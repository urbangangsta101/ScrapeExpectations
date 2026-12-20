package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TVDB uses TheTVDB v4 API (thetvdb.com). Needs a project API key; a subscriber PIN
// is only needed for user-supported keys.
type TVDB struct {
	Key string
	Pin string
}

var (
	tvdbLim      = &limiter{gap: 150 * time.Millisecond}
	tvdbTokenMu  sync.Mutex
	tvdbToken    string
	tvdbTokenKey string
	tvdbTokenAt  time.Time
)

const tvdbBase = "https://api4.thetvdb.com/v4"

func (t *TVDB) token(ctx context.Context) (string, error) {
	key := strings.TrimSpace(t.Key)
	if key == "" {
		return "", ErrNeedKey{"TheTVDB"}
	}
	tvdbTokenMu.Lock()
	defer tvdbTokenMu.Unlock()
	if tvdbToken != "" && tvdbTokenKey == key+t.Pin && time.Since(tvdbTokenAt) < 20*24*time.Hour {
		return tvdbToken, nil
	}
	body := map[string]string{"apikey": key}
	if strings.TrimSpace(t.Pin) != "" {
		body["pin"] = strings.TrimSpace(t.Pin)
	}
	var res struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := getJSON(ctx, request{method: "POST", url: tvdbBase + "/login", body: body, lim: tvdbLim}, &res); err != nil {
		return "", fmt.Errorf("TheTVDB sign-in failed: %v", err)
	}
	if res.Data.Token == "" {
		return "", fmt.Errorf("TheTVDB did not accept the API key")
	}
	tvdbToken, tvdbTokenKey, tvdbTokenAt = res.Data.Token, key+t.Pin, time.Now()
	return tvdbToken, nil
}

func (t *TVDB) get(ctx context.Context, path string, v any) error {
	tok, err := t.token(ctx)
	if err != nil {
		return err
	}
	return getJSON(ctx, request{url: tvdbBase + path, lim: tvdbLim, headers: map[string]string{"Authorization": "Bearer " + tok}}, v)
}

type tvdbHit struct {
	TVDBID       string            `json:"tvdb_id"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Year         string            `json:"year"`
	FirstAir     string            `json:"first_air_time"`
	Overview     string            `json:"overview"`
	Translations map[string]string `json:"translations"`
	Overviews    map[string]string `json:"overviews"`
	Aliases      []string          `json:"aliases"`
}

func (t *TVDB) search(ctx context.Context, query, kind string, year int) ([]Hit, error) {
	q := url.Values{"query": {query}, "type": {kind}, "limit": {"20"}}
	if year > 0 {
		q.Set("year", fmt.Sprint(year))
	}
	var res struct {
		Data []tvdbHit `json:"data"`
	}
	if err := t.get(ctx, "/search?"+q.Encode(), &res); err != nil {
		return nil, err
	}
	if len(res.Data) == 0 && year > 0 {
		return t.search(ctx, query, kind, 0)
	}
	hits := []Hit{}
	for _, x := range res.Data {
		id := x.TVDBID
		if id == "" {
			id = x.ID[strings.LastIndex(x.ID, "-")+1:]
		}
		name := x.Name
		if en := x.Translations["eng"]; en != "" {
			name = en
		}
		ov := x.Overview
		if en := x.Overviews["eng"]; en != "" {
			ov = en
		}
		y := yearOf(x.Year)
		if y == 0 {
			y = yearOf(x.FirstAir)
		}
		h := Hit{ID: id, Name: name, Year: y, Overview: shorten(ov, 220)}
		if name != x.Name {
			h.Extra = x.Name
		}
		hits = append(hits, h)
	}
	return hits, nil
}

func (t *TVDB) SearchShows(ctx context.Context, query string, year int) ([]Hit, error) {
	return t.search(ctx, query, "series", year)
}

func (t *TVDB) SearchMovies(ctx context.Context, query string, year int) ([]Hit, error) {
	return t.search(ctx, query, "movie", year)
}

func (t *TVDB) GetShow(ctx context.Context, id string) (*Show, error) {
	show := &Show{}
	for page := 0; page < 100; page++ {
		var res struct {
			Data struct {
				Series struct {
					Name     string `json:"name"`
					Year     string `json:"year"`
					FirstAir string `json:"firstAired"`
				} `json:"series"`
				Episodes []struct {
					ID       int    `json:"id"`
					Season   int    `json:"seasonNumber"`
					Number   int    `json:"number"`
					Absolute int    `json:"absoluteNumber"`
					Name     string `json:"name"`
					Aired    string `json:"aired"`
					Runtime  *int   `json:"runtime"`
				} `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next json.RawMessage `json:"next"`
			} `json:"links"`
		}
		path := fmt.Sprintf("/series/%s/episodes/default/eng?page=%d", url.PathEscape(id), page)
		if err := t.get(ctx, path, &res); err != nil {
			if err == errNotFound && page == 0 { // no English translation: fall back to the original language
				return t.getShowOriginal(ctx, id)
			}
			return nil, err
		}
		if page == 0 {
			show.Name = res.Data.Series.Name
			show.Year = yearOf(res.Data.Series.Year)
			if show.Year == 0 {
				show.Year = yearOf(res.Data.Series.FirstAir)
			}
		}
		for _, e := range res.Data.Episodes {
			show.Episodes = append(show.Episodes, Episode{ID: strconv.Itoa(e.ID), Season: e.Season, Number: e.Number, Absolute: e.Absolute, Title: e.Name, AirDate: e.Aired, Runtime: deref(e.Runtime)})
		}
		next := strings.TrimSpace(string(res.Links.Next))
		if len(res.Data.Episodes) == 0 || next == "" || next == "null" || next == `""` {
			break
		}
	}
	FillAbsolute(show.Episodes)
	return show, nil
}

func (t *TVDB) getShowOriginal(ctx context.Context, id string) (*Show, error) {
	show := &Show{}
	for page := 0; page < 100; page++ {
		var res struct {
			Data struct {
				Series struct {
					Name string `json:"name"`
					Year string `json:"year"`
				} `json:"series"`
				Episodes []struct {
					ID       int    `json:"id"`
					Season   int    `json:"seasonNumber"`
					Number   int    `json:"number"`
					Absolute int    `json:"absoluteNumber"`
					Name     string `json:"name"`
					Aired    string `json:"aired"`
					Runtime  *int   `json:"runtime"`
				} `json:"episodes"`
			} `json:"data"`
		}
		if err := t.get(ctx, fmt.Sprintf("/series/%s/episodes/default?page=%d", url.PathEscape(id), page), &res); err != nil {
			return nil, err
		}
		if page == 0 {
			show.Name, show.Year = res.Data.Series.Name, yearOf(res.Data.Series.Year)
		}
		if len(res.Data.Episodes) == 0 {
			break
		}
		for _, e := range res.Data.Episodes {
			show.Episodes = append(show.Episodes, Episode{ID: strconv.Itoa(e.ID), Season: e.Season, Number: e.Number, Absolute: e.Absolute, Title: e.Name, AirDate: e.Aired, Runtime: deref(e.Runtime)})
		}
		if len(res.Data.Episodes) < 500 {
			break
		}
	}
	FillAbsolute(show.Episodes)
	return show, nil
}
