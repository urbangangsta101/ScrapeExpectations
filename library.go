package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"mediarenamer/naming"
	"mediarenamer/sources"
	"mediarenamer/tags"
)

// Item is one file in the list.
type Item struct {
	ID     int        `json:"id"`
	Path   string     `json:"path"`
	Dir    string     `json:"dir"`
	Name   string     `json:"name"`
	Ext    string     `json:"ext"`
	Tags   *tags.Tags `json:"tags,omitempty"`
	CanTag bool       `json:"canTag"`
	Note   string     `json:"note,omitempty"`
	Mode   string     `json:"mode"`
	Inside string     `json:"inside,omitempty"` // title stored inside a video file
}

var (
	itemsMu sync.Mutex
	items   = map[int]*Item{}
	nextID  = 1
)

func getItem(id int) (*Item, error) {
	itemsMu.Lock()
	defer itemsMu.Unlock()
	it, ok := items[id]
	if !ok {
		return nil, fmt.Errorf("file %d is no longer in the list", id)
	}
	cp := *it
	return &cp, nil
}

func setItemPath(id int, path string) {
	itemsMu.Lock()
	defer itemsMu.Unlock()
	if it, ok := items[id]; ok {
		it.Path, it.Dir, it.Name, it.Ext = path, filepath.Dir(path), filepath.Base(path), filepath.Ext(path)
	}
}

// files that sit next to media and are never the thing being renamed
var ignoredExt = map[string]bool{
	".srt": true, ".ass": true, ".ssa": true, ".sub": true, ".idx": true, ".vtt": true, ".sup": true, ".nfo": true,
	".txt": true, ".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".bmp": true, ".webp": true, ".db": true,
	".ini": true, ".url": true, ".lnk": true, ".log": true, ".cue": true, ".m3u": true, ".m3u8": true, ".pls": true,
	".sfv": true, ".md5": true, ".nzb": true, ".torrent": true, ".part": true, ".tmp": true, ".mrtmp": true,
	".exe": true, ".dll": true, ".zip": true, ".rar": true, ".7z": true, ".pdf": true, ".xml": true, ".json": true,
}

// sidecar subtitle/info files renamed along with a video
var sidecarExt = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".sub": true, ".idx": true, ".vtt": true, ".sup": true, ".nfo": true}

func addPaths(paths []string, recursive bool, mode string) ([]*Item, int, error) {
	list, skipped, _, err := addPathsEx(paths, recursive, mode)
	return list, skipped, err
}

// addPathsEx also says how many movie extras were set aside (they go in Extras on renaming).
func addPathsEx(paths []string, recursive bool, mode string) ([]*Item, int, int, error) {
	var found []string
	skipped := 0
	seen := map[string]bool{}
	itemsMu.Lock()
	for _, it := range items {
		if it.Mode == mode { // the same file may be listed under another tab
			seen[strings.ToLower(it.Path)] = true
		}
	}
	itemsMu.Unlock()
	add := func(p string) {
		if !seen[strings.ToLower(p)] {
			seen[strings.ToLower(p)] = true
			found = append(found, p)
		}
	}
	for _, p := range paths {
		p = strings.Trim(strings.TrimSpace(p), `"`)
		if p == "" {
			continue
		}
		st, err := os.Stat(p)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("can't open %s", p)
		}
		if !st.IsDir() {
			add(p)
			continue
		}
		filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if path != p && (!recursive || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$") || strings.EqualFold(name, "__MACOSX")) {
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(name))
			if strings.HasPrefix(name, ".") || ignoredExt[ext] || (mode == "music" && !isAudio(ext)) || (mode != "music" && isAudio(ext)) {
				skipped++
				return nil
			}
			add(path)
			return nil
		})
	}
	sort.Slice(found, func(i, j int) bool { return naturalLess(found[i], found[j]) })
	extras := 0
	if mode == "movie" {
		found, extras = dropExtras(found, paths)
	}
	found, other := otherTabFiles(found, mode)
	otherTabCount = other
	out := []*Item{}
	for _, p := range found {
		it := &Item{Path: p, Dir: filepath.Dir(p), Name: filepath.Base(p), Ext: filepath.Ext(p), Mode: mode}
		if mode != "music" {
			it.Inside = tags.EmbeddedTitle(p)
		}
		if mode == "music" {
			it.CanTag = tags.Supported(p)
			if it.CanTag {
				t, err := tags.Read(p)
				if err != nil {
					it.Note = "Couldn't read tags: " + err.Error()
				}
				it.Tags = &t
			} else {
				it.Tags = &tags.Tags{}
				it.Note = "Tags can't be edited for " + it.Ext + " files; it can still be renamed"
			}
		}
		itemsMu.Lock()
		it.ID = nextID
		nextID++
		items[it.ID] = it
		itemsMu.Unlock()
		cp := *it
		out = append(out, &cp)
	}
	return out, skipped, extras, nil
}

