package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mediarenamer/sources"
	"mediarenamer/tags"
)

func TestLooseSongs(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	mk(t, filepath.Join(dir, "Music"), "04 - Devil In I.mp3", "01 - Speak to Me.mp3", "02 - Breathe.mp3", "Radiohead - Creep.mp3")
	ids := addAll(t, "music", filepath.Join(dir, "Music"))
	setTags(t, ids["04 - Devil In I.mp3"], tags.Tags{Artist: "Slipknot", Title: "Devil In I", Track: 4})
	setTags(t, ids["01 - Speak to Me.mp3"], tags.Tags{Artist: "Pink Floyd", Album: "The Dark Side of the Moon", Track: 1})
	setTags(t, ids["02 - Breathe.mp3"], tags.Tags{Artist: "Pink Floyd", Album: "The Dark Side of the Moon", Track: 2})
	all := []int{ids["04 - Devil In I.mp3"], ids["01 - Speak to Me.mp3"], ids["02 - Breathe.mp3"], ids["Radiohead - Creep.mp3"]}

	groups := makeGroups("music", all)
	if len(groups) != 2 || groups[0].Singles == groups[1].Singles {
		t.Fatalf("groups: %+v", groups)
	}
	var singles, album Group
	for _, g := range groups {
		if g.Singles {
			singles = g
		} else {
			album = g
		}
	}
	// Creep has no tags: offered to the album here first, then looked up on its own
	if len(singles.Items) != 1 || len(album.Maybe) != 1 || album.Maybe[0] != ids["Radiohead - Creep.mp3"] {
		t.Fatalf("singles: %+v album: %+v", singles, album)
	}
	singles.Items = append(singles.Items, album.Maybe...)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		js := func(v any) { json.NewEncoder(w).Encode(v) }
		switch r.URL.Path {
		case "/search/track":
			switch r.URL.Query().Get("q") {
			case `artist:"Slipknot" track:"Devil In I"`:
				js(map[string]any{"data": []any{map[string]any{"id": 77, "title": "Devil In I", "artist": map[string]any{"name": "Slipknot"}, "album": map[string]any{"id": 9, "title": ".5: The Gray Chapter"}}}})
			case `artist:"Radiohead" track:"Creep"`:
				js(map[string]any{"data": []any{map[string]any{"id": 88, "title": "Creep", "artist": map[string]any{"name": "Radiohead"}, "album": map[string]any{"id": 10, "title": "Pablo Honey"}}}})
			default:
				js(map[string]any{"data": []any{}})
			}
		case "/track/77":
			js(map[string]any{"id": 77, "title": "Devil In I", "track_position": 4, "disk_number": 1, "release_date": "2014-10-17", "artist": map[string]any{"name": "Slipknot"}, "album": map[string]any{"id": 9, "title": ".5: The Gray Chapter"}})
		case "/track/88":
			js(map[string]any{"id": 88, "title": "Creep", "track_position": 2, "disk_number": 1, "release_date": "1993-02-22", "artist": map[string]any{"name": "Radiohead"}, "album": map[string]any{"id": 10, "title": "Pablo Honey"}})
		case "/album/9":
			js(map[string]any{"id": 9, "title": ".5: The Gray Chapter", "release_date": "2014-10-17", "genres": map[string]any{"data": []any{map[string]any{"name": "Metal"}}}})
		case "/album/10":
			js(map[string]any{"id": 10, "title": "Pablo Honey", "release_date": "1993-02-22", "genres": map[string]any{"data": []any{map[string]any{"name": "Alternative"}}}})
		}
	}))
	defer srv.Close()
	old := sources.DeezerBase
	sources.DeezerBase = srv.URL
	defer func() { sources.DeezerBase = old }()

	res := matchSongs(context.Background(), "deezer", singles.Items)
	got := map[string]Result{}
	for _, r := range res {
		it, _ := getItem(r.ID)
		got[it.Name] = r
	}
	d := got["04 - Devil In I.mp3"]
	if d.Status != "warn" || d.NewName != "04 - Devil In I" || d.Tags == nil || d.Tags.Album != ".5: The Gray Chapter" || d.Tags.Year != 2014 || d.Tags.Genre != "Metal" {
		t.Errorf("devil in i: %+v %+v", d, d.Tags)
	}
	c := got["Radiohead - Creep.mp3"] // no tags: artist and title from the file name
	if c.Tags == nil || c.Tags.Artist != "Radiohead" || c.Tags.Album != "Pablo Honey" || c.Tags.Track != 2 {
		t.Errorf("creep: %+v %+v", c, c.Tags)
	}
}

