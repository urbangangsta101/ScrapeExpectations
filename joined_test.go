package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"mediarenamer/naming"
	"mediarenamer/sources"
)

func TestJoinedWordsLookUp(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	var terms []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		term := r.URL.Query().Get("term")
		terms = append(terms, term)
		res := []map[string]any{}
		switch term {
		case "evil dead burn":
			res = append(res, map[string]any{"trackId": 1, "trackName": "Evil Dead Burn", "releaseDate": "2026-07-24T07:00:00Z", "kind": "feature-movie"})
		case "southpark": // iTunes matches loosely and finds it as written
			res = append(res, map[string]any{"trackId": 2, "trackName": "South Park: Bigger, Longer & Uncut", "releaseDate": "1999-06-30T07:00:00Z"},
				map[string]any{"trackId": 3, "trackName": "Southpark", "releaseDate": "2001-01-01T07:00:00Z"})
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()

	hits, best, err := search(context.Background(), "movie", "itunes", "evildeadburn", "", 2026, 0)
	if err != nil || best != 0 || len(hits) != 1 || hits[0].Name != "Evil Dead Burn" {
		t.Fatalf("evildeadburn: %v best=%d %+v (searched %v)", err, best, hits, terms)
	}
	if terms[0] != "evildeadburn" || terms[len(terms)-1] != "evil dead burn" { // (iTunes also retries without the year)
		t.Errorf("searches: %q", terms)
	}
	// found as written: no second search
	terms = nil
	hits, best, _ = search(context.Background(), "movie", "itunes", "southpark", "", 0, 0)
	if len(terms) != 1 || best < 0 || hits[best].Name != "Southpark" {
		t.Errorf("southpark: best=%d %+v %q", best, hits, terms)
	}
}

func TestJoinedWithYear(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	var terms []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		term := r.URL.Query().Get("term")
		terms = append(terms, term)
		res := []map[string]any{}
		if term == "evil dead burn" {
			res = append(res, map[string]any{"trackId": 1, "trackName": "Evil Dead Burn", "releaseDate": "2026-07-24T07:00:00Z", "kind": "feature-movie"})
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()
	mk(t, filepath.Join(dir, "M"), "evildeadburn2006.mkv")
	ids := addAll(t, "movie", filepath.Join(dir, "M"))
	g := makeGroups("movie", []int{ids["evildeadburn2006.mkv"]})[0]
	if g.Query != "evildeadburn" || g.Year != 2006 {
		t.Fatalf("group: %+v", g)
	}
	hits, best, err := search(context.Background(), "movie", "itunes", g.Query, "", g.Year, 0)
	if err != nil || len(hits) == 0 || hits[0].Name != "Evil Dead Burn" {
		t.Fatalf("hits %+v best %d err %v searched %q", hits, best, err, terms)
	}
	res := matchMovie(context.Background(), "itunes", hits[0], []int{ids["evildeadburn2006.mkv"]})
	if res[0].NewName != "Evil Dead Burn (2026)" {
		t.Errorf("name: %+v", res[0])
	}
}

func TestBattleRoyal(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	var terms []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		term := r.URL.Query().Get("term")
		terms = append(terms, term)
		res := []map[string]any{}
		switch term {
		case "battle royal", "battle royale":
			res = append(res, map[string]any{"trackId": 1, "trackName": "Battle Royale", "releaseDate": "2000-12-16T08:00:00Z", "kind": "feature-movie"},
				map[string]any{"trackId": 2, "trackName": "Battle Royale II: Requiem", "releaseDate": "2003-07-05T07:00:00Z", "kind": "feature-movie"})
		case "the godfather":
			res = append(res, map[string]any{"trackId": 3, "trackName": "The Godfather", "releaseDate": "1972-03-24T08:00:00Z", "kind": "feature-movie"},
				map[string]any{"trackId": 4, "trackName": "The Godfather, Part II", "releaseDate": "1974-12-20T08:00:00Z", "kind": "feature-movie"})
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()
	hits, best, err := search(context.Background(), "movie", "itunes", "battleroyal", "", 0, 0)
	if err != nil || best < 0 || hits[best].Name != "Battle Royale" {
		t.Errorf("battleroyal: best %d %+v (searched %q)", best, hits, terms)
	}
	terms = nil
	hits, best, _ = search(context.Background(), "movie", "itunes", "the godfathr", "", 1972, 0)
	if best < 0 || hits[best].Name != "The Godfather" {
		t.Errorf("godfathr: best %d %+v (searched %q)", best, hits, terms)
	}
}

// battleroyal.1080p.x264.mkv against sources that answer "battle royal" in different ways
func TestBattleRoyalSources(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	br := func(id int, name, date string) map[string]any {
		return map[string]any{"trackId": id, "trackName": name, "releaseDate": date, "kind": "feature-movie"}
	}
	cases := []struct {
		name string
		fn   func(term string) []map[string]any
	}{
		{"royal finds unrelated films", func(term string) []map[string]any {
			switch term {
			case "battle royal":
				return []map[string]any{br(9, "Royal Battle of the Bands", "2015-01-01T00:00:00Z"), br(8, "Battle: Los Angeles", "2011-01-01T00:00:00Z")}
			case "battle royale":
				return []map[string]any{br(1, "Battle Royale", "2000-12-16T00:00:00Z"), br(5, "Battle Royale", "2000-12-16T00:00:00Z"), br(2, "Battle Royale II: Requiem", "2003-07-05T00:00:00Z")}
			}
			return nil
		}},
		{"only one word finds it", func(term string) []map[string]any {
			if term == "battle" {
				return []map[string]any{br(8, "Battle: Los Angeles", "2011-01-01T00:00:00Z"), br(1, "Battle Royale", "2000-12-16T00:00:00Z"), br(7, "Battle", "2020-01-01T00:00:00Z")}
			}
			return nil
		}},
		{"two listings of the film", func(term string) []map[string]any {
			if term == "battle royal" {
				return []map[string]any{br(1, "Battle Royale", "2000-12-16T00:00:00Z"), br(5, "Battle Royale", "2001-01-01T00:00:00Z"), br(2, "Battle Royale II: Requiem", "2003-07-05T00:00:00Z")}
			}
			return nil
		}},
	}
	for _, c := range cases {
		var terms []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			term := r.URL.Query().Get("term")
			terms = append(terms, term)
			res := c.fn(term)
			if res == nil {
				res = []map[string]any{}
			}
			json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
		}))
		old := sources.ITunesBase
		sources.ITunesBase = srv.URL
		p := naming.ParseMovieFile("battleroyal.1080p.x264.mkv")
		hits, best, err := search(context.Background(), "movie", "itunes", p.Title, "", p.Year, 0)
		if err != nil || best < 0 || hits[best].Name != "Battle Royale" || hits[best].ID != "1" {
			t.Errorf("%s: best %d %+v (searched %q)", c.name, best, hits, terms)
		}
		sources.ITunesBase = old
		srv.Close()
	}
}
