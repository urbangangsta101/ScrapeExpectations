package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMovieSubtitles(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	root := filepath.Join(dir, "Movies")
	mk(t, root,
		"Evil Dead 1981/The.Evil.Dead.1981.1080p.BluRay.mkv",
		"Evil Dead 1981/evil.dead.english.srt",
		"Evil Dead 1981/The.Evil.Dead.1981.1080p.BluRay.eng.forced.srt",
		"Evil Dead 1981/French.srt",
		"Evil Dead 1981/2_English.srt", // clashes with evil.dead.english: left alone
		"Evil Dead 1981/evil.dead.en.hi.srt",
		"Evil Dead 1981/The.Evil.Dead.1981.1080p.BluRay.nfo",
		"Johnny English 2003/Johnny.English.2003.720p.mkv",
		"Johnny English 2003/johnny.english.fr.srt",
		"Johnny English 2003/johnny.english.srt",
		"Two/Alien.1979.mkv", "Two/Aliens.1986.mkv", "Two/english.srt", // two movies: subtitles untouched
		"Heat (1995)/Heat (1995).mkv", "Heat (1995)/heat.eng.srt", // movie already named right
	)
	ids := addAll(t, "movie", root)
	reqs := []RenameReq{
		{ID: ids["The.Evil.Dead.1981.1080p.BluRay.mkv"], NewName: "Evil Dead, The (1981)"},
		{ID: ids["Johnny.English.2003.720p.mkv"], NewName: "Johnny English (2003)"},
		{ID: ids["Alien.1979.mkv"], NewName: "Alien (1979)"},
		{ID: ids["Aliens.1986.mkv"], NewName: "Aliens (1986)"},
		{ID: ids["Heat (1995).mkv"], NewName: "Heat (1995)"},
	}
	for _, p := range planMovieSubs(reqs) {
		t.Logf("%-45s -> %-40s %s", filepath.Base(p.From), filepath.Base(p.To), p.Note)
	}
	res, _, _ := doRenames(reqs, false, "movie")
	want := []string{
		"Evil Dead, The (1981)/Evil Dead, The (1981).mkv",
		"Evil Dead, The (1981)/Evil Dead, The (1981).en.srt",
		"Evil Dead, The (1981)/Evil Dead, The (1981).en.forced.srt",
		"Evil Dead, The (1981)/Evil Dead, The (1981).fr.srt",
		"Evil Dead, The (1981)/Evil Dead, The (1981).en.sdh.srt",
		"Evil Dead, The (1981)/2_English.srt",
		"Evil Dead, The (1981)/Evil Dead, The (1981).nfo",
		"Johnny English (2003)/Johnny English (2003).fr.srt",
		"Johnny English (2003)/Johnny English (2003).srt",
		"Two/english.srt",
		"Heat (1995)/Heat (1995).en.srt",
	}
	for _, w := range want {
		if !exists(filepath.Join(root, filepath.FromSlash(w))) {
			t.Errorf("missing: %s", w)
		}
	}
	for _, r := range res {
		if r.ID == ids["Heat (1995).mkv"] && (r.Status != "done" || r.Detail == "") {
			t.Errorf("already-named movie should report its subtitle: %+v", r)
		}
	}
	if _, errs, _, err := undoLast(); err != nil || len(errs) > 0 {
		t.Fatalf("undo: %v %v", err, errs)
	}
	for _, w := range []string{"Evil Dead 1981/evil.dead.english.srt", "Evil Dead 1981/The.Evil.Dead.1981.1080p.BluRay.eng.forced.srt",
		"Evil Dead 1981/The.Evil.Dead.1981.1080p.BluRay.nfo", "Johnny English 2003/johnny.english.fr.srt", "Heat (1995)/heat.eng.srt"} {
		if !exists(filepath.Join(root, filepath.FromSlash(w))) {
			t.Errorf("not restored by undo: %s", w)
		}
	}
}
