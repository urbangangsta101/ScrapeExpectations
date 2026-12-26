package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/tags"
)

func TestEmptyFoldersRemoved(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	os.Setenv("XDG_DATA_HOME_ORIG", filepath.Join(dir, "data")) // Linux Trash for the clutter
	loadSettings()
	scan, lib := filepath.Join(dir, "Downloads"), filepath.Join(dir, "TV Shows")
	os.MkdirAll(lib, 0o755)
	mk(t, scan, "tvshow/The Simpsons S01/The.Simpsons.S01E01.mkv", "tvshow/The Simpsons S01/The.Simpsons.S01E02.mkv", "tvshow/The Simpsons S01/Thumbs.db",
		"tvshow/The.Simpsons.S02E01.mkv", "tvshow/desktop.ini", "other/keep.txt")
	ids := addAll(t, "tv", scan)
	reqs := []RenameReq{
		{ID: ids["The.Simpsons.S01E01.mkv"], NewName: "The Simpsons - 1x01 - Bart the Genius", Season: 1, Show: "The Simpsons", Year: 1989},
		{ID: ids["The.Simpsons.S01E02.mkv"], NewName: "The Simpsons - 1x02 - Homer's Odyssey", Season: 1, Show: "The Simpsons", Year: 1989},
		{ID: ids["The.Simpsons.S02E01.mkv"], NewName: "The Simpsons - 2x01 - Bart the General", Season: 2, Show: "The Simpsons", Year: 1989},
	}
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{"tv": {Action: "move", Path: lib}}
	saveSettings(s)
	_, _, batch := doRenames(reqs, false, "tv")
	scanRoots = []string{scan}
	j, err := startOrganise("tv", reqs, s.Organise["tv"], batch)
	if err != nil {
		t.Fatal(err)
	}
	for !j.status()["done"].(bool) {
	}
	if got := tree(scan); got != "other/keep.txt" {
		t.Errorf("left in Downloads: %s", got)
	}
	if _, err := os.Stat(filepath.Join(scan, "tvshow")); !os.IsNotExist(err) {
		t.Error("tvshow folder still there")
	}
	if _, err := os.Stat(scan); err != nil {
		t.Error("the scanned folder itself was removed")
	}
	want := "Simpsons, The (1989)/Season 01/The Simpsons - 1x01 - Bart the Genius.mkv, Simpsons, The (1989)/Season 01/The Simpsons - 1x02 - Homer's Odyssey.mkv, Simpsons, The (1989)/Season 01/Thumbs.db, Simpsons, The (1989)/Season 02/The Simpsons - 2x01 - Bart the General.mkv"
	if got := tree(lib); got != want {
		t.Errorf("library: %s", got)
	}
	if _, _, _, err := undoLast(); err != nil {
		t.Fatal(err)
	}
	if got := tree(scan); got != "other/keep.txt, tvshow/The Simpsons S01/The.Simpsons.S01E01.mkv, tvshow/The Simpsons S01/The.Simpsons.S01E02.mkv, tvshow/The Simpsons S01/Thumbs.db, tvshow/The.Simpsons.S02E01.mkv" {
		t.Errorf("after undo: %s", got)
	}
}

func TestLibraryRemade(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	scan, lib := filepath.Join(dir, "Downloads"), filepath.Join(dir, "Media", "Movies") // neither Media nor Movies exists
	mk(t, scan, "casino.royale.mkv")
	ids := addAll(t, "movie", scan)
	reqs := []RenameReq{{ID: ids["casino.royale.mkv"], NewName: "Casino Royale (2000)", Show: "Casino Royale", Year: 2000}}
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{"movie": {Action: "move", Path: lib}}
	saveSettings(s)
	_, _, batch := doRenames(reqs, false, "movie")
	j, err := startOrganise("movie", reqs, s.Organise["movie"], batch)
	if err != nil {
		t.Fatal(err)
	}
	for !j.status()["done"].(bool) {
	}
	if got := tree(lib); got != "Casino Royale (2000)/Casino Royale (2000).mkv" {
		t.Errorf("library: %q", got)
	}
	if _, _, _, err := undoLast(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Media")); !os.IsNotExist(err) {
		t.Error("undo left the library folders it made")
	}
	if got := tree(scan); got != "casino.royale.mkv" {
		t.Errorf("after undo: %q", got)
	}
	if !mountArea("/media/someone") || !mountArea("/mnt") || mountArea("/home/someone") {
		t.Error("mountArea")
	}
}

