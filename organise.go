package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"mediarenamer/naming"
	"mediarenamer/sources"
	"mediarenamer/tags"
)

const defaultAlbumFolder = "{artist} - {album}"

// albumInfo is what an album's folders are named from.
type albumInfo struct {
	Artist, Album, Genre string
	Year                 int
}

// albumFolderName fills a template like "{artist} - {album} ({year})". A missing year
// drops out cleanly, and the result is safe as a Windows folder name.
func albumFolderName(tmpl string, a albumInfo) string {
	if strings.TrimSpace(tmpl) == "" {
		tmpl = defaultAlbumFolder
	}
	year := ""
	if a.Year > 0 {
		year = fmt.Sprint(a.Year)
	}
	genre := a.Genre
	if strings.TrimSpace(genre) == "" {
		genre = "Unknown Genre"
	}
	r := strings.NewReplacer("{artist}", "\x00a", "{album}", "\x00b", "{year}", "\x00y", "{genre}", "\x00g")
	seg := r.Replace(strings.NewReplacer("/", " ", "\\", " ").Replace(tmpl))
	seg = strings.NewReplacer("\x00a", fsSafe(a.Artist), "\x00b", fsSafe(a.Album), "\x00g", fsSafe(genre), "\x00y", year).Replace(seg)
	seg = strings.NewReplacer("()", "", "[]", "").Replace(seg) // what an empty year leaves
	seg = strings.Trim(strings.Join(strings.Fields(seg), " "), " -_.")
	if seg == "" {
		return fsSafe(a.Album)
	}
	return seg
}

// musicTags is a file's tags with the ones about to be written laid over them.
func musicTags(it *Item, rq RenameReq) tags.Tags {
	var t tags.Tags
	if it.Tags != nil {
		t = *it.Tags
	}
	if rq.Tags != nil {
		t.Artist, t.Album, t.Year, t.Genre = rq.Tags.Artist, rq.Tags.Album, rq.Tags.Year, rq.Tags.Genre
	}
	return t
}

// albumOf works out the one album a set of tracks belongs to, or "" with a reason.
// Tracks by different artists on the same album count as one album ("Various Artists").
func albumOf(ts []tags.Tags) (albumInfo, string) {
	var a albumInfo
	artists := map[string]bool{}
	years := map[int]int{}
	for i, t := range ts {
		album := strings.TrimSpace(t.Album)
		if album == "" {
			return a, "a track has no album"
		}
		if i == 0 {
			a.Album, a.Genre = album, strings.TrimSpace(t.Genre)
		} else if !strings.EqualFold(sources.Normalize(album), sources.Normalize(a.Album)) {
			return a, "the tracks are from more than one album"
		}
		who := strings.TrimSpace(t.AlbumArtist)
		if who == "" {
			who = strings.TrimSpace(t.Artist)
		}
		if who != "" {
			artists[strings.ToLower(who)] = true
			if a.Artist == "" {
				a.Artist = who
			}
		}
		if t.Year > 0 {
			years[t.Year]++
		}
	}
	if len(artists) > 1 {
		a.Artist = "Various Artists"
	}
	if a.Artist == "" {
		return a, "the tracks have no artist"
	}
	best := 0
	for y, n := range years { // the year most tracks give
		if n > best || (n == best && y < a.Year) {
			a.Year, best = y, n
		}
	}
	return a, ""
}

// fsSafe makes text usable as one folder name on Windows.
func fsSafe(s string) string {
	s = strings.Map(func(c rune) rune {
		switch {
		case c < 32:
			return -1
		case strings.ContainsRune(`<>"|?*`, c):
			return -1
		case c == ':':
			return '-'
		case c == '/' || c == '\\':
			return '-'
		}
		return c
	}, s)
	s = strings.Trim(strings.Join(strings.Fields(s), " "), " .")
	if s == "" {
		return "Unknown"
	}
	switch strings.ToUpper(strings.SplitN(s, ".", 2)[0]) { // names Windows reserves
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
		s = "_" + s
	}
	return s
}

// OrgResult reports what the "after renaming" step did with one file.
type OrgResult struct {
	ID     int    `json:"id"`
	Status string `json:"status"` // done | skipped | error
	Detail string `json:"detail"`
	Path   string `json:"path,omitempty"`
}

