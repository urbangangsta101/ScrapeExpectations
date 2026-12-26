package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"mediarenamer/sources"
)

// "Stephen-King's-The-Stand-1994-1080p-x264.mp4": the 1994 miniseries in one file
func TestMiniseries(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	js := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	mux := http.NewServeMux()
	mux.HandleFunc("/search/shows", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("q") {
		case "The Stand", "Stephen King's The Stand":
			js(w, []any{
				map[string]any{"show": map[string]any{"id": 7, "name": "The Stand", "premiered": "2020-12-17"}},
				map[string]any{"show": map[string]any{"id": 1, "name": "The Stand", "premiered": "1994-05-08"}},
			})
		default:
			js(w, []any{})
		}
	})
	mux.HandleFunc("/shows/1", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"name": "The Stand", "premiered": "1994-05-08"})
	})
	mux.HandleFunc("/shows/1/episodes", func(w http.ResponseWriter, r *http.Request) {
		js(w, []any{
			map[string]any{"id": 11, "season": 1, "number": 1, "name": "Part 1", "runtime": 96},
			map[string]any{"id": 12, "season": 1, "number": 2, "name": "Part 2", "runtime": 96},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer sources.SendAllTo(srv.URL)()

	s := currentSettings()
	for i, e := range s.SourceOrder["tv"] { // TVMaze only: the others need keys
		e.On = e.ID == "tvmaze"
		s.SourceOrder["tv"][i] = e
	}
	saveSettings(s)
	mk(t, dir, "m/Stephen-King's-The-Stand-1994-1080p-x264.mp4", "m/The Stand 1994 english subs.srt")
	ids := addAll(t, "movie", filepath.Join(dir, "m"))
	id := ids["Stephen-King's-The-Stand-1994-1080p-x264.mp4"]
	found := findMiniseries(context.Background(), id)
	if !found.Found || found.Hit.Name != "The Stand" || found.Hit.Year != 1994 || found.Episodes != 2 {
		t.Fatalf("found: %+v", found)
	}
	if !isWholePath(filepath.Join(dir, "m", "Stephen-King's-The-Stand-1994-1080p-x264.mp4")) {
		t.Error("isWholePath")
	}
	res, err := matchTV(context.Background(), "tvmaze", found.Hit, []int{id})
	if err != nil || len(res) != 1 {
		t.Fatalf("match: %v %+v", err, res)
	}
	// the file's length can't be read here, so it's taken as the whole series
	if res[0].NewName != "Stand, The - 1x01 & 1x02 - Part 1 & Part 2" {
		t.Errorf("name: %q", res[0].NewName)
	}
	if res[0].Status == "error" || res[0].Season != 1 {
		t.Errorf("result: %+v", res[0])
	}
	reqs := []RenameReq{{ID: id, NewName: res[0].NewName, Show: res[0].Show, Year: res[0].Year, Season: 1}}
	results, _, _ := doRenames(reqs, false, "tv")
	got := tree(filepath.Join(dir, "m"))
	stem := res[0].NewName
	if got != stem+".en.srt, "+stem+".mp4" {
		t.Errorf("folder: %q (%+v)", got, results)
	}
	// a film is never taken for a miniseries without a year
	mk(t, dir, "n/The Stand.mp4")
	nid := addAll(t, "movie", filepath.Join(dir, "n"))["The Stand.mp4"]
	if f := findMiniseries(context.Background(), nid); f.Found {
		t.Errorf("no year: %+v", f)
	}
}