func isAudio(ext string) bool {
	switch ext {
	case ".mp3", ".flac", ".m4a", ".m4b", ".aac", ".alac", ".ogg", ".oga", ".opus", ".wav", ".wma", ".ape", ".wv", ".aiff", ".aif", ".dsf", ".dff", ".mka", ".mpc", ".tta":
		return true
	}
	return false
}

var reDigits = regexp.MustCompile(`\d+|\D+`)

// naturalLess sorts "Episode 2" before "Episode 10".
func naturalLess(a, b string) bool {
	pa, pb := reDigits.FindAllString(strings.ToLower(a), -1), reDigits.FindAllString(strings.ToLower(b), -1)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		if ea == nil && eb == nil && na != nb {
			return na < nb
		}
		return pa[i] < pb[i]
	}
	return len(pa) < len(pb)
}

func itemsByID(id int) *Item { return items[id] }

func removeItems(ids []int) {
	itemsMu.Lock()
	defer itemsMu.Unlock()
	for _, id := range ids {
		delete(items, id)
	}
}

// Group is a set of files looked up together: one show, one movie or one album.
type Group struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Query      string `json:"query"`
	Artist     string `json:"artist,omitempty"`
	Year       int    `json:"year,omitempty"`
	Items      []int  `json:"items"`
	TrackCount int    `json:"trackCount,omitempty"`
	Problem    string `json:"problem,omitempty"`
	// a second search to try when the first finds nothing (from the file's own tags, or
	// from the file name when the tags were tried first)
	Alt     string `json:"alt,omitempty"`
	AltYear int    `json:"altYear,omitempty"`
	// music: songs with no album in their tags, in a folder where others have one; they're
	// looked up one by one from their title and artist
	Singles bool `json:"singles,omitempty"`
	// music: songs from the same folder that may be on this album (lone songs, or ones whose
	// tags name a single); they're in Items too, but are only placed if the album lists them
	Maybe []int `json:"maybe,omitempty"`

	dir      string // music: the folder, and whether the group is one album tag's songs
	albumTag bool
}

