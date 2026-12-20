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
	mk(t, filepath.Join(dir, "DL"), "Firefly/S00/Firefly.S00E01.mkv", "Firefly/S00/Firefly.S00E02.mkv", "Firefly/Firefly S01/Firefly.S01E01.mkv", "Mixed/Firefly.S01E02.mkv", "Mixed/Firefly.S00E03.mkv")
	ids := addAll(t, "tv", filepath.Join(dir, "DL"))
	reqs := []RenameReq{
		{ID: ids["Firefly.S00E01.mkv"], NewName: "Firefly - 0x01 - Here's How It Was", Season: 0, Show: "Firefly", Year: 2002},
		{ID: ids["Firefly.S00E02.mkv"], NewName: "Firefly - 0x02 - Done the Impossible", Season: 0, Show: "Firefly", Year: 2002},
		{ID: ids["Firefly.S01E01.mkv"], NewName: "Firefly - 1x01 - Serenity", Season: 1, Show: "Firefly", Year: 2002},
		{ID: ids["Firefly.S01E02.mkv"], NewName: "Firefly - 1x02 - The Train Job", Season: 1, Show: "Firefly", Year: 2002},
		{ID: ids["Firefly.S00E03.mkv"], NewName: "Firefly - 0x03 - Gag Reel", Season: 0, Show: "Firefly", Year: 2002},
	}
	got := map[string]string{}
	for _, f := range planFolders("tv", reqs) {
		got[filepath.Base(f.From)] = filepath.Base(f.To) + "|" + f.Note
	}
	if got["S00"] != "Specials|" || got["Firefly S01"] != "Season 01|" {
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
	want := "Firefly (2002)/Season 01/Firefly - 1x01 - Serenity.mkv, Firefly (2002)/Season 01/Firefly - 1x02 - The Train Job.mkv, " +
		"Firefly (2002)/Specials/Firefly - 0x01 - Here's How It Was.mkv, Firefly (2002)/Specials/Firefly - 0x02 - Done the Impossible.mkv, Firefly (2002)/Specials/Firefly - 0x03 - Gag Reel.mkv"
	if g := tree(lib); g != want {
		t.Errorf("library:\n got  %s\n want %s", g, want)
	}
}
