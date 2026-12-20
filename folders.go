package main

import (
	"fmt"
	"mediarenamer/tags"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"mediarenamer/naming"
	"mediarenamer/sources"
)

// FolderMove is one planned folder rename. A move with a Note is shown but not done.
type FolderMove struct {
	From string `json:"from"`
	To   string `json:"to"`
	Note string `json:"note,omitempty"`
}

var videoExt = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".mov": true, ".wmv": true, ".ts": true, ".m2ts": true,
	".webm": true, ".mpg": true, ".mpeg": true, ".flv": true, ".divx": true, ".ogm": true, ".vob": true, ".iso": true,
	".rmvb": true, ".3gp": true,
}

// files that may sit in a movie's folder without making it "more than one movie"
var harmlessExt = map[string]bool{
	".srt": true, ".ass": true, ".ssa": true, ".sub": true, ".idx": true, ".vtt": true, ".sup": true, ".nfo": true,
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".bmp": true, ".webp": true, ".tbn": true, ".txt": true,
	".sfv": true, ".md5": true, ".url": true, ".db": true, ".ini": true, ".xml": true,
}

// sub-folders that belong to a movie (Plex/Kodi conventions)
var extrasDirs = map[string]bool{
	"subs": true, "subtitles": true, "sample": true, "samples": true, "extras": true, "featurettes": true,
	"behind the scenes": true, "deleted scenes": true, "interviews": true, "scenes": true, "shorts": true,
	"trailers": true, "other": true, "artwork": true, "proof": true,
}

var rePartSuffix = regexp.MustCompile(`\s+-\s+Part\s+\d+$`)

func isRoot(dir string) bool {
	parent := filepath.Dir(dir)
	return parent == dir || dir == filepath.VolumeName(dir)+string(filepath.Separator)
}

// planFolders works out which folders to rename alongside a batch of file renames.
// It is called before any file is renamed, so folders are still at their old paths.
func planFolders(mode string, reqs []RenameReq) []FolderMove {
	s := currentSettings()
	byDir := map[string][]RenameReq{}
	var dirs []string
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil {
			continue
		}
		if _, ok := byDir[it.Dir]; !ok {
			dirs = append(dirs, it.Dir)
		}
		byDir[it.Dir] = append(byDir[it.Dir], rq)
	}
	plan := []FolderMove{}
	for _, dir := range dirs {
		if isRoot(dir) {
			continue
		}
		var mv *FolderMove
		switch {
		case mode == "tv" && s.RenameSeasonFolders:
			mv = planSeasonFolder(dir, byDir[dir])
		case mode == "movie" && s.RenameMovieFolders:
			mv = planMovieFolder(dir, byDir[dir])
		case mode == "music" && s.RenameAlbumFolders:
			continue // planned below, by album folder
		}
		if mv != nil {
			plan = append(plan, *mv)
		}
	}
	if mode == "music" && s.RenameAlbumFolders {
		plan = append(plan, planAlbumFolders(reqs, s.AlbumFolder)...)
	}
	return plan
}

var reDiscDir = regexp.MustCompile(`(?i)^\s*(?:cd|disc|disk)\s*[-_.]?\s*\d{1,2}\b`)

// artDirs are folders that can sit inside an album folder.
var artDirs = map[string]bool{"scans": true, "artwork": true, "covers": true, "cover": true, "art": true, "booklet": true, "images": true}

// planAlbumFolders renames a folder holding one album's tracks (and nothing else that
// matters) after the album, like "Season 01" folders for TV. Disc folders ("CD1",
// "Disc 2") stay as they are and the folder holding them is renamed.
func planAlbumFolders(reqs []RenameReq, tmpl string) []FolderMove {
	byDir := map[string][]RenameReq{}
	var dirs []string
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil {
			continue
		}
		d := it.Dir
		if reDiscDir.MatchString(filepath.Base(d)) {
			d = filepath.Dir(d)
		}
		if _, ok := byDir[d]; !ok {
			dirs = append(dirs, d)
		}
		byDir[d] = append(byDir[d], rq)
	}
	plan := []FolderMove{}
	junk := junkSoon("music")
	for _, dir := range dirs {
		if isRoot(dir) {
			continue
		}
		allSingles := true
		lone := loneSingles(byDir[dir])
		for _, rq := range byDir[dir] {
			allSingles = allSingles && lone[rq.ID]
		}
		if allSingles {
			continue // they're going loose into the Singles folder
		}
		var ts []tags.Tags
		listed := map[string]bool{}
		for _, rq := range byDir[dir] {
			it, _ := getItem(rq.ID)
			ts = append(ts, musicTags(it, rq))
			listed[strings.ToLower(it.Path)] = true
		}
		a, why := albumOf(ts)
		if why != "" {
			if why == "the tracks are from more than one album" {
				plan = append(plan, FolderMove{From: dir, To: dir, Note: "Not renamed: " + why})
			}
			continue
		}
		to := filepath.Join(filepath.Dir(dir), albumFolderName(tmpl, a))
		if note := albumFolderClean(dir, listed, junk, true); note != "" {
			plan = append(plan, FolderMove{From: dir, To: to, Note: "Not renamed: " + note})
			continue
		}
		if mv := finishMove(dir, to); mv != nil {
			plan = append(plan, *mv)
		}
	}
	return plan
}

