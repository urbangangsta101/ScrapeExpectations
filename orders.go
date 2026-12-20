package main

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"mediarenamer/sources"
)

// getOrderShow is the show with its episodes in the given order ("" = the default, aired order).
func getOrderShow(ctx context.Context, source, showID, orderID string) (*sources.Show, error) {
	base, err := getShow(ctx, source, showID)
	if err != nil || orderID == "" {
		return base, err
	}
	k := showKey{source, showID + "\x00" + orderID}
	showCacheMu.Lock()
	sh := showCache[k]
	showCacheMu.Unlock()
	if sh != nil {
		return sh, nil
	}
	os, ok := tvSource(source, currentSettings()).(sources.OrderSource)
	if !ok {
		return nil, fmt.Errorf("%s has only one episode order", sourceName(source))
	}
	eps, err := os.OrderEpisodes(ctx, showID, orderID)
	if err != nil {
		return nil, err
	}
	sh = &sources.Show{Name: base.Name, Year: base.Year, Episodes: eps}
	showCacheMu.Lock()
	showCache[k] = sh
	showCacheMu.Unlock()
	return sh, nil
}

// listOrders gives the aired order first, then any others the source has for the show.
func listOrders(ctx context.Context, source, showID string) ([]sources.OrderInfo, error) {
	out := []sources.OrderInfo{{ID: "", Name: "Aired order"}}
	os, ok := tvSource(source, currentSettings()).(sources.OrderSource)
	if !ok {
		return out, nil
	}
	more, err := os.ListOrders(ctx, showID)
	if err != nil {
		return out, err
	}
	return append(out, more...), nil
}

func sourceName(id string) string {
	n := map[string]string{"tvmaze": "TVMaze", "tmdb": "TheMovieDB", "tvdb": "TheTVDB", "imdb": "IMDb", "itunes": "Apple iTunes"}[id]
	if n == "" {
		return id
	}
	return n
}

// mapEpisodes finds the same episodes in another order: by the source's episode ID, or
// failing that by title. Episodes with no place in that order are returned as lost.
func mapEpisodes(eps []*sources.Episode, target *sources.Show) (out, lost []*sources.Episode) {
	seen := map[*sources.Episode]bool{}
	for _, e := range eps {
		t := findSame(e, target)
		if t == nil {
			lost = append(lost, e)
			continue
		}
		if !seen[t] { // two aired episodes cut as one: name it once
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, lost
}

func findSame(e *sources.Episode, target *sources.Show) *sources.Episode {
	if e.ID != "" {
		for i := range target.Episodes {
			t := &target.Episodes[i]
			if t.ID == e.ID {
				return t
			}
			for _, a := range t.Also {
				if a == e.ID {
					return t
				}
			}
		}
	}
	if n := normTitle(e.Title); n != "" {
		var hit *sources.Episode
		for i := range target.Episodes {
			if t := &target.Episodes[i]; normTitle(t.Title) == n {
				if hit != nil {
					return nil // two with the same title: don't guess
				}
				hit = t
			}
		}
		return hit
	}
	return nil
}

func codesOf(eps []*sources.Episode) string {
	c := make([]string, len(eps))
	for i, e := range eps {
		c[i] = fmt.Sprintf("%dx%02d", e.Season, e.Number)
	}
	return strings.Join(c, " & ")
}

var (
	reNonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	reEpMark  = regexp.MustCompile(`(?i)(?:\bs\d{1,2}\s*e\d{1,3}(?:\s*[-e&]+\s*e?\d{1,3})*|\b\d{1,2}x\d{2,3}(?:\s*[-x&]+\s*\d{2,3})*|\bep(?:isode)?\s*\d{1,3})`)
	reJunkTag = regexp.MustCompile(`(?i)[\s.\-_\[(](?:2160p|1080[pi]|720p|576p|480p|4k|uhd|x26[45]|h\.?26[45]|hevc|avc|xvid|divx|web(?:[-.]?(?:dl|rip))?|webrip|blu-?ray|bdrip|brrip|dvdrip|dvd|hdtv|pdtv|sdtv|hdrip|proper|repack|internal|extended|remastered|aac\d?|ac3|e?ac-?3|ddp?\d|dts|truehd|atmos|10bit|8bit|hdr\d*|dv|multi|subbed|dubbed|amzn|nf|dsnp|hmax|atvp)\b.*$`)
)

// normTitle makes titles comparable: lower case, "&" as "and", punctuation dropped, no leading "the".
func normTitle(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "&", " and "))
	s = strings.TrimSpace(reNonWord.ReplaceAllString(s, " "))
	return strings.TrimPrefix(s, "the ")
}

// fileTitle is the episode title written in a file name after its episode number:
// "Firefly - 1x01 - The Train Job" -> "The Train Job". Empty when there isn't one.
func fileTitle(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	loc := reEpMark.FindStringIndex(base)
	if loc == nil {
		return ""
	}
	rest := base[loc[1]:]
	if !strings.Contains(rest, " ") { // dotted scene names: Show.S01E02.The.Train.Job.720p
		rest = strings.NewReplacer(".", " ", "_", " ").Replace(rest)
	}
	rest = reJunkTag.ReplaceAllString(" "+rest, "")
	rest = strings.TrimRight(strings.Trim(rest, " -._"), " -._[(")
	if len(normTitle(rest)) < 3 {
		return ""
	}
	return rest
}

// findByTitle finds the episode a title names. Exact (normalised) titles win; otherwise the
// longest episode title the text starts with. Specials only match exactly.
func findByTitle(sh *sources.Show, title string) *sources.Episode {
	n := normTitle(title)
	if n == "" {
		return nil
	}
	var exact []*sources.Episode
	for i := range sh.Episodes {
		if e := &sh.Episodes[i]; normTitle(e.Title) == n {
			exact = append(exact, e)
		}
	}
	if len(exact) > 1 { // the same title twice: prefer a regular episode
		var reg []*sources.Episode
		for _, e := range exact {
			if e.Season > 0 {
				reg = append(reg, e)
			}
		}
		exact = reg
	}
	if len(exact) == 1 {
		return exact[0]
	}
	if len(exact) > 1 {
		return nil
	}
	var best *sources.Episode
	bestLen, tie := 0, false
	for i := range sh.Episodes {
		e := &sh.Episodes[i]
		t := normTitle(e.Title)
		if e.Season == 0 || len(t) < 6 || !strings.HasPrefix(n+" ", t+" ") {
			continue
		}
		switch {
		case len(t) > bestLen:
			best, bestLen, tie = e, len(t), false
		case len(t) == bestLen:
			tie = true
		}
	}
	if tie {
		return nil
	}
	return best
}
