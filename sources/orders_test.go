package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// sends every request to the fake server, whatever host it was for
type rewrite struct{ to *url.URL }

func (r rewrite) RoundTrip(q *http.Request) (*http.Response, error) {
	q = q.Clone(q.Context())
	q.URL.Scheme, q.URL.Host = r.to.Scheme, r.to.Host
	q.URL.Path = strings.TrimPrefix(q.URL.Path, "/v4")
	q.URL.Path = strings.TrimPrefix(q.URL.Path, "/3")
	return http.DefaultTransport.RoundTrip(q)
}

func TestEpisodeOrderSources(t *testing.T) {
	mux := http.NewServeMux()
	js := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	// TVMaze
	mux.HandleFunc("/shows/180/alternatelists", func(w http.ResponseWriter, r *http.Request) {
		js(w, []any{map[string]any{"id": 1, "dvd_release": true}, map[string]any{"id": 7, "streaming_premiere": true, "webChannel": map[string]any{"name": "Netflix"}}})
	})
	mux.HandleFunc("/alternatelists/1/alternateepisodes", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("embed") != "episodes" {
			t.Error("episodes not embedded")
		}
		js(w, []any{
			map[string]any{"season": 1, "number": 2, "name": "The Train Job", "_embedded": map[string]any{"episodes": []any{map[string]any{"id": 12995, "name": "The Train Job"}}}},
			map[string]any{"season": 1, "number": 1, "name": "Serenity", "runtime": 120, "_embedded": map[string]any{"episodes": []any{map[string]any{"id": 13005}, map[string]any{"id": 13006}}}},
		})
	})
	// TheTVDB
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"data": map[string]any{"token": "T"}})
	})
	mux.HandleFunc("/series/78874/extended", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"data": map[string]any{"seasons": []any{
			map[string]any{"type": map[string]any{"type": "official", "name": "Aired Order"}},
			map[string]any{"type": map[string]any{"type": "dvd", "name": "DVD Order"}},
			map[string]any{"type": map[string]any{"type": "dvd", "name": "DVD Order"}},
			map[string]any{"type": map[string]any{"type": "alternate", "name": "Alternate Order", "alternateName": "Netflix"}},
		}}})
	})
	mux.HandleFunc("/series/78874/episodes/dvd/eng", func(w http.ResponseWriter, r *http.Request) {
		eps := []any{map[string]any{"id": 297989, "seasonNumber": 1, "number": 1, "name": "Serenity"}}
		if r.URL.Query().Get("page") == "1" {
			eps = []any{map[string]any{"id": 297990, "seasonNumber": 1, "number": 2, "name": "The Train Job"}}
		}
		next := any("x")
		if r.URL.Query().Get("page") == "1" {
			next = nil
		}
		js(w, map[string]any{"data": map[string]any{"episodes": eps}, "links": map[string]any{"next": next}})
	})
	// TheMovieDB
	mux.HandleFunc("/tv/1437/episode_groups", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"results": []any{map[string]any{"id": "5b11", "name": "DVD Order", "type": 3, "episode_count": 14}, map[string]any{"id": "6c22", "name": "Story arcs", "type": 5, "episode_count": 3}}})
	})
	mux.HandleFunc("/tv/episode_group/5b11", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"groups": []any{
			map[string]any{"name": "Specials", "order": 0, "episodes": []any{map[string]any{"id": 9, "name": "Here's How It Was", "order": 0}}},
			map[string]any{"name": "Volume 1", "order": 1, "episodes": []any{map[string]any{"id": 1, "name": "Serenity", "order": 0}, map[string]any{"id": 2, "name": "The Train Job", "order": 1}}},
		}})
	})
	mux.HandleFunc("/tv/episode_group/6c22", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"groups": []any{
			map[string]any{"name": "The beginning", "order": 0, "episodes": []any{map[string]any{"id": 1, "name": "Serenity", "order": 0}}},
			map[string]any{"name": "The middle", "order": 1, "episodes": []any{map[string]any{"id": 3, "name": "Bushwhacked", "order": 0}}},
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	oldT := httpClient.Transport
	httpClient.Transport = rewrite{u}
	defer func() { httpClient.Transport = oldT }()
	for _, l := range []*limiter{tvmazeLim, tvdbLim, tmdbLim} {
		l.gap = time.Millisecond
	}
	ctx := context.Background()
	show := func(eps []Episode) string {
		var s []string
		for _, e := range eps {
			s = append(s, e.ID+":"+codes(e)+" "+e.Title+strings.Join(e.Also, "+"))
		}
		return strings.Join(s, " | ")
	}

	o, err := TVMaze{}.ListOrders(ctx, "180")
	if err != nil || len(o) != 2 || o[0].Name != "DVD order" || o[1].Name != "Streaming order (Netflix)" || o[0].ID != "1" {
		t.Errorf("tvmaze orders %v %+v", err, o)
	}
	eps, err := TVMaze{}.OrderEpisodes(ctx, "180", "1")
	if got := show(eps); err != nil || got != "13005:1x01 Serenity13006 | 12995:1x02 The Train Job" {
		t.Errorf("tvmaze episodes %v %q", err, got)
	}

	tv := &TVDB{Key: "k"}
	o, err = tv.ListOrders(ctx, "78874")
	if err != nil || len(o) != 2 || o[0].Name != "Alternate order (Netflix)" || o[1].ID != "dvd" {
		t.Errorf("tvdb orders %v %+v", err, o)
	}
	eps, err = tv.OrderEpisodes(ctx, "78874", "dvd")
	if got := show(eps); err != nil || got != "297989:1x01 Serenity | 297990:1x02 The Train Job" {
		t.Errorf("tvdb episodes %v %q", err, got)
	}

	tm := &TMDb{Key: "k"}
	o, err = tm.ListOrders(ctx, "1437")
	if err != nil || len(o) != 2 || o[0].Name != "DVD order (14 episodes)" || o[1].Name != "Story arc order: Story arcs (3 episodes)" {
		t.Errorf("tmdb orders %v %+v", err, o)
	}
	eps, err = tm.OrderEpisodes(ctx, "1437", "5b11")
	if got := show(eps); err != nil || got != "9:0x01 Here's How It Was | 1:1x01 Serenity | 2:1x02 The Train Job" {
		t.Errorf("tmdb dvd %v %q", err, got)
	}
	eps, _ = tm.OrderEpisodes(ctx, "1437", "6c22") // groups numbered from 0 with no names: seasons 1 and 2
	if got := show(eps); got != "1:1x01 Serenity | 3:2x01 Bushwhacked" {
		t.Errorf("tmdb arcs %q", got)
	}
}

func codes(e Episode) string {
	return strings.TrimSpace(strings.Join([]string{itoa(e.Season), "x", pad(e.Number)}, ""))
}
func itoa(n int) string { return strings.TrimSpace(strings.Repeat(" ", 0) + string(rune('0'+n))) }
func pad(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n/10) + itoa(n%10)
}
