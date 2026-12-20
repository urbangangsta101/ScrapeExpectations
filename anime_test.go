package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/sources"
)

func TestAnimeNumbering(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	old := fileDuration
	fileDuration = func(string) float64 { return 0 }
	defer func() { fileDuration = old }()
	eps := []sources.Episode{}
	for i, title := range []string{"Asteroid Blues", "Stray Dog Strut", "Honky Tonk Women", "Gateway Shuffle", "Ballad of Fallen Angels"} {
		eps = append(eps, sources.Episode{ID: "k" + string(rune('1'+i)), Season: 1, Number: i + 1, Absolute: i + 1, Title: title})
	}
	for _, src := range []string{"kitsu", "anilist"} {
		showCacheMu.Lock()
		showCache[showKey{src, "1"}] = &sources.Show{Name: "Cowboy Bebop", Year: 1998, Episodes: eps}
		showCacheMu.Unlock()
	}
	mk(t, filepath.Join(dir, "A"), "[Group] Cowboy Bebop - 05 [1080p].mkv", "Cowboy.Bebop.S01E02.mkv")
	ids := addAll(t, "tv", filepath.Join(dir, "A"))
	for _, src := range []string{"kitsu", "anilist"} {
		res, err := matchTV(context.Background(), src, sources.Hit{ID: "1", Name: "Cowboy Bebop"}, []int{ids["[Group] Cowboy Bebop - 05 [1080p].mkv"], ids["Cowboy.Bebop.S01E02.mkv"]})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range res {
			got = append(got, r.NewName)
		}
		if g := strings.Join(got, " | "); g != "Cowboy Bebop - 1x05 - Ballad of Fallen Angels | Cowboy Bebop - 1x02 - Stray Dog Strut" {
			t.Errorf("%s: %s", src, g)
		}
	}
}

func TestNewSourcesJoinSavedOrder(t *testing.T) {
	saved := map[string][]SourceEntry{
		"music": {{"itunes", true}, {"musicbrainz", false}},
		"tv":    {{"tmdb", true}, {"tvmaze", true}, {"anidb", true}}, // a source no longer offered: dropped
	}
	got := fixOrder(saved)
	ids := func(l []SourceEntry) string {
		var o []string
		for _, e := range l {
			o = append(o, e.ID)
		}
		return strings.Join(o, ",")
	}
	if ids(got["music"]) != "itunes,musicbrainz,deezer" || !got["music"][2].On {
		t.Errorf("music: %s", ids(got["music"]))
	}
	if ids(got["tv"]) != "tmdb,tvdb,itunes,imdb,anilist,kitsu,tvmaze" || got["tv"][4].On || got["tv"][5].On {
		t.Errorf("tv: %s %+v", ids(got["tv"]), got["tv"])
	}
}
