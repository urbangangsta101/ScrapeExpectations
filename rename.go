package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mediarenamer/naming"
	"mediarenamer/tags"
)

// Move is one rename that can be undone.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind,omitempty"` // "" a rename or move; "copy" a copy made; "mkdir" a folder made
}

// Batch is one press of the Rename button.
type Batch struct {
	ID    int64     `json:"id"`
	When  time.Time `json:"when"`
	Moves []Move    `json:"moves"`
}

// addToBatch adds moves to the undo batch with this ID (made by the rename just before),
// or starts a new batch; it returns the batch's ID.
func addToBatch(id int64, moves []Move) int64 {
	if len(moves) == 0 {
		return id
	}
	undoMu.Lock()
	defer undoMu.Unlock()
	h := loadUndo()
	if id != 0 && len(h) > 0 && h[len(h)-1].ID == id {
		h[len(h)-1].Moves = append(h[len(h)-1].Moves, moves...)
	} else {
		id = time.Now().UnixNano()
		h = append(h, Batch{ID: id, When: time.Now(), Moves: moves})
	}
	saveUndo(h)
	return id
}

var undoMu sync.Mutex

func undoPath() string { return filepath.Join(dataDir(), "undo-history.json") }

func loadUndo() []Batch {
	var b []Batch
	if data, err := os.ReadFile(undoPath()); err == nil {
		json.Unmarshal(data, &b)
	}
	return b
}

func saveUndo(b []Batch) {
	if len(b) > 50 {
		b = b[len(b)-50:]
	}
	data, _ := json.MarshalIndent(b, "", " ")
	os.WriteFile(undoPath(), data, 0o644)
}

// RenameReq is one file to rename and/or retag.
type RenameReq struct {
	ID      int        `json:"id"`
	NewName string     `json:"newName"`
	Tags    *tags.Tags `json:"tags,omitempty"`
	Season  int        `json:"season,omitempty"` // TV: the episode's season, for season folders
	Show    string     `json:"show,omitempty"`
	Year    int        `json:"showYear,omitempty"` // TV: the show's first year, for its library folder
}

// RenameResult reports what happened to one file.
type RenameResult struct {
	ID     int    `json:"id"`
	Path   string `json:"path"`
	Status string `json:"status"` // done | skipped | error
	Detail string `json:"detail,omitempty"`
}

