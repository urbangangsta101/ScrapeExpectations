package main

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mediarenamer/naming"
	"mediarenamer/sources"
	"mediarenamer/tags"
)

// Result is the proposed outcome for one file.
type Result struct {
	ID      int        `json:"id"`
	NewName string     `json:"newName"`
	Status  string     `json:"status"` // ok | warn | error
	Message string     `json:"message,omitempty"`
	Tags    *tags.Tags `json:"tags,omitempty"`
	Discs   int        `json:"discs,omitempty"`
	Season  int        `json:"season,omitempty"`
	Show    string     `json:"show,omitempty"`
	Year    int        `json:"showYear,omitempty"`
	// what subtitle searches use when the file itself isn't recognised
	Query   string `json:"query,omitempty"`
	QYear   int    `json:"qyear,omitempty"`
	Episode int    `json:"episode,omitempty"`
	// for switching episode order
	ShowID string `json:"showId,omitempty"`
	Codes  string `json:"codes,omitempty"` // "1x01" (or "1x01 & 1x02") in the order used for the name
	Was    string `json:"was,omitempty"`   // the same episode(s) in the order the files are numbered in, when different
	// what's missing from the season(s) or album these files belong to, shown by the folder
	SetNote string `json:"setNote,omitempty"`
	SetWarn bool   `json:"setWarn,omitempty"` // something is missing
}

func search(ctx context.Context, mode, source, query, artist string, year, trackCount int) (hits []sources.Hit, best int, err error) {
	s := currentSettings()
	findYear := func(q string, y int) ([]sources.Hit, error) {
		switch mode {
		case "tv":
			return tvSource(source, s).SearchShows(ctx, q, y)
		case "movie":
			return movieSource(source, s).SearchMovies(ctx, q, y)
		case "music":
			return musicSource(source, s).SearchAlbums(ctx, q, artist, trackCount)
		}
		return nil, fmt.Errorf("unknown mode %q", mode)
	}
	find := func(q string) ([]sources.Hit, error) {
		h, err := findYear(q, year)
		if err == nil && len(h) == 0 && year > 0 && mode != "music" {
			h, err = findYear(q, 0) // the year in the file name may be wrong
		}
		return h, err
	}
	hits, err = find(query)
	if err != nil {
		return nil, -1, err
	}
	// words run together in the file name ("savingprivateryan"): when nothing found matches the
	// name as written, split it into words and search again; then try fixing misspelt words
	// when nothing found is the title or a letter or two from it, try a few likely spelling
	// fixes ("casinoroyal" -> "casino royale"), keeping results only if they're close
	defer func() {
		if err != nil || mode == "music" || sources.AnyClose(hits, query) {
			return
		}
		seg := naming.Segment(query)
		tried := map[string]bool{query: true, seg: true}
		partial := map[string]bool{} // one word of the title: results judged against the whole name
		var qs []string
		add := func(q string) {
			if q != "" && !tried[q] {
				tried[q] = true
				qs = append(qs, q)
			}
		}
		add(naming.Correct(seg))
		add(naming.Correct(query))
		for _, q := range naming.Variants(seg, 4) {
			add(q)
		}
		// each longer word alone: "casino" brings up Casino Royale when "casino royal" finds nothing
		if ws := strings.Fields(seg); len(ws) > 1 && len(ws) <= 3 {
			sort.SliceStable(ws, func(i, j int) bool { return len(ws[i]) > len(ws[j]) })
			for _, w := range ws[:min(2, len(ws))] {
				if len(w) >= 4 && !tried[w] {
					add(w)
					partial[w] = true
				}
			}
		}
		if len(qs) > 7 {
			qs = qs[:7]
		}
		for _, q := range qs {
			more, e := find(q)
			if e != nil || len(more) == 0 {
				continue
			}
			if !sources.AnyClose(more, query) && (partial[q] || !sources.AnyClose(more, q)) {
				continue
			}
			hits, best = more, -1
			if !s.AlwaysAsk {
				if partial[q] {
					best = sources.BestHit(more, query, year)
				} else if best = sources.BestHit(more, q, year); best < 0 {
					best = sources.BestHit(more, query, year)
				}
			}
			return
		}
	}()
	if mode != "music" && !sources.AnySquashMatch(hits, query) {
		if alt := naming.Segment(query); alt != query {
			if more, err := find(alt); err == nil && len(more) > 0 {
				seen := map[string]bool{}
				merged := []sources.Hit{}
				for _, h := range append(more, hits...) {
					if !seen[h.ID] {
						seen[h.ID] = true
						merged = append(merged, h)
					}
				}
				hits = merged
			}
		}
	}
	if hits == nil {
		hits = []sources.Hit{}
	}
	best = -1
	if !s.AlwaysAsk {
		if mode == "music" {
			best = bestAlbum(hits, query, artist)
		} else {
			best = sources.BestHit(hits, query, year)
		}
	}
	return hits, best, nil
}