func TestTagSites(t *testing.T) {
	for in, want := range map[string]string{
		"Slipknot www.mp3crazy.com":           "Slipknot",
		"[musicsite.co.uk] Slipknot":          "Slipknot",
		"The Wall - downloaded from site.org": "The Wall - downloaded from",
		"Pink Floyd (http://foo.net/x)":       "Pink Floyd",
		"Will.i.am":                           "Will.i.am",
		"Mr. Brightside":                      "Mr. Brightside",
		"www.freemusic.ru":                    "",
		"Devil In I | SongsLover.com":         "Devil In I",
	} {
		if got := cleanTag(in); got != want {
			t.Errorf("cleanTag(%q) = %q, want %q", in, got, want)
		}
	}
}

// a song alone from its album is a single; one with album-mates is an album track
func TestSinglesAndAlbums(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	mk(t, dir, "A/01 - Sarcastrophe.mp3", "A/02 - AOV.mp3", "A/04 - Devil In I.mp3",
		"B/04 - Devil In I.mp3", "B/Creep.mp3")
	a := addAll(t, "music", filepath.Join(dir, "A"))
	b := addAll(t, "music", filepath.Join(dir, "B"))
	gray := "www.metalsite.com .5: The Gray Chapter"
	setTags(t, a["01 - Sarcastrophe.mp3"], tags.Tags{Artist: "Slipknot", Album: ".5: The Gray Chapter", Title: "Sarcastrophe", Track: 1})
	setTags(t, a["02 - AOV.mp3"], tags.Tags{Artist: "Slipknot [metalsite.com]", Album: gray, Title: "AOV", Track: 2})
	setTags(t, a["04 - Devil In I.mp3"], tags.Tags{Artist: "Slipknot", Album: "Devil In I - Single", Title: "Devil In I", Track: 1})
	setTags(t, b["04 - Devil In I.mp3"], tags.Tags{Artist: "Slipknot", Album: ".5: The Gray Chapter", Title: "Devil In I", Track: 4})
	setTags(t, b["Creep.mp3"], tags.Tags{Artist: "Radiohead", Album: "Pablo Honey", Title: "Creep", Track: 2})
	var all []int
	for _, m := range []map[string]int{a, b} {
		for _, id := range m {
			all = append(all, id)
		}
	}
	groups := makeGroups("music", all)
	var albumA, singlesB *Group
	for i, g := range groups {
		switch {
		case !g.Singles && g.dir == filepath.Join(dir, "A"):
			albumA = &groups[i]
		case g.Singles && g.dir == filepath.Join(dir, "B"):
			singlesB = &groups[i]
		}
	}
	if len(groups) != 2 || albumA == nil || singlesB == nil {
		t.Fatalf("groups: %+v", groups)
	}
	if albumA.Query != ".5: The Gray Chapter" || albumA.Artist != "Slipknot" || len(albumA.Items) != 3 || len(albumA.Maybe) != 1 {
		t.Errorf("album A: %+v", albumA)
	}
	if len(singlesB.Items) != 2 {
		t.Errorf("singles B: %+v", singlesB)
	}

	// iTunes: Devil In I is on the album and on a single; AOV is only on the album
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		res := []map[string]any{}
		song := func(id int, name, coll string, n int) map[string]any {
			return map[string]any{"wrapperType": "track", "kind": "song", "trackId": id, "trackName": name, "artistName": "Slipknot", "collectionName": coll,
				"collectionId": 500, "trackNumber": n, "discNumber": 1, "releaseDate": "2014-10-17T07:00:00Z", "primaryGenreName": "Metal", "trackCount": 14}
		}
		switch {
		case r.URL.Path == "/search" && q.Get("entity") == "song" && q.Get("term") == "Devil In I Slipknot":
			res = append(res, song(1, "Devil In I", ".5: The Gray Chapter", 4), song(2, "Devil In I", "Devil In I - Single", 1))
		case r.URL.Path == "/search" && q.Get("entity") == "song" && q.Get("term") == "Creep Radiohead":
			// not found as a song: the album from the tags is tried instead
		case r.URL.Path == "/search" && q.Get("entity") == "album" && q.Get("term") == "Pablo Honey Radiohead":
			res = append(res, map[string]any{"wrapperType": "collection", "collectionType": "Album", "collectionId": 600, "collectionName": "Pablo Honey", "artistName": "Radiohead", "trackCount": 12, "releaseDate": "1993-02-22T08:00:00Z"})
		case r.URL.Path == "/lookup" && q.Get("id") == "2":
			res = append(res, song(2, "Devil In I", "Devil In I - Single", 1))
		case r.URL.Path == "/lookup" && q.Get("id") == "1":
			res = append(res, song(1, "Devil In I", ".5: The Gray Chapter", 4))
		case r.URL.Path == "/lookup" && q.Get("id") == "600":
			res = append(res, map[string]any{"wrapperType": "collection", "collectionId": 600, "collectionName": "Pablo Honey", "artistName": "Radiohead", "trackCount": 2, "releaseDate": "1993-02-22T08:00:00Z", "primaryGenreName": "Alternative"},
				map[string]any{"wrapperType": "track", "kind": "song", "trackId": 61, "trackName": "You", "artistName": "Radiohead", "trackNumber": 1, "discNumber": 1},
				map[string]any{"wrapperType": "track", "kind": "song", "trackId": 62, "trackName": "Creep", "artistName": "Radiohead", "trackNumber": 2, "discNumber": 1})
		case r.URL.Path == "/lookup" && q.Get("id") == "500":
			res = append(res, map[string]any{"wrapperType": "collection", "collectionId": 500, "collectionName": ".5: The Gray Chapter", "artistName": "Slipknot", "trackCount": 3, "releaseDate": "2014-10-17T07:00:00Z", "primaryGenreName": "Metal"},
				song(11, "Sarcastrophe", ".5: The Gray Chapter", 1), song(12, "AOV", ".5: The Gray Chapter", 2), song(1, "Devil In I", ".5: The Gray Chapter", 4))
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()

	// folder A: the single's file is on the album that's here, so it joins it
	resA, err := matchMusic(context.Background(), "itunes", "500", albumA.Items)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range resA {
		it, _ := getItem(r.ID)
		if r.Status == "error" || r.Tags.Album != ".5: The Gray Chapter" {
			t.Errorf("A %s: %+v", it.Name, r)
		}
		if it.Name == "04 - Devil In I.mp3" && r.Tags.Track != 4 {
			t.Errorf("A devil in i track %d", r.Tags.Track)
		}
	}
	// folder B: alone from their albums, so singles: Devil In I as its single release;
	// Creep isn't found as a song, so its album from the tags is used
	resB := matchSongs(context.Background(), "itunes", singlesB.Items)
	for _, r := range resB {
		it, _ := getItem(r.ID)
		switch it.Name {
		case "04 - Devil In I.mp3":
			if r.Tags == nil || r.Tags.Album != "Devil In I" {
				t.Errorf("B devil in i: %+v %+v", r, r.Tags)
			}
		case "Creep.mp3":
			if r.Tags == nil || r.Tags.Album != "Pablo Honey" || r.Tags.Track != 2 {
				t.Errorf("B creep: %+v %+v", r, r.Tags)
			}
		}
	}
}

// "Artist - Song.mp3" whose Artist tag is only a web address: the file name's artist is used
func TestSongArtistFromName(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	mk(t, dir, "x/Slipknot - Devil In I.mp3")
	ids := addAll(t, "music", filepath.Join(dir, "x"))
	id := ids["Slipknot - Devil In I.mp3"]
	setTags(t, id, tags.Tags{Title: "Devil In I", Artist: "address.com"})
	it, _ := getItem(id)
	if qs := songQueries(it); qs[0].title != "Devil In I" || qs[0].artist != "Slipknot" {
		t.Fatalf("queries: %+v", qs)
	}
	var terms []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		song := func(id int, artist string) map[string]any {
			return map[string]any{"wrapperType": "track", "kind": "song", "trackId": id, "trackName": "Devil In I", "artistName": artist,
				"collectionName": "Devil In I - Single", "trackNumber": 1, "discNumber": 1, "releaseDate": "2014-08-01T07:00:00Z"}
		}
		res := []map[string]any{}
		switch {
		case r.URL.Path == "/search":
			terms = append(terms, q.Get("term"))
			// a title-only search finds a cover by someone else first
			res = append(res, song(7, "Tribute Band"), song(1, "Slipknot"))
		case r.URL.Path == "/lookup" && q.Get("id") == "1":
			res = append(res, song(1, "Slipknot"))
		case r.URL.Path == "/lookup" && q.Get("id") == "7":
			res = append(res, song(7, "Tribute Band"))
		}
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(res), "results": res})
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()
	res := matchSongs(context.Background(), "itunes", []int{id})
	if len(res) != 1 || res[0].Tags == nil || res[0].Tags.Artist != "Slipknot" {
		t.Errorf("result: %+v %+v (searched %q)", res, res[0].Tags, terms)
	}
}

