package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mediarenamer/sources"
	"mediarenamer/tags"
)

// Possible duplicates: two or more files that are the same thing. For music, the same
// song by the same artist (featured artists, punctuation and "Original Mix" aside; a
// remix or live take is a different song), whatever each file ends up named. For movies
// and TV, files whose new names come out the same: the same film and year (and edition),
// or the same show, season and episodes. The largest file is kept as the main copy; the
// others can be moved into a "Duplicates" folder in the folder that was scanned, so they
// never clash in the library.

type dupIn struct {
	ID      int        `json:"id"`
	Tags    *tags.Tags `json:"tags"`
	NewName string     `json:"newName"` // movies and TV: the name it will get
}

type DupMark struct {
	ID   int    `json:"id"`
	Role string `json:"role"` // "keep": the copy kept; "dupe": another copy of it
	Of   string `json:"of"`   // the other file(s) it duplicates
}

func songKey(t *tags.Tags) string {
	if t == nil || strings.TrimSpace(t.Title) == "" {
		return ""
	}
	a := t.Artist
	if plainArtist(a) == "" {
		a = t.AlbumArtist
	}
	if plainArtist(a) == "" {
		return ""
	}
	base, ver := songParts(t.Title)
	return plainArtist(a) + "|" + squash(base) + "|" + squash(ver)
}

// nameKey: a movie's or episode's new name, with case, spacing and punctuation aside.
func nameKey(name string) string {
	return squash(sources.Normalize(name))
}

// findDupes marks the files that appear more than once.
func findDupes(mode string, items []dupIn) []DupMark {
	groups := map[string][]int{}
	var order []string
	for _, in := range items {
		k := ""
		if mode == "music" {
			k = songKey(in.Tags)
			if k == "" {
				if it, err := getItem(in.ID); err == nil && it.Tags != nil {
					k = songKey(it.Tags) // not looked up yet: the file's own tags
				}
			}
		} else if strings.TrimSpace(in.NewName) != "" {
			k = nameKey(in.NewName)
		}
		if k == "" {
			continue
		}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], in.ID)
	}
	out := []DupMark{}
	for _, k := range order {
		ids := groups[k]
		if len(ids) < 2 {
			continue
		}
		size := func(id int) int64 {
			if it, err := getItem(id); err == nil {
				if fi, err := os.Stat(it.Path); err == nil {
					return fi.Size()
				}
			}
			return 0
		}
		sort.SliceStable(ids, func(i, j int) bool { return size(ids[i]) > size(ids[j]) }) // the largest is kept
		name := func(id int) string {
			if it, err := getItem(id); err == nil {
				return it.Name
			}
			return ""
		}
		var others []string
		for _, id := range ids[1:] {
			others = append(others, name(id))
		}
		out = append(out, DupMark{ID: ids[0], Role: "keep", Of: strings.Join(others, ", ")})
		for _, id := range ids[1:] {
			out = append(out, DupMark{ID: id, Role: "dupe", Of: name(ids[0])})
		}
	}
	return out
}

// moveDupes moves files into a "Duplicates" folder in the scanned folder that holds them
// (or beside them, if none does), keeping their names; Undo puts them back.
func moveDupes(ids []int, roots []string) (moved []int, notes map[int]string) {
	notes = map[int]string{}
	var moves []Move
	made := map[string]bool{}
	for _, id := range ids {
		it, err := getItem(id)
		if err != nil {
			continue
		}
		root := it.Dir
		for _, r := range roots {
			r = filepath.Clean(r)
			if within(it.Path, r) && len(r) <= len(root) {
				root = r
			}
		}
		dir := filepath.Join(root, "Duplicates")
		if !made[strings.ToLower(dir)] && !exists(dir) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				notes[id] = "Not moved: " + friendlyErr(err)
				continue
			}
			moves = append(moves, Move{To: dir, Kind: "mkdir"})
		}
		made[strings.ToLower(dir)] = true
		stem, ext := strings.TrimSuffix(it.Name, filepath.Ext(it.Name)), filepath.Ext(it.Name)
		dst := filepath.Join(dir, it.Name)
		for n := 2; exists(dst); n++ {
			dst = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, n, ext))
		}
		if err := moveFile(context.Background(), nil, it.Path, dst, false); err != nil {
			notes[id] = "Not moved: " + friendlyErr(err)
			continue
		}
		moves = append(moves, Move{From: it.Path, To: dst})
		moved = append(moved, id)
		// a video's own subtitles ("Film.srt", "Film.en.srt") go with it
		newStem := strings.TrimSuffix(filepath.Base(dst), ext)
		if entries, err := os.ReadDir(it.Dir); err == nil {
			for _, e := range entries {
				n := e.Name()
				if e.IsDir() || !subtitleExt[strings.ToLower(filepath.Ext(n))] || !strings.HasPrefix(n, stem+".") {
					continue
				}
				from := filepath.Join(it.Dir, n)
				to := filepath.Join(dir, newStem+strings.TrimPrefix(n, stem))
				if !exists(to) && os.Rename(from, to) == nil {
					moves = append(moves, Move{From: from, To: to})
				}
			}
		}
	}
	addToBatch(0, moves)
	removeItems(moved)
	return moved, notes
}