func samePath(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// safeName cleans a name typed into the list so it is a valid Windows filename.
func safeName(s string) string {
	s = naming.CleanTitle(s)
	s = strings.TrimRight(s, ". ")
	upper := strings.ToUpper(strings.SplitN(s, ".", 2)[0])
	switch upper {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
		s = "_" + s
	}
	return s
}

var junkReport string // what the last rename's junk clean-up did

func doRenames(reqs []RenameReq, writeTags bool, mode string) ([]RenameResult, []FolderMove, int64) {
	s := currentSettings()
	if mode == "music" {
		nameSingles(reqs)
	}
	folderPlan := planFolders(mode, reqs) // worked out before any file moves
	subPlan := []SubPlan{}
	if mode == "movie" && s.RenameMovieSubs {
		subPlan = planMovieSubs(reqs)
	}
	if mode == "tv" && s.RenameMovieSubs { // a whole miniseries in one file: its subtitles go with it, as a film's do
		var whole []RenameReq
		for _, rq := range reqs {
			if _, ok := wholeShow(rq.ID); ok {
				whole = append(whole, rq)
			}
		}
		if len(whole) > 0 {
			subPlan = planMovieSubs(whole)
		}
	}
	var extraPlan []ExtraPlan
	if mode == "movie" {
		extraPlan = planMovieExtras(reqs)
	}
	subsHandled := map[int]bool{} // movies whose subtitles the plan above takes care of
	for _, p := range subPlan {
		subsHandled[p.MovieID] = true
	}
	results := []RenameResult{}
	var moves []Move
	planned := map[string]bool{}
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil {
			results = append(results, RenameResult{ID: rq.ID, Status: "error", Detail: err.Error()})
			continue
		}
		res := RenameResult{ID: it.ID, Path: it.Path}
		notes := []string{}
		if _, err := os.Stat(it.Path); err != nil {
			res.Status, res.Detail = "error", "File is missing (moved or deleted outside the app)"
			results = append(results, res)
			continue
		}
		// tags first, so a failed tag write leaves the name unchanged and easy to retry
		if mode == "music" && writeTags && rq.Tags != nil && it.CanTag {
			if err := tags.Write(it.Path, *rq.Tags, tags.WriteOptions{RemoveArt: s.RemoveMusicArt}); err != nil {
				res.Status, res.Detail = "error", "Tags not written: "+err.Error()
				results = append(results, res)
				continue
			}
			itemsMu.Lock()
			if p, ok := items[it.ID]; ok {
				t := *rq.Tags
				p.Tags = &t
			}
			itemsMu.Unlock()
			notes = append(notes, "tags written")
		}
		name := safeName(rq.NewName)
		if name == "" {
			res.Status = "skipped"
			if len(notes) > 0 {
				res.Status = "done"
			}
			res.Detail = strings.Join(append(notes, "no new name"), "; ")
			results = append(results, res)
			continue
		}
		target := filepath.Join(it.Dir, name+it.Ext)
		if target == it.Path {
			res.Status = "skipped"
			if len(notes) > 0 {
				res.Status = "done"
			}
			res.Detail = strings.Join(append(notes, "name already correct"), "; ")
			results = append(results, res)
			continue
		}
		if planned[strings.ToLower(target)] {
			res.Status, res.Detail = "error", "Another file in this batch is getting the same name"
			results = append(results, res)
			continue
		}
		if _, err := os.Stat(target); err == nil && !samePath(target, it.Path) {
			res.Status, res.Detail = "error", "A file called \""+filepath.Base(target)+"\" already exists"
			results = append(results, res)
			continue
		}
		if err := os.Rename(it.Path, target); err != nil {
			res.Status, res.Detail = "error", friendlyErr(err)
			results = append(results, res)
			continue
		}
		planned[strings.ToLower(target)] = true
		moves = append(moves, Move{From: it.Path, To: target})
		if mode == "music" && s.ClearMusicOnRename && !(writeTags && rq.Tags != nil && it.CanTag) {
			// with Write tags the tags were already replaced in full; otherwise they're cleared
			if msg, err := tags.Clear(target, tags.ClearOptions{KeepArt: !s.RemoveMusicArt}); err != nil {
				notes = append(notes, "tags not cleared: "+friendlyErr(err))
			} else if msg != "No metadata to remove" {
				notes = append(notes, "tags cleared")
			}
		}
		if mode != "music" && s.ClearOnRename {
			if n := clearAfterRename(target, s.KeepCoverArt); n != "" {
				notes = append(notes, n)
			}
		}
		if mode != "music" && s.RenameSidecars {
			sc := renameSidecars(it.Path, target, subsHandled[it.ID])
			moves = append(moves, sc...)
			if len(sc) > 0 {
				notes = append(notes, fmt.Sprintf("%d subtitle/info file(s) renamed too", len(sc)))
			}
		}
		setItemPath(it.ID, target)
		res.Status, res.Path, res.Detail = "done", target, strings.Join(notes, "; ")
		results = append(results, res)
	}
	smoves, subCount := doSubMoves(subPlan) // before folders move, while paths are as planned
	moves = append(moves, smoves...)
	emoves, extraCount := doExtraMoves(extraPlan)
	moves = append(moves, emoves...)
	for i := range results {
		if n := extraCount[results[i].ID]; n > 0 && results[i].Status != "error" {
			if results[i].Detail == "" || strings.HasPrefix(results[i].Detail, "name already correct") {
				results[i].Status = "done"
			}
			results[i].Detail = strings.TrimPrefix(results[i].Detail+"; "+extrasNote(n), "; ")
		}
	}
	for i := range results {
		if n := subCount[results[i].ID]; n > 0 && results[i].Status != "error" {
			note := fmt.Sprintf("%d subtitle file(s) renamed to match", n)
			if results[i].Detail == "" || strings.HasPrefix(results[i].Detail, "name already correct") {
				results[i].Status = "done"
			}
			results[i].Detail = strings.TrimPrefix(strings.Join([]string{results[i].Detail, note}, "; "), "; ")
		}
	}
	folders, fmoves := doFolderMoves(folderPlan)
	moves = append(moves, fmoves...)
	for i := range results { // report files at their final paths
		if it, err := getItem(results[i].ID); err == nil && results[i].Status != "error" {
			results[i].Path = it.Path
		}
	}
	batch := addToBatch(0, moves)
	// junk last, from the folders the files are now in
	var finals []string
	for _, r := range results {
		if r.Status != "error" && r.Path != "" {
			finals = append(finals, r.Path)
		}
	}
	if n, errs := removeJunk(mode, finals); n > 0 || len(errs) > 0 {
		junkReport = fmt.Sprintf("%d junk file%s moved to the Recycle Bin", n, map[bool]string{true: "", false: "s"}[n == 1])
		if len(errs) > 0 {
			junkReport += "; not removed: " + strings.Join(errs, ", ")
		}
	} else {
		junkReport = ""
	}
	return results, folders, batch
}

