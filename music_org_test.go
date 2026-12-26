package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"mediarenamer/tags"
)

func setTags(t *testing.T, id int, tg tags.Tags) {
	t.Helper()
	itemsMu.Lock()
	defer itemsMu.Unlock()
	it, ok := items[id]
	if !ok {
		t.Fatal("no item", id)
	}
	it.Tags = &tg
}

func tree(root string) string {
	var out []string
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			r, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(r))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func TestAlbumFolderName(t *testing.T) {
	a := albumInfo{Artist: "AC/DC", Album: "Back in Black: Remastered?", Year: 1980}
	cases := map[string]string{
		"{artist} - {album}": "AC-DC - Back in Black- Remastered",
		"{album} ({year})":   "Back in Black- Remastered (1980)",
		"{year} - {album}":   "1980 - Back in Black- Remastered",
		"{artist}/{album}":   "AC-DC Back in Black- Remastered",
		"":                   "AC-DC - Back in Black- Remastered",
	}
	for tmpl, want := range cases {
		if got := albumFolderName(tmpl, a); got != want {
			t.Errorf("%q: got %q want %q", tmpl, got, want)
		}
	}
	a.Year = 0
	if got := albumFolderName("{album} ({year})", a); got != "Back in Black- Remastered" {
		t.Errorf("no year: %q", got)
	}
	if got := albumFolderName("{year} - {album}", a); got != "Back in Black- Remastered" {
		t.Errorf("no year, leading: %q", got)
	}
	if fsSafe("con") != "_con" || fsSafe("  ...  ") != "Unknown" {
		t.Error("fsSafe")
	}
}