// bestAlbum auto-picks only when the top result's title and artist both match.
func bestAlbum(hits []sources.Hit, album, artist string) int {
	if len(hits) == 0 {
		return -1
	}
	h := hits[0]
	if sources.Normalize(h.Name) == sources.Normalize(album) && (artist == "" || sources.Normalize(h.Extra) == sources.Normalize(artist)) &&
		strings.Contains(h.Overview, "tracks") {
		return 0
	}
	return -1
}

type showKey struct{ source, id string }

var (
	showCacheMu sync.Mutex
	showCache   = map[showKey]*sources.Show{}
)

func getShow(ctx context.Context, source, id string) (*sources.Show, error) {
	k := showKey{source, id}
	showCacheMu.Lock()
	sh := showCache[k]
	showCacheMu.Unlock()
	if sh != nil {
		return sh, nil
	}
	sh, err := tvSource(source, currentSettings()).GetShow(ctx, id)
	if err != nil {
		return nil, err
	}
	showCacheMu.Lock()
	showCache[k] = sh
	showCacheMu.Unlock()
	return sh, nil
}

func matchTV(ctx context.Context, source string, hit sources.Hit, ids []int) ([]Result, error) {
	return matchTVOrder(ctx, source, hit, ids, OrderReq{})
}

// OrderReq says which episode order the files are numbered in (From), which order the
// new names use (To), and whether a title in the file name identifies the episode.
type OrderReq struct {
	From    string `json:"from"`
	To      string `json:"to"`
	ByTitle bool   `json:"byTitle"`
}

