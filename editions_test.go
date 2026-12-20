package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/sources"
)

func TestMovieEditions(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	durs := map[string]float64{"Alien.1979.a.mkv": 117 * 60, "Alien.1979.b.mkv": 138 * 60, "Alien.1979.Directors.Cut.mkv": 116 * 60, "Aliens.1986.mkv": 154 * 60, "Alien3.mkv": 114 * 60}
	old := videoDuration
	videoDuration = func(p string) float64 { return durs[filepath.Base(p)] }
	defer func() { videoDuration = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mins := map[string]int{"1": 117, "2": 137}[r.URL.Query().Get("id")]
		json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"trackId": 1, "trackName": "x", "trackTimeMillis": mins * 60000}}})
	}))
	defer srv.Close()
	oldB := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = oldB }()

	root := filepath.Join(dir, "M")
	mk(t, root, "two/Alien.1979.a.mkv", "two/Alien.1979.b.mkv", "dc/Alien.1979.Directors.Cut.mkv", "long/Aliens.1986.mkv", "fine/Alien3.mkv")
	ids := addAll(t, "movie", root)
	ctx := context.Background()
	names := func(res []Result) string {
		var o []string
		for _, r := range res {
			o = append(o, r.NewName+" ["+r.Status+"]")
		}
		return strings.Join(o, " | ")
	}
	alien := sources.Hit{ID: "1", Name: "Alien", Year: 1979}
	res := matchMovie(ctx, "itunes", alien, []int{ids["Alien.1979.a.mkv"], ids["Alien.1979.b.mkv"]})
	if got := names(res); got != "Alien (1979) (Theatrical) [warn] | Alien (1979) (Extended) [warn]" || !strings.Contains(res[0].Message, "1h 57m, 2h 18m") {
		t.Errorf("two cuts: %s / %s", got, res[0].Message)
	}
	res = matchMovie(ctx, "itunes", alien, []int{ids["Alien.1979.Directors.Cut.mkv"]})
	if got := names(res); got != "Alien (1979) (Director's Cut) [ok]" {
		t.Errorf("named cut: %s", got)
	}
	res = matchMovie(ctx, "itunes", sources.Hit{ID: "2", Name: "Aliens", Year: 1986}, []int{ids["Aliens.1986.mkv"]})
	if res[0].NewName != "Aliens (1986)" || res[0].Status != "warn" || !strings.Contains(res[0].Message, "17 min longer than the listed 2h 17m") {
		t.Errorf("long single: %+v", res[0])
	}
	res = matchMovie(ctx, "itunes", sources.Hit{ID: "1", Name: "Alien 3", Year: 1992}, []int{ids["Alien3.mkv"]})
	if res[0].Status != "ok" {
		t.Errorf("normal: %+v", res[0])
	}
	// Plex style, and both cuts share one folder
	s := currentSettings()
	s.EditionStyle = "plex"
	saveSettings(s)
	res = matchMovie(ctx, "itunes", alien, []int{ids["Alien.1979.a.mkv"], ids["Alien.1979.b.mkv"]})
	if res[1].NewName != "Alien (1979) {edition-Extended}" {
		t.Errorf("plex: %s", res[1].NewName)
	}
	reqs := []RenameReq{{ID: res[0].ID, NewName: res[0].NewName}, {ID: res[1].ID, NewName: res[1].NewName}}
	doRenames(reqs, false, "movie")
	if got := tree(filepath.Join(root, "Alien (1979)")); got != "Alien (1979) {edition-Extended}.mkv, Alien (1979) {edition-Theatrical}.mkv" {
		t.Errorf("folder: %s", got)
	}
}