// Job is a running move/copy into the library.
type Job struct {
	ID      string
	pr      progress
	total   atomic.Int64
	files   atomic.Int64
	ofFiles atomic.Int64
	cancel  context.CancelFunc
	mu      sync.Mutex
	done    bool
	results []OrgResult
	action  string
	made    string // the library folder, when it had to be made
}

var jobs sync.Map // id -> *Job

func (j *Job) status() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	cur, _ := j.pr.current.Load().(string)
	return map[string]any{"done": j.done, "bytes": j.pr.bytes.Load(), "total": j.total.Load(),
		"file": j.files.Load(), "files": j.ofFiles.Load(), "current": cur, "action": j.action, "results": j.results, "made": j.made}
}

// orgOp is one thing to move: a whole folder, or one file with its sidecars.
type orgOp struct {
	ids   []int    // listed files this op carries
	src   string   // file or folder
	dst   string   // where it ends up
	extra []string // a file's sidecars (subtitles, .nfo) to bring along
	isDir bool
	note  string // set: skipped, with this reason
}

// libraryDest is the folder a renamed file belongs in, or "" with a reason.
func libraryDest(mode string, it *Item, rq RenameReq, lib string) (string, string) {
	switch mode {
	case "tv":
		if rq.Show == "" {
			return "", "Not moved: look it up first so the show is known"
		}
		opt := naming.Options{ArticleLast: currentSettings().ArticleLast}
		return filepath.Join(lib, naming.ShowFolder(rq.Show, rq.Year, opt), naming.SeasonFolderName(rq.Season)), ""
	case "movie":
		stem := strings.TrimSuffix(it.Name, it.Ext)
		return filepath.Join(lib, naming.StripEdition(rePartSuffix.ReplaceAllString(stem, ""))), ""
	case "music":
		if singlesHere(rq.ID) {
			return filepath.Join(lib, singlesDir), ""
		}
		a, why := albumOf([]tags.Tags{musicTags(it, rq)})
		if why != "" {
			return "", "Not moved: needs an artist and album (Look up, or type them in)"
		}
		s := currentSettings()
		name := albumFolderName(s.AlbumFolder, a)
		if s.Organise["music"].ArtistFolder {
			return filepath.Join(lib, fsSafe(a.Artist), name), ""
		}
		return filepath.Join(lib, name), ""
	}
	return "", "Not moved"
}

// within reports whether p is dir or inside it.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// dedicated reports whether a folder holds only these listed videos plus things that
// belong with them (subtitles, artwork, .nfo, samples, extras folders), so the whole
// folder can be moved.
func dedicated(dir string, names map[string]bool) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || isRoot(dir) {
		return false
	}
	for _, e := range entries {
		name, low := e.Name(), strings.ToLower(e.Name())
		if e.IsDir() {
			if !extrasDirs[low] && !macJunkDir(low) {
				return false
			}
			continue
		}
		ext := filepath.Ext(low)
		switch {
		case strings.HasPrefix(name, "."):
		case videoExt[ext]:
			if !names[name] && !strings.Contains(low, "sample") && !strings.Contains(low, "trailer") {
				return false
			}
		case audioExt[ext]:
			if !names[name] {
				return false
			}
		case harmlessExt[ext] || subtitleExt[ext] || musicExtraExt[ext] || strings.HasPrefix(name, "."):
		default:
			return false
		}
	}
	return true
}

// musicExtraExt: files that belong with an album (cue sheets, rip logs, playlists, lyrics)
var musicExtraExt = map[string]bool{".cue": true, ".log": true, ".m3u": true, ".m3u8": true, ".accurip": true, ".lrc": true, ".pdf": true}

// sidecarsOf lists files next to a video that share its name: "Name.en.srt", "Name.nfo".
func sidecarsOf(path string) []string {
	dir, base := filepath.Dir(path), filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || n == base || !sidecarExt[strings.ToLower(filepath.Ext(n))] {
			continue
		}
		if len(n) > len(stem) && strings.EqualFold(n[:len(stem)], stem) && n[len(stem)] == '.' {
			out = append(out, filepath.Join(dir, n))
		}
	}
	return out
}

