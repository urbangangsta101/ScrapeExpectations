package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"mediarenamer/tags"
)

// Movie extras: featurettes, deleted scenes, interviews, trailers... found beside a movie.
// They aren't looked up as films; when the movie is renamed they move into an "Other"
// folder inside its folder: Plex's folder for extras of any kind (it ignores one called
// "Extras"), which Jellyfin and Emby read too.

// extrasFolder is where a movie's extras go.
const extrasFolder = "Other"

var reExtraName = regexp.MustCompile(`(?i)(?:^|[\s._\-\[(])(?:featurettes?|behind[\s._-]?the[\s._-]?scenes|behindthescenes|bts|deleted[\s._-]?scenes?|alternate[\s._-]?(?:ending|scenes?)|extended[\s._-]?scenes?|making[\s._-]?of|interviews?|trailers?|teasers?|tv[\s._-]?spots?|bonus|extras?|gag[\s._-]?reel|bloopers?|outtakes?|promos?|vfx|b[\s._-]?roll|featurette|commentary|storyboards?|screen[\s._-]?tests?|music[\s._-]?video)(?:$|[\s._\-\])\d])|-(?:short|other|deleted|scene|clip)$`)

// looksLikeExtra is the name test: "The.Howling.Featurette.mkv", "Deleted Scenes.mp4",
// Plex-style "Anything-behindthescenes.mkv".
func looksLikeExtra(name string) bool {
	return reExtraName.MatchString(strings.TrimSuffix(name, filepath.Ext(name)))
}

// fileDurationFn is replaceable in tests.
var videoDuration = func(p string) float64 { return tags.Duration(p) }

// extraOf decides whether a video beside the main movie is one of its extras: named like
// one, or under 40% of the movie's length (two cuts of a film, or the halves of a two-part
// film, are both long and so stay movies).
func extraOf(path, mainPath string) bool {
	if samePath(path, mainPath) {
		return false
	}
	if looksLikeExtra(filepath.Base(path)) {
		return true
	}
	d, m := videoDuration(path), videoDuration(mainPath)
	return d > 0 && m > 0 && d < 0.4*m
}

// mainVideo picks a folder's main movie: the largest video in it.
func mainVideo(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, size := "", int64(-1)
	for _, e := range entries {
		low := strings.ToLower(e.Name())
		if e.IsDir() || strings.HasPrefix(low, ".") || !videoExt[filepath.Ext(low)] {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Size() > size {
			best, size = filepath.Join(dir, e.Name()), fi.Size()
		}
	}
	return best
}

// dropExtras takes a movie folder's extras out of a list of found files (and everything in
// Plex-style extras folders such as "Featurettes"), returning what's left and how many went.
func dropExtras(found []string, roots []string) ([]string, int) {
	inRoot := func(dir string) bool {
		for _, r := range roots {
			if samePath(r, dir) {
				return true
			}
		}
		return false
	}
	byDir := map[string]int{}
	for _, p := range found {
		byDir[filepath.Dir(p)]++
	}
	mains := map[string]string{}
	kept, n := []string{}, 0
	for _, p := range found {
		dir := filepath.Dir(p)
		if extrasDirs[strings.ToLower(filepath.Base(dir))] && !strings.EqualFold(filepath.Base(dir), "subs") && !inRoot(dir) {
			n++ // already in a Featurettes/Extras/... folder
			continue
		}
		if byDir[dir] > 1 {
			m, ok := mains[dir]
			if !ok {
				m = mainVideo(dir)
				mains[dir] = m
			}
			if m != "" && extraOf(p, m) {
				n++
				continue
			}
		}
		kept = append(kept, p)
	}
	return kept, n
}

// ExtraPlan is one extra going into its movie's Extras folder.
type ExtraPlan = SubPlan

// planMovieExtras finds the extras beside each movie being renamed.
func planMovieExtras(reqs []RenameReq) []ExtraPlan {
	plan := []ExtraPlan{}
	listed := map[string]bool{}
	for _, rq := range reqs {
		if it, err := getItem(rq.ID); err == nil {
			listed[strings.ToLower(it.Path)] = true
		}
	}
	done := map[string]bool{}
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil || done[strings.ToLower(it.Dir)] || isRoot(it.Dir) {
			continue
		}
		if m := mainVideo(it.Dir); m == "" || !samePath(m, it.Path) {
			continue // only the folder's main movie takes the extras
		}
		done[strings.ToLower(it.Dir)] = true
		entries, _ := os.ReadDir(it.Dir)
		for _, e := range entries {
			p := filepath.Join(it.Dir, e.Name())
			low := strings.ToLower(e.Name())
			if e.IsDir() || strings.HasPrefix(low, ".") || !videoExt[filepath.Ext(low)] || listed[strings.ToLower(p)] || !extraOf(p, it.Path) {
				continue
			}
			to := filepath.Join(it.Dir, extrasFolder, e.Name())
			ep := ExtraPlan{MovieID: it.ID, From: p, To: to}
			if exists(to) {
				ep.Note = "Not moved: " + e.Name() + " is already in " + extrasFolder
			}
			plan = append(plan, ep)
		}
		// an "Extras" folder from an earlier version: Plex ignores it, so its files move to Other
		for _, e := range entries {
			if !e.IsDir() || !strings.EqualFold(e.Name(), "Extras") {
				continue
			}
			old := filepath.Join(it.Dir, e.Name())
			files, _ := os.ReadDir(old)
			for _, f := range files {
				if f.IsDir() {
					continue
				}
				to := filepath.Join(it.Dir, extrasFolder, f.Name())
				ep := ExtraPlan{MovieID: it.ID, From: filepath.Join(old, f.Name()), To: to}
				if exists(to) {
					ep.Note = "Not moved: " + f.Name() + " is already in " + extrasFolder
				}
				plan = append(plan, ep)
			}
		}
	}
	return plan
}

// doExtraMoves moves extras into Other folders, making them as needed (Undo removes them
// again if they end up empty). An old "Extras" folder left empty is removed (Undo puts it back).
func doExtraMoves(plan []ExtraPlan) ([]Move, map[int]int) {
	var moves []Move
	count := map[int]int{}
	made := map[string]bool{}
	for _, p := range plan {
		if p.Note != "" {
			continue
		}
		if _, err := os.Stat(p.From); err != nil {
			continue
		}
		d := filepath.Dir(p.To)
		if !made[d] && !exists(d) {
			if os.Mkdir(d, 0o755) != nil {
				continue
			}
			made[d] = true
			moves = append(moves, Move{To: d, Kind: "mkdir"})
		}
		if os.Rename(p.From, p.To) == nil {
			moves = append(moves, Move{From: p.From, To: p.To})
			count[p.MovieID]++
			if from := filepath.Dir(p.From); strings.EqualFold(filepath.Base(from), "Extras") {
				if left, err := os.ReadDir(from); err == nil && len(left) == 0 && os.Remove(from) == nil {
					moves = append(moves, Move{To: from, Kind: "rmdir"})
				}
			}
		}
	}
	return moves, count
}

func extrasNote(n int) string {
	return fmt.Sprintf("%d extra%s moved into %s", n, map[bool]string{true: "", false: "s"}[n == 1], extrasFolder)
}
