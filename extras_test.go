package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestMovieExtras(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	// durations by name; the main film is also the largest file
	durs := map[string]float64{"the.howling.1981.mkv": 5100, "clip01.mkv": 240, "The.Interview.2014.mkv": 6720,
		"Kill.Bill.Part.1.mkv": 6660, "Kill.Bill.Part.2.mkv": 8220, "Alien.1979.Theatrical.mkv": 7020, "Alien.1979.Directors.Cut.mkv": 6960}
	old := videoDuration
	videoDuration = func(p string) float64 { return durs[filepath.Base(p)] }
	defer func() { videoDuration = old }()
	root := filepath.Join(dir, "Movies")
	mk(t, root, "the.howling.1981/Howling - Featurette.mkv", "the.howling.1981/Deleted Scenes.mkv", "the.howling.1981/Interview with Dee Wallace.mkv",
		"the.howling.1981/clip01.mkv", "the.howling.1981/the.howling.1981.srt", "the.howling.1981/Featurettes/Making the Book.mkv",
		"The.Interview.2014/The.Interview.2014.mkv",
		"kill.bill/Kill.Bill.Part.1.mkv", "kill.bill/Kill.Bill.Part.2.mkv",
		"alien/Alien.1979.Theatrical.mkv", "alien/Alien.1979.Directors.Cut.mkv")
	big := make([]byte, 5000)
	os.WriteFile(filepath.Join(root, "the.howling.1981/the.howling.1981.mkv"), big, 0o644)

	list, _, extras, err := addPathsEx([]string{root}, true, "movie")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	ids := map[string]int{}
	for _, it := range list {
		names = append(names, it.Name)
		ids[it.Name] = it.ID
	}
	sort.Strings(names)
	want := "Alien.1979.Directors.Cut.mkv, Alien.1979.Theatrical.mkv, Kill.Bill.Part.1.mkv, Kill.Bill.Part.2.mkv, The.Interview.2014.mkv, the.howling.1981.mkv"
	if got := strings.Join(names, ", "); got != want || extras != 5 {
		t.Fatalf("listed: %s (extras %d)", got, extras)
	}

	res, folders, _ := doRenames([]RenameReq{{ID: ids["the.howling.1981.mkv"], NewName: "Howling, The (1981)"}}, false, "movie")
	if len(folders) != 1 || folders[0].Note != "" {
		t.Errorf("folder: %+v", folders)
	}
	if !strings.Contains(res[0].Detail, "4 extras moved into Other") {
		t.Errorf("result: %+v", res[0])
	}
	got := tree(filepath.Join(root, "Howling, The (1981)"))
	if got != "Featurettes/Making the Book.mkv, Howling, The (1981).en.srt, Howling, The (1981).mkv, Other/Deleted Scenes.mkv, Other/Howling - Featurette.mkv, Other/Interview with Dee Wallace.mkv, Other/clip01.mkv" &&
		got != "Featurettes/Making the Book.mkv, Howling, The (1981).mkv, Howling, The (1981).srt, Other/Deleted Scenes.mkv, Other/Howling - Featurette.mkv, Other/Interview with Dee Wallace.mkv, Other/clip01.mkv" {
		t.Errorf("after rename: %s", got)
	}
	if _, _, _, err := undoLast(); err != nil {
		t.Fatal(err)
	}
	if got := tree(filepath.Join(root, "the.howling.1981")); got != "Deleted Scenes.mkv, Featurettes/Making the Book.mkv, Howling - Featurette.mkv, Interview with Dee Wallace.mkv, clip01.mkv, the.howling.1981.mkv, the.howling.1981.srt" {
		t.Errorf("after undo: %s", got)
	}
	for _, n := range []string{"Trailer Park Boys - 1x01.mkv", "The Interview.mkv"} {
		_ = n
	}
	if !looksLikeExtra("Alien-behindthescenes.mkv") || !looksLikeExtra("Alien - Deleted Scene 3.mkv") || looksLikeExtra("Alien.1979.mkv") || looksLikeExtra("Extraction.2020.mkv") {
		t.Error("name rules")
	}
}

// an "Extras" folder from an earlier version: its files move into Other, and it goes
func TestOldExtrasFolder(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	root := filepath.Join(dir, "Movies")
	mk(t, root, "district9/Extras/Making Of.mkv", "district9/Extras/Trailer.mp4", "district9/Gag Reel.mkv")
	os.WriteFile(filepath.Join(root, "district9", "district9.mkv"), make([]byte, 5000), 0o644)
	ids := addAll(t, "movie", root)
	reqs := []RenameReq{{ID: ids["district9.mkv"], NewName: "District 9 (2009)", Show: "District 9", Year: 2009}}
	res, _, _ := doRenames(reqs, false, "movie")
	dirOf := filepath.Dir(res[0].Path)
	if got := tree(dirOf); got != "District 9 (2009).mkv, Other/Gag Reel.mkv, Other/Making Of.mkv, Other/Trailer.mp4" {
		t.Errorf("folder: %q (%+v)", got, res)
	}
	if _, _, _, err := undoLast(); err != nil {
		t.Fatal(err)
	}
	if got := tree(root); got != "district9/Extras/Making Of.mkv, district9/Extras/Trailer.mp4, district9/Gag Reel.mkv, district9/district9.mkv" {
		t.Errorf("after undo: %q", got)
	}
}