// planOrganise works out what to move where. Items are at their final (renamed) paths.
func planOrganise(mode string, reqs []RenameReq, lib string) ([]orgOp, []OrgResult) {
	skipped := []OrgResult{}
	lone := map[int]bool{}
	if mode == "music" {
		lone = loneSingles(reqs)
	}
	type entry struct {
		it   *Item
		rq   RenameReq
		dest string
	}
	byDir := map[string][]entry{}
	var dirs []string
	var all []entry
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil {
			continue
		}
		dest, why := libraryDest(mode, it, rq, lib)
		if dest == "" {
			skipped = append(skipped, OrgResult{ID: it.ID, Status: "skipped", Detail: why})
			continue
		}
		all = append(all, entry{it, rq, dest})
	}
	if mode == "music" { // an album's tracks go together, even with different artists
		groups := map[string][]int{}
		for i, e := range all {
			if lone[e.it.ID] {
				continue // loose in the Singles folder
			}
			t := musicTags(e.it, e.rq)
			k := sources.Normalize(t.Album) + "\x00" + strings.ToLower(strings.TrimSpace(t.AlbumArtist))
			groups[k] = append(groups[k], i)
		}
		s := currentSettings()
		for _, idx := range groups {
			var ts []tags.Tags
			for _, i := range idx {
				ts = append(ts, musicTags(all[i].it, all[i].rq))
			}
			a, why := albumOf(ts)
			if why != "" {
				continue
			}
			dest := filepath.Join(lib, albumFolderName(s.AlbumFolder, a))
			if s.Organise["music"].ArtistFolder {
				dest = filepath.Join(lib, fsSafe(a.Artist), albumFolderName(s.AlbumFolder, a))
			}
			for _, i := range idx {
				all[i].dest = dest
			}
		}
	}
	if mode == "music" && currentSettings().Organise["music"].DiscFolders {
		// albums whose files carry more than one disc number get "Disc 1", "Disc 2"... folders
		discs := map[string]map[int]bool{}
		for _, e := range all {
			k := strings.ToLower(e.dest)
			if discs[k] == nil {
				discs[k] = map[int]bool{}
			}
			discs[k][e.it.discNo()] = true
		}
		for i, e := range all {
			if lone[e.it.ID] {
				continue
			}
			if len(discs[strings.ToLower(e.dest)]) > 1 && e.it.discNo() > 0 {
				all[i].dest = filepath.Join(e.dest, fmt.Sprintf("Disc %d", e.it.discNo()))
			}
		}
	}
	home := func(e entry) string { // the folder that would move as a whole
		if mode == "music" && reDiscDir.MatchString(filepath.Base(e.it.Dir)) {
			return filepath.Dir(e.it.Dir) // CD1, CD2... move with their album folder
		}
		return e.it.Dir
	}
	var loose []entry // singles: always moved file by file, never with their folder
	for _, e := range all {
		if mode == "music" && lone[e.it.ID] {
			loose = append(loose, e)
			continue
		}
		d := home(e)
		if _, ok := byDir[d]; !ok {
			dirs = append(dirs, d)
		}
		byDir[d] = append(byDir[d], e)
	}
	var ops []orgOp
	for _, dir := range dirs {
		es := byDir[dir]
		dest := es[0].dest
		same := true
		names := map[string]bool{}
		paths := map[string]bool{}
		var ids []int
		for _, e := range es {
			same = same && samePath(e.dest, dest)
			names[e.it.Name] = true
			paths[strings.ToLower(e.it.Path)] = true
			ids = append(ids, e.it.ID)
		}
		whole := dedicated(dir, names)
		if mode == "music" {
			whole = albumFolderClean(dir, paths, nil, true) == ""
		}
		if same && samePath(dir, dest) {
			for _, id := range ids {
				skipped = append(skipped, OrgResult{ID: id, Status: "skipped", Detail: "Already in the library folder"})
			}
			continue
		}
		// the whole folder can go when it holds just these, and the destination is new
		if same && !exists(dest) && !within(dest, dir) && !within(lib, dir) && whole && !isRoot(dir) {
			ops = append(ops, orgOp{ids: ids, src: dir, dst: dest, isDir: true})
			continue
		}
		for _, e := range es {
			op := orgOp{ids: []int{e.it.ID}, src: e.it.Path, dst: filepath.Join(e.dest, e.it.Name)}
			if samePath(op.src, op.dst) {
				op.note = "Already in the library folder"
			} else if exists(op.dst) {
				op.note = "Not moved: " + filepath.Join(filepath.Base(e.dest), e.it.Name) + " is already in the library"
			} else {
				op.extra = sidecarsOf(e.it.Path)
			}
			ops = append(ops, op)
		}
	}
	for _, e := range loose {
		op := orgOp{ids: []int{e.it.ID}, src: e.it.Path, dst: filepath.Join(e.dest, e.it.Name)}
		if samePath(op.src, op.dst) {
			op.note = "Already in the Singles folder"
		} else if exists(op.dst) {
			op.note = "Not moved: " + filepath.Join(singlesDir, e.it.Name) + " is already in the library"
		}
		ops = append(ops, op)
	}
	return ops, skipped
}

