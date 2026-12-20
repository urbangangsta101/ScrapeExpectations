package main

import (
	"os"
	"path/filepath"
	"testing"

	"mediarenamer/sources"
	"mediarenamer/tags"
)

// TestFixMusicApply checks that applying a chosen recording keeps the file's own track
// number while taking title/artist/album/year/genre from the match.
func TestFixMusicApply(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("APPDATA", dir)
	os.Setenv("XDG_CONFIG_HOME", dir)
	loadSettings()
	f := filepath.Join(dir, "05 angel.mp3")
	os.WriteFile(f, []byte("x"), 0o644)
	items, _, err := addPaths([]string{f}, false, "music")
	if err != nil || len(items) != 1 {
		t.Fatal(err)
	}
	id := items[0].ID
	// pretend the file already had a track number and a wrong album
	itemsMu.Lock()
	items2 := items
	_ = items2
	it := itemsByID(id)
	it.CanTag = true
	it.Tags = &tags.Tags{Track: 5, Album: "Old Wrong Album"}
	itemsMu.Unlock()

	rec := &sources.Recording{ID: "r1", Title: "Angel", Artist: "Massive Attack", Genre: "Trip-Hop",
		Releases: []sources.RecRelease{{Title: "Mezzanine", Year: 1998, Type: "Album"}}}
	r := applyRecording(rec, id)
	if r.Status != "ok" || r.Tags.Title != "Angel" || r.Tags.Artist != "Massive Attack" || r.Tags.Album != "Mezzanine" ||
		r.Tags.Year != 1998 || r.Tags.Genre != "Trip-Hop" || r.Tags.Track != 5 {
		t.Fatalf("apply: %+v", r.Tags)
	}
	if r.NewName != "05 - Angel" {
		t.Fatalf("name: %q", r.NewName)
	}
}
