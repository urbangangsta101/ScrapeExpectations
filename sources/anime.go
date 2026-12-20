package sources

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Anime sources, no keys needed. Each series entry is numbered from episode 1 (season 1),
// with absolute numbers too, so "Show - 05.mkv" and "Show S01E05.mkv" both match.

// ---------- AniList (GraphQL) ----------

var (
	AniListURL = "https://graphql.anilist.co"
	// AniList allows 90 requests a minute (30 while it says it's degraded); stay under 30
	anilistLim = &limiter{gap: 2100 * time.Millisecond}
)

type AniList struct{}

type alTitle struct {
	Romaji  string `json:"romaji"`
	English string `json:"english"`
}

func (t alTitle) best() (string, string) {
	if t.English != "" {
		return t.English, t.Romaji
	}
	return t.Romaji, ""
}

type alMedia struct {
	ID        int      `json:"id"`
	Title     alTitle  `json:"title"`
	Synonyms  []string `json:"synonyms"`
	Format    string   `json:"format"`
	Episodes  *int     `json:"episodes"`
	Duration  *int     `json:"duration"`
	StartDate struct {
		Year *int `json:"year"`
	} `json:"startDate"`
	Description       string `json:"description"`
	NextAiringEpisode *struct {
		Episode int `json:"episode"`
	} `json:"nextAiringEpisode"`
	StreamingEpisodes []struct {
		Title string `json:"title"`
	} `json:"streamingEpisodes"`
	AiringSchedule struct {
		Nodes []struct {
			Episode  int   `json:"episode"`
			AiringAt int64 `json:"airingAt"`
		} `json:"nodes"`
	} `json:"airingSchedule"`
}

func (AniList) query(ctx context.Context, q string, vars map[string]any, v any) error {
	return getJSON(ctx, request{method: "POST", url: AniListURL, lim: anilistLim,
		headers: map[string]string{"Accept": "application/json"},
		body:    map[string]any{"query": q, "variables": vars}}, v)
}

const alSearch = `query ($q: String, $formats: [MediaFormat]) { Page(perPage: 15) { media(search: $q, type: ANIME, format_in: $formats, sort: SEARCH_MATCH) {
  id title { romaji english } synonyms format episodes startDate { year } description(asHtml: false) } } }`