// TV and Music libraries are made too when missing; a pasted Music path with quotes and a
// trailing space is tidied when saved
func TestLibraryRemadeTVMusic(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	tvLib, muLib := filepath.Join(dir, "Media", "TV Shows"), filepath.Join(dir, "Media", "Music")
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{
		"tv":    {Action: "move", Path: tvLib},
		"music": {Action: "move", Path: ` "` + muLib + `" `, ArtistFolder: true},
	}
	fixSettings(&s)
	saveSettings(s)
	if got := currentSettings().Organise["music"].Path; got != muLib {
		t.Fatalf("music path saved as %q", got)
	}
	mk(t, filepath.Join(dir, "scan"), "tv/Breaking.Bad.S01E01.mkv", "music/Creep.mp3")
	tv := addAll(t, "tv", filepath.Join(dir, "scan", "tv"))
	mu := addAll(t, "music", filepath.Join(dir, "scan", "music"))
	treq := []RenameReq{{ID: tv["Breaking.Bad.S01E01.mkv"], NewName: "Breaking Bad - 1x01 - Pilot", Show: "Breaking Bad", Year: 2008, Season: 1}}
	mreq := []RenameReq{{ID: mu["Creep.mp3"], NewName: "01 - Creep", Tags: &tags.Tags{Artist: "Radiohead", Album: "Pablo Honey", Title: "Creep", Track: 1}}}
	for _, c := range []struct {
		mode string
		reqs []RenameReq
		lib  string
		want string
	}{{"tv", treq, tvLib, "Breaking Bad (2008)/Season 01/Breaking Bad - 1x01 - Pilot.mkv"}, {"music", mreq, muLib, "Radiohead/Radiohead - Pablo Honey/01 - Creep.mp3"}} {
		_, _, batch := doRenames(c.reqs, false, c.mode)
		j, err := startOrganise(c.mode, c.reqs, currentSettings().Organise[c.mode], batch)
		if err != nil {
			t.Fatalf("%s: %v", c.mode, err)
		}
		for !j.status()["done"].(bool) {
		}
		if got := tree(c.lib); got != c.want {
			t.Errorf("%s library: %q (results %+v)", c.mode, got, j.status()["results"])
		}
		if j.status()["made"] != c.lib && c.mode == "tv" {
			t.Errorf("%s: made %v", c.mode, j.status()["made"])
		}
	}
}