const singlesDir = "Singles"

// singlesHere: a song found as a single may go loose into the library's Singles folder.
func singlesHere(id int) bool {
	o := currentSettings().Organise["music"]
	return o.SinglesFolder && o.Action != "" && cleanPath(o.Path) != "" && isSingle(id)
}

// singleName: a single's file name in the Singles folder: "Artist - Song", or the usual
// pattern without the track (and disc) number, as chosen in Settings. "" means the
// usual name.
func singleName(t tags.Tags) string {
	o := currentSettings().Organise["music"]
	switch {
	case o.SinglesArtistSong && t.Artist != "" && t.Title != "":
		return naming.MusicName("{artist} - {title}", 0, 0, t.Title, t.Artist, t.Album, t.Year)
	case o.SinglesNoNumber || o.SinglesArtistSong:
		t.Track, t.Disc = 0, 0
		return musicName(t, 0)
	}
	return ""
}

// nameSingles settles the names of singles just before renaming: ones going loose into
// the Singles folder get the singles' name; ones that turned out to share an album with
// another song here keep the album name with its track number.
func nameSingles(reqs []RenameReq) {
	o := currentSettings().Organise["music"]
	if !o.SinglesNoNumber && !o.SinglesArtistSong {
		return
	}
	lone := loneSingles(reqs)
	for i, rq := range reqs {
		if !isSingle(rq.ID) {
			continue
		}
		it, err := getItem(rq.ID)
		if err != nil {
			continue
		}
		t := musicTags(it, rq)
		if rq.Tags != nil { // the matched song's own title and number
			t = *rq.Tags
		}
		if lone[rq.ID] {
			if n := singleName(t); n != "" {
				reqs[i].NewName = n
			}
		} else if t.Title != "" && t.Track > 0 {
			reqs[i].NewName = musicName(t, 0)
		}
	}
}

// loneSingles: the songs that really go into the Singles folder: found as singles, and the
// only song from their album in their folder. Two or more from one album there (even if
// each was looked up on its own) stay together as that album.
func loneSingles(reqs []RenameReq) map[int]bool {
	out := map[int]bool{}
	if o := currentSettings().Organise["music"]; !o.SinglesFolder || o.Action == "" || cleanPath(o.Path) == "" {
		return out
	}
	key := func(it *Item, rq RenameReq) string {
		d := it.Dir
		if reDiscDir.MatchString(filepath.Base(d)) {
			d = filepath.Dir(d)
		}
		t := musicTags(it, rq)
		a := t.AlbumArtist
		if a == "" {
			a = t.Artist
		}
		return strings.ToLower(d) + "\x00" + sources.Normalize(t.Album) + "\x00" + sources.Normalize(a)
	}
	// counted by different songs: two copies of one song (a duplicate) don't make an album
	songs := map[string]map[string]bool{}
	count := map[string]int{}
	keys := map[int]string{}
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil {
			continue
		}
		k := key(it, rq)
		keys[rq.ID] = k
		t := musicTags(it, rq)
		if rq.Tags != nil {
			t = *rq.Tags
		}
		base, ver := songParts(t.Title)
		if songs[k] == nil {
			songs[k] = map[string]bool{}
		}
		songs[k][squash(base)+"|"+squash(ver)] = true
		count[k] = len(songs[k])
	}
	for _, rq := range reqs {
		if k, ok := keys[rq.ID]; ok && isSingle(rq.ID) && (count[k] == 1 || strings.HasSuffix(k, "\x00\x00")) {
			out[rq.ID] = true
		}
	}
	return out
}

func opSize(op orgOp) int64 {
	if op.note != "" {
		return 0
	}
	if op.isDir {
		return treeSize(op.src)
	}
	var n int64
	for _, p := range append([]string{op.src}, op.extra...) {
		if st, err := os.Stat(p); err == nil {
			n += st.Size()
		}
	}
	return n
}

