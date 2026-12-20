package main

import (
	"context"

	"mediarenamer/sources"
	"mediarenamer/tags"
)

// fixSearch runs the search behind "Fix match" for a single file. For music it searches
// at the track (recording) level so a song matched to the wrong artist can be corrected.
func fixSearch(ctx context.Context, mode, source, scope, query, artist string, year int) ([]sources.Hit, error) {
	if mode == "music" && scope == "recording" {
		hits, err := musicSource(source, currentSettings()).SearchRecordings(ctx, query, artist)
		if hits == nil {
			hits = []sources.Hit{}
		}
		return hits, err
	}
	hits, _, err := search(ctx, mode, source, query, artist, year, 0)
	return hits, err
}

// fixApply applies a chosen match to one file and returns the new result for that file.
func fixApply(ctx context.Context, mode, source string, hit sources.Hit, id int) (Result, error) {
	switch mode {
	case "tv":
		res, err := matchTV(ctx, source, hit, []int{id})
		if err != nil {
			return Result{}, err
		}
		return first(res, id), nil
	case "movie":
		return first(matchMovie(ctx, source, hit, []int{id}), id), nil
	default:
		return fixMusic(ctx, source, hit.ID, id)
	}
}

func first(res []Result, id int) Result {
	for _, r := range res {
		return r
	}
	return Result{ID: id, Status: "error", Message: "No result"}
}

// fixMusic sets one track's tags from a chosen recording, keeping the track number
// that was already read from the file or its name.
func fixMusic(ctx context.Context, source, recID string, id int) (Result, error) {
	rec, err := musicSource(source, currentSettings()).GetRecording(ctx, recID)
	if err != nil {
		return Result{}, err
	}
	return applyRecording(rec, id), nil
}

// applyRecording builds the new tags and name for one file from a chosen recording.
func applyRecording(rec *sources.Recording, id int) Result {
	markSingle(id, true) // a song picked on its own in Fix match
	return applyRecordingAs(rec, id, false)
}

// applyRecordingAs: with asSingle, the song is named as its single release when it has one
// (it's alone in its folder, not with the rest of an album).
func applyRecordingAs(rec *sources.Recording, id int, asSingle bool) Result {
	it, err := getItem(id)
	if err != nil {
		return Result{ID: id, Status: "error", Message: err.Error()}
	}
	var cur tags.Tags
	if it.Tags != nil {
		cur = *it.Tags
	}
	t := tags.Tags{Title: rec.Title, Artist: rec.Artist, AlbumArtist: rec.Artist, Genre: rec.Genre, Track: cur.Track, Disc: cur.Disc, Year: cur.Year}
	if t.Track == 0 && rec.Track > 0 { // only when the file has no track number of its own
		t.Track, t.Disc = rec.Track, rec.Disc
	}
	// pick the album: keep the current one if the recording is on it, else the best-ranked
	if len(rec.Releases) > 0 {
		chosen := rec.Releases[0]
		single := -1
		if asSingle {
			for i, rel := range rec.Releases {
				if rel.Type == "Single" {
					single = i
					break
				}
			}
		}
		if single >= 0 {
			chosen = rec.Releases[single]
		} else if cur.Album != "" {
			for _, rel := range rec.Releases {
				if sources.Normalize(rel.Title) == sources.Normalize(cleanTag(cur.Album)) {
					chosen = rel
					break
				}
			}
		}
		t.Album = chosen.Title
		if chosen.Year > 0 {
			t.Year = chosen.Year
		}
	} else {
		t.Album = cleanTag(cur.Album)
	}
	discs := 1
	if cur.Disc > 1 {
		discs = cur.Disc
	}
	r := Result{ID: id, Status: "ok", Tags: &t, Discs: discs, NewName: musicName(t, discs)}
	if !it.CanTag {
		r.Status, r.Message = "warn", "Will be renamed; tags can't be written for "+it.Ext+" files"
	} else if t.Genre == "" {
		r.Status, r.Message = "warn", "No genre found for this track"
	}
	return r
}

// groupForFile returns the search seed (query, artist, year) for one file, reusing the
// same parsing the grouped look-up uses.
func groupForFile(mode string, id int) Group {
	gs := makeGroups(mode, []int{id})
	if len(gs) == 1 {
		return gs[0]
	}
	return Group{Items: []int{id}}
}
