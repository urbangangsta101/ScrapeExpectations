package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDupesMoviesTV(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	scan := filepath.Join(dir, "scan")
	mk(t, scan, "a/the.howling.1981.720p.mkv", "a/the.howling.1981.720p.en.srt", "a/Howling Unrated 1981.mkv", "a/breaking bad 1x01.mkv", "a/Breaking.Bad.S01E01.HDTV.mkv", "a/Breaking.Bad.S01E02.mkv")
	os.WriteFile(filepath.Join(scan, "a", "The.Howling.1981.1080p.mkv"), make([]byte, 9000), 0o644) // the largest copy
	ids := addAll(t, "movie", scan)
	marks := findDupes("movie", []dupIn{
		{ID: ids["the.howling.1981.720p.mkv"], NewName: "Howling, The (1981)"},
		{ID: ids["The.Howling.1981.1080p.mkv"], NewName: "Howling, The (1981)"},
		{ID: ids["Howling Unrated 1981.mkv"], NewName: "Howling, The (1981) (Unrated)"}, // another edition: not a duplicate
	})
	if len(marks) != 2 || marks[0].ID != ids["The.Howling.1981.1080p.mkv"] || marks[0].Role != "keep" || marks[1].ID != ids["the.howling.1981.720p.mkv"] {
		t.Fatalf("movie marks: %+v", marks)
	}
	tv := findDupes("tv", []dupIn{
		{ID: ids["breaking bad 1x01.mkv"], NewName: "Breaking Bad - 1x01 - Pilot"},
		{ID: ids["Breaking.Bad.S01E01.HDTV.mkv"], NewName: "breaking bad - 1x01 - pilot "},
		{ID: ids["Breaking.Bad.S01E02.mkv"], NewName: "Breaking Bad - 1x02 - Cancer Man"},
	})
	if len(tv) != 2 {
		t.Fatalf("tv marks: %+v", tv)
	}
	// the duplicate film goes to Duplicates with its subtitle
	moved, notes := moveDupes([]int{ids["the.howling.1981.720p.mkv"]}, []string{scan})
	if len(moved) != 1 || len(notes) != 0 {
		t.Fatalf("moved %v notes %v", moved, notes)
	}
	if got := tree(filepath.Join(scan, "Duplicates")); got != "the.howling.1981.720p.en.srt, the.howling.1981.720p.mkv" {
		t.Errorf("Duplicates: %q", got)
	}
	if _, _, _, err := undoLast(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(scan, "a", "the.howling.1981.720p.en.srt")); err != nil {
		t.Error("undo didn't bring the subtitle back")
	}
}
