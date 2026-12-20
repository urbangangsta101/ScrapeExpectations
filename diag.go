package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"mediarenamer/sources"
)

// TestResult is one line of the "Test connections" report in Settings.
type TestResult struct {
	Source string `json:"source"`
	Status string `json:"status"` // ok | fail | skip
	Detail string `json:"detail"`
}

// testSources makes one small real look-up against each source, using the keys in s
// (which may not be saved yet), so the user can see exactly which ones work.
func testSources(ctx context.Context, s Settings) []TestResult {
	type check struct {
		name   string
		needs  string // the key this source needs, or "" for none
		key    string
		run    func(ctx context.Context) (int, error)
		reason string // set to skip the check
	}
	tmdbKey := orBundled(s.TMDbKey, bundled.TMDb)
	tvdbKey := orBundled(s.TVDBKey, bundled.TVDB)
	omdbKey := orBundled(s.OMDbKey, bundled.OMDb)
	count := func(h []sources.Hit, err error) (int, error) { return len(h), err }
	checks := []check{
		{name: "TVMaze", run: func(ctx context.Context) (int, error) { return count(sources.TVMaze{}.SearchShows(ctx, "Friends", 0)) }},
		{name: "Apple iTunes (movies)", run: func(ctx context.Context) (int, error) { return count(sources.ITunes{}.SearchMovies(ctx, "Heat", 1995)) }},
		{name: "Deezer", run: func(ctx context.Context) (int, error) {
			return count(sources.Deezer{}.SearchAlbums(ctx, "OK Computer", "Radiohead", 0))
		}},
		{name: "AniList", run: func(ctx context.Context) (int, error) {
			return count(sources.AniList{}.SearchShows(ctx, "Cowboy Bebop", 1998))
		}},
		{name: "Kitsu", run: func(ctx context.Context) (int, error) {
			return count(sources.Kitsu{}.SearchShows(ctx, "Cowboy Bebop", 1998))
		}},
		{name: "MusicBrainz", run: func(ctx context.Context) (int, error) {
			return count(sources.MusicBrainz{Contact: s.MBContact}.SearchAlbums(ctx, "OK Computer", "Radiohead", 0))
		}},
		{name: "TheMovieDB", needs: "TheMovieDB key", key: tmdbKey, run: func(ctx context.Context) (int, error) {
			return count((&sources.TMDb{Key: tmdbKey, Language: s.Language}).SearchMovies(ctx, "Heat", 1995))
		}},
		{name: "TheTVDB", needs: "TheTVDB key", key: tvdbKey, run: func(ctx context.Context) (int, error) {
			return count((&sources.TVDB{Key: tvdbKey, Pin: orBundled(s.TVDBPin, bundled.TVDBPin)}).SearchShows(ctx, "Friends", 0))
		}},
		{name: "IMDb (OMDb)", needs: "OMDb key", key: omdbKey, run: func(ctx context.Context) (int, error) {
			return count(sources.OMDb{Key: omdbKey}.SearchMovies(ctx, "Heat", 1995))
		}},
		{name: "Apple iTunes (TV)", run: func(ctx context.Context) (int, error) { return count(sources.ITunes{}.SearchShows(ctx, "Friends", 0)) }},
		{name: "OpenSubtitles", needs: "OpenSubtitles key", key: s.OSKey, run: func(ctx context.Context) (int, error) {
			res, err := openSubs(s).Search(ctx, sources.SubQuery{Query: "the matrix", Year: 1999})
			return len(res), err
		}},
	}
	out := make([]TestResult, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		out[i] = TestResult{Source: c.name}
		switch {
		case c.reason != "":
			out[i].Status, out[i].Detail = "skip", c.reason
			continue
		case c.needs != "" && strings.TrimSpace(c.key) == "":
			out[i].Status, out[i].Detail = "skip", "No "+c.needs+" entered"
			continue
		}
		wg.Add(1)
		go func(i int, c check) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			n, err := c.run(cctx)
			if err != nil {
				out[i].Status, out[i].Detail = "fail", err.Error()
				return
			}
			out[i].Status, out[i].Detail = "ok", fmt.Sprintf("Connected, %d result(s) for a test search", n)
		}(i, c)
	}
	wg.Wait()
	for _, r := range out {
		if r.Status == "fail" {
			log.Printf("connection test: %s failed: %s", r.Source, r.Detail)
		}
	}
	return out
}