// a web address in any tag puts the file name first
func TestSiteInAnyTag(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	mk(t, dir, "y/Slipknot - Devil In I.mp3", "y/Radiohead - Creep.mp3")
	ids := addAll(t, "music", filepath.Join(dir, "y"))
	// the album holds the address; title and artist tags are wrong
	setTags(t, ids["Slipknot - Devil In I.mp3"], tags.Tags{Title: "Track 04", Artist: "Unknown", Album: "Best Hits [freemp3.net]"})
	setTags(t, ids["Radiohead - Creep.mp3"], tags.Tags{Title: "Creep", Artist: "Radiohead", Album: "Pablo Honey"}) // clean: tags first
	it, _ := getItem(ids["Slipknot - Devil In I.mp3"])
	if qs := songQueries(it); qs[0].title != "Devil In I" || qs[0].artist != "Slipknot" || qs[0].from != "its file name" {
		t.Errorf("site in album tag: %+v", qs)
	}
	it, _ = getItem(ids["Radiohead - Creep.mp3"])
	if qs := songQueries(it); qs[0].from != "its tags" {
		t.Errorf("clean tags: %+v", qs)
	}
	for in, want := range map[string]bool{"Best Hits [freemp3.net]": true, "www.site.org": true, "Mr. Brightside": false, "Will.i.am": false} {
		if reTagSite.MatchString(in) != want {
			t.Errorf("site in %q: %v", in, !want)
		}
	}
}

