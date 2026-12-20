package sources

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ITunes uses Apple's iTunes Search API (itunes.apple.com). It needs no key and covers
// movies, TV shows and music.
type ITunes struct {
	Country string // store country, e.g. "US", "GB"
}

// ITunesBase can be pointed at a test server.
var ITunesBase = "https://itunes.apple.com"

// Apple allows roughly 20 requests a minute.
var itunesLim = &limiter{gap: 3 * time.Second}

func (t ITunes) country() string {
	if c := strings.TrimSpace(t.Country); c != "" {
		return c
	}
	return "US"
}

type itunesItem struct {
	WrapperType    string `json:"wrapperType"`
	Kind           string `json:"kind"`
	ArtistID       int64  `json:"artistId"`
	CollectionID   int64  `json:"collectionId"`
	TrackID        int64  `json:"trackId"`
	ArtistName     string `json:"artistName"`
	CollectionName string `json:"collectionName"`
	TrackName      string `json:"trackName"`
	TrackNumber    int    `json:"trackNumber"`
	TrackCount     int    `json:"trackCount"`
	DiscNumber     int    `json:"discNumber"`
	DiscCount      int    `json:"discCount"`
	ReleaseDate    string `json:"releaseDate"`
	TrackTimeMs    int    `json:"trackTimeMillis"`
	Genre          string `json:"primaryGenreName"`
	Short          string `json:"shortDescription"`
	Long           string `json:"longDescription"`
}

func (t ITunes) call(ctx context.Context, path string, q url.Values) ([]itunesItem, error) {
	q.Set("country", t.country())
	var res struct {
		Results []itunesItem `json:"results"`
	}
	if err := getJSON(ctx, request{url: ITunesBase + path + "?" + q.Encode(), lim: itunesLim}, &res); err != nil {
		return nil, err
	}
	return res.Results, nil
}

func (t ITunes) search(ctx context.Context, term, media, entity string) ([]itunesItem, error) {
	return t.call(ctx, "/search", url.Values{"term": {term}, "media": {media}, "entity": {entity}, "limit": {"50"}})
}

func (t ITunes) lookup(ctx context.Context, id, entity string) ([]itunesItem, error) {
	q := url.Values{"id": {id}, "limit": {"200"}}
	if entity != "" {
		q.Set("entity", entity)
	}
	return t.call(ctx, "/lookup", q)
}

// ---- Movies ----

func (t ITunes) SearchMovies(ctx context.Context, query string, year int) ([]Hit, error) {
	results, err := t.search(ctx, query, "movie", "movie")
	if err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, r := range results {
		if r.TrackName == "" {
			continue
		}
		y := yearOf(r.ReleaseDate)
		if year > 0 && y > 0 && abs(y-year) > 1 {
			continue
		}
		desc := r.Short
		if desc == "" {
			desc = r.Long
		}
		hits = append(hits, Hit{ID: strconv.FormatInt(r.TrackID, 10), Name: r.TrackName, Year: y, Extra: r.Genre, Overview: shorten(desc, 220)})
	}
	if len(hits) == 0 && year > 0 {
		return t.SearchMovies(ctx, query, 0)
	}
	return hits, nil
}

// ---- TV ----

var reITunesSeason = regexp.MustCompile(`(?i)\b(?:season|series|staffel|saison|temporada)\s*(\d{1,3})\b`)