func makeGroups(mode string, ids []int) []Group {
	groups := []Group{}
	index := map[string]int{}
	put := func(key string, g Group, id int) {
		if i, ok := index[key]; ok {
			groups[i].Items = append(groups[i].Items, id)
			return
		}
		g.Key, g.Items = key, []int{id}
		index[key] = len(groups)
		groups = append(groups, g)
	}
	for _, id := range ids {
		it, err := getItem(id)
		if err != nil {
			continue
		}
		switch mode {
		case "tv":
			p := tvInfoFor(it.Path)
			if h, whole := wholeShow(id); whole && !p.OK { // a whole miniseries: grouped under its show
				put(fmt.Sprintf("tv|%s|%d", sources.Normalize(h.Name), h.Year), Group{Label: h.Name, Query: h.Name, Year: h.Year}, id)
				continue
			}
			if !p.OK {
				put("?"+strconv.Itoa(id), Group{Label: it.Name, Query: p.Show, Problem: "Couldn't find a season/episode number in the name or the file's tags"}, id)
				continue
			}
			put(fmt.Sprintf("tv|%s|%d", sources.Normalize(p.Show), p.Year), Group{Label: p.Show, Query: p.Show, Year: p.Year}, id)
		case "movie":
			p := naming.ParseMovieFile(it.Path)
			g := Group{Label: p.Title, Query: p.Title, Year: p.Year}
			// what the file says about itself: its title tag, often the release name
			if vi := tags.ReadVideoInfo(it.Path); vi.Title != "" {
				// tag titles can carry a disc number ("BATTLE ROYALE DISC 1")
				t := naming.ParseMovie(reTagDisc.ReplaceAllString(vi.Title, "") + ".mkv")
				y := t.Year
				if y == 0 {
					y = vi.Year
				}
				if t.Title != "" && !strings.EqualFold(t.Title, p.Title) && (p.Year == 0 || !closeTitle(t.Title, p.Title)) {
					switch {
					case p.Year == 0 && (y > 0 || closeTitle(t.Title, p.Title)):
						// the tag says more (a year), or is the name spelt properly
						// ("BATTLE ROYALE" for "battleroyal"): search it first
						g.Query, g.Year, g.Alt, g.AltYear = t.Title, y, p.Title, p.Year
					case p.Year > 0 && y == p.Year:
						// the same year but another title: the file was renamed badly
						// ("Untitled Movie 1966" holding "Grand.Prix.1966.1080p..."): the tag first
						g.Query, g.Alt, g.AltYear = t.Title, p.Title, p.Year
					default:
						g.Alt, g.AltYear = t.Title, y
					}
				}
			}
			put(fmt.Sprintf("mv|%s|%d", sources.Normalize(g.Query), g.Year), g, id)
		case "music":
			// one group per album: a folder can hold several albums, or loose songs
			album := ""
			if it.Tags != nil {
				album = sources.Normalize(cleanTag(it.Tags.Album))
			}
			switch {
			case album != "":
				put("mu|"+strings.ToLower(it.Dir)+"|"+album, Group{dir: it.Dir, albumTag: true}, id)
			case dirHasAlbums(it.Dir, ids):
				put("mu|"+strings.ToLower(it.Dir)+"|?", Group{Singles: true, dir: it.Dir}, id)
			default: // nothing tagged: the folder is the album ("Artist - Album")
				put("mu|"+strings.ToLower(it.Dir), Group{}, id)
			}
		}
	}
	if mode == "music" {
		for i := range groups {
			fillAlbumGuess(&groups[i])
		}
		groups = sortSingles(groups)
		for i := range groups {
			if groups[i].Singles {
				groups[i].Label = filepath.Base(itemDir(groups[i].Items)) + ": single songs"
			}
		}
	}
	return groups
}

var reFolderJunk = regexp.MustCompile(`(?i)\s*[\[(]\s*(\d{4}|flac|mp3|320|v0|web|cd|vinyl|24bit|16bit|[^\])]*kbps)[^\])]*[\])]\s*`)

// fillAlbumGuess picks the most common artist/album from the tags, falling back to folder names.
func fillAlbumGuess(g *Group) {
	artists, albums, named := map[string]int{}, map[string]int{}, map[string]int{}
	var dir string
	for _, id := range g.Items {
		it, err := getItem(id)
		if err != nil {
			continue
		}
		dir = it.Dir
		// "Artist - Song" file names: the artist, when the tags have none (or only a web address)
		if qs := songQueries(it); len(qs) > 0 {
			for _, q := range qs {
				if q.from == "its file name" && q.artist != "" {
					named[q.artist]++
					break
				}
			}
		}
		if it.Tags != nil {
			if a := cleanTag(it.Tags.Artist); a != "" {
				artists[a]++ // with a web address in the tags, the file names' artist outvotes it below
			}
			if a := cleanTag(it.Tags.Album); a != "" {
				albums[a]++
			}
		}
	}
	g.Query, g.Artist = top(albums), top(artists)
	if n := top(named); n != "" && (g.Artist == "" || named[n] > len(g.Items)/2 && anySite(g.Items)) {
		g.Artist = n
	}
	if g.Query == "" {
		folder := strings.Join(strings.Fields(reFolderJunk.ReplaceAllString(filepath.Base(dir), " ")), " ")
		if a, b, ok := cutArtistSong(folder); ok {
			if g.Artist == "" {
				g.Artist = strings.TrimSpace(a)
			}
			g.Query = strings.TrimSpace(b)
		} else {
			g.Query = folder
			if g.Artist == "" {
				g.Artist = filepath.Base(filepath.Dir(dir))
			}
		}
	}
	g.Label = filepath.Base(dir)
	g.TrackCount = len(g.Items)
}

func top(m map[string]int) string {
	best, n := "", 0
	for k, v := range m {
		if v > n || (v == n && k < best) {
			best, n = k, v
		}
	}
	return best
}