func matchTVOrder(ctx context.Context, source string, hit sources.Hit, ids []int, ord OrderReq) ([]Result, error) {
	sh, err := getOrderShow(ctx, source, hit.ID, ord.From)
	if err != nil {
		return nil, err
	}
	target := sh
	if ord.To != ord.From {
		if target, err = getOrderShow(ctx, source, hit.ID, ord.To); err != nil {
			return nil, err
		}
	}
	s := currentSettings()
	name := sh.Name
	if name == "" {
		name = hit.Name
	}
	opt := naming.Options{ArticleLast: s.ArticleLast}

	// pass 1: match each file to its episode(s)
	type tvFile struct {
		id      int
		path    string
		eps     []*sources.Episode
		missing []string
		note    string
		warn    string
		byTitle bool
	}
	var files []*tvFile
	present := map[[2]int]bool{} // episodes that have a file of their own in this batch
	for _, id := range ids {
		it, err := getItem(id)
		if err != nil {
			continue
		}
		f := &tvFile{id: id, path: it.Path}
		p := tvInfoFor(it.Path)
		if ord.ByTitle {
			if e := findByTitle(sh, fileTitle(it.Path)); e != nil {
				f.eps = append(f.eps, e)
				f.byTitle = true
				present[[2]int{e.Season, e.Number}] = true
				files = append(files, f)
				continue
			}
		}
		if p.Date != "" { // a daily show named by air date
			if e := findByDate(sh, p.Date); e != nil {
				f.eps = append(f.eps, e)
			} else {
				f.missing = append(f.missing, "air date "+p.Date)
			}
		}
		if _, whole := wholeShow(id); whole && len(p.Episodes) == 0 && p.Date == "" {
			// a whole miniseries in one file: it starts at the first episode, and its
			// length decides how many more it holds (pass 2)
			for i := range sh.Episodes {
				if sh.Episodes[i].Season == 1 {
					f.eps = append(f.eps, &sh.Episodes[i])
					break
				}
			}
		}
		for _, n := range p.Episodes {
			e := findEpisode(sh, source, p, n)
			if e == nil {
				if p.Absolute {
					f.missing = append(f.missing, fmt.Sprintf("episode %d", n))
				} else {
					f.missing = append(f.missing, fmt.Sprintf("S%02dE%02d", p.Season, n))
				}
				continue
			}
			f.eps = append(f.eps, e)
		}
		for _, e := range f.eps {
			present[[2]int{e.Season, e.Number}] = true
		}
		files = append(files, f)
	}

	// pass 2: a file followed by episodes that have no file of their own (the next parts
	// of a "(1) (2)" story, or simply missing episodes) may hold them too; its length decides
	durs := map[int]float64{}
	dur := func(f *tvFile) float64 {
		if d, ok := durs[f.id]; ok {
			return d
		}
		d := fileDuration(f.path)
		durs[f.id] = d
		return d
	}
	singleLen := func(except int) float64 { // typical length of one episode, from the other files
		var v []float64
		for _, g := range files {
			if g.id != except && len(g.eps) == 1 {
				if d := dur(g); d > 0 {
					v = append(v, d)
				}
			}
		}
		return median(v)
	}
	for _, f := range files {
		if len(f.eps) != 1 {
			continue
		}
		e := f.eps[0]
		if e.Season == 0 {
			continue // specials aren't numbered as a run
		}
		_, whole := wholeShow(f.id)
		limit := 3
		if whole {
			limit = len(sh.Episodes) // a whole miniseries: any number of parts
		}
		next := nextMissing(sh, e, present, limit)
		if len(next) == 0 {
			continue
		}
		d := dur(f)
		if d <= 0 {
			if whole { // length unknown, but known to be the whole series
				f.eps = append(f.eps, next...)
				for _, x := range next {
					present[[2]int{x.Season, x.Number}] = true
				}
			}
			continue // length unknown (e.g. a .ts file): leave it as one episode
		}
		single := singleLen(f.id)
		best, bestErr := 0, 1.0
		for m := 1; m <= len(next); m++ {
			parts := append([]*sources.Episode{e}, next[:m]...)
			var ratio float64
			lo, hi := 0.85, 1.15
			if single > 0 {
				ratio = d / (float64(len(parts)) * single)
			} else {
				sum := 0
				for _, x := range parts {
					rt := x.Runtime
					if rt == 0 {
						rt = e.Runtime
					}
					sum += rt
				}
				if sum == 0 {
					break
				}
				// listed runtimes are often the broadcast slot, longer than the episode
				ratio, lo, hi = d/float64(sum*60), 0.68, 1.3
			}
			if ratio < lo || ratio > hi {
				continue
			}
			if single > 0 { // real episode lengths: the closest fit wins
				if math.Abs(1-ratio) < bestErr {
					best, bestErr = m, math.Abs(1-ratio)
				}
			} else { // listed runtimes only: the most parts that still fit
				best = m
			}
		}
		if best > 0 {
			f.eps = append(f.eps, next[:best]...)
			last := f.eps[len(f.eps)-1]
			_, p1, ok1 := naming.PartMarker(e.Title)
			p2, ok2 := partNum(last.Title)
			if ok1 && ok2 && p2 > p1 {
				f.note = fmt.Sprintf("Holds parts %d to %d: its length matches", p1, p2)
			} else {
				f.note = fmt.Sprintf("Holds episodes %d to %d (no separate files for %s): its length matches", e.Number, last.Number, missingList(next[:best]))
			}
			continue
		}
		one := single
		if one == 0 && e.Runtime > 0 {
			one = float64(e.Runtime * 60)
		}
		if one > 0 && d > 1.6*one {
			f.warn = "Longer than one episode, so it may hold the next part too. Check the name or use Fix match"
		}
	}

	out := []Result{}
	defer func() { // what's missing from these seasons, in the order the names use
		var have []*sources.Episode
		for _, f := range files {
			have = append(have, f.eps...)
		}
		note, warn := seasonGaps(target, have, time.Now().Format("2006-01-02"))
		for i := range out {
			out[i].SetNote, out[i].SetWarn = note, warn
		}
	}()
	for _, f := range files {
		r := Result{ID: f.id, ShowID: hit.ID}
		if len(f.eps) == 0 {
			r.Status, r.Message = "error", "Not found in "+name+": "+strings.Join(f.missing, ", ")
			out = append(out, r)
			continue
		}
		from := f.eps
		if target != sh { // the same episodes, numbered the other way
			mapped, lost := mapEpisodes(f.eps, target)
			if len(mapped) == 0 {
				r.Status, r.Message = "error", fmt.Sprintf("%s isn't in the order chosen for the new names", codesOf(f.eps))
				r.Was = codesOf(f.eps)
				out = append(out, r)
				continue
			}
			for _, e := range lost {
				f.missing = append(f.missing, codesOf([]*sources.Episode{e})+" (not in that order)")
			}
			f.eps = mapped
		}
		r.Codes = codesOf(f.eps)
		if c := codesOf(from); c != r.Codes {
			r.Was = c
		}
		eps := make([]naming.Episode, len(f.eps))
		for i, e := range f.eps {
			eps[i] = naming.Episode{Season: e.Season, Number: e.Number, Title: e.Title}
		}
		r.NewName = naming.TVName(s.TVTemplate, name, sh.Year, eps, opt)
		r.Season, r.Show, r.Year = eps[0].Season, name, sh.Year
		r.Query, r.Episode = name, eps[0].Number
		r.Status, r.Message = "ok", f.note
		switch {
		case len(f.missing) > 0:
			r.Status, r.Message = "warn", "Missing "+strings.Join(f.missing, ", ")
		case f.warn != "":
			r.Status, r.Message = "warn", f.warn
		case eps[0].Title == "":
			r.Status, r.Message = "warn", "No episode title yet"
		case f.byTitle && r.Message == "":
			r.Message = "Matched by the title in the file name"
		}
		out = append(out, r)
	}
	return out, nil
}