// Stop: a cancelled look-up gives up at once, even with a slow source and many songs
func TestSongMatchStops(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	var names []string
	for i := 0; i < 20; i++ {
		names = append(names, fmt.Sprintf("s/Artist - Song %d.mp3", i))
	}
	mk(t, dir, names...)
	ids := addAll(t, "music", filepath.Join(dir, "s"))
	var all []int
	for _, id := range ids {
		all = append(all, id)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select { // a source that takes ages to answer
		case <-time.After(30 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	old := sources.ITunesBase
	sources.ITunesBase = srv.URL
	defer func() { sources.ITunesBase = old }()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	start := time.Now()
	res := matchSongs(ctx, "itunes", all)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v to stop", d)
	}
	if len(res) != 0 {
		t.Errorf("answers after stopping: %d", len(res))
	}
}

func TestSpacesInNames(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	cases := map[string][2]string{
		"Eric Prydz  - Call on Me.mp3":     {"Eric Prydz", "Call on Me"},
		"Eric  Prydz -  Call  on Me.mp3":   {"Eric Prydz", "Call on Me"},
		"Eric Prydz -Call on Me.mp3":       {"Eric Prydz", "Call on Me"},
		"Eric Prydz- Call on Me.mp3":       {"Eric Prydz", "Call on Me"},
		"Jay-Z - Empire State of Mind.mp3": {"Jay-Z", "Empire State of Mind"},
		"05   Jay-Z -  99 Problems.mp3":    {"Jay-Z", "99 Problems"},
	}
	var names []string
	for n := range cases {
		names = append(names, "sp/"+n)
	}
	mk(t, dir, names...)
	ids := addAll(t, "music", filepath.Join(dir, "sp"))
	for n, want := range cases {
		it, _ := getItem(ids[n])
		title, artist := songQuery(it)
		if artist != want[0] || title != want[1] {
			t.Errorf("%q: artist %q title %q", n, artist, title)
		}
	}
	if cleanTag("Eric   Prydz ") != "Eric Prydz" {
		t.Error("cleanTag spaces")
	}
}
