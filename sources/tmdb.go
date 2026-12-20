package sources

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TMDb uses The Movie Database API (themoviedb.org). Accepts either a v3 API key
// or a v4 "API Read Access Token".
type TMDb struct {
	Key      string
	Language string
}

var tmdbLim = &limiter{gap: 120 * time.Millisecond}

func (t *TMDb) req(path string, q url.Values) (request, error) {
	if strings.TrimSpace(t.Key) == "" {
		return request{}, ErrNeedKey{"TMDb"}
	}
	if q == nil {
		q = url.Values{}
	}
	if t.Language != "" {
		q.Set("language", t.Language)
	}
	r := request{lim: tmdbLim, headers: map[string]string{}}
	key := strings.TrimSpace(t.Key)
	if strings.HasPrefix(key, "eyJ") { // a v4 read access token (JWT)
		r.headers["Authorization"] = "Bearer " + key
	} else {
		q.Set("api_key", key)
	}
	r.url = "https://api.themoviedb.org/3" + path + "?" + q.Encode()
	return r, nil
}

type tmdbSearch struct {
	Results []struct {
		ID            int    `json:"id"`
		Name          string `json:"name"`
		OriginalName  string `json:"original_name"`
		Title         string `json:"title"`
		OriginalTitle string `json:"original_title"`
		FirstAir      string `json:"first_air_date"`
		Release       string `json:"release_date"`
		Overview      string `json:"overview"`
	} `json:"results"`
}

func (t *TMDb) SearchShows(ctx context.Context, query string, year int) ([]Hit, error) {
	q := url.Values{"query": {query}}
	if year > 0 {
		q.Set("first_air_date_year", fmt.Sprint(year))
	}
	r, err := t.req("/search/tv", q)
	if err != nil {
		return nil, err
	}
	var res tmdbSearch
	if err := getJSON(ctx, r, &res); err != nil {
		return nil, err
	}
	if len(res.Results) == 0 && year > 0 { // the year in a filename is sometimes wrong
		return t.SearchShows(ctx, query, 0)
	}
	hits := []Hit{}
	for _, x := range res.Results {
		h := Hit{ID: fmt.Sprint(x.ID), Name: x.Name, Year: yearOf(x.FirstAir), Overview: shorten(x.Overview, 220)}
		if x.OriginalName != "" && x.OriginalName != x.Name {
			h.Extra = x.OriginalName
		}
		hits = append(hits, h)
	}
	return hits, nil
}

func (t *TMDb) GetShow(ctx context.Context, id string) (*Show, error) {
	r, err := t.req("/tv/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	var info struct {
		Name     string `json:"name"`
		FirstAir string `json:"first_air_date"`
		Seasons  []struct {
			Number int `json:"season_number"`
		} `json:"seasons"`
	}
	if err := getJSON(ctx, r, &info); err != nil {
		return nil, err
	}
	show := &Show{Name: info.Name, Year: yearOf(info.FirstAir)}
	for _, s := range info.Seasons {
		r, err := t.req(fmt.Sprintf("/tv/%s/season/%d", url.PathEscape(id), s.Number), nil)
		if err != nil {
			return nil, err
		}
		var season struct {
			Episodes []struct {
				ID      int    `json:"id"`
				Number  int    `json:"episode_number"`
				Season  int    `json:"season_number"`
				Name    string `json:"name"`
				AirDate string `json:"air_date"`
				Runtime *int   `json:"runtime"`
			} `json:"episodes"`
		}
		if err := getJSON(ctx, r, &season); err != nil {
			if err == errNotFound {
				continue
			}
			return nil, err
		}
		for _, e := range season.Episodes {
			show.Episodes = append(show.Episodes, Episode{ID: strconv.Itoa(e.ID), Season: e.Season, Number: e.Number, Title: e.Name, AirDate: e.AirDate, Runtime: deref(e.Runtime)})
		}
	}
	FillAbsolute(show.Episodes)
	return show, nil
}

func (t *TMDb) SearchMovies(ctx context.Context, query string, year int) ([]Hit, error) {
	q := url.Values{"query": {query}}
	if year > 0 {
		q.Set("year", fmt.Sprint(year))
	}
	r, err := t.req("/search/movie", q)
	if err != nil {
		return nil, err
	}
	var res tmdbSearch
	if err := getJSON(ctx, r, &res); err != nil {
		return nil, err
	}
	if len(res.Results) == 0 && year > 0 {
		return t.SearchMovies(ctx, query, 0)
	}
	hits := []Hit{}
	for _, x := range res.Results {
		h := Hit{ID: fmt.Sprint(x.ID), Name: x.Title, Year: yearOf(x.Release), Overview: shorten(x.Overview, 220)}
		if x.OriginalTitle != "" && x.OriginalTitle != x.Title {
			h.Extra = x.OriginalTitle
		}
		hits = append(hits, h)
	}
	return hits, nil
}
