package main

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"mediarenamer/sources"
)

// Single songs (a song alone from its album in its folder, or with no album tag) are looked
// up by artist and title first: from the tags, then from an "Artist - Title" file name.
// Only if that finds nothing is the album in the tags searched for the song.

type songAsk struct{ title, artist, from string }

// songQueries: what to search for, best clue first. Web addresses in tags are left out.
func songQueries(it *Item) []songAsk {
	var out []songAsk
	add := func(a songAsk) {
		if a.title == "" {
			return
		}
		for _, o := range out {
			if strings.EqualFold(o.title, a.title) && strings.EqualFold(o.artist, a.artist) {
				return
			}
		}
		out = append(out, a)
	}
	// the file name's clue: "Artist - Song", or just the song
	stem := strings.TrimSpace(reLeadStrip.ReplaceAllString(strings.TrimSuffix(it.Name, filepath.Ext(it.Name)), ""))
	// spaces typed twice by mistake ("Artist  - Song") don't count
	stem = strings.Join(strings.Fields(cleanTag(strings.NewReplacer("_", " ").Replace(stem))), " ")
	fileArtist, fileTitle := "", strings.ReplaceAll(stem, ".", " ")
	if a, b, ok := cutArtistSong(stem); ok {
		fileArtist, fileTitle = a, b
	}
	tagArtist, tagTitle := "", ""
	if it.Tags != nil {
		tagArtist = cleanTag(it.Tags.Artist)
		if tagArtist == "" {
			tagArtist = cleanTag(it.Tags.AlbumArtist)
		}
		tagTitle = cleanTag(it.Tags.Title)
	}
	// an artist tag that was only a web address (or missing) is filled from the file name
	artist := tagArtist
	if artist == "" {
		artist = fileArtist
	}
	if tagsHaveSite(it) && fileTitle != "" {
		// a web address in any tag: the tags were stamped by a download site, so the file
		// name is the better clue and goes first (the tags' artist fills a gap in it)
		fa := fileArtist
		if fa == "" {
			fa = tagArtist
		}
		add(songAsk{fileTitle, fa, "its file name"})
		add(songAsk{tagTitle, artist, "its tags"})
	} else {
		add(songAsk{tagTitle, artist, "its tags"})
		add(songAsk{fileTitle, fileArtist, "its file name"})
		if fileArtist == "" {
			add(songAsk{fileTitle, tagArtist, "its file name"})
		}
	}
	// a search with an artist always goes before one with only a title, which could match
	// anyone's song of that name
	sort.SliceStable(out, func(i, j int) bool { return out[i].artist != "" && out[j].artist == "" })
	return out
}

// songQuery: the first (best) title and artist to search for.
func songQuery(it *Item) (string, string) {
	if qs := songQueries(it); len(qs) > 0 {
		return qs[0].title, qs[0].artist
	}
	return "", ""
}

// matchSongs finds each file as a single song on one source.
func matchSongs(ctx context.Context, source string, ids []int) []Result {
	src := musicSource(source, currentSettings())
	out := []Result{}
	for _, id := range ids {
		if ctx.Err() != nil { // stopped: no answer for the rest
			break
		}
		it, err := getItem(id)
		if err != nil {
			continue
		}
		r := matchSong(ctx, source, src, it)
		if ctx.Err() != nil {
			break
		}
		out = append(out, r)
	}
	return out
}

func matchSong(ctx context.Context, source string, src sources.MusicSource, it *Item) Result {
	r := Result{ID: it.ID, Status: "error", Message: "Not found as a single song either"}
	qs := songQueries(it)
	if len(qs) == 0 {
		r.Message = "No title in the name or tags to search for"
		return r
	}
	for _, q := range qs {
		// the song in the file's version is taken at once; the plain song (or a version the
		// file doesn't name) only once every search has been tried without finding better
		var hits []sources.Hit
		pick, score := -1, -1
		for _, s := range songSearches(q) {
			if ctx.Err() != nil {
				return r
			}
			h, err := src.SearchRecordings(ctx, s.title, s.artist)
			if err != nil {
				r.Message = err.Error()
				continue
			}
			if i, sc := pickSongScore(h, q.title, q.artist); i >= 0 && sc > score {
				hits, pick, score = h, i, sc
				if sc >= 3 {
					break
				}
			}
		}
		if pick < 0 {
			continue
		}
		fallback := ""
		if _, ver := songParts(q.title); score == 0 && ver != "" {
			fallback = "its version (" + ver + ") isn't listed, so it's named as the song itself"
		}
		rec, err := src.GetRecording(ctx, hits[pick].ID)
		if err != nil {
			r.Message = err.Error()
			continue
		}
		res := applyRecordingAs(rec, it.ID, true)
		markSingle(it.ID, true)
		if singlesHere(it.ID) && res.Tags != nil { // the name it will have in the Singles folder
			if n := singleName(*res.Tags); n != "" {
				res.NewName = n
			}
		}
		note := "Found as a single song from " + q.from
		if fallback != "" {
			note += "; " + fallback
		}
		if res.Message != "" {
			note += "; " + res.Message
		}
		res.Status, res.Message = "warn", note
		return res
	}
	// last: the album named in the tags, if the song is on it
	if it.Tags != nil {
		if album := cleanTag(it.Tags.Album); album != "" {
			artist := qs[0].artist // the tags' artist, or the file name's when the tag was only a web address
			if hits, best, err := search(ctx, "music", source, album, artist, 0, 0); err == nil && best >= 0 {
				if res, err := matchMusic(ctx, source, hits[best].ID, []int{it.ID}); err == nil && len(res) == 1 && res[0].Status != "error" {
					markSingle(it.ID, true) // alone from its album here, so still kept with the singles
					res[0].SetNote, res[0].SetWarn = "", false
					res[0].Status, res[0].Message = "warn", "Found on its album "+hits[best].Name+" (from its tags), not as a single song"
					return res[0]
				}
			}
		}
	}
	return r
}

// tagsHaveSite: whether any of the file's tags holds a web address.
func tagsHaveSite(it *Item) bool {
	if it.Tags == nil {
		return false
	}
	t := it.Tags
	for _, f := range []string{t.Title, t.Artist, t.Album, t.AlbumArtist, t.Genre} {
		if f != "" && reTagSite.MatchString(f) {
			return true
		}
	}
	return false
}

var (
	singleMu  sync.Mutex
	singleIDs = map[int]bool{} // music files last matched as single songs
)

func markSingle(id int, on bool) {
	singleMu.Lock()
	defer singleMu.Unlock()
	if on {
		singleIDs[id] = true
	} else {
		delete(singleIDs, id)
	}
}

func isSingle(id int) bool {
	singleMu.Lock()
	defer singleMu.Unlock()
	return singleIDs[id]
}

// cutArtistSong splits "Artist - Song", also written "Artist -Song" or "Artist- Song"
// (but not a hyphenated name like "Jay-Z" or "Song-Title").
func cutArtistSong(stem string) (string, string, bool) {
	for _, sep := range []string{" - ", " -", "- ", " – ", " — "} {
		if a, b, ok := strings.Cut(stem, sep); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(b) != "" {
			return strings.TrimSpace(a), strings.TrimSpace(b), true
		}
	}
	return "", "", false
}