// SearchShows finds shows by searching their seasons, which is how iTunes sells TV.
func (t ITunes) SearchShows(ctx context.Context, query string, year int) ([]Hit, error) {
	results, err := t.search(ctx, query, "tvShow", "tvSeason")
	if err != nil {
		return nil, err
	}
	type agg struct {
		hit     Hit
		seasons int
	}
	byShow := map[int64]*agg{}
	order := []int64{}
	for _, r := range results {
		if r.ArtistID == 0 || r.ArtistName == "" {
			continue
		}
		a := byShow[r.ArtistID]
		if a == nil {
			a = &agg{hit: Hit{ID: strconv.FormatInt(r.ArtistID, 10), Name: r.ArtistName, Extra: r.Genre}}
			byShow[r.ArtistID] = a
			order = append(order, r.ArtistID)
		}
		a.seasons++
		if y := yearOf(r.ReleaseDate); y > 0 && (a.hit.Year == 0 || y < a.hit.Year) {
			a.hit.Year = y
		}
	}
	hits := []Hit{}
	for _, id := range order {
		a := byShow[id]
		a.hit.Overview = fmt.Sprintf("%d season(s) on iTunes", a.seasons)
		if year > 0 && a.hit.Year > 0 && abs(a.hit.Year-year) > 1 {
			continue
		}
		hits = append(hits, a.hit)
	}
	if len(hits) == 0 && year > 0 {
		return t.SearchShows(ctx, query, 0)
	}
	return hits, nil
}

// GetShow fetches every season of a show, then each season's episodes.
func (t ITunes) GetShow(ctx context.Context, id string) (*Show, error) {
	items, err := t.lookup(ctx, id, "tvSeason")
	if err != nil {
		return nil, err
	}
	show := &Show{}
	type season struct {
		num int
		id  int64
	}
	seen := map[int]bool{}
	var seasons []season
	for _, it := range items {
		if it.WrapperType == "artist" {
			show.Name = it.ArtistName
			continue
		}
		if it.WrapperType != "collection" || it.CollectionID == 0 {
			continue
		}
		if show.Name == "" {
			show.Name = it.ArtistName
		}
		n := 0
		if m := reITunesSeason.FindStringSubmatch(it.CollectionName); m != nil {
			n, _ = strconv.Atoi(m[1])
		}
		if n == 0 || seen[n] { // HD and SD copies of a season share a number
			continue
		}
		seen[n] = true
		seasons = append(seasons, season{n, it.CollectionID})
		if y := yearOf(it.ReleaseDate); y > 0 && (show.Year == 0 || y < show.Year) {
			show.Year = y
		}
	}
	if len(seasons) == 0 {
		return nil, fmt.Errorf("iTunes has no numbered seasons for this show")
	}
	sort.Slice(seasons, func(i, j int) bool { return seasons[i].num < seasons[j].num })
	for _, s := range seasons {
		eps, err := t.lookup(ctx, strconv.FormatInt(s.id, 10), "tvEpisode")
		if err != nil {
			return nil, err
		}
		for _, e := range eps {
			if e.WrapperType != "track" || e.TrackNumber == 0 {
				continue
			}
			date := e.ReleaseDate
			if len(date) > 10 {
				date = date[:10]
			}
			show.Episodes = append(show.Episodes, Episode{Season: s.num, Number: e.TrackNumber, Title: e.TrackName, AirDate: date, Runtime: (e.TrackTimeMs + 30000) / 60000})
		}
	}
	FillAbsolute(show.Episodes)
	return show, nil
}

// ---- Music ----

// iTunes labels some releases as singles or EPs inside the title; those labels aren't
// part of the album name.
var reStoreSuffix = regexp.MustCompile(`\s+-\s+(Single|EP)$`)

func cleanAlbum(s string) string { return reStoreSuffix.ReplaceAllString(strings.TrimSpace(s), "") }