func (a AniList) search(ctx context.Context, query string, year int, formats []string) ([]Hit, error) {
	var res struct {
		Data struct {
			Page struct {
				Media []alMedia `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}
	if err := a.query(ctx, alSearch, map[string]any{"q": query, "formats": formats}, &res); err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, m := range res.Data.Page.Media {
		name, other := m.Title.best()
		h := Hit{ID: strconv.Itoa(m.ID), Name: name, Extra: other, Overview: shorten(m.Description, 160)}
		if m.StartDate.Year != nil {
			h.Year = *m.StartDate.Year
		}
		info := []string{strings.ReplaceAll(m.Format, "_", " ")}
		if m.Episodes != nil && m.Format != "MOVIE" {
			info = append(info, fmt.Sprintf("%d episodes", *m.Episodes))
		}
		h.Overview = strings.TrimSpace(strings.Join(info, " · ") + ". " + h.Overview)
		hits = append(hits, h)
	}
	return sortByYear(hits, year), nil
}

func (a AniList) SearchShows(ctx context.Context, query string, year int) ([]Hit, error) {
	return a.search(ctx, query, year, []string{"TV", "TV_SHORT", "ONA", "OVA", "SPECIAL"})
}

func (a AniList) SearchMovies(ctx context.Context, query string, year int) ([]Hit, error) {
	return a.search(ctx, query, year, []string{"MOVIE"})
}

const alShow = `query ($id: Int) { Media(id: $id, type: ANIME) { id title { romaji english } format episodes startDate { year }
  nextAiringEpisode { episode } streamingEpisodes { title } airingSchedule(perPage: 50) { nodes { episode airingAt } } } }`

var reStreamEp = regexp.MustCompile(`(?i)^\s*(?:episode|ep\.?)\s*(\d+)\s*[-:–]\s*(.+)$`)

func (a AniList) GetShow(ctx context.Context, id string) (*Show, error) {
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil, fmt.Errorf("not an AniList ID: %s", id)
	}
	var res struct {
		Data struct {
			Media *alMedia `json:"Media"`
		} `json:"data"`
	}
	if err := a.query(ctx, alShow, map[string]any{"id": n}, &res); err != nil {
		return nil, err
	}
	m := res.Data.Media
	if m == nil {
		return nil, fmt.Errorf("AniList has no anime %s", id)
	}
	name, _ := m.Title.best()
	sh := &Show{Name: name}
	if m.StartDate.Year != nil {
		sh.Year = *m.StartDate.Year
	}
	count := 0
	if m.Episodes != nil {
		count = *m.Episodes
	}
	if m.NextAiringEpisode != nil && m.NextAiringEpisode.Episode-1 > count {
		count = m.NextAiringEpisode.Episode - 1 // still airing: what's out so far
	}
	titles := map[int]string{}
	for _, s := range m.StreamingEpisodes { // "Episode 3 - Title", from legal streaming sites
		if mm := reStreamEp.FindStringSubmatch(s.Title); mm != nil {
			k, _ := strconv.Atoi(mm[1])
			if titles[k] == "" {
				titles[k] = strings.TrimSpace(mm[2])
			}
			if k > count {
				count = k
			}
		}
	}
	dates := map[int]string{}
	for _, s := range m.AiringSchedule.Nodes {
		dates[s.Episode] = time.Unix(s.AiringAt, 0).UTC().Format("2006-01-02")
	}
	for e := 1; e <= count; e++ {
		sh.Episodes = append(sh.Episodes, Episode{ID: fmt.Sprintf("%s-%d", id, e), Season: 1, Number: e, Absolute: e, Title: titles[e], AirDate: dates[e]})
	}
	return sh, nil
}

// ---------- Kitsu (JSON:API) ----------

var (
	KitsuBase = "https://kitsu.io/api/edge"
	kitsuLim  = &limiter{gap: 300 * time.Millisecond}
)

type Kitsu struct{}

type ksTitles struct {
	En   string `json:"en"`
	EnUS string `json:"en_us"`
	EnJP string `json:"en_jp"`
}

type ksAnime struct {
	ID         string `json:"id"`
	Attributes struct {
		CanonicalTitle string   `json:"canonicalTitle"`
		Titles         ksTitles `json:"titles"`
		StartDate      string   `json:"startDate"`
		EpisodeCount   *int     `json:"episodeCount"`
		Subtype        string   `json:"subtype"`
		Synopsis       string   `json:"synopsis"`
	} `json:"attributes"`
}

func (ksAnime) title(a ksTitles, canonical string) (string, string) {
	en := a.En
	if en == "" {
		en = a.EnUS
	}
	if en != "" && !strings.EqualFold(en, canonical) {
		return en, canonical
	}
	return canonical, ""
}

func (Kitsu) get(ctx context.Context, path string, q url.Values, v any) error {
	u := KitsuBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return getJSON(ctx, request{url: u, lim: kitsuLim, headers: map[string]string{"Accept": "application/vnd.api+json"}}, v)
}

func (k Kitsu) search(ctx context.Context, query string, year int, subtypes string) ([]Hit, error) {
	var res struct {
		Data []ksAnime `json:"data"`
	}
	if err := k.get(ctx, "/anime", url.Values{"filter[text]": {query}, "filter[subtype]": {subtypes}, "page[limit]": {"15"}}, &res); err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, a := range res.Data {
		name, other := a.title(a.Attributes.Titles, a.Attributes.CanonicalTitle)
		info := []string{strings.ToUpper(a.Attributes.Subtype)}
		if a.Attributes.EpisodeCount != nil && a.Attributes.Subtype != "movie" {
			info = append(info, fmt.Sprintf("%d episodes", *a.Attributes.EpisodeCount))
		}
		hits = append(hits, Hit{ID: a.ID, Name: name, Extra: other, Year: yearOf(a.Attributes.StartDate),
			Overview: strings.Join(info, " · ") + ". " + shorten(a.Attributes.Synopsis, 160)})
	}
	return sortByYear(hits, year), nil
}

func (k Kitsu) SearchShows(ctx context.Context, query string, year int) ([]Hit, error) {
	return k.search(ctx, query, year, "TV,ONA,OVA,special")
}

func (k Kitsu) SearchMovies(ctx context.Context, query string, year int) ([]Hit, error) {
	return k.search(ctx, query, year, "movie")
}

func (k Kitsu) GetShow(ctx context.Context, id string) (*Show, error) {
	var one struct {
		Data ksAnime `json:"data"`
	}
	if err := k.get(ctx, "/anime/"+url.PathEscape(id), nil, &one); err != nil {
		if err == errNotFound {
			return nil, fmt.Errorf("Kitsu has no anime %s", id)
		}
		return nil, err
	}
	name, _ := one.Data.title(one.Data.Attributes.Titles, one.Data.Attributes.CanonicalTitle)
	sh := &Show{Name: name, Year: yearOf(one.Data.Attributes.StartDate)}
	for offset := 0; offset < 3000; offset += 20 {
		var page struct {
			Data []struct {
				ID         string `json:"id"`
				Attributes struct {
					CanonicalTitle string   `json:"canonicalTitle"`
					Titles         ksTitles `json:"titles"`
					Number         *int     `json:"number"`
					Airdate        string   `json:"airdate"`
					Length         *int     `json:"length"`
				} `json:"attributes"`
			} `json:"data"`
			Links struct {
				Next string `json:"next"`
			} `json:"links"`
		}
		q := url.Values{"page[limit]": {"20"}, "page[offset]": {strconv.Itoa(offset)}, "sort": {"number"}}
		if err := k.get(ctx, "/anime/"+url.PathEscape(id)+"/episodes", q, &page); err != nil {
			return nil, err
		}
		for _, e := range page.Data {
			if e.Attributes.Number == nil || *e.Attributes.Number <= 0 {
				continue
			}
			t := e.Attributes.Titles.EnUS
			if t == "" {
				t = e.Attributes.Titles.En
			}
			if t == "" {
				t = e.Attributes.CanonicalTitle
			}
			n := *e.Attributes.Number
			sh.Episodes = append(sh.Episodes, Episode{ID: e.ID, Season: 1, Number: n, Absolute: n, Title: t, AirDate: e.Attributes.Airdate, Runtime: deref(e.Attributes.Length)})
		}
		if page.Links.Next == "" || len(page.Data) == 0 {
			break
		}
	}
	return sh, nil
}

// sortByYear puts results from the year asked for first.
func sortByYear(hits []Hit, year int) []Hit {
	if year <= 0 {
		return hits
	}
	var first, rest []Hit
	for _, h := range hits {
		if h.Year == year {
			first = append(first, h)
		} else {
			rest = append(rest, h)
		}
	}
	return append(first, rest...)
}