func TestSinglesFolder(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	scan, lib := filepath.Join(dir, "scan"), filepath.Join(dir, "Music")
	mk(t, scan, "rumours/01 - Second Hand News.mp3", "rumours/02 - Dreams.mp3", "rumours/Creep.mp3",
		"one/Numb.mp3", "two/Karma Police.mp3", "two/Airbag.mp3")
	ids := addAll(t, "music", scan)
	tg := func(artist, album, title string, n int) *tags.Tags {
		return &tags.Tags{Artist: artist, Album: album, Title: title, Track: n, Year: 1979}
	}
	reqs := []RenameReq{
		{ID: ids["01 - Second Hand News.mp3"], NewName: "01 - Second Hand News", Tags: tg("Fleetwood Mac", "Rumours", "Second Hand News", 1)},
		{ID: ids["02 - Dreams.mp3"], NewName: "02 - Dreams", Tags: tg("Fleetwood Mac", "Rumours", "Dreams", 2)},
		{ID: ids["Creep.mp3"], NewName: "Radiohead - Creep", Tags: tg("Radiohead", "Creep", "Creep", 1)},                     // a single sitting with an album
		{ID: ids["Numb.mp3"], NewName: "Linkin Park - Numb", Tags: tg("Linkin Park", "Numb", "Numb", 1)},                     // alone in its folder
		{ID: ids["Karma Police.mp3"], NewName: "06 - Karma Police", Tags: tg("Radiohead", "OK Computer", "Karma Police", 6)}, // looked up one by one,
		{ID: ids["Airbag.mp3"], NewName: "01 - Airbag", Tags: tg("Radiohead", "OK Computer", "Airbag", 1)},                   // but both from one album
	}
	for _, n := range []string{"Creep.mp3", "Numb.mp3", "Karma Police.mp3", "Airbag.mp3"} {
		markSingle(ids[n], true)
	}
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{"music": {Action: "move", Path: lib, ArtistFolder: true, SinglesFolder: true}}
	saveSettings(s)
	_, _, batch := doRenames(reqs, false, "music")
	scanRoots = []string{scan}
	j, err := startOrganise("music", reqs, s.Organise["music"], batch)
	if err != nil {
		t.Fatal(err)
	}
	for !j.status()["done"].(bool) {
	}
	want := "Fleetwood Mac/Fleetwood Mac - Rumours/01 - Second Hand News.mp3, Fleetwood Mac/Fleetwood Mac - Rumours/02 - Dreams.mp3, " +
		"Radiohead/Radiohead - OK Computer/01 - Airbag.mp3, Radiohead/Radiohead - OK Computer/06 - Karma Police.mp3, " +
		"Singles/Linkin Park - Numb.mp3, Singles/Radiohead - Creep.mp3"
	if got := tree(lib); got != want {
		t.Errorf("library:\n got %s\nwant %s\n%+v", got, want, j.status()["results"])
	}
	if got := tree(scan); got != "" {
		t.Errorf("left behind: %s", got)
	}
}

// singles' names in the Singles folder: no track number, or "Artist - Song"
func TestSinglesNames(t *testing.T) {
	for _, c := range []struct {
		nonum, artist bool
		want          string
	}{
		{false, false, "Music/Radiohead/Radiohead - OK Computer/Airbag.mp3, Music/Radiohead/Radiohead - OK Computer/Karma Police.mp3, Music/Singles/01 - Creep.mp3"}, // names left as they are
		{true, false, "Music/Radiohead/Radiohead - OK Computer/01 - Airbag.mp3, Music/Radiohead/Radiohead - OK Computer/06 - Karma Police.mp3, Music/Singles/Creep.mp3"},
		{false, true, "Music/Radiohead/Radiohead - OK Computer/01 - Airbag.mp3, Music/Radiohead/Radiohead - OK Computer/06 - Karma Police.mp3, Music/Singles/Radiohead - Creep.mp3"},
	} {
		dir := t.TempDir()
		os.Setenv("XDG_CONFIG_HOME", dir)
		os.Setenv("APPDATA", dir)
		loadSettings()
		scan, lib := filepath.Join(dir, "scan"), filepath.Join(dir, "lib", "Music")
		mk(t, scan, "a/track1.mp3", "b/x.mp3", "b/y.mp3")
		ids := addAll(t, "music", scan)
		s := currentSettings()
		s.Organise = map[string]OrganiseOpt{"music": {Action: "move", Path: lib, ArtistFolder: true, SinglesFolder: true, SinglesNoNumber: c.nonum, SinglesArtistSong: c.artist}}
		saveSettings(s)
		creep := tags.Tags{Artist: "Radiohead", Album: "Creep", Title: "Creep", Track: 1}
		reqs := []RenameReq{
			{ID: ids["track1.mp3"], NewName: musicName(creep, 0), Tags: &creep},
			// looked up one by one, both on OK Computer: an album, numbers kept
			{ID: ids["x.mp3"], NewName: "Airbag", Tags: &tags.Tags{Artist: "Radiohead", Album: "OK Computer", Title: "Airbag", Track: 1}},
			{ID: ids["y.mp3"], NewName: "Karma Police", Tags: &tags.Tags{Artist: "Radiohead", Album: "OK Computer", Title: "Karma Police", Track: 6}},
		}
		for _, id := range ids {
			markSingle(id, true)
		}
		_, _, batch := doRenames(reqs, false, "music")
		j, err := startOrganise("music", reqs, s.Organise["music"], batch)
		if err != nil {
			t.Fatal(err)
		}
		for !j.status()["done"].(bool) {
		}
		if got := tree(filepath.Join(dir, "lib")); got != c.want {
			t.Errorf("nonum=%v artist=%v:\n got %s\nwant %s", c.nonum, c.artist, got, c.want)
		}
	}
}

