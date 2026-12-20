package sources

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TVMaze uses the free TVMaze API (tvmaze.com). No key needed.
type TVMaze struct{}

var tvmazeLim = &limiter{gap: 550 * time.Millisecond} // 20 calls / 10 s

func (TVMaze) SearchShows(ctx context.Context, query string, year int) ([]Hit, error) {
	var res []struct {
		Show struct {
			ID        int    `json:"id"`
			Name      string `json:"name"`
			Premiered string `json:"premiered"`
			Summary   string `json:"summary"`
			Network   *struct {
				Name    string `json:"name"`
				Country *struct {
					Code string `json:"code"`
				} `json:"country"`
			} `json:"network"`
		} `json:"show"`
	}
	u := "https://api.tvmaze.com/search/shows?q=" + url.QueryEscape(query)
	if err := getJSON(ctx, request{url: u, lim: tvmazeLim}, &res); err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, r := range res {
		h := Hit{ID: fmt.Sprint(r.Show.ID), Name: r.Show.Name, Year: yearOf(r.Show.Premiered), Overview: shorten(r.Show.Summary, 220)}
		if r.Show.Network != nil {
			h.Extra = ""
			h.Overview = strings.TrimSpace(r.Show.Network.Name + ". " + h.Overview)
		}
		hits = append(hits, h)
	}
	return hits, nil
}

func (TVMaze) GetShow(ctx context.Context, id string) (*Show, error) {
	var info struct {
		Name      string `json:"name"`
		Premiered string `json:"premiered"`
	}
	if err := getJSON(ctx, request{url: "https://api.tvmaze.com/shows/" + url.PathEscape(id), lim: tvmazeLim}, &info); err != nil {
		return nil, err
	}
	var eps []struct {
		ID      int    `json:"id"`
		Season  int    `json:"season"`
		Number  *int   `json:"number"`
		Name    string `json:"name"`
		Type    string `json:"type"`
		AirDate string `json:"airdate"`
		Runtime *int   `json:"runtime"`
	}
	if err := getJSON(ctx, request{url: "https://api.tvmaze.com/shows/" + url.PathEscape(id) + "/episodes?specials=1", lim: tvmazeLim}, &eps); err != nil {
		return nil, err
	}
	show := &Show{Name: info.Name, Year: yearOf(info.Premiered)}
	specials := 0
	for _, e := range eps {
		if e.Number == nil { // TVMaze specials have no number; list them as season 0
			specials++
			show.Episodes = append(show.Episodes, Episode{ID: strconv.Itoa(e.ID), Season: 0, Number: specials, Title: e.Name, AirDate: e.AirDate, Runtime: deref(e.Runtime)})
			continue
		}
		show.Episodes = append(show.Episodes, Episode{ID: strconv.Itoa(e.ID), Season: e.Season, Number: *e.Number, Title: e.Name, AirDate: e.AirDate, Runtime: deref(e.Runtime)})
	}
	FillAbsolute(show.Episodes)
	return show, nil
}

// OMDb gives IMDb data through the OMDb API (omdbapi.com), which needs a free key.
// IMDb itself has no free API and does not allow scraping its pages.
type OMDb struct{ Key string }

var omdbLim = &limiter{gap: 120 * time.Millisecond}

func (o OMDb) get(ctx context.Context, q url.Values, v any) error {
	if strings.TrimSpace(o.Key) == "" {
		return ErrNeedKey{"IMDb (OMDb)"}
	}
	q.Set("apikey", strings.TrimSpace(o.Key))
	return getJSON(ctx, request{url: "https://www.omdbapi.com/?" + q.Encode(), lim: omdbLim}, v)
}

func (o OMDb) search(ctx context.Context, query, kind string, year int) ([]Hit, error) {
	hits := []Hit{}
	// an exact title lookup first: OMDb search is loose and ranks poorly
	exact := url.Values{"t": {query}, "type": {kind}}
	if year > 0 {
		exact.Set("y", fmt.Sprint(year))
	}
	var one struct {
		Title, Year, ImdbID, Plot, Response, Error string
	}
	if err := o.get(ctx, exact, &one); err != nil {
		return nil, err
	}
	if err := omdbErr(one.Response, one.Error); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	if one.Response == "True" {
		hits = append(hits, Hit{ID: one.ImdbID, Name: one.Title, Year: yearOf(one.Year), Overview: shorten(one.Plot, 220), Extra: ""})
		seen[one.ImdbID] = true
	}
	q := url.Values{"s": {query}, "type": {kind}}
	if year > 0 {
		q.Set("y", fmt.Sprint(year))
	}
	var res struct {
		Search []struct {
			Title, Year, ImdbID string
		}
		Response, Error string
	}
	if err := o.get(ctx, q, &res); err != nil {
		return nil, err
	}
	if err := omdbErr(res.Response, res.Error); err != nil {
		return nil, err
	}
	for _, r := range res.Search {
		if !seen[r.ImdbID] {
			hits = append(hits, Hit{ID: r.ImdbID, Name: r.Title, Year: yearOf(r.Year), Overview: "IMDb " + r.ImdbID})
			seen[r.ImdbID] = true
		}
	}
	if len(hits) == 0 && year > 0 {
		return o.search(ctx, query, kind, 0)
	}
	return hits, nil
}

func (o OMDb) SearchShows(ctx context.Context, query string, year int) ([]Hit, error) {
	return o.search(ctx, query, "series", year)
}

func (o OMDb) SearchMovies(ctx context.Context, query string, year int) ([]Hit, error) {
	return o.search(ctx, query, "movie", year)
}

func (o OMDb) GetShow(ctx context.Context, id string) (*Show, error) {
	var info struct {
		Title, Year, TotalSeasons string
		Response                  string
	}
	if err := o.get(ctx, url.Values{"i": {id}}, &info); err != nil {
		return nil, err
	}
	if info.Response != "True" {
		return nil, fmt.Errorf("IMDb title %s not found", id)
	}
	show := &Show{Name: info.Title, Year: yearOf(info.Year)}
	seasons, _ := strconv.Atoi(info.TotalSeasons)
	for s := 1; s <= seasons && s < 100; s++ {
		var season struct {
			Episodes []struct {
				Title, Episode string
			}
		}
		if err := o.get(ctx, url.Values{"i": {id}, "Season": {fmt.Sprint(s)}}, &season); err != nil {
			return nil, err
		}
		for _, e := range season.Episodes {
			n, _ := strconv.Atoi(e.Episode)
			show.Episodes = append(show.Episodes, Episode{Season: s, Number: n, Title: e.Title})
		}
	}
	FillAbsolute(show.Episodes)
	return show, nil
}

// omdbErr turns OMDb's in-body errors (sent with HTTP 200) into real errors, except
// the ordinary "nothing found" answers.
func omdbErr(response, msg string) error {
	if response != "False" || msg == "" {
		return nil
	}
	l := strings.ToLower(msg)
	if strings.Contains(l, "not found") || strings.Contains(l, "too many results") {
		return nil
	}
	if strings.Contains(l, "invalid api key") {
		return fmt.Errorf("OMDb says the key is invalid. New OMDb keys only work after you click the activation link OMDb emails you")
	}
	return fmt.Errorf("OMDb says: %s", msg)
}