// tvInfoFor reads a file's show, season and episode from its name, or failing that from its
// own tags (iTunes-style MP4s carry show, season and episode).
func tvInfoFor(path string) naming.TVInfo {
	p := naming.ParseTV(path)
	if p.OK {
		return p
	}
	if vi := tags.ReadVideoInfo(path); vi.Show != "" && vi.Episode > 0 {
		return naming.TVInfo{Show: vi.Show, Season: vi.Season, Episodes: []int{vi.Episode}, OK: true}
	}
	return p
}

// dirHasAlbums: does any listed file in this folder have an album in its tags?
func dirHasAlbums(dir string, ids []int) bool {
	for _, id := range ids {
		if it, err := getItem(id); err == nil && strings.EqualFold(it.Dir, dir) && it.Tags != nil && cleanTag(it.Tags.Album) != "" {
			return true
		}
	}
	return false
}

func itemDir(ids []int) string {
	for _, id := range ids {
		if it, err := getItem(id); err == nil {
			return it.Dir
		}
	}
	return ""
}

// otherTabCount says how many files the last add left out for belonging to the other tab
// (read straight after addPathsEx by the window's request).
var otherTabCount int

// reExplicitEp: an unmistakable episode number: S01E02, 1x02, or an air date.
var reExplicitEp = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s\d{1,2}[\s._-]*ep?\d{1,3}|\d{1,2}x\d{1,3}|(?:season|series)[\s._-]*\d{1,2}[\s._-]*(?:-[\s._-]*)?episode[\s._-]*\d{1,3}|(?:19|20)\d\d[.\-]\d\d[.\-]\d\d)(?:$|[^0-9])`)

// otherTabFiles keeps TV episodes out of the Movies tab and films out of the TV tab, when
// both scan the same folder. Files that look like neither stay.
func otherTabFiles(found []string, mode string) ([]string, int) {
	if mode != "tv" && mode != "movie" {
		return found, 0
	}
	kept, n := []string{}, 0
	for _, p := range found {
		name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		name = reGluedEpFix.ReplaceAllString(name, "$1 $2")
		episode := reExplicitEp.MatchString(name)
		switch {
		case mode == "movie" && (episode || isWholePath(p)):
			n++
		case mode == "tv" && !episode && !tvInfoFor(p).OK && naming.ParseMovieFile(p).Year > 0 && !isWholePath(p):
			n++
		default:
			kept = append(kept, p)
		}
	}
	return kept, n
}

var reGluedEpFix = regexp.MustCompile(`(?i)([a-z])(s\d{1,2}e\d{1,3}|\d{1,2}x\d{2,3})(?:$|[^0-9])`)

var (
	maybeMu  sync.Mutex
	maybeIDs = map[int]bool{} // music files offered to an album only if it lists them
)

// sortSingles decides, folder by folder, which songs are album tracks and which are singles.
// A song is a single when no other song from its album is in the folder (its album tag
// names a single, or the rest of the album isn't there). A lone song in a folder that does
// hold an album (two or more of its tracks) by the same artist is offered to that album
// first, and only placed there if the album lists it; otherwise it's looked up as a single.
func sortSingles(groups []Group) []Group {
	type dirInfo struct {
		albums  []int // groups with two or more songs of one album tag
		lone    []int // song ids alone from their album, or with no album tag
		singles int   // index of the folder's single-songs group, -1 if none yet
	}
	dirs := map[string]*dirInfo{}
	var order []string
	drop := map[int]bool{}
	for i, g := range groups {
		if g.dir == "" {
			continue
		}
		k := strings.ToLower(g.dir)
		d := dirs[k]
		if d == nil {
			d = &dirInfo{singles: -1}
			dirs[k] = d
			order = append(order, k)
		}
		switch {
		case g.Singles:
			d.lone = append(d.lone, g.Items...)
			d.singles = i
		case g.albumTag && len(g.Items) == 1:
			d.lone = append(d.lone, g.Items...)
			drop[i] = true
		case g.albumTag:
			d.albums = append(d.albums, i)
		}
	}
	maybeMu.Lock()
	defer maybeMu.Unlock()
	for _, k := range order {
		d := dirs[k]
		for _, id := range d.lone {
			delete(maybeIDs, id)
			if target := albumFor(groups, d.albums, id); target >= 0 {
				groups[target].Items = append(groups[target].Items, id)
				groups[target].Maybe = append(groups[target].Maybe, id)
				maybeIDs[id] = true
			}
		}
		if len(d.lone) == 0 {
			continue
		}
		// every lone song is also looked up as a single if its album doesn't list it
		if d.singles < 0 {
			it, _ := getItem(d.lone[0])
			dir := ""
			if it != nil {
				dir = it.Dir
			}
			groups = append(groups, Group{Key: "mu|" + k + "|?", Singles: true, dir: dir})
			d.singles = len(groups) - 1
		}
		var single []int
		for _, id := range d.lone {
			if !maybeIDs[id] {
				single = append(single, id)
			}
		}
		groups[d.singles].Items = single
		groups[d.singles].TrackCount = len(single)
		if len(single) == 0 {
			drop[d.singles] = true
		}
	}
	out := groups[:0:0]
	for i, g := range groups {
		if !drop[i] {
			out = append(out, g)
		}
	}
	return out
}

// albumFor: the album in the folder a lone song may belong to: the one by the same artist,
// or the only one there.
func albumFor(groups []Group, albums []int, id int) int {
	if len(albums) == 0 {
		return -1
	}
	it, err := getItem(id)
	if err != nil {
		return -1
	}
	artist := ""
	if it.Tags != nil {
		artist = sources.Normalize(cleanTag(it.Tags.Artist))
		if artist == "" {
			artist = sources.Normalize(cleanTag(it.Tags.AlbumArtist))
		}
	}
	match := -1
	for _, i := range albums {
		if artist != "" && sources.Normalize(groups[i].Artist) == artist {
			if match >= 0 {
				return -1 // two albums by that artist here: look it up on its own
			}
			match = i
		}
	}
	if match < 0 && len(albums) == 1 && (artist == "" || groups[albums[0]].Artist == "") {
		match = albums[0]
	}
	return match
}

func isMaybe(id int) bool {
	maybeMu.Lock()
	defer maybeMu.Unlock()
	return maybeIDs[id]
}

// reTagSite: web addresses that download sites stamp into tags ("www.site.com",
// "Artist [site.co.uk]", "http://..."); they're not part of the artist, album or title.
var reTagSite = regexp.MustCompile(`(?i)(?:https?://[^\s\])]+|\bwww\.[^\s\])]+|\b[a-z0-9][a-z0-9-]*(?:\.[a-z0-9-]+)*\.(?:com|org|net|info|biz|co\.uk|org\.uk|me\.uk|uk|ru|de|fr|nl|to|cc|tv|fm|io|pl|eu|us|ca|au|xyz|club|site|online|top|ws|mobi|mx|br|es|it|se|dk|be|ch|cz|ro|gr|tk|pw|su|lt|lv|ua|kz)\b(?:/[^\s\])]*)?)`)
var reEmptyBrackets = regexp.MustCompile(`[\[(]\s*[\])]`)

// cleanTag takes web addresses out of a tag, keeping its other words.
func cleanTag(s string) string {
	if !strings.Contains(s, ".") && !strings.Contains(strings.ToLower(s), "www") {
		return strings.Join(strings.Fields(s), " ") // spaces typed twice don't count
	}
	s = reTagSite.ReplaceAllString(s, " ")
	s = reEmptyBrackets.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	return strings.Trim(s, " -|/~:,;@")
}

// reTagDisc: a disc or part number at the end of a title tag ("... DISC 1", "... D2", "... CD1").
var reTagDisc = regexp.MustCompile(`(?i)[\s._-]+(?:dis[ck]|cd|d|part|pt)[\s._-]*\d{1,2}\s*$`)

// closeTitle: the same title written differently: spaces, case, punctuation, or a letter
// or two out.
func closeTitle(a, b string) bool {
	sa, sb := sources.Squash(sources.Normalize(a)), sources.Squash(sources.Normalize(b))
	if sa == "" || sb == "" {
		return false
	}
	if sa == sb {
		return true
	}
	allowed := 1
	if len(sb) >= 9 {
		allowed = 2
	}
	return len(sb) >= 6 && sources.EditDistance(sa, sb) <= allowed
}

func anySite(ids []int) bool {
	for _, id := range ids {
		if it, err := getItem(id); err == nil && tagsHaveSite(it) {
			return true
		}
	}
	return false
}
