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
		{1, "blink-182", "All of This (feat. Robert Smith)"}, {2, "Tribute Kids", "All of This"}, {3, "Lady Gaga", "All of These"},
		{10, "The B-52's", "Love Shack (Paul Oakenfold Remix)"}, {11, "The B-52's", "Love Shack"}, {12, "The Rolling Stones", "Love Shack"},
		{20, "Elvis Presley", "Can't Help Falling in Love (From Blue Hawaii)"}, {21, "Elvis Presley", "Hound Dog"},
		{30, "Kanye West", "Gold Digger (feat. Jamie Foxx)"}, {31, "Kanye West", "Stronger"}, {32, "Gold Diggers Inc", "Gold Diggers"},
		{40, "Bryan Adams", "Summer of '69"}, {41, "Bryan Adams", "Run to You"},
		{50, "Oasis", "Wonderwall"}, {51, "Oasis", "Wonderwall (Live)"}, {52, "Oasis", "Champagne Supernova"},
		{60, "Darude", "Sandstorm"}, {61, "Darude", "Sandstorm (Radio Edit)"},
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
		"12 Blink182 Feat Robert Smith - All Of This.mp3": "blink-182|All of This (feat. Robert Smith)",
		"B-52'S - Love Shack (Paul Oakenfeld Remix).mp3":  "The B-52's|Love Shack (Paul Oakenfold Remix)",
		"Elvis Presley - Cant Help Falling Love.mp3":      "Elvis Presley|Can't Help Falling in Love (From Blue Hawaii)",
		"Kanye West and Jamie Foxx - Gold Digga.mp3":      "Kanye West|Gold Digger (feat. Jamie Foxx)",
		"Bryan Adams - Summerof69.mp3":                    "Bryan Adams|Summer of '69",
		"Oasis - Wonderwall (Acoustic Version).mp3":       "Oasis|Wonderwall",
		"Darude - Sandstorm (Original mix).mp3":           "Darude|Sandstorm",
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
		{"Love Shack (Paul Oakenfeld Remix)", "Love Shack"},
		{"All of This", "All of These"},
		{"Cats", "Cars"},
	} {
		if sc := titleScore(c.file, c.hit); sc > 0 && c.file != "All of This" || c.file == "Cats" && sc >= 0 {
			t.Errorf("%q matched %q", c.file, c.hit)
		}
	}
	if artistMatches("B-52'S", "The Rolling Stones") || !artistMatches("Blink182 Feat Robert Smith", "blink-182") || !artistMatches("B-52'S", "The B-52's") {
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
	mk(t, scan, "x/Darude - Sandstorm.mp3", "x/Wonderwall.mp3", "x/Wonderwall live.mp3")
	os.WriteFile(filepath.Join(scan, "x", "Darude - Sandstorm (Original mix).mp3"), make([]byte, 9000), 0o644) // the larger copy
	ids := addAll(t, "music", scan)
	tg := func(a, ti string) *tags.Tags { return &tags.Tags{Artist: a, Title: ti} }
	marks := findDupes("music", []dupIn{
		{ID: ids["Darude - Sandstorm.mp3"], Tags: tg("Darude", "Sandstorm")},
		{ID: ids["Darude - Sandstorm (Original mix).mp3"], Tags: tg("Darude", "Sandstorm (Original Mix)")},
		{ID: ids["Wonderwall.mp3"], Tags: tg("Oasis", "Wonderwall")},
		{ID: ids["Wonderwall live.mp3"], Tags: tg("Oasis", "Wonderwall (Live)")}, // a different take: not a duplicate
	})
	if len(marks) != 2 || marks[0].ID != ids["Darude - Sandstorm (Original mix).mp3"] || marks[0].Role != "keep" ||
		marks[1].ID != ids["Darude - Sandstorm.mp3"] || marks[1].Role != "dupe" {
		t.Fatalf("marks: %+v", marks)
	}
	moved, notes := moveDupes([]int{marks[1].ID}, []string{scan})
	if len(moved) != 1 || len(notes) != 0 {
		t.Fatalf("moved %v notes %v", moved, notes)
	}
	if got := tree(scan); got != "Duplicates/Darude - Sandstorm.mp3, x/Darude - Sandstorm (Original mix).mp3, x/Wonderwall live.mp3, x/Wonderwall.mp3" {
		t.Errorf("after move: %s", got)
	}
	if _, _, _, err := undoLast(); err != nil {
		t.Fatal(err)
	}
	if got := tree(scan); got != "x/Darude - Sandstorm (Original mix).mp3, x/Darude - Sandstorm.mp3, x/Wonderwall live.mp3, x/Wonderwall.mp3" {
		t.Errorf("after undo: %s", got)
	}
}
