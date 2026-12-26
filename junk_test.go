package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJunk(t *testing.T) {
	pats := junkPatterns(defaultJunk)
	cases := map[string]bool{
		"poster.jpg": true, "Movie.nfo": true, "Download.url": true, "setup.EXE": true, "Thumbs.db": true,
		"ehthumbs_vista.db": true, "desktop.ini": true, ".DS_Store": true, "._Movie.mkv": true, "._cover.jpg": true,
		"Icon\r": true, ".localized": true, "RARBG.txt": true,
		"Movie.mkv": false, "Movie.en.srt": false, "01 - Song.flac": false, "Icon.png.mkv": false, "notes.md": false,
		"Iconic": false, "movies.db.bak": false,
	}
	for n, want := range cases {
		if got := isJunk(n, 4096, pats); got != want {
			t.Errorf("isJunk(%q) = %v, want %v", n, got, want)
		}
	}
	if isJunk("._Big.mkv", 50<<20, pats) {
		t.Error("a large ._ video should be kept")
	}
	for _, d := range []string{"__MACOSX", ".Trashes", ".Spotlight-V100", ".fseventsd", ".AppleDouble", ".TemporaryItems"} {
		if !isJunkDir(d, pats) {
			t.Errorf("folder %s should be junk", d)
		}
	}
	for _, d := range []string{"Subs", "Extras", "Sample", "Season 01"} {
		if isJunkDir(d, pats) {
			t.Errorf("folder %s should be kept", d)
		}
	}
	if len(junkPatterns("*, *.*, */")) != 0 {
		t.Error("catch-all patterns must be ignored")
	}
	if p := junkPatterns(".nfo"); len(p) != 1 || p[0] != "*.nfo" {
		t.Errorf("'.nfo' should mean *.nfo, got %v", p)
	}

	dir := t.TempDir()
	mov := filepath.Join(dir, "Film")
	os.MkdirAll(filepath.Join(mov, "__MACOSX"), 0o755)
	os.MkdirAll(filepath.Join(mov, "Subs"), 0o755)
	for _, f := range []string{"Film (2001).mkv", "Film (2001).en.srt", "poster.jpg", "Thumbs.db", ".DS_Store", "._Film (2001).mkv", "info.nfo", "__MACOSX/._x", "Subs/junk.txt"} {
		os.WriteFile(filepath.Join(mov, f), []byte("x"), 0o644)
	}
	got := junkIn([]string{mov, mov}, pats)
	if len(got) != 6 {
		t.Fatalf("found %d junk entries: %+v", len(got), got)
	}
	n, errs := recycle([]string{got[0].Path})
	if n != 1 || len(errs) != 0 {
		t.Fatal(n, errs)
	}
	for _, keep := range []string{"Film (2001).mkv", "Film (2001).en.srt", "Subs/junk.txt"} {
		if _, err := os.Stat(filepath.Join(mov, keep)); err != nil {
			t.Errorf("%s was removed", keep)
		}
	}
}

func TestJunkOnRename(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	mk(t, filepath.Join(dir, "DL"), "the.howling.1981/the.howling.1981.mkv", "the.howling.1981/the.howling.english.srt",
		"the.howling.1981/RARBG.txt", "the.howling.1981/www.site.url", "the.howling.1981/Thumbs.db", "the.howling.1981/.DS_Store",
		"the.howling.1981/._the.howling.1981.mkv", "the.howling.1981/__MACOSX/._x", "the.howling.1981/Sample/sample.mkv",
		"other/keep.jpg", "other/song.mp3")
	ids := addAll(t, "movie", filepath.Join(dir, "DL"))
	reqs := []RenameReq{{ID: ids["the.howling.1981.mkv"], NewName: "Howling, The (1981)"}}
	if n := len(planJunk("movie", reqs)); n != 0 {
		t.Fatalf("junk planned while switched off: %d", n)
	}
	s := currentSettings()
	s.Junk = map[string]bool{"movie": true}
	saveSettings(s)
	if n := len(planJunk("movie", reqs)); n != 6 {
		t.Fatalf("planned %d junk items, want 6", n)
	}
	rr, ff, _ := doRenames(reqs, false, "movie")
	if len(rr) != 1 || rr[0].Status != "done" || len(ff) != 1 || ff[0].Note != "" {
		t.Errorf("results %+v folders %+v", rr, ff)
	}
	got := map[string]bool{}
	filepath.Walk(filepath.Join(dir, "DL"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && p != filepath.Join(dir, "DL") {
			r, _ := filepath.Rel(filepath.Join(dir, "DL"), p)
			got[filepath.ToSlash(r)] = true
		}
		return nil
	})
	want := []string{"Howling, The (1981)", "Howling, The (1981)/Howling, The (1981).mkv", "Howling, The (1981)/Howling, The (1981).en.srt",
		"Howling, The (1981)/Sample", "Howling, The (1981)/Sample/sample.mkv", "other", "other/keep.jpg", "other/song.mp3"}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing %s", w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("left behind: %v", got)
	}
	if !strings.Contains(junkReport, "6 junk files moved") {
		t.Errorf("report: %q", junkReport)
	}
}
