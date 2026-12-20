package main

import (
	"os"
	"path/filepath"
	"testing"
)

func mk(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func addAll(t *testing.T, mode string, path string) map[string]int {
	t.Helper()
	list, _, err := addPaths([]string{path}, true, mode)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int{}
	for _, it := range list {
		ids[it.Name] = it.ID
	}
	return ids
}

func TestSeasonFolders(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	root := filepath.Join(dir, "TV")
	mk(t, root,
		"Breaking Bad/S01/Breaking.Bad.S01E01.mkv", "Breaking Bad/S01/Breaking.Bad.S01E02.mkv", "Breaking Bad/S01/Breaking.Bad.S01E01.en.srt",
		"Lost/Season 1/Lost.S01E01.mkv", "Lost/Season 1/Lost.S02E01.mkv", // a stray season 2 episode
		"Firefly/Firefly.S01E01.mkv",                             // no season folder at all
		"The Wire/The.Wire.S02.1080p.BluRay/The.Wire.S02E01.mkv", // season pack inside the show folder
		"The.Shield.S03.720p/The.Shield.S03E01.mkv",              // season pack loose in TV/: keep its name
	)
	ids := addAll(t, "tv", root)
	reqs := []RenameReq{
		{ID: ids["Breaking.Bad.S01E01.mkv"], NewName: "Breaking Bad - 1x01 - Pilot", Season: 1, Show: "Breaking Bad"},
		{ID: ids["Breaking.Bad.S01E02.mkv"], NewName: "Breaking Bad - 1x02 - Cat's in the Bag", Season: 1, Show: "Breaking Bad"},
		{ID: ids["Lost.S01E01.mkv"], NewName: "Lost - 1x01 - Pilot (1)", Season: 1, Show: "Lost"},
		{ID: ids["Firefly.S01E01.mkv"], NewName: "Firefly - 1x01 - Serenity", Season: 1, Show: "Firefly"},
		{ID: ids["The.Wire.S02E01.mkv"], NewName: "Wire, The - 2x01 - Ebb Tide", Season: 2, Show: "The Wire"},
		{ID: ids["The.Shield.S03E01.mkv"], NewName: "Shield, The - 3x01 - Playing Tight", Season: 3, Show: "The Shield"},
	}
	plan := planFolders("tv", reqs)
	for _, p := range plan {
		t.Logf("plan: %s -> %s %s", filepath.Base(p.From), filepath.Base(p.To), p.Note)
	}
	res, folders, _ := doRenames(reqs, false, "tv")
	for _, r := range res {
		if r.Status != "done" {
			t.Errorf("file not renamed: %+v", r)
		}
	}
	want := []string{
		"Breaking Bad/Season 01/Breaking Bad - 1x01 - Pilot.mkv",
		"Breaking Bad/Season 01/Breaking Bad - 1x01 - Pilot.en.srt",
		"Breaking Bad/Season 01/Breaking Bad - 1x02 - Cat's in the Bag.mkv",
		"Lost/Season 1/Lost - 1x01 - Pilot (1).mkv", // folder kept: mixed seasons
		"Firefly/Firefly - 1x01 - Serenity.mkv",     // show folder never renamed
		"The Wire/Season 02/Wire, The - 2x01 - Ebb Tide.mkv",
		"The.Shield.S03.720p/Shield, The - 3x01 - Playing Tight.mkv",
	}
	for _, w := range want {
		if !exists(filepath.Join(root, filepath.FromSlash(w))) {
			t.Errorf("missing after rename: %s", w)
		}
	}
	done := 0
	for _, f := range folders {
		if f.Note == "" {
			done++
		}
	}
	if done != 2 {
		t.Errorf("want 2 folders renamed, got %+v", folders)
	}
	// listed paths follow the folder rename
	if it, _ := getItem(ids["Breaking.Bad.S01E02.mkv"]); filepath.Base(it.Dir) != "Season 01" {
		t.Errorf("item path not updated: %s", it.Path)
	}
	// undo puts folders and files back
	if _, errs, _, err := undoLast(); err != nil || len(errs) > 0 {
		t.Fatalf("undo: %v %v", err, errs)
	}
	for _, w := range []string{"Breaking Bad/S01/Breaking.Bad.S01E01.mkv", "Breaking Bad/S01/Breaking.Bad.S01E01.en.srt", "The Wire/The.Wire.S02.1080p.BluRay/The.Wire.S02E01.mkv"} {
		if !exists(filepath.Join(root, filepath.FromSlash(w))) {
			t.Errorf("missing after undo: %s", w)
		}
	}
	if it, _ := getItem(ids["Breaking.Bad.S01E01.mkv"]); it.Name != "Breaking.Bad.S01E01.mkv" || filepath.Base(it.Dir) != "S01" {
		t.Errorf("item path not restored by undo: %s", it.Path)
	}
}

func TestMovieFolders(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	root := filepath.Join(dir, "Movies")
	mk(t, root,
		"The.Matrix.1999.1080p.BluRay/The.Matrix.1999.1080p.BluRay.mkv",
		"The.Matrix.1999.1080p.BluRay/The.Matrix.1999.1080p.BluRay.srt",
		"The.Matrix.1999.1080p.BluRay/Sample/sample.mkv",
		"The.Matrix.1999.1080p.BluRay/RARBG.txt",
		"Heat 1995/Heat.CD1.avi", "Heat 1995/Heat.CD2.avi",
		"Downloads/Alien.Romulus.2024.mkv", "Downloads/setup.exe", // other stuff: don't touch
		"Two Movies/Alien.1979.mkv", "Two Movies/Aliens.1986.mkv",
		"Already Right (2000)/Already Right (2000).mkv",
	)
	ids := addAll(t, "movie", root)
	reqs := []RenameReq{
		{ID: ids["The.Matrix.1999.1080p.BluRay.mkv"], NewName: "The Matrix (1999)"},
		{ID: ids["Heat.CD1.avi"], NewName: "Heat (1995) - Part 1"},
		{ID: ids["Heat.CD2.avi"], NewName: "Heat (1995) - Part 2"},
		{ID: ids["Alien.Romulus.2024.mkv"], NewName: "Alien - Romulus (2024)"},
		{ID: ids["Alien.1979.mkv"], NewName: "Alien (1979)"},
		{ID: ids["Aliens.1986.mkv"], NewName: "Aliens (1986)"},
		{ID: ids["Already Right (2000).mkv"], NewName: "Already Right (2000)"},
	}
	_, folders, _ := doRenames(reqs, false, "movie")
	for _, f := range folders {
		t.Logf("%s -> %s %s", filepath.Base(f.From), filepath.Base(f.To), f.Note)
	}
	want := []string{
		"The Matrix (1999)/The Matrix (1999).mkv",
		"The Matrix (1999)/The Matrix (1999).srt",
		"The Matrix (1999)/Sample/sample.mkv",
		"Heat (1995)/Heat (1995) - Part 1.avi",
		"Downloads/Alien - Romulus (2024).mkv",
		"Downloads/setup.exe",
		"Two Movies/Alien (1979).mkv",
		"Already Right (2000)/Already Right (2000).mkv",
	}
	for _, w := range want {
		if !exists(filepath.Join(root, filepath.FromSlash(w))) {
			t.Errorf("missing: %s", w)
		}
	}
	if _, errs, _, err := undoLast(); err != nil || len(errs) > 0 {
		t.Fatalf("undo: %v %v", err, errs)
	}
	if !exists(filepath.Join(root, "The.Matrix.1999.1080p.BluRay", "The.Matrix.1999.1080p.BluRay.mkv")) || !exists(filepath.Join(root, "Heat 1995", "Heat.CD2.avi")) {
		t.Error("undo didn't restore the movie folders")
	}
}