func TestMusicFoldersAndLibrary(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	dl, lib := filepath.Join(dir, "DL"), filepath.Join(dir, "Music")
	os.MkdirAll(lib, 0o755)
	mk(t, dl,
		"rumours_rip/01 - Second Hand News.flac", "rumours_rip/02 - Dreams.flac", "rumours_rip/folder.jpg", "rumours_rip/rip.log",
		"now/01 - a.mp3", "now/02 - b.mp3",
		"mixed/01 - x.mp3", "mixed/02 - y.mp3",
		"withvideo/01 - z.mp3", "withvideo/clip.mkv",
		"Abbey/CD1/01 - Come Together.flac", "Abbey/CD2/01 - Here Comes.flac", "Abbey/cover.jpg")
	ids := addAll(t, "music", dl)
	wall := tags.Tags{Artist: "Fleetwood Mac", Album: "Rumours", Year: 1977}
	setTags(t, ids["01 - Second Hand News.flac"], wall)
	setTags(t, ids["02 - Dreams.flac"], wall)
	setTags(t, ids["01 - a.mp3"], tags.Tags{Artist: "Blur", Album: "Now 30", Year: 1995})
	setTags(t, ids["02 - b.mp3"], tags.Tags{Artist: "Oasis", Album: "Now 30", Year: 1995})
	setTags(t, ids["01 - x.mp3"], tags.Tags{Artist: "A", Album: "One"})
	setTags(t, ids["02 - y.mp3"], tags.Tags{Artist: "A", Album: "Two"})
	setTags(t, ids["01 - z.mp3"], tags.Tags{Artist: "Z", Album: "Zed"})
	setTags(t, ids["01 - Come Together.flac"], tags.Tags{Artist: "The Beatles", Album: "Abbey Road", Year: 1969, Disc: 1})
	setTags(t, ids["01 - Here Comes.flac"], tags.Tags{Artist: "The Beatles", Album: "Abbey Road", Year: 1969, Disc: 2})
	var reqs []RenameReq
	for n, id := range ids {
		reqs = append(reqs, RenameReq{ID: id, NewName: strings.TrimSuffix(n, filepath.Ext(n))})
	}
	// the tags being written win over the file's: Rumours' first track gets a year typed in
	for i := range reqs {
		if reqs[i].ID == ids["01 - Second Hand News.flac"] {
			w := wall
			reqs[i].Tags = &w
		}
	}

	plan := planFolders("music", reqs)
	got := map[string]string{}
	for _, f := range plan {
		got[filepath.Base(f.From)] = filepath.Base(f.To) + "|" + f.Note
	}
	want := map[string]string{
		"rumours_rip": "Fleetwood Mac - Rumours|",
		"now":         "Various Artists - Now 30|",
		"mixed":       "mixed|Not renamed: the tracks are from more than one album",
		"withvideo":   "Z - Zed|Not renamed: it holds other files (clip.mkv)",
		"Abbey":       "The Beatles - Abbey Road|",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("plan: %v", got)
	}

	// rename, then move into Music\Artist\Album
	s := currentSettings()
	s.AlbumFolder = "{album} ({year})"
	s.Organise = map[string]OrganiseOpt{"music": {Action: "move", Path: lib, ArtistFolder: true}}
	saveSettings(s)
	doRenames(reqs, false, "music")
	ops, skipped := planOrganise("music", reqs, lib)
	if len(skipped) != 0 {
		t.Errorf("skipped: %+v", skipped)
	}
	j, err := startOrganise("music", reqs, s.Organise["music"], 0)
	if err != nil {
		t.Fatal(err)
	}
	for !j.status()["done"].(bool) {
	}
	_ = ops
	wantLib := "Blur/One/01 - x.mp3, Blur/Two/02 - y.mp3"
	_ = wantLib
	gotLib := tree(lib)
	for _, w := range []string{
		"Fleetwood Mac/Rumours (1977)/01 - Second Hand News.flac", "Fleetwood Mac/Rumours (1977)/folder.jpg", "Fleetwood Mac/Rumours (1977)/rip.log",
		"Various Artists/Now 30 (1995)/01 - a.mp3", "Various Artists/Now 30 (1995)/02 - b.mp3",
		"The Beatles/Abbey Road (1969)/CD1/01 - Come Together.flac", "The Beatles/Abbey Road (1969)/CD2/01 - Here Comes.flac", "The Beatles/Abbey Road (1969)/cover.jpg",
		"A/One/01 - x.mp3", "A/Two/02 - y.mp3", "Z/Zed/01 - z.mp3",
	} {
		if !strings.Contains(", "+gotLib+", ", ", "+w+", ") {
			t.Errorf("library is missing %s\nhave: %s", w, gotLib)
		}
	}
	if left := tree(dl); left != "mixed/.keep, withvideo/clip.mkv" && left != "withvideo/clip.mkv" {
		t.Errorf("left in downloads: %s", left)
	}
}

func TestMusicDiscFolders(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	dl, lib := filepath.Join(dir, "DL"), filepath.Join(dir, "Music")
	os.MkdirAll(lib, 0o755)
	mk(t, dl, "loose/1-01 Speak.flac", "loose/2-01 Wish.flac", "loose/notes.docx")
	ids := addAll(t, "music", dl)
	setTags(t, ids["1-01 Speak.flac"], tags.Tags{Artist: "PF", Album: "Box", Disc: 1})
	setTags(t, ids["2-01 Wish.flac"], tags.Tags{Artist: "PF", Album: "Box", Disc: 2})
	reqs := []RenameReq{{ID: ids["1-01 Speak.flac"], NewName: "01 - Speak"}, {ID: ids["2-01 Wish.flac"], NewName: "01 - Wish"}}
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{"music": {Action: "copy", Path: lib, DiscFolders: true}}
	saveSettings(s)
	doRenames(reqs, false, "music")
	j, _ := startOrganise("music", reqs, s.Organise["music"], 0)
	for !j.status()["done"].(bool) {
	}
	if got := tree(lib); got != "PF - Box/Disc 1/01 - Speak.flac, PF - Box/Disc 2/01 - Wish.flac" {
		t.Errorf("disc folders: %s", got)
	}
}
