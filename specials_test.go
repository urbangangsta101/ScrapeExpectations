package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTVSpecials(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	lib := filepath.Join(dir, "TV")
	os.MkdirAll(lib, 0o755)
	mk(t, filepath.Join(dir, "DL"), "Breaking Bad/S00/Breaking Bad.S00E01.mkv", "Breaking Bad/S00/Breaking Bad.S00E02.mkv", "Breaking Bad/Breaking Bad S01/Breaking.Bad.S01E01.mkv", "Mixed/Breaking.Bad.S01E02.mkv", "Mixed/Breaking Bad.S00E03.mkv")
	ids := addAll(t, "tv", filepath.Join(dir, "DL"))
	reqs := []RenameReq{
		{ID: ids["Breaking Bad.S00E01.mkv"], NewName: "Breaking Bad - 0x01 - Good Cop Bad Cop", Season: 0, Show: "Breaking Bad", Year: 2008},
		{ID: ids["Breaking Bad.S00E02.mkv"], NewName: "Breaking Bad - 0x02 - Wedding Day", Season: 0, Show: "Breaking Bad", Year: 2008},
		{ID: ids["Breaking.Bad.S01E01.mkv"], NewName: "Breaking Bad - 1x01 - Pilot", Season: 1, Show: "Breaking Bad", Year: 2008},
		{ID: ids["Breaking.Bad.S01E02.mkv"], NewName: "Breaking Bad - 1x02 - Cancer Man", Season: 1, Show: "Breaking Bad", Year: 2008},
		{ID: ids["Breaking Bad.S00E03.mkv"], NewName: "Breaking Bad - 0x03 - Gag Reel", Season: 0, Show: "Breaking Bad", Year: 2008},
	}
	got := map[string]string{}
	for _, f := range planFolders("tv", reqs) {
		got[filepath.Base(f.From)] = filepath.Base(f.To) + "|" + f.Note
	}
	if got["S00"] != "Specials|" || got["Breaking Bad S01"] != "Season 01|" {
		t.Errorf("season folders: %v", got)
	}
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{"tv": {Action: "copy", Path: lib}}
	saveSettings(s)
	doRenames(reqs, false, "tv")
	j, err := startOrganise("tv", reqs, s.Organise["tv"], 0)
	if err != nil {
		t.Fatal(err)
	}
	for !j.status()["done"].(bool) {
	}
	want := "Breaking Bad (2008)/Season 01/Breaking Bad - 1x01 - Pilot.mkv, Breaking Bad (2008)/Season 01/Breaking Bad - 1x02 - Cancer Man.mkv, " +
		"Breaking Bad (2008)/Specials/Breaking Bad - 0x01 - Good Cop Bad Cop.mkv, Breaking Bad (2008)/Specials/Breaking Bad - 0x02 - Wedding Day.mkv, Breaking Bad (2008)/Specials/Breaking Bad - 0x03 - Gag Reel.mkv"
	if g := tree(lib); g != want {
		t.Errorf("library:\n got  %s\n want %s", g, want)
	}
}
