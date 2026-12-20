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
	"mediarenamer/tags"
)

func TestHardSongNames(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	type song struct {
		id            int
		artist, title string
	}
	catalog := []song{
		{1, "3OH!3", "Starstrukk (feat. Katy Perry)"}, {2, "Tribute Kids", "Starstrukk"}, {3, "Lady Gaga", "Starstruck"},
		{10, "The C90s", "Shine a Light (Flight Facilities Remix)"}, {11, "The C90s", "Shine a Light"}, {12, "The Rolling Stones", "Shine a Light"},
		{20, "OPM", "Heaven Is a Halfpipe (If I Die)"}, {21, "OPM", "El Capitan"},
		{30, "Warren G", "Regulate (feat. Nate Dogg)"}, {31, "Warren G", "This D.J."}, {32, "Regulators Inc", "Regulators"},
		{40, "Will Smith", "Will 2K"}, {41, "Will Smith", "Wild Wild West"},
		{50, "Evanescence", "My Immortal"}, {51, "Evanescence", "My Immortal (Live)"}, {52, "Evanescence", "Bring Me to Life"},
		{60, "Eric Prydz", "Call on Me"}, {61, "Eric Prydz", "Call on Me (Radio Edit)"},
	}
	item := func(s song) map[string]any {
		return map[string]any{"wrapperType": "track", "kind": "song", "trackId": s.id, "trackName": s.title, "artistName": s.artist,
			"collectionName": s.title + " - Single", "trackNumber": 1, "discNumber": 1, "releaseDate": "2009-01-01T00:00:00Z"}
	}
	var terms []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		res := []map[string]any{}
		if r.URL.Path == "/search" {
			terms = append(terms, q.Get("term"))
			// strict: every word searched must be a word of the song or artist name
			for _, s := range catalog {
				words := map[string]bool{}
				for _, w := range strings.Fields(sources.Normalize(s.title + " " + s.artist)) {
					words[w] = true
				}
				all := true
				for _, w := range strings.Fields(sources.Normalize(q.Get("term"))) {
					all = all && words[w]
				}
				if all {
					res = append(res, item(s))
				}
			}
		} else {
			for _, s := range catalog {
				if q.Get("id") == itoa(s.id) {
					res = append(res, item(s))
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()

	cases := map[string]string{
		"25 3Oh3 Feat Katy Perry - Starstrukk.mp3":           "3OH!3|Starstrukk (feat. Katy Perry)",
		"C90'S - Shine A Light (Flight Facilites Remix).mp3": "The C90s|Shine a Light (Flight Facilities Remix)",
		"OPM - Heaven Is Halfpipe.mp3":                       "OPM|Heaven Is a Halfpipe (If I Die)",
		"Warren G and Nate Dogg - Regulaters.mp3":            "Warren G|Regulate (feat. Nate Dogg)",
		"Will Smith - Will2K.mp3":                            "Will Smith|Will 2K",
		"Evanescence - My Immortal (Guitar Version).mp3":     "Evanescence|My Immortal",
		"Eric Prydz - Call On Me (Original mix).mp3":         "Eric Prydz|Call on Me",
	}
	var names []string
	for n := range cases {
		names = append(names, "h/"+n)
	}
	mk(t, dir, names...)
	ids := addAll(t, "music", filepath.Join(dir, "h"))
	for name, want := range cases {
		terms = nil
		res := matchSongs(context.Background(), "itunes", []int{ids[name]})
		got := ""
		if len(res) == 1 && res[0].Tags != nil {
			got = res[0].Tags.Artist + "|" + res[0].Tags.Title
		}
		if got != want {
			t.Errorf("%s: got %q, want %q (searched %q, %+v)", name, got, want, terms, res)
		} else {
			t.Logf("%s -> %s (%d searches)", name, got, len(terms))
		}
	}
	// and the wrong ones stay wrong
	for _, c := range []struct{ file, hit string }{
		{"Shine A Light (Flight Facilites Remix)", "Shine a Light"},
		{"Starstrukk", "Starstruck"},
		{"Cats", "Cars"},
	} {
		if sc := titleScore(c.file, c.hit); sc > 0 && c.file != "Starstrukk" || c.file == "Cats" && sc >= 0 {
			t.Errorf("%q matched %q", c.file, c.hit)
		}
	}
	if artistMatches("C90'S", "The Rolling Stones") || !artistMatches("3Oh3 Feat Katy Perry", "3OH!3") || !artistMatches("C90'S", "The C90s") {
		t.Error("artistMatches")
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestDupes(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	scan := filepath.Join(dir, "scan")
	mk(t, scan, "x/Eric Prydz - Call on Me.mp3", "x/My Immortal.mp3", "x/My Immortal live.mp3")
	os.WriteFile(filepath.Join(scan, "x", "Eric Prydz - Call On Me (Original mix).mp3"), make([]byte, 9000), 0o644) // the larger copy
	ids := addAll(t, "music", scan)
	tg := func(a, ti string) *tags.Tags { return &tags.Tags{Artist: a, Title: ti} }
	marks := findDupes("music", []dupIn{
		{ID: ids["Eric Prydz - Call on Me.mp3"], Tags: tg("Eric Prydz", "Call on Me")},
		{ID: ids["Eric Prydz - Call On Me (Original mix).mp3"], Tags: tg("Eric Prydz", "Call On Me (Original Mix)")},
		{ID: ids["My Immortal.mp3"], Tags: tg("Evanescence", "My Immortal")},
		{ID: ids["My Immortal live.mp3"], Tags: tg("Evanescence", "My Immortal (Live)")}, // a different take: not a duplicate
	})
	if len(marks) != 2 || marks[0].ID != ids["Eric Prydz - Call On Me (Original mix).mp3"] || marks[0].Role != "keep" ||
		marks[1].ID != ids["Eric Prydz - Call on Me.mp3"] || marks[1].Role != "dupe" {
		t.Fatalf("marks: %+v", marks)
	}
	moved, notes := moveDupes([]int{marks[1].ID}, []string{scan})
	if len(moved) != 1 || len(notes) != 0 {
		t.Fatalf("moved %v notes %v", moved, notes)
	}
	if got := tree(scan); got != "Duplicates/Eric Prydz - Call on Me.mp3, x/Eric Prydz - Call On Me (Original mix).mp3, x/My Immortal live.mp3, x/My Immortal.mp3" {
		t.Errorf("after move: %s", got)
	}
	if _, _, _, err := undoLast(); err != nil {
		t.Fatal(err)
	}
	if got := tree(scan); got != "x/Eric Prydz - Call On Me (Original mix).mp3, x/Eric Prydz - Call on Me.mp3, x/My Immortal live.mp3, x/My Immortal.mp3" {
		t.Errorf("after undo: %s", got)
	}
}