func TestMusicTagsOnRename(t *testing.T) {
	src, err := os.ReadFile("testdata/tagged.mp3")
	if err != nil {
		t.Skip("sample file missing")
	}
	for _, write := range []bool{false, true} {
		dir := t.TempDir()
		os.Setenv("XDG_CONFIG_HOME", dir)
		os.Setenv("APPDATA", dir)
		loadSettings()
		s := currentSettings()
		s.ClearMusicOnRename, s.RemoveMusicArt = true, true
		saveSettings(s)
		os.MkdirAll(filepath.Join(dir, "m"), 0o755)
		os.WriteFile(filepath.Join(dir, "m", "x.mp3"), src, 0o644)
		ids := addAll(t, "music", filepath.Join(dir, "m"))
		nt := tags.Tags{Title: "Numb", Artist: "Linkin Park", AlbumArtist: "Linkin Park", Album: "Gray", Track: 4, TrackTotal: 14, Year: 2003}
		res, _, _ := doRenames([]RenameReq{{ID: ids["x.mp3"], NewName: "04 - Numb", Tags: &nt}}, write, "music")
		got, err := tags.Read(res[0].Path)
		if err != nil {
			t.Fatal(err, res)
		}
		b, _ := os.ReadFile(res[0].Path)
		if strings.Contains(string(b), "Ripped by") || strings.Contains(string(b), "junk.com") || strings.Contains(string(b), "\x89PNG") {
			t.Errorf("write=%v: old tags or art left (%+v)", write, res)
		}
		if write && (got.Title != "Numb" || got.AlbumArtist != "Linkin Park" || got.Track != 4) {
			t.Errorf("write: %+v", got)
		}
		if !write && (got.Title != "" || got.Artist != "") {
			t.Errorf("clear only: %+v", got)
		}
	}
}

// two copies of one song don't make an album: both stay singles (named Artist - Song)
func TestDuplicateSinglesStaySingles(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{"music": {Action: "move", Path: filepath.Join(dir, "lib"), SinglesFolder: true, SinglesArtistSong: true}}
	saveSettings(s)
	mk(t, dir, "e/Darude - Sandstorm.mp3", "e/Darude - Sandstorm (Original mix).mp3")
	ids := addAll(t, "music", filepath.Join(dir, "e"))
	a, b := ids["Darude - Sandstorm.mp3"], ids["Darude - Sandstorm (Original mix).mp3"]
	markSingle(a, true)
	markSingle(b, true)
	t1 := tags.Tags{Artist: "Darude", Album: "Sandstorm", Title: "Sandstorm", Track: 1}
	t2 := tags.Tags{Artist: "Darude", Album: "Sandstorm", Title: "Sandstorm", Track: 2}
	reqs := []RenameReq{{ID: a, NewName: "01 - Sandstorm", Tags: &t1}, {ID: b, NewName: "02 - Sandstorm", Tags: &t2}}
	if lone := loneSingles(reqs); !lone[a] || !lone[b] {
		t.Errorf("lone: %v", lone)
	}
	nameSingles(reqs)
	if reqs[0].NewName != "Darude - Sandstorm" || reqs[1].NewName != "Darude - Sandstorm" {
		t.Errorf("names: %q %q", reqs[0].NewName, reqs[1].NewName)
	}
}
