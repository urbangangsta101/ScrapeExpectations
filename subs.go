package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"mediarenamer/naming"
)

var subtitleExt = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".sub": true, ".idx": true, ".vtt": true, ".sup": true, ".smi": true}

var reYearSuffix = regexp.MustCompile(`\s*\(\d{4}\)\s*$`)

// SubPlan is one subtitle rename, tied to the movie it belongs to.
type SubPlan struct {
	MovieID int    `json:"movieId"`
	From    string `json:"from"`
	To      string `json:"to"`
	Note    string `json:"note,omitempty"`
}

// onlyVideo reports whether the folder holds exactly one video (samples and trailers
// aside) and that it is the given file.
func onlyVideo(dir, name string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	n, found := 0, false
	main := filepath.Join(dir, name)
	for _, e := range entries {
		low := strings.ToLower(e.Name())
		if e.IsDir() || strings.HasPrefix(low, ".") || !videoExt[filepath.Ext(low)] || strings.Contains(low, "sample") || strings.Contains(low, "trailer") {
			continue
		}
		if e.Name() != name && extraOf(filepath.Join(dir, e.Name()), main) {
			continue // its extras go into Extras
		}
		n++
		if e.Name() == name {
			found = true
		}
	}
	return n == 1 && found
}

// movieNamePrefixes lists the ways a movie's name may begin a subtitle file's name.
func movieNamePrefixes(oldStem, oldPath, newName string) [][]string {
	title := reYearSuffix.ReplaceAllString(naming.StripEdition(rePartSuffix.ReplaceAllString(newName, "")), "")
	parsed := naming.ParseMovieFile(oldPath).Title
	var out [][]string
	addTitle := func(t string) {
		if t == "" {
			return
		}
		out = append(out, naming.Tokens(t))
		// "Evil Dead, The" <-> "The Evil Dead", and without "The" at all
		if i := strings.LastIndex(t, ", The"); i > 0 {
			out = append(out, naming.Tokens("The "+t[:i]+t[i+5:]), naming.Tokens(t[:i]+t[i+5:]))
		}
		if strings.HasPrefix(strings.ToLower(t), "the ") {
			out = append(out, naming.Tokens(t[4:]))
		}
	}
	out = append(out, naming.Tokens(oldStem))
	addTitle(title)
	addTitle(parsed)
	return out
}

// subDirs are folders inside a movie's folder that often hold its subtitles.
var subDirs = map[string]bool{"subs": true, "sub": true, "subtitles": true, "subtitle": true, "srt": true}

// subFile is a subtitle found near a movie.
type subFile struct {
	path, name string
	inSubDir   bool
}

// subtitlesIn lists subtitles in a folder and in its Subs/Subtitles folders.
func subtitlesIn(dir string) []subFile {
	var out []subFile
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() {
			if subDirs[strings.ToLower(e.Name())] {
				inner, _ := os.ReadDir(filepath.Join(dir, e.Name()))
				for _, f := range inner {
					if !f.IsDir() && subtitleExt[strings.ToLower(filepath.Ext(f.Name()))] {
						out = append(out, subFile{filepath.Join(dir, e.Name(), f.Name()), f.Name(), true})
					}
				}
			}
			continue
		}
		if subtitleExt[strings.ToLower(filepath.Ext(e.Name()))] {
			out = append(out, subFile{filepath.Join(dir, e.Name()), e.Name(), false})
		}
	}
	return out
}