// madeDirs lists the folders MkdirAll(dir) would create, outermost first.
func madeDirs(dir string) []string {
	var out []string
	for d := dir; !exists(d); {
		out = append([]string{d}, out...)
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return out
}

// startOrganise moves or copies renamed files into the library in the background.
func startOrganise(mode string, reqs []RenameReq, opt OrganiseOpt, batch int64) (*Job, error) {
	lib := filepath.Clean(cleanPath(opt.Path))
	if cleanPath(opt.Path) == "" {
		return nil, errors.New("choose a library folder in Settings > After renaming")
	}
	made, err := ensureLibrary(lib)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 8)
	rand.Read(b)
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{ID: hex.EncodeToString(b), cancel: cancel, action: opt.Action, results: []OrgResult{}}
	if len(made) > 0 {
		j.made = lib
	}
	jobs.Store(j.ID, j)
	go func() {
		defer cancel()
		ops, skipped := planOrganise(mode, reqs, lib)
		var total int64
		for _, op := range ops {
			total += opSize(op)
			if op.note == "" {
				j.ofFiles.Add(int64(len(op.ids)))
			}
		}
		j.total.Store(total)
		copyOnly := opt.Action == "copy"
		verb := map[bool]string{true: "Copied", false: "Moved"}[copyOnly]
		var undo []Move
		for _, d := range made { // undo removes a library folder made here, if it's empty again
			undo = append(undo, Move{To: d, Kind: "mkdir"})
		}
		add := func(r OrgResult) {
			j.mu.Lock()
			j.results = append(j.results, r)
			j.mu.Unlock()
		}
		for _, r := range skipped {
			add(r)
		}
		srcDirs := map[string]bool{}
		for _, op := range ops {
			if op.note != "" {
				for _, id := range op.ids {
					add(OrgResult{ID: id, Status: "skipped", Detail: op.note})
				}
				continue
			}
			if ctx.Err() != nil {
				for _, id := range op.ids {
					add(OrgResult{ID: id, Status: "skipped", Detail: "Stopped before this file"})
				}
				continue
			}
			j.pr.at(filepath.Base(op.src))
			made := madeDirs(filepath.Dir(op.dst))
			err := moveFile(ctx, &j.pr, op.src, op.dst, copyOnly)
			if err == nil {
				for _, d := range made {
					undo = append(undo, Move{To: d, Kind: "mkdir"})
				}
				kind := ""
				if copyOnly {
					kind = "copy"
				}
				undo = append(undo, Move{From: op.src, To: op.dst, Kind: kind})
				for _, x := range op.extra { // subtitles and .nfo go along
					to := filepath.Join(filepath.Dir(op.dst), filepath.Base(x))
					if moveFile(ctx, &j.pr, x, to, copyOnly) == nil {
						undo = append(undo, Move{From: x, To: to, Kind: kind})
					}
				}
			}
			for _, id := range op.ids {
				it, _ := getItem(id)
				if err != nil {
					msg := friendlyErr(err)
					if errors.Is(err, errExists) {
						msg = "something with that name is already in the library"
					} else if errors.Is(err, context.Canceled) {
						msg = "stopped part-way; the original is untouched"
					}
					add(OrgResult{ID: id, Status: "error", Detail: "Not " + strings.ToLower(verb) + ": " + msg})
					continue
				}
				j.files.Add(1)
				newPath := op.dst
				if op.isDir && it != nil {
					newPath = filepath.Join(op.dst, it.Name)
				}
				r := OrgResult{ID: id, Status: "done", Detail: verb + " to " + filepath.Dir(newPath)}
				if !copyOnly {
					r.Path = newPath
				}
				add(r)
			}
			if err == nil && !copyOnly {
				remapItems(op.src, op.dst)
				srcDirs[filepath.Dir(op.src)] = true // what it was in may now be empty
			}
		}
		// folders left empty by moving their files out are tidied away, up to the scanned folder
		if !copyOnly && !currentSettings().KeepEmptyDirs {
			undo = append(undo, removeEmptyDirs(srcDirs, scanRoots)...)
		}
		addToBatch(batch, undo)
		j.mu.Lock()
		j.done = true
		j.mu.Unlock()
	}()
	return j, nil
}

// organiseCount is how many of these files the "after renaming" step would move or
// copy, so Rename can be pressed even when every name is already right.
func organiseCount(mode string, reqs []RenameReq) int {
	opt := currentSettings().Organise[mode]
	if opt.Action == "" || cleanPath(opt.Path) == "" {
		return 0
	}
	lib := filepath.Clean(cleanPath(opt.Path))
	n := 0
	for _, rq := range reqs {
		it, err := getItem(rq.ID)
		if err != nil {
			continue
		}
		name := it.Name
		if s := safeName(rq.NewName); s != "" {
			name = s + it.Ext
		}
		tmp := *it
		tmp.Name, tmp.Ext = name, it.Ext
		dest, _ := libraryDest(mode, &tmp, rq, lib)
		if dest != "" && !samePath(it.Dir, dest) {
			n++
		}
	}
	return n
}