// fileDuration reads a video's length; tests replace it.
var fileDuration = tags.Duration

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	if len(v)%2 == 1 {
		return v[len(v)/2]
	}
	return (v[len(v)/2-1] + v[len(v)/2]) / 2
}

func partNum(title string) (int, bool) {
	_, n, ok := naming.PartMarker(title)
	return n, ok
}

func missingList(eps []*sources.Episode) string {
	var v []string
	for _, e := range eps {
		v = append(v, fmt.Sprintf("%dx%02d", e.Season, e.Number))
	}
	return strings.Join(v, ", ")
}

// nextMissing returns the episodes straight after e in the same season that have no file
// of their own in this batch (at most max of them), stopping at the first one that does.
func nextMissing(sh *sources.Show, e *sources.Episode, present map[[2]int]bool, max int) []*sources.Episode {
	idx := -1
	for i := range sh.Episodes {
		if &sh.Episodes[i] == e {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	var out []*sources.Episode
	want := e.Number + 1
	for i := idx + 1; i < len(sh.Episodes) && len(out) < max; i++ {
		x := &sh.Episodes[i]
		if x.Season != e.Season || x.Number != want || present[[2]int{x.Season, x.Number}] {
			break
		}
		out = append(out, x)
		want++
	}
	return out
}

func findByDate(sh *sources.Show, date string) *sources.Episode {
	for i := range sh.Episodes {
		if e := &sh.Episodes[i]; len(e.AirDate) >= 10 && e.AirDate[:10] == date {
			return e
		}
	}
	return nil
}

func findEpisode(sh *sources.Show, source string, p naming.TVInfo, n int) *sources.Episode {
	byAbsolute := p.Absolute || ((source == "anilist" || source == "kitsu") && p.Season <= 1)
	if !byAbsolute {
		for i := range sh.Episodes {
			if e := &sh.Episodes[i]; e.Season == p.Season && e.Number == n {
				return e
			}
		}
		return nil
	}
	for i := range sh.Episodes {
		if e := &sh.Episodes[i]; e.Absolute == n && e.Season > 0 {
			return e
		}
	}
	return nil
}

func matchMovie(ctx context.Context, source string, hit sources.Hit, ids []int) []Result {
	s := currentSettings()
	opt := naming.Options{ArticleLast: s.ArticleLast}
	type file struct {
		id      int
		path    string
		part    int
		edition string
		auto    bool // edition worked out from running time
	}
	var files []*file
	for _, id := range ids {
		it, err := getItem(id)
		if err != nil {
			continue
		}
		p := naming.ParseMovieFile(it.Path)
		files = append(files, &file{id: id, path: it.Path, part: p.Part, edition: p.Edition})
	}
	listed := -1 // the film's listed (theatrical) running time in minutes, fetched when needed
	runtime := func() int {
		if listed < 0 {
			listed = 0
			if rs, ok := movieSource(source, s).(sources.RuntimeSource); ok {
				if n, err := rs.MovieRuntime(ctx, hit.ID); err == nil {
					listed = n
				}
			}
		}
		return listed
	}
	notes := map[int]string{}
	// several files of the same film (and part) with no edition in their names: two cuts.
	// The one nearest the listed running time is the theatrical cut; longer ones are extended.
	groups := map[int][]*file{}
	for _, f := range files {
		if f.edition == "" {
			groups[f.part] = append(groups[f.part], f)
		}
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		mins := map[*file]float64{}
		for _, f := range g {
			mins[f] = videoDuration(f.path) / 60
		}
		sort.SliceStable(g, func(i, j int) bool { return mins[g[i]] < mins[g[j]] })
		theatrical := g[0]
		if lr := float64(runtime()); lr > 0 {
			for _, f := range g {
				if mins[f] > 0 && math.Abs(mins[f]-lr) < math.Abs(mins[theatrical]-lr) {
					theatrical = f
				}
			}
		}
		var lens []string
		for _, f := range g {
			lens = append(lens, clockMin(mins[f]))
		}
		longer := 0
		for _, f := range g {
			f.auto = true
			switch {
			case f == theatrical:
				f.edition = "Theatrical"
			case mins[f] > mins[theatrical]:
				longer++
				f.edition = "Extended"
				if longer > 1 {
					f.edition = fmt.Sprintf("Extended %d", longer)
				}
			default:
				f.edition = "Alternate Cut"
			}
			notes[f.id] = fmt.Sprintf("%d versions of this film (%s): named by running time. Check the edition, and change it in the name if needed", len(g), strings.Join(lens, ", "))
		}
	}
	out := []Result{}
	for _, f := range files {
		r := Result{ID: f.id, Status: "ok", Query: hit.Name, QYear: hit.Year, ShowID: hit.ID,
			NewName: naming.MovieNameEdition(s.MovieTemplate, hit.Name, hit.Year, f.part, f.edition, s.EditionStyle, opt)}
		switch {
		case notes[f.id] != "":
			r.Status, r.Message = "warn", notes[f.id]
		case hit.Year == 0:
			r.Status, r.Message = "warn", "No release year known"
		case f.edition == "" && f.part == 0:
			// one copy, no edition named: say so if it runs well over the listed length
			if m := videoDuration(f.path) / 60; m > 0 {
				if lr := float64(runtime()); lr > 0 && m > lr+math.Max(8, lr*0.07) {
					r.Status, r.Message = "warn", fmt.Sprintf("Runs %s, %d min longer than the listed %s: probably an extended or unrated cut. Add it to the name if so, e.g. “(Extended)”", clockMin(m), int(m-lr+0.5), clockMin(lr))
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// clockMin: 137 -> "2h 17m"
func clockMin(m float64) string {
	t := int(m + 0.5)
	if t < 60 {
		return fmt.Sprintf("%dm", t)
	}
	return fmt.Sprintf("%dh %02dm", t/60, t%60)
}

var (
	reLeadNum   = regexp.MustCompile(`^\s*(?:(\d)[-.])?(\d{1,3})(?:\s|[-._)]|$)`)
	reLeadStrip = regexp.MustCompile(`^\s*(?:\d[-.])?\d{1,3}\s*[-._)]*\s*`)
)

func matchMusic(ctx context.Context, source, albumID string, ids []int) ([]Result, error) {
	s := currentSettings()
	alb, err := musicSource(source, s).GetAlbum(ctx, albumID)
	if err != nil {
		return nil, err
	}
	used := map[int]bool{}
	out := []Result{}
	// songs only offered to this album go last, so they never take another file's track
	sort.SliceStable(ids, func(i, j int) bool { return !isMaybe(ids[i]) && isMaybe(ids[j]) })
	for _, id := range ids {
		it, err := getItem(id)
		if err != nil {
			continue
		}
		maybe := isMaybe(id)
		var cur tags.Tags
		if it.Tags != nil {
			cur = *it.Tags
		}
		stem := strings.TrimSuffix(it.Name, it.Ext)
		num, disc := cur.Track, cur.Disc
		if num == 0 {
			if m := reLeadNum.FindStringSubmatch(stem); m != nil {
				num, _ = strconv.Atoi(m[2])
				if m[1] != "" {
					disc, _ = strconv.Atoi(m[1])
				}
			}
		}
		title := cleanTag(cur.Title)
		if title == "" {
			title = strings.Join(strings.Fields(reLeadStrip.ReplaceAllString(stem, "")), " ")
			if a, b, ok := cutArtistSong(title); ok && cur.Artist == "" { // "Artist - Title"
				_ = a
				title = b
			}
		}
		if maybe { // a single or a lone song: on this album only if its title is
			num, disc = 0, 0
		}
		k := pickTrack(alb, num, disc, title, used)
		r := Result{ID: id}
		if k < 0 {
			r.Status, r.Message = "error", "No matching track on "+alb.Title
			if maybe {
				r.Message = "Not on " + alb.Title + " (looked up as a single song)"
			}
			out = append(out, r)
			continue
		}
		used[k] = true
		tr := alb.Tracks[k]
		t := tags.Tags{Artist: tr.Artist, Album: alb.Title, Title: tr.Title, Track: tr.Number, Disc: tr.Disc, Year: alb.Year, Genre: alb.Genre,
			AlbumArtist: alb.Artist, TrackTotal: tracksOnDisc(alb, tr.Disc)}
		if t.Artist == "" {
			t.Artist = alb.Artist
		}
		if alb.Discs > 1 {
			t.DiscTotal = alb.Discs
		} else if t.Disc > 0 {
			t.DiscTotal = 1
		}
		r.Tags, r.Discs = &t, alb.Discs
		r.NewName = musicName(t, alb.Discs)
		r.Status = "ok"
		markSingle(id, false) // placed on an album
		if !it.CanTag {
			r.Status, r.Message = "warn", "Will be renamed; tags can't be written for "+it.Ext+" files"
		} else if alb.Genre == "" {
			r.Status, r.Message = "warn", "MusicBrainz has no genre for this album"
		}
		out = append(out, r)
	}
	note, warn := albumGaps(alb, used)
	for i := range out {
		out[i].SetNote, out[i].SetWarn = note, warn
	}
	return out, nil
}

// albumGaps says which of an album's tracks have no file here.
func albumGaps(alb *sources.Album, used map[int]bool) (string, bool) {
	if len(alb.Tracks) == 0 {
		return "", false
	}
	// named like the TV notes: "Fleetwood Mac - Rumours (1977): Missing 2 of 26 tracks (...)"
	who := alb.Title
	if alb.Artist != "" {
		who = alb.Artist + " - " + who
	}
	if alb.Year > 0 {
		who += fmt.Sprintf(" (%d)", alb.Year)
	}
	var miss []string
	for i, t := range alb.Tracks {
		if used[i] {
			continue
		}
		c := fmt.Sprintf("%02d", t.Number)
		if alb.Discs > 1 {
			c = fmt.Sprintf("Disc %d-%02d", t.Disc, t.Number)
		}
		if t.Title != "" {
			c += " " + t.Title
		}
		miss = append(miss, c)
	}
	if len(miss) == 0 {
		return fmt.Sprintf("%s: Complete (%d %s)", who, len(alb.Tracks), plural(len(alb.Tracks), "track")), false
	}
	return fmt.Sprintf("%s: Missing %d of %d tracks (%s)", who, len(miss), len(alb.Tracks), shortList(miss)), true
}

// shortList: "1x04, 1x07 and 9 more"
func shortList(items []string) string {
	if len(items) <= 8 {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:6], ", ") + fmt.Sprintf(" and %d more", len(items)-6)
}

// seasonGaps says which aired episodes of the seasons these files are from have no file
// (a file holding two episodes counts for both). Specials aren't counted: there are often
// dozens, and few people collect them all.
func seasonGaps(sh *sources.Show, have []*sources.Episode, today string) (string, bool) {
	got := map[[2]int]bool{}
	seasons := map[int]bool{}
	for _, e := range have {
		got[[2]int{e.Season, e.Number}] = true
		if e.Season > 0 {
			seasons[e.Season] = true
		}
	}
	if len(seasons) == 0 {
		return "", false
	}
	var ss []int
	for s := range seasons {
		ss = append(ss, s)
	}
	sort.Ints(ss)
	var notes []string
	warn := false
	who := "" // named, so several shows in one folder can't be confused
	if sh.Name != "" {
		who = sh.Name + " - "
	}
	for _, s := range ss {
		var miss []string
		total := 0
		for _, e := range sh.Episodes {
			if e.Season != s || e.Number <= 0 {
				continue
			}
			if e.AirDate != "" && len(e.AirDate) >= 10 && e.AirDate[:10] > today {
				continue // not shown yet
			}
			total++
			if !got[[2]int{e.Season, e.Number}] {
				miss = append(miss, fmt.Sprintf("%dx%02d", e.Season, e.Number))
			}
		}
		switch {
		case total == 0:
		case len(miss) == 0:
			notes = append(notes, fmt.Sprintf("%sSeason %02d: Complete (%d %s)", who, s, total, plural(total, "episode")))
		default:
			warn = true
			notes = append(notes, fmt.Sprintf("%sSeason %02d: Missing %d of %d (%s)", who, s, len(miss), total, shortList(miss)))
		}
	}
	return strings.Join(notes, " · "), warn
}

func pickTrack(a *sources.Album, num, disc int, title string, used map[int]bool) int {
	nt := sources.Normalize(title)
	// 1. track number (and disc) that also agrees with the title, 2. title alone, 3. number alone
	if num > 0 {
		cands := []int{}
		for i, t := range a.Tracks {
			if t.Number == num && (disc == 0 || a.Discs <= 1 || t.Disc == disc) && !used[i] {
				cands = append(cands, i)
			}
		}
		for _, i := range cands {
			if nt != "" && similar(sources.Normalize(a.Tracks[i].Title), nt) {
				return i
			}
		}
		if len(cands) == 1 && (nt == "" || a.Discs <= 1) {
			return cands[0]
		}
	}
	if nt != "" {
		for i, t := range a.Tracks {
			if !used[i] && sources.Normalize(t.Title) == nt {
				return i
			}
		}
		for i, t := range a.Tracks {
			if !used[i] && similar(sources.Normalize(t.Title), nt) {
				return i
			}
		}
	}
	return -1
}

func similar(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.Contains(a, b) || strings.Contains(b, a)
}

func musicName(t tags.Tags, discs int) string {
	tmpl := currentSettings().MusicTemplate
	if discs > 1 && !strings.Contains(tmpl, "{disc") {
		tmpl = "{disc}-" + tmpl
	}
	return naming.MusicName(tmpl, t.Track, t.Disc, t.Title, t.Artist, t.Album, t.Year)
}

// lookupTimeout bounds one search or match; some sources allow only one request every few seconds.
const lookupTimeout = 3 * time.Minute

// tracksOnDisc: how many tracks the album has on one disc (all of them for a one-disc album).
func tracksOnDisc(alb *sources.Album, disc int) int {
	n := 0
	for _, tr := range alb.Tracks {
		if alb.Discs <= 1 || tr.Disc == disc || disc == 0 {
			n++
		}
	}
	return n
}

// plural: "1 track", "2 tracks".
func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