func friendlyErr(err error) string {
	var pe *os.LinkError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	msg := err.Error()
	if strings.Contains(strings.ToLower(msg), "used by another process") || strings.Contains(msg, "sharing violation") {
		return "The file is open in another program"
	}
	if os.IsPermission(err) {
		return "Windows didn't allow the rename (permission denied)"
	}
	return msg
}

// renameSidecars renames "Old.en.srt", "Old.nfo" etc. next to a renamed video.
func renameSidecars(oldPath, newPath string, skipSubs bool) []Move {
	dir := filepath.Dir(oldPath)
	oldBase := strings.TrimSuffix(filepath.Base(oldPath), filepath.Ext(oldPath))
	newBase := strings.TrimSuffix(filepath.Base(newPath), filepath.Ext(newPath))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var moves []Move
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !sidecarExt[strings.ToLower(filepath.Ext(n))] || (skipSubs && subtitleExt[strings.ToLower(filepath.Ext(n))]) {
			continue
		}
		if len(n) <= len(oldBase) || !strings.EqualFold(n[:len(oldBase)], oldBase) || n[len(oldBase)] != '.' {
			continue
		}
		from := filepath.Join(dir, n)
		to := filepath.Join(dir, newBase+n[len(oldBase):])
		if _, err := os.Stat(to); err == nil {
			continue
		}
		if os.Rename(from, to) == nil {
			moves = append(moves, Move{From: from, To: to})
		}
	}
	return moves
}

// undoLast reverses the most recent batch.
func undoLast() (int, []string, []Move, error) {
	undoMu.Lock()
	defer undoMu.Unlock()
	h := loadUndo()
	if len(h) == 0 {
		return 0, nil, nil, errors.New("There's nothing to undo")
	}
	b := h[len(h)-1]
	var errs []string
	var done []Move
	for i := len(b.Moves) - 1; i >= 0; i-- {
		m := b.Moves[i]
		switch m.Kind {
		case "mkdir": // a library folder this app made: removed only if it's empty again
			os.Remove(m.To)
			continue
		case "rmdir": // a folder emptied by moving its files: made again so they can go back
			os.MkdirAll(m.To, 0o755)
			continue
		case "copy": // a copy this app made: the original was never touched
			if err := os.RemoveAll(m.To); err != nil {
				errs = append(errs, filepath.Base(m.To)+": copy not removed: "+friendlyErr(err))
			}
			continue
		}
		if _, err := os.Stat(m.To); err != nil {
			errs = append(errs, filepath.Base(m.To)+": no longer there")
			continue
		}
		if _, err := os.Stat(m.From); err == nil && !samePath(m.From, m.To) {
			errs = append(errs, filepath.Base(m.From)+": a file with the old name exists again")
			continue
		}
		var err error
		if samePath(m.From, m.To) { // only the letter case changed
			err = os.Rename(m.To, m.From)
		} else {
			err = moveFile(context.Background(), nil, m.To, m.From, false) // may cross drives
		}
		if err != nil {
			errs = append(errs, filepath.Base(m.To)+": "+friendlyErr(err))
			continue
		}
		done = append(done, m)
	}
	for _, m := range done { // same order as undone, so folders are put back before the files in them
		remapItems(m.To, m.From)
	}
	saveUndo(h[:len(h)-1])
	return len(done), errs, done, nil
}