func (t ITunes) SearchAlbums(ctx context.Context, album, artist string, trackCount int) ([]Hit, error) {
	term := strings.TrimSpace(album + " " + artist)
	if term == "" {
		return nil, fmt.Errorf("need an album or artist name to search")
	}
	results, err := t.search(ctx, term, "music", "album")
	if err != nil {
		return nil, err
	}
	type ranked struct {
		h     Hit
		score int
	}
	var list []ranked
	for i, r := range results {
		if r.CollectionID == 0 {
			continue
		}
		info := []string{fmt.Sprintf("%d tracks", r.TrackCount)}
		if r.Genre != "" {
			info = append(info, r.Genre)
		}
		if d := r.ReleaseDate; len(d) >= 10 {
			info = append(info, d[:10])
		}
		h := Hit{ID: strconv.FormatInt(r.CollectionID, 10), Name: cleanAlbum(r.CollectionName), Year: yearOf(r.ReleaseDate),
			Extra: r.ArtistName, Overview: strings.Join(info, " · ")}
		score := 100 - i
		if trackCount > 0 && r.TrackCount == trackCount {
			score += 50
		}
		if artist != "" && Normalize(r.ArtistName) == Normalize(artist) {
			score += 30
		}
		list = append(list, ranked{h, score})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	hits := []Hit{}
	for _, x := range list {
		hits = append(hits, x.h)
	}
	return hits, nil
}

func (t ITunes) GetAlbum(ctx context.Context, id string) (*Album, error) {
	items, err := t.lookup(ctx, id, "song")
	if err != nil {
		return nil, err
	}
	a := &Album{ID: id}
	for _, it := range items {
		switch it.WrapperType {
		case "collection":
			a.Title, a.Artist, a.Year, a.Genre, a.Discs = cleanAlbum(it.CollectionName), it.ArtistName, yearOf(it.ReleaseDate), it.Genre, 1
		case "track":
			if it.Kind != "" && it.Kind != "song" {
				continue
			}
			disc := it.DiscNumber
			if disc == 0 {
				disc = 1
			}
			if it.DiscCount > a.Discs {
				a.Discs = it.DiscCount
			}
			a.Tracks = append(a.Tracks, Track{Disc: disc, Number: it.TrackNumber, Title: it.TrackName, Artist: it.ArtistName})
		}
	}
	if a.Title == "" && len(a.Tracks) == 0 {
		return nil, fmt.Errorf("iTunes has no tracks for this album")
	}
	sort.SliceStable(a.Tracks, func(i, j int) bool {
		if a.Tracks[i].Disc != a.Tracks[j].Disc {
			return a.Tracks[i].Disc < a.Tracks[j].Disc
		}
		return a.Tracks[i].Number < a.Tracks[j].Number
	})
	return a, nil
}

func (t ITunes) SearchRecordings(ctx context.Context, title, artist string) ([]Hit, error) {
	term := strings.TrimSpace(title + " " + artist)
	if term == "" {
		return nil, fmt.Errorf("need a song title to search")
	}
	results, err := t.search(ctx, term, "music", "song")
	if err != nil {
		return nil, err
	}
	hits := []Hit{}
	seen := map[string]bool{}
	for _, r := range results {
		if r.TrackID == 0 {
			continue
		}
		key := strings.ToLower(r.TrackName + "|" + r.ArtistName + "|" + cleanAlbum(r.CollectionName))
		if seen[key] {
			continue
		}
		seen[key] = true
		album := cleanAlbum(r.CollectionName)
		y := yearOf(r.ReleaseDate)
		if y > 0 {
			album += fmt.Sprintf(" (%d)", y)
		}
		single := strings.HasSuffix(strings.TrimSpace(r.CollectionName), " - Single") || Normalize(cleanAlbum(r.CollectionName)) == Normalize(r.TrackName)
		hits = append(hits, Hit{ID: strconv.FormatInt(r.TrackID, 10), Name: r.TrackName, Extra: r.ArtistName, Year: y, Overview: album, Single: single})
	}
	return hits, nil
}

func (t ITunes) GetRecording(ctx context.Context, id string) (*Recording, error) {
	items, err := t.lookup(ctx, id, "")
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.WrapperType != "track" {
			continue
		}
		disc := it.DiscNumber
		typ := "Album"
		if strings.HasSuffix(strings.TrimSpace(it.CollectionName), " - Single") || Normalize(cleanAlbum(it.CollectionName)) == Normalize(it.TrackName) {
			typ = "Single"
		}
		return &Recording{ID: id, Title: it.TrackName, Artist: it.ArtistName, Genre: it.Genre, Track: it.TrackNumber, Disc: disc,
			Releases: []RecRelease{{Title: cleanAlbum(it.CollectionName), Year: yearOf(it.ReleaseDate), Type: typ}}}, nil
	}
	return nil, fmt.Errorf("iTunes has no track %s", id)
}