// albumFolderClean checks a folder holds only listed tracks plus things that belong with an
// album (art, cue sheets, logs, playlists, disc and artwork folders). "" means it does.
func albumFolderClean(dir string, listed map[string]bool, junk func(os.DirEntry) bool, top bool) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "it can't be read"
	}
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		if junk != nil && junk(e) {
			continue
		}
		if e.IsDir() {
			switch {
			case macJunkDir(low) || artDirs[low]:
			case top && reDiscDir.MatchString(name):
				if n := albumFolderClean(filepath.Join(dir, name), listed, junk, false); n != "" {
					return n
				}
			default:
				return "it holds other folders (" + name + ")"
			}
			continue
		}
		ext := filepath.Ext(low)
		switch {
		case strings.HasPrefix(name, "."):
		case audioExt[ext]:
			if !listed[strings.ToLower(filepath.Join(dir, name))] {
				return "it holds other tracks (" + name + ")"
			}
		case harmlessExt[ext] || musicExtraExt[ext]:
		default:
			return "it holds other files (" + name + ")"
		}
	}
	return ""
}

func planSeasonFolder(dir string, reqs []RenameReq) *FolderMove {
	n, rest, ok := naming.SeasonFolder(filepath.Base(dir))
	if !ok || n < 0 {
		return nil
	}
	show := ""
	for _, rq := range reqs {
		if rq.Season != n {
			return nil // the episodes being renamed aren't all from this folder's season
		}
		if show == "" {
			show = rq.Show
		}
	}
	parent := filepath.Dir(dir)
	if rest != "" {
		// a season pack named after the show: only rename it when it already sits in
		// the show's own folder, so the show's name isn't lost
		p := sources.Normalize(filepath.Base(parent))
		r := sources.Normalize(rest)
		if p == "" || (p != r && p != sources.Normalize(show)) {
			return nil
		}
	}
	// every episode on disk in the folder must be from the same season
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() || !videoExt[strings.ToLower(filepath.Ext(e.Name()))] {
			continue
		}
		p := naming.ParseTV(e.Name())
		if len(p.Episodes) > 0 && !p.Absolute && p.Season != n {
			return &FolderMove{From: dir, To: filepath.Join(parent, naming.SeasonFolderName(n)),
				Note: fmt.Sprintf("Not renamed: it also holds season %d episodes", p.Season)}
		}
	}
	return finishMove(dir, filepath.Join(parent, naming.SeasonFolderName(n)))
}

func planMovieFolder(dir string, reqs []RenameReq) *FolderMove {
	title := ""
	inList := map[string]bool{}
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil || strings.TrimSpace(rq.NewName) == "" {
			return nil
		}
		inList[strings.ToLower(it.Name)] = true
		t := naming.StripEdition(rePartSuffix.ReplaceAllString(safeName(rq.NewName), "")) // all cuts share the folder
		if title != "" && !strings.EqualFold(title, t) {
			return nil // more than one movie in this folder
		}
		title = t
	}
	if title == "" {
		return nil
	}
	to := filepath.Join(filepath.Dir(dir), title)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	junk := junkSoon("movie")
	for _, e := range entries {
		name := e.Name()
		low := strings.ToLower(name)
		if junk != nil && junk(e) { // removed straight after renaming
			continue
		}
		if e.IsDir() {
			if !extrasDirs[low] && !macJunkDir(low) {
				return &FolderMove{From: dir, To: to, Note: "Not renamed: it holds other folders (" + name + ")"}
			}
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch {
		case strings.HasPrefix(name, "."): // hidden, incl. macOS "._" copies
		case videoExt[ext]:
			if !inList[low] && !strings.Contains(low, "sample") && !strings.Contains(low, "trailer") && !extraOf(filepath.Join(dir, name), mainVideo(dir)) {
				return &FolderMove{From: dir, To: to, Note: "Not renamed: it holds other videos (" + name + ")"}
			}
		case harmlessExt[ext] || strings.HasPrefix(name, "."):
		default:
			return &FolderMove{From: dir, To: to, Note: "Not renamed: it holds other files (" + name + ")"}
		}
	}
	return finishMove(dir, to)
}

// macJunkDir is for folders macOS leaves behind; they never stop a folder being renamed.
func macJunkDir(low string) bool {
	return low == "__macosx" || strings.HasPrefix(low, ".")
}

func finishMove(from, to string) *FolderMove {
	if from == to {
		return nil // already right
	}
	if _, err := os.Stat(to); err == nil && !samePath(from, to) {
		return &FolderMove{From: from, To: to, Note: "Not renamed: a folder called \"" + filepath.Base(to) + "\" already exists"}
	}
	return &FolderMove{From: from, To: to}
}

// doFolderMoves renames the planned folders and keeps every listed file's path in step.
func doFolderMoves(plan []FolderMove) (done []FolderMove, moves []Move) {
	done = []FolderMove{}
	for _, f := range plan {
		if f.Note != "" {
			continue
		}
		if st, err := os.Stat(f.From); err != nil || !st.IsDir() {
			continue
		}
		if err := os.Rename(f.From, f.To); err != nil {
			f.Note = "Not renamed: " + friendlyErr(err)
			done = append(done, f)
			continue
		}
		remapItems(f.From, f.To)
		moves = append(moves, Move{From: f.From, To: f.To})
		done = append(done, f)
	}
	return done, moves
}

// remapItems updates listed files after a folder they're in was renamed.
func remapItems(from, to string) {
	itemsMu.Lock()
	defer itemsMu.Unlock()
	prefix := from + string(filepath.Separator)
	for _, it := range items {
		if it.Path == from || strings.HasPrefix(it.Path, prefix) {
			it.Path = to + it.Path[len(from):]
			it.Dir, it.Name, it.Ext = filepath.Dir(it.Path), filepath.Base(it.Path), filepath.Ext(it.Path)
		}
	}
}
