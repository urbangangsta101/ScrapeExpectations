package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"mediarenamer/sources"
	"mediarenamer/tags"
)

// SubsReq asks for subtitles for one listed video; the look-up's title, year, season and
// episode are used when OpenSubtitles doesn't recognise the file itself.
type SubsReq struct {
	ID      int    `json:"id"`
	Query   string `json:"query"`
	Year    int    `json:"year"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Source  string `json:"source"`  // where the look-up found it
	MediaID string `json:"mediaId"` // the film's or show's ID there
}

// SubOption is a subtitle with how well it fits this video.
type SubOption struct {
	sources.SubResult
	Fit string `json:"fit"` // exact | fps | unknown | otherfps | multicd
}

// SubsFound is what a search returns to the window.
type SubsFound struct {
	FPS      float64     `json:"fps"`
	Duration float64     `json:"duration"`
	Options  []SubOption `json:"options"`
	Matching int         `json:"matching"` // exact + fps + unknown
	Langs    []string    `json:"langs"`    // languages with a matching subtitle, most common first
	FPOLangs []string    `json:"fpoLangs"` // languages with a matching foreign-parts-only subtitle
}

// fpsMatch allows for rounding: 23.976 vs 23.98, 29.97 vs 29.970.
func fpsMatch(a, b float64) bool { return math.Abs(a-b) <= 0.03 }

func searchSubs(ctx context.Context, req SubsReq) (*SubsFound, error) {
	it, err := getItem(req.ID)
	if err != nil {
		return nil, err
	}
	s := currentSettings()
	if strings.TrimSpace(s.OSKey) == "" {
		return nil, sources.ErrNeedKey{Source: "OpenSubtitles"}
	}
	q := sources.SubQuery{Query: req.Query, Year: req.Year, Season: req.Season, Episode: req.Episode, Languages: s.SubLangs}
	subIDs(ctx, s, req, &q)
	want := map[string]bool{}
	for _, l := range s.SubLangs {
		want[strings.ToLower(l)] = true
	}
	if h, _, err := sources.OSHash(it.Path); err == nil {
		q.Hash = h
	}
	res, err := openSubs(s).Search(ctx, q)
	if err != nil {
		return nil, err
	}
	out := &SubsFound{FPS: tags.VideoFPS(it.Path), Duration: tags.Duration(it.Path), Options: []SubOption{}, Langs: []string{}, FPOLangs: []string{}}
	langCount := map[string]int{}
	fpo := map[string]bool{}
	for _, r := range res {
		if len(want) > 0 && !want[strings.ToLower(r.Language)] {
			continue // a language you've switched off
		}
		o := SubOption{SubResult: r}
		switch {
		case r.HashMatch:
			o.Fit = "exact"
		case r.CDs > 1:
			o.Fit = "multicd" // split for a two-disc release: won't line up with one file
		case r.FPS <= 0 || out.FPS <= 0:
			o.Fit = "unknown"
		case fpsMatch(r.FPS, out.FPS):
			o.Fit = "fps"
		default:
			o.Fit = "otherfps"
		}
		if o.Fit == "exact" || o.Fit == "fps" || o.Fit == "unknown" {
			out.Matching++
			langCount[r.Language]++
			if r.FPO {
				fpo[r.Language] = true
			}
		}
		out.Options = append(out.Options, o)
	}
	rank := map[string]int{"exact": 0, "fps": 1, "unknown": 2, "otherfps": 3, "multicd": 4}
	sort.SliceStable(out.Options, func(i, j int) bool {
		a, b := out.Options[i], out.Options[j]
		if rank[a.Fit] != rank[b.Fit] {
			return rank[a.Fit] < rank[b.Fit]
		}
		return a.Downloads > b.Downloads
	})
	for l := range langCount {
		out.Langs = append(out.Langs, l)
	}
	sort.Slice(out.Langs, func(i, j int) bool {
		if langCount[out.Langs[i]] != langCount[out.Langs[j]] {
			return langCount[out.Langs[i]] > langCount[out.Langs[j]]
		}
		return out.Langs[i] < out.Langs[j]
	})
	for l := range fpo {
		out.FPOLangs = append(out.FPOLangs, l)
	}
	sort.Strings(out.FPOLangs)
	return out, nil
}

// SubPick is a subtitle the user chose to download.
type SubPick struct {
	FileID   int64  `json:"fileId"`
	Language string `json:"language"`
	FPO      bool   `json:"fpo"`
	HI       bool   `json:"hi"`
}

// SubSaved reports one download.
type SubSaved struct {
	FileID int64  `json:"fileId"`
	Status string `json:"status"` // done | warn | error
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail"`
}