// planMovieSubs works out how to rename subtitle files so they match their movie's new
// name: "evil.dead.english.srt" -> "Evil Dead, The (1981).en.srt". In a folder holding one
// movie, every subtitle there (and in its Subs folder) is that movie's. In a folder holding
// several, each subtitle goes to the movie whose title its name begins with, however it's
// written ("Apollo13_EnglishSubs.srt" is Apollo 13's). It runs before anything is renamed.
func planMovieSubs(reqs []RenameReq) []SubPlan {
	type movie struct {
		rq       RenameReq
		it       *Item
		prefixes [][]string // the old file name and the title, all the ways it can be written
		titles   [][]string // the title alone
	}
	byDir := map[string][]*movie{}
	var dirs []string
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil || strings.TrimSpace(rq.NewName) == "" {
			continue
		}
		newStem := safeName(rq.NewName)
		m := &movie{rq: rq, it: it, prefixes: movieNamePrefixes(strings.TrimSuffix(it.Name, it.Ext), it.Path, newStem)}
		m.titles = m.prefixes[1:] // [0] is the old file name
		if _, ok := byDir[it.Dir]; !ok {
			dirs = append(dirs, it.Dir)
		}
		byDir[it.Dir] = append(byDir[it.Dir], m)
	}
	plan := []SubPlan{}
	taken := map[string]bool{}
	for _, dir := range dirs {
		movies := byDir[dir]
		single := len(movies) == 1 && onlyVideo(dir, movies[0].it.Name)
		type claim struct {
			sub    subFile
			suffix string
			match  int
		}
		claims := map[*movie][]claim{}
		// the other videos in this folder (ones not being renamed), by title
		var others [][]string
		if !single {
			listed := map[string]bool{}
			for _, m := range movies {
				listed[strings.ToLower(m.it.Name)] = true
			}
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				low := strings.ToLower(e.Name())
				if !e.IsDir() && videoExt[filepath.Ext(low)] && !listed[low] {
					if t := naming.ParseMovieFile(filepath.Join(dir, e.Name())).Title; t != "" {
						others = append(others, naming.Tokens(t))
					}
				}
			}
		}
		for _, sf := range subtitlesIn(dir) {
			stem := strings.TrimSuffix(sf.name, filepath.Ext(sf.name))
			if single {
				suf, n := naming.SubtitleSuffixLen(stem, movies[0].prefixes)
				claims[movies[0]] = append(claims[movies[0]], claim{sf, suf, n})
				continue
			}
			// several movies here: the subtitle must begin with one of their titles
			var best *movie
			bestN, tie := 0, false
			for _, m := range movies {
				n := naming.TitleMatch(stem, m.titles)
				if o := naming.TitleMatch(stem, m.prefixes[:1]); o > n {
					n = o
				}
				switch {
				case n > bestN:
					best, bestN, tie = m, n, false
				case n == bestN && n > 0:
					tie = true
				}
			}
			if best == nil || naming.TitleMatch(stem, others) > bestN {
				continue // not clearly any of these movies' (or another film's here): left alone
			}
			if tie {
				plan = append(plan, SubPlan{MovieID: best.rq.ID, From: sf.path, To: sf.path, Note: "Not renamed: " + sf.name + " could belong to more than one movie here"})
				continue
			}
			suf, n := naming.SubtitleSuffixLen(stem, best.prefixes)
			claims[best] = append(claims[best], claim{sf, suf, n})
		}
		for _, m := range movies {
			cl := claims[m]
			// files clearly named after this movie get first claim on a name
			sort.SliceStable(cl, func(i, j int) bool { return cl[i].match > cl[j].match })
			newStem := safeName(m.rq.NewName)
			for _, c := range cl {
				ext := filepath.Ext(c.sub.name)
				to := newStem
				if c.suffix != "" {
					to += "." + c.suffix
				}
				to += strings.ToLower(ext)
				p := SubPlan{MovieID: m.rq.ID, From: c.sub.path, To: filepath.Join(dir, to)}
				if p.From == p.To {
					continue // already right
				}
				key := strings.ToLower(p.To)
				if _, err := os.Stat(p.To); taken[key] || (err == nil && !samePath(p.From, p.To)) {
					p.Note = "Not renamed: another subtitle would get the same name (" + to + ")"
				} else {
					taken[key] = true
				}
				plan = append(plan, p)
			}
		}
	}
	return plan
}

// doSubMoves renames the planned subtitles; it returns the moves done and, per movie,
// how many of its subtitles were renamed.
func doSubMoves(plan []SubPlan) ([]Move, map[int]int) {
	var moves []Move
	count := map[int]int{}
	for _, p := range plan {
		if p.Note != "" {
			continue
		}
		if _, err := os.Stat(p.From); err != nil {
			continue
		}
		if os.Rename(p.From, p.To) == nil {
			moves = append(moves, Move{From: p.From, To: p.To})
			count[p.MovieID]++
		}
	}
	return moves, count
}
