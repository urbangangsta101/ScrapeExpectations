package main

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"mediarenamer/naming"
	"mediarenamer/sources"
)

// A TV miniseries in one file ("Stephen-King's-The-Stand-1994-1080p.mp4"): named like a movie,
// so it lands on the Movies tab, where no film is found. Its title and year are then
// looked for among TV shows; a show from that year with one short season is taken as the
// file holding the whole series, and it moves to the TV Shows tab as S01E01-E02 and so on.

var (
	wholeMu  sync.Mutex
	wholeTV  = map[int]sources.Hit{} // files holding a whole miniseries, with its show
	rePossOf = regexp.MustCompile(`(?i)^[\pL.' ]+?['’]s\s+`)
)

func wholeShow(id int) (sources.Hit, bool) {
	wholeMu.Lock()
	defer wholeMu.Unlock()
	h, ok := wholeTV[id]
	return h, ok
}

// MiniFind: what the Movies tab is told when a file turns out to be a miniseries.
type MiniFind struct {
	Found    bool        `json:"found"`
	Source   string      `json:"source,omitempty"`
	Hit      sources.Hit `json:"hit,omitempty"`
	Episodes int         `json:"episodes,omitempty"`
}

// findMiniseries looks for the file's title and year among TV shows.
func findMiniseries(ctx context.Context, id int) MiniFind {
	it, err := getItem(id)
	if err != nil || naming.ParseTV(it.Path).OK {
		return MiniFind{}
	}
	p := naming.ParseMovieFile(it.Path)
	if p.Year == 0 || p.Title == "" {
		return MiniFind{} // without a year, a film and a series of the same name can't be told apart
	}
	queries := []string{p.Title}
	if q := rePossOf.ReplaceAllString(p.Title, ""); q != p.Title && q != "" {
		queries = append(queries, q) // "Stephen King's The Stand" is also listed as "The Stand"
	}
	s := currentSettings()
	for _, e := range s.SourceOrder["tv"] {
		if !e.On || tvSource(e.ID, s) == nil {
			continue
		}
		for _, q := range queries {
			if ctx.Err() != nil {
				return MiniFind{}
			}
			hits, _, err := search(ctx, "tv", e.ID, q, "", p.Year, 0)
			if err != nil {
				break // this source isn't answering (no key, offline): try the next
			}
			for _, h := range hits {
				if h.Year == 0 || (h.Year-p.Year > 1 || p.Year-h.Year > 1) {
					continue
				}
				if !sameShowTitle(h.Name, queries) {
					continue
				}
				sh, err := tvSource(e.ID, s).GetShow(ctx, h.ID)
				if err != nil {
					continue
				}
				seasons, n := map[int]bool{}, 0
				for _, ep := range sh.Episodes {
					if ep.Season > 0 {
						seasons[ep.Season] = true
						n++
					}
				}
				if len(seasons) != 1 || n == 0 || n > 12 {
					continue // a running series, not a miniseries
				}
				wholeMu.Lock()
				wholeTV[id] = h
				wholeMu.Unlock()
				return MiniFind{Found: true, Source: e.ID, Hit: h, Episodes: n}
			}
		}
	}
	return MiniFind{}
}

// sameShowTitle: the show's name is one of the titles asked for, punctuation, case,
// "The" and an author's "Stephen King's" aside.
func sameShowTitle(name string, queries []string) bool {
	n := strings.TrimPrefix(sources.Normalize(rePossOf.ReplaceAllString(name, "")), "the ")
	for _, q := range queries {
		qn := strings.TrimPrefix(sources.Normalize(rePossOf.ReplaceAllString(q, "")), "the ")
		if squash(n) == squash(qn) || closeTitle(n, qn) {
			return true
		}
	}
	return false
}

// isWholePath: the file at this path was found to hold a whole miniseries (it stays on
// the TV Shows tab).
func isWholePath(p string) bool {
	wholeMu.Lock()
	ids := make([]int, 0, len(wholeTV))
	for id := range wholeTV {
		ids = append(ids, id)
	}
	wholeMu.Unlock()
	for _, id := range ids {
		if it, err := getItem(id); err == nil && samePath(it.Path, p) {
			return true
		}
	}
	return false
}
