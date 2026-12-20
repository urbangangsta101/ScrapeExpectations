package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestSubtitlePairing(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	durs := map[string]float64{}
	old := videoDuration
	videoDuration = func(p string) float64 { return durs[filepath.Base(p)] }
	defer func() { videoDuration = old }()
	dl := filepath.Join(dir, "Downloads")
	mk(t, dl, "apollo-13-1080p-x264.mp4", "Apollo13_EnglishSubs.srt", "Apollo 13 - French.srt",
		"Alien.1979.mkv", "Alien.1979.Spanish.srt", "Alien.Covenant.2017.mkv", "Alien.Covenant.English.srt",
		"random.notes.srt",
		"heat/Heat.1995.1080p.mkv", "heat/Subs/2_English.srt", "heat/Subs/3_German.srt")
	ids := addAll(t, "movie", dl)
	reqs := []RenameReq{
		{ID: ids["apollo-13-1080p-x264.mp4"], NewName: "Apollo 13 (1995)"},
		{ID: ids["Alien.1979.mkv"], NewName: "Alien (1979)"}, // Alien: Covenant isn't being renamed
		{ID: ids["Heat.1995.1080p.mkv"], NewName: "Heat (1995)"},
	}
	var got []string
	for _, p := range planMovieSubs(reqs) {
		from, _ := filepath.Rel(dl, p.From)
		to, _ := filepath.Rel(dl, p.To)
		got = append(got, filepath.ToSlash(from)+" -> "+filepath.ToSlash(to)+map[bool]string{true: " [" + p.Note + "]", false: ""}[p.Note != ""])
	}
	sort.Strings(got)
	want := []string{
		"Alien.1979.Spanish.srt -> Alien (1979).es.srt",
		"Apollo 13 - French.srt -> Apollo 13 (1995).fr.srt",
		"Apollo13_EnglishSubs.srt -> Apollo 13 (1995).en.srt",
		"heat/Subs/2_English.srt -> heat/Heat (1995).en.srt",
		"heat/Subs/3_German.srt -> heat/Heat (1995).de.srt",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