// subLangCode turns OpenSubtitles' language codes into the ones Plex reads.
func subLangCode(l string) string {
	l = strings.TrimSpace(l)
	switch strings.ToLower(l) {
	case "pt-pt":
		return "pt"
	case "pt-br":
		return "pt-BR"
	case "zh-cn":
		return "zh"
	case "zh-tw":
		return "zh-TW"
	case "":
		return "und"
	}
	if i := strings.IndexByte(l, '-'); i > 0 {
		return strings.ToLower(l[:i]) + "-" + strings.ToUpper(l[i+1:])
	}
	return strings.ToLower(l)
}

// subName is "Video name.<lang>[.forced][.sdh].srt", next to the video.
func subName(videoPath string, p SubPick) string {
	stem := strings.TrimSuffix(videoPath, filepath.Ext(videoPath))
	name := stem + "." + subLangCode(p.Language)
	if p.FPO {
		name += ".forced"
	}
	if p.HI {
		name += ".sdh"
	}
	return name + ".srt"
}

var reCueEnd = regexp.MustCompile(`-->\s*(?:(\d+):)?(\d{1,2}):(\d{2})[,.](\d{1,3})`)

// lastCue returns when the last subtitle line ends, in seconds.
func lastCue(data []byte) float64 {
	var last float64
	for _, m := range reCueEnd.FindAllSubmatch(data, -1) {
		h, _ := strconv.Atoi(string(m[1]))
		mi, _ := strconv.Atoi(string(m[2]))
		se, _ := strconv.Atoi(string(m[3]))
		ms, _ := strconv.Atoi((string(m[4]) + "00")[:3])
		t := float64(h*3600+mi*60+se) + float64(ms)/1000
		if t > last {
			last = t
		}
	}
	return last
}

// timingNote warns when a subtitle clearly doesn't fit the video's length.
func timingNote(sub []byte, videoLen float64, fpo bool) string {
	end := lastCue(sub)
	if end <= 0 || videoLen <= 0 {
		return ""
	}
	if end > videoLen+90 {
		return fmt.Sprintf("its last line is at %s and the video is only %s long, so it may be for a different cut", clock(end), clock(videoLen))
	}
	// foreign-parts subtitles naturally stop early; full ones shouldn't end far too soon
	if !fpo && videoLen > 20*60 && end < videoLen*0.6 {
		return fmt.Sprintf("it stops at %s and the video runs %s, so it may be for a different cut", clock(end), clock(videoLen))
	}
	return ""
}

func clock(s float64) string {
	t := int(s)
	if t >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}

func downloadSubs(ctx context.Context, id int, picks []SubPick) ([]SubSaved, int) {
	out := []SubSaved{}
	it, err := getItem(id)
	if err != nil {
		return append(out, SubSaved{Status: "error", Detail: err.Error()}), -1
	}
	osc := openSubs(currentSettings())
	videoLen := tags.Duration(it.Path)
	left := -1
	taken := map[string]bool{}
	for _, p := range picks {
		r := SubSaved{FileID: p.FileID}
		dst := subName(it.Path, p)
		if exists(dst) || taken[strings.ToLower(dst)] {
			r.Status, r.Detail = "error", filepath.Base(dst)+" already exists, so it wasn't downloaded"
			out = append(out, r)
			continue
		}
		data, _, remaining, err := osc.Download(ctx, p.FileID)
		if remaining >= 0 && err == nil {
			left = remaining
		}
		if err != nil {
			r.Status, r.Detail = "error", err.Error()
			out = append(out, r)
			continue
		}
		if err := writeNew(dst, data); err != nil {
			r.Status, r.Detail = "error", friendlyErr(err)
			out = append(out, r)
			continue
		}
		taken[strings.ToLower(dst)] = true
		r.Status, r.Path, r.Detail = "done", dst, "Saved as "+filepath.Base(dst)
		if n := timingNote(data, videoLen, p.FPO); n != "" {
			r.Status, r.Detail = "warn", "Saved as "+filepath.Base(dst)+", but "+n
		}
		out = append(out, r)
	}
	return out, left
}

// writeNew writes a file that must not exist yet.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// subIDs fills in the database IDs OpenSubtitles can search by, so results are for exactly
// this film or show. Without one, the title search is used and its results are checked.
func subIDs(ctx context.Context, s Settings, req SubsReq, q *sources.SubQuery) {
	id := strings.TrimSpace(req.MediaID)
	if id == "" {
		return
	}
	tv := req.Season > 0 || req.Episode > 0
	switch req.Source {
	case "tmdb":
		q.TMDbID = id
	case "imdb", "omdb":
		if strings.HasPrefix(id, "tt") {
			q.IMDbID = id
		}
	case "tvmaze", "tvdb":
		if !tv {
			return
		}
		tvdb, _ := tvSource("tvdb", s).(*sources.TVDB)
		if imdb, err := sources.ShowIMDb(ctx, req.Source, id, tvdb); err == nil && imdb != "" {
			q.IMDbID = imdb
		}
	}
}
