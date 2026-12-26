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

func TestMovieEdgeCases(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	film := func(id int, name, date string) map[string]any {
		return map[string]any{"trackId": id, "trackName": name, "releaseDate": date, "kind": "feature-movie"}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := []map[string]any{}
		switch r.URL.Query().Get("term") {
		case "the empire strikes back":
			res = append(res, film(1, "The Empire Strikes Back Revisited", "2011-05-12T07:00:00Z"), film(2, "Star Wars: The Empire Strikes Back", "1980-05-21T07:00:00Z"))
		case "the empire strikes backs":
			res = append(res, film(3, "The Empire", "1981-01-01T07:00:00Z"))
		case "Untitled Movie":
			res = append(res, film(4, "Zulu", "1964-01-22T07:00:00Z")) // one unrelated film
		case "Goldfinger":
			res = append(res, film(5, "Goldfinger", "1964-09-17T07:00:00Z"), film(6, "Goldfinger", "1934-01-01T07:00:00Z"))
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()
	ctx := context.Background()

	p := naming.ParseMovieFile("theempirestrikesback.1980.1080p.h264-GRP.mkv")
	hits, best, _ := search(ctx, "movie", "itunes", p.Title, "", p.Year, 0)
	if best < 0 || hits[best].Name != "Star Wars: The Empire Strikes Back" {
		t.Errorf("theempirestrikesback: best=%d %+v", best, hits)
	}
	// a single unrelated result is no longer taken
	hits, best, _ = search(ctx, "movie", "itunes", "Untitled Movie", "", 1964, 0)
	if best >= 0 {
		t.Errorf("untitled movie took %+v", hits[best])
	}
	// the file's own title tag (same year, the real title) is searched first
	os.MkdirAll(filepath.Join(dir, "gp"), 0o755)
	b, err := os.ReadFile("testdata/Untitled Movie 1964.mkv")
	if err != nil {
		t.Skip("sample file missing")
	}
	os.WriteFile(filepath.Join(dir, "gp", "Untitled Movie 1964.mkv"), b, 0o644)
	ids := addAll(t, "movie", filepath.Join(dir, "gp"))
	g := makeGroups("movie", []int{ids["Untitled Movie 1964.mkv"]})
	if len(g) != 1 || g[0].Query != "Goldfinger" || g[0].Year != 1964 || g[0].Alt != "Untitled Movie" {
		t.Fatalf("group: %+v", g)
	}
	hits, best, _ = search(ctx, "movie", "itunes", g[0].Query, "", g[0].Year, 0)
	if best < 0 || hits[best].ID != "5" {
		t.Errorf("goldfinger: best=%d %+v", best, hits)
	}
}
