package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/sources"
)

func TestEndToEndTV(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("APPDATA", dir)
	os.Setenv("XDG_CONFIG_HOME", dir)
	show := filepath.Join(dir, "TV", "The Office (US)")
	os.MkdirAll(show, 0o755)
	for _, n := range []string{"The.Office.US.S02E05.720p.mkv", "The.Office.US.S02E05.720p.en.srt", "The.Office.US.S02E06.mkv", "the office us 2x99.mkv", "cover.jpg"} {
		os.WriteFile(filepath.Join(show, n), []byte("x"), 0o644)
	}
	items, skipped, err := addPaths([]string{filepath.Join(dir, "TV")}, true, "tv")
	if err != nil || len(items) != 3 || skipped != 2 {
		t.Fatalf("add: %v %d %d", err, len(items), skipped)
	}
	ids := []int{items[0].ID, items[1].ID, items[2].ID}
	groups := makeGroups("tv", ids)
	if len(groups) != 1 || !strings.EqualFold(groups[0].Query, "The Office US") {
		t.Fatalf("groups: %+v", groups)
	}
	showCache[showKey{"fake", "1"}] = &sources.Show{Name: "The Office", Year: 2005, Episodes: []sources.Episode{
		{Season: 2, Number: 5, Title: "Halloween"}, {Season: 2, Number: 6, Title: "The Fight: Part 1"}}}
	res, err := matchTV(context.Background(), "fake", sources.Hit{ID: "1"}, ids)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"The.Office.US.S02E05.720p.mkv": "Office, The - 2x05 - Halloween", "The.Office.US.S02E06.mkv": "Office, The - 2x06 - The Fight - Part 1"}
	var reqs []RenameReq
	for _, r := range res {
		it, _ := getItem(r.ID)
		if w, ok := want[it.Name]; ok {
			if r.NewName != w || r.Status != "ok" {
				t.Errorf("%s -> %q %s", it.Name, r.NewName, r.Status)
			}
		} else if r.Status != "error" {
			t.Errorf("2x99 should be an error, got %+v", r)
		}
		reqs = append(reqs, RenameReq{ID: r.ID, NewName: r.NewName})
	}
	out, _, _ := doRenames(reqs, false, "tv")
	for _, o := range out {
		t.Logf("%+v", o)
	}
	for _, f := range []string{"Office, The - 2x05 - Halloween.mkv", "Office, The - 2x05 - Halloween.en.srt", "Office, The - 2x06 - The Fight - Part 1.mkv", "the office us 2x99.mkv"} {
		if _, err := os.Stat(filepath.Join(show, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	n, errs, _, err := undoLast()
	if err != nil || n != 3 || len(errs) != 0 {
		t.Fatalf("undo %d %v %v", n, errs, err)
	}
	for _, f := range []string{"The.Office.US.S02E05.720p.mkv", "The.Office.US.S02E05.720p.en.srt", "The.Office.US.S02E06.mkv"} {
		if _, err := os.Stat(filepath.Join(show, f)); err != nil {
			t.Errorf("undo missing %s", f)
		}
	}
	// a clash with an existing file must not overwrite it
	os.WriteFile(filepath.Join(show, "Taken.mkv"), []byte("keep"), 0o644)
	out, _, _ = doRenames([]RenameReq{{ID: ids[0], NewName: "Taken"}}, false, "tv")
	if out[0].Status != "error" {
		t.Fatalf("clash not caught: %+v", out[0])
	}
}

func TestPickTrack(t *testing.T) {
	a := &sources.Album{Discs: 1, Tracks: []sources.Track{{1, 1, "Airbag", "Radiohead"}, {1, 2, "Paranoid Android", "Radiohead"}, {1, 3, "Subterranean Homesick Alien", "Radiohead"}}}
	if pickTrack(a, 2, 0, "", map[int]bool{}) != 1 || pickTrack(a, 0, 0, "paranoid android", map[int]bool{}) != 1 || pickTrack(a, 9, 0, "Airbag", map[int]bool{}) != 0 {
		t.Fatal("pickTrack")
	}
}