func (it *Item) discNo() int {
	if it.Tags == nil {
		return 0
	}
	return it.Tags.Disc
}

// scanRoots are the folders the window scanned for the current rename.
var scanRoots []string

// osClutter: files Windows and macOS leave in folders; a folder holding only these is empty.
func osClutter(name string) bool {
	low := strings.ToLower(name)
	return low == "thumbs.db" || low == "ehthumbs.db" || low == "ehthumbs_vista.db" || low == "desktop.ini" ||
		low == ".ds_store" || strings.HasPrefix(low, "._") || low == ".localized" || low == "icon\r"
}

// removeEmptyDirs removes folders left empty, then their parents if those are now empty,
// stopping at a scanned folder (which stays) or the top of a drive. A folder holding only
// system clutter (Thumbs.db, .DS_Store...) counts as empty; the clutter goes to the
// Recycle Bin. Undo puts the folders back.
func removeEmptyDirs(dirs map[string]bool, roots []string) []Move {
	isScanRoot := func(d string) bool {
		for _, r := range roots {
			if samePath(strings.TrimRight(r, `/\`), d) {
				return true
			}
		}
		return false
	}
	var moves []Move
	queue := []string{}
	for d := range dirs {
		queue = append(queue, d)
	}
	seen := map[string]bool{}
	for len(queue) > 0 {
		sort.Sort(sort.Reverse(sort.StringSlice(queue))) // deepest first
		d := queue[0]
		queue = queue[1:]
		key := strings.ToLower(d)
		if seen[key] || isRoot(d) || isScanRoot(d) {
			continue
		}
		seen[key] = true
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		var clutter []string
		empty := true
		for _, e := range entries {
			if !e.IsDir() && osClutter(e.Name()) {
				clutter = append(clutter, filepath.Join(d, e.Name()))
				continue
			}
			empty = false
			break
		}
		if !empty {
			continue
		}
		if len(clutter) > 0 {
			if n, _ := recycle(clutter); n != len(clutter) {
				continue
			}
		}
		if os.Remove(d) != nil {
			continue
		}
		moves = append(moves, Move{To: d, Kind: "rmdir"})
		queue = append(queue, filepath.Dir(d))
	}
	return moves
}

// ensureLibrary makes the library folder (and any folders above it) when it has gone, e.g.
// deleted since it was chosen. It won't when the nearest folder still there is the top of
// a drive's mount area (/media, /mnt, /run/media/you...) on Linux or macOS: then the drive
// is most likely unplugged, and making the folder would fill the system disk instead.
// Returns the folders made, outermost first.
func ensureLibrary(lib string) ([]string, error) {
	if st, err := os.Stat(lib); err == nil {
		if !st.IsDir() {
			return nil, fmt.Errorf("the library folder %s is a file, not a folder", lib)
		}
		return nil, nil
	}
	var missing []string
	d := lib
	for {
		if _, err := os.Stat(d); err == nil {
			break
		}
		missing = append([]string{d}, missing...)
		up := filepath.Dir(d)
		if up == d {
			return nil, fmt.Errorf("the library folder %s can't be made: its drive isn't there", lib)
		}
		d = up
	}
	if mountArea(d) {
		return nil, fmt.Errorf("the library folder %s can't be found. Is its drive plugged in?", lib)
	}
	for _, m := range missing {
		if err := os.Mkdir(m, 0o755); err != nil && !os.IsExist(err) {
			return nil, fmt.Errorf("the library folder %s couldn't be made: %s", lib, friendlyErr(err))
		}
	}
	return missing, nil
}

// mountArea: a folder where removable and network drives appear when connected.
func mountArea(d string) bool {
	if filepath.Separator == '\\' {
		return false // a drive letter that exists is a connected drive
	}
	d = filepath.Clean(d)
	switch d {
	case "/", "/media", "/mnt", "/run/media", "/Volumes", "/net":
		return true
	}
	up := filepath.Dir(d)
	return up == "/media" || up == "/run/media" // /media/you, /run/media/you
}
