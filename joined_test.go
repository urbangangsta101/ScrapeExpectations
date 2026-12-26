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
		case "saving private ryan":
			res = append(res, map[string]any{"trackId": 1, "trackName": "Saving Private Ryan", "releaseDate": "1998-07-24T07:00:00Z", "kind": "feature-movie"})
		case "familyguy": // iTunes matches loosely and finds it as written
			res = append(res, map[string]any{"trackId": 2, "trackName": "Family Guy Presents: Stewie Griffin", "releaseDate": "1999-06-30T07:00:00Z"},
				map[string]any{"trackId": 3, "trackName": "Familyguy", "releaseDate": "2001-01-01T07:00:00Z"})
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()

	hits, best, err := search(context.Background(), "movie", "itunes", "savingprivateryan", "", 1998, 0)
	if err != nil || best != 0 || len(hits) != 1 || hits[0].Name != "Saving Private Ryan" {
		t.Fatalf("savingprivateryan: %v best=%d %+v (searched %v)", err, best, hits, terms)
	}
	if terms[0] != "savingprivateryan" || terms[len(terms)-1] != "saving private ryan" { // (iTunes also retries without the year)
		t.Errorf("searches: %q", terms)
	}
	// found as written: no second search
	terms = nil
	hits, best, _ = search(context.Background(), "movie", "itunes", "familyguy", "", 0, 0)
	if len(terms) != 1 || best < 0 || hits[best].Name != "Familyguy" {
		t.Errorf("familyguy: best=%d %+v %q", best, hits, terms)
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
		if term == "saving private ryan" {
			res = append(res, map[string]any{"trackId": 1, "trackName": "Saving Private Ryan", "releaseDate": "1998-07-24T07:00:00Z", "kind": "feature-movie"})
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()
	mk(t, filepath.Join(dir, "M"), "savingprivateryan1998.mkv")
	ids := addAll(t, "movie", filepath.Join(dir, "M"))
	g := makeGroups("movie", []int{ids["savingprivateryan1998.mkv"]})[0]
	if g.Query != "savingprivateryan" || g.Year != 1998 {
		t.Fatalf("group: %+v", g)
	}
	hits, best, err := search(context.Background(), "movie", "itunes", g.Query, "", g.Year, 0)
	if err != nil || len(hits) == 0 || hits[0].Name != "Saving Private Ryan" {
		t.Fatalf("hits %+v best %d err %v searched %q", hits, best, err, terms)
	}
	res := matchMovie(context.Background(), "itunes", hits[0], []int{ids["savingprivateryan1998.mkv"]})
	if res[0].NewName != "Saving Private Ryan (1998)" {
		t.Errorf("name: %+v", res[0])
	}
}

func TestCasinoRoyal(t *testing.T) {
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
		case "casino royal", "casino royale":
			res = append(res, map[string]any{"trackId": 1, "trackName": "Casino Royale", "releaseDate": "2006-11-14T08:00:00Z", "kind": "feature-movie"},
				map[string]any{"trackId": 2, "trackName": "Quantum of Solace", "releaseDate": "2001-07-18T07:00:00Z", "kind": "feature-movie"})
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
	hits, best, err := search(context.Background(), "movie", "itunes", "casinoroyal", "", 0, 0)
	if err != nil || best < 0 || hits[best].Name != "Casino Royale" {
		t.Errorf("casinoroyal: best %d %+v (searched %q)", best, hits, terms)
	}
	terms = nil
	hits, best, _ = search(context.Background(), "movie", "itunes", "the godfathr", "", 1972, 0)
	if best < 0 || hits[best].Name != "The Godfather" {
		t.Errorf("godfathr: best %d %+v (searched %q)", best, hits, terms)
	}
}

// casinoroyal.1080p.x264.mkv against sources that answer "casino royal" in different ways
func TestCasinoRoyalSources(t *testing.T) {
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
			case "casino royal":
				return []map[string]any{br(9, "Royal Casino Nights", "2015-01-01T00:00:00Z"), br(8, "Casino", "2011-01-01T00:00:00Z")}
			case "casino royale":
				return []map[string]any{br(1, "Casino Royale", "2006-11-14T00:00:00Z"), br(5, "Casino Royale", "2006-11-14T00:00:00Z"), br(2, "Quantum of Solace", "2001-07-18T00:00:00Z")}
			}
			return nil
		}},
		{"only one word finds it", func(term string) []map[string]any {
			if term == "casino" {
				return []map[string]any{br(8, "Casino", "2011-01-01T00:00:00Z"), br(1, "Casino Royale", "2006-11-14T00:00:00Z"), br(7, "Casino", "2020-01-01T00:00:00Z")}
			}
			return nil
		}},
		{"two listings of the film", func(term string) []map[string]any {
			if term == "casino royal" {
				return []map[string]any{br(1, "Casino Royale", "2006-11-14T00:00:00Z"), br(5, "Casino Royale", "2001-01-01T00:00:00Z"), br(2, "Quantum of Solace", "2001-07-18T00:00:00Z")}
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
		p := naming.ParseMovieFile("casinoroyal.1080p.x264.mkv")
		hits, best, err := search(context.Background(), "movie", "itunes", p.Title, "", p.Year, 0)
		if err != nil || best < 0 || hits[best].Name != "Casino Royale" || hits[best].ID != "1" {
			t.Errorf("%s: best %d %+v (searched %q)", c.name, best, hits, terms)
		}
		sources.ITunesBase = old
		srv.Close()
	}
}
