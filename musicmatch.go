package main

import (
	"regexp"
	"strings"

	"mediarenamer/naming"
	"mediarenamer/sources"
)

// Comparing a song in a file name or tags with a source's result: featured artists aside,
// punctuation and a leading "The" ignored in artists ("Blink182" = "blink-182", "B-52'S" = "The
// B-52's"), and a remix or other version compared apart from the title, allowing a typo.

var (
	// "(feat. Robert Smith)", "[ft Someone]", or a trailing "feat. Someone"
	reFeatPart = regexp.MustCompile(`(?i)\s*[(\[]\s*(?:feat|ft|featuring|with)\b\.?[^)\]]*[)\]]|\s+(?:feat|ft|featuring)\b\.?\s.*$`)
	// where featured artists start in an artist name
	reArtistSplit = regexp.MustCompile(`(?i)\s+(?:feat\.?|ft\.?|featuring|vs\.?|x|with)\s+|\s*[(\[]\s*(?:feat|ft|featuring)\b\.?`)
	reBracket     = regexp.MustCompile(`\s*[(\[]([^)\]]*)[)\]]`)
	reVersionWord = regexp.MustCompile(`(?i)\b(?:remix|mix|edit|version|live|acoustic|instrumental|demo|dub|rework|bootleg|vip|extended|radio|club|unplugged|session|cover)\b`)
	reLetterNum   = regexp.MustCompile(`(\pL)(\d)`)
	reIgnoreWord  = regexp.MustCompile(`(?i)\b(?:remaster(?:ed)?|digital(?:ly)?|deluxe|edition|mono|stereo|explicit|clean|single|bonus|track|(?:19|20)\d\d)\b`)
)

// mainArtist: the artist without featured ones ("Blink182 Feat Robert Smith" -> "Blink182").
func mainArtist(a string) string {
	if loc := reArtistSplit.FindStringIndex(a); loc != nil && loc[0] > 0 {
		a = a[:loc[0]]
	}
	return strings.TrimSpace(a)
}

// plainArtist: an artist as letters and digits only, without a leading "The".
func plainArtist(a string) string {
	n := sources.Normalize(strings.NewReplacer("'", "", "’", "", "!", "", ".", "").Replace(mainArtist(a)))
	return strings.ReplaceAll(strings.TrimPrefix(n, "the "), " ", "")
}

// songParts splits a song title into the song itself and any version (remix, live,
// acoustic...), dropping featured artists and remaster notes.
func songParts(title string) (base, version string) {
	t := reFeatPart.ReplaceAllString(title, "")
	var vs []string
	t = reBracket.ReplaceAllStringFunc(t, func(m string) string {
		inner := reBracket.FindStringSubmatch(m)[1]
		vs = append(vs, inner)
		return " "
	})
	// "Song - Paul Oakenfold Remix", "Song - Live at Wembley"
	if a, b, ok := strings.Cut(t, " - "); ok && (reVersionWord.MatchString(b) || reIgnoreWord.MatchString(b)) {
		t = a
		vs = append(vs, b)
	}
	var keep []string
	for _, v := range vs {
		if !reVersionWord.MatchString(v) {
			continue // a subtitle ("Can't Help Falling in Love (From Blue Hawaii)") or a note, not a version
		}
		v = sources.Normalize(reIgnoreWord.ReplaceAllString(v, " "))
		switch v {
		case "", "album version", "original mix", "original version", "original", "version":
			continue
		}
		keep = append(keep, v)
	}
	return sources.Normalize(t), strings.Join(keep, " ")
}

// near: two strings the same but for a slip or two (more allowed for longer ones).
func near(a, b string) bool {
	if a == b {
		return true
	}
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	allowed := n / 5
	if allowed < 1 && n >= 5 {
		allowed = 1
	}
	if allowed > 3 {
		allowed = 3
	}
	return allowed > 0 && sources.EditDistance(a, b) <= allowed
}

func squash(s string) string { return strings.ReplaceAll(s, " ", "") }

// artistMatches: the result's artist is the file's (featured artists aside).
func artistMatches(file, hit string) bool {
	fa, ha := plainArtist(file), plainArtist(hit)
	if fa == "" {
		return true
	}
	if ha == "" {
		return false
	}
	if fa == ha || near(fa, ha) {
		return true
	}
	if len(fa) >= 4 && len(ha) >= 4 && (strings.Contains(fa, ha) || strings.Contains(ha, fa)) {
		return true
	}
	// "Simon & Garfunkel" written "Simon and Garfunkel", or only the first of several named
	first := func(s string) string {
		s = mainArtist(s)
		for _, sep := range []string{" & ", ", ", " and "} {
			if a, _, ok := strings.Cut(strings.ToLower(s), sep); ok {
				return plainArtist(a)
			}
		}
		return plainArtist(s)
	}
	f1, h1 := first(file), first(hit)
	return len(f1) >= 3 && f1 == h1
}

// titleScore: how well a result's title fits the file's: -1 not the song; 3 the same
// song and version; 1 the song, but a version the file didn't name; 0 the plain song when
// the file names a version (used only if that version isn't listed anywhere).
func titleScore(file, hit string) int {
	fb, fv := songParts(file)
	hb, hv := songParts(hit)
	if fb == "" || hb == "" || !near(squash(fb), squash(hb)) {
		return -1
	}
	switch {
	case fv == "" && hv == "":
		return 3
	case fv == "":
		return 1 // a remix or live take when the file names none: only if nothing better
	case hv == "":
		return 0 // the file names a version ("Acoustic Version"): the plain song, as a last resort
	case near(squash(fv), squash(hv)):
		return 3
	}
	return -1
}

// pickSong: the result that is the file's song by the file's artist (anyone's, when the
// artist isn't known); the best version first, then a single's release, as the song is
// alone here rather than with the rest of its album.
func pickSong(hits []sources.Hit, title, artist string) int {
	i, _ := pickSongScore(hits, title, artist)
	return i
}

// pickSongScore also says how good the pick is (titleScore's scale).
func pickSongScore(hits []sources.Hit, title, artist string) (int, int) {
	best, bestScore := -1, -1
	for i, h := range hits {
		if !artistMatches(artist, h.Extra) {
			continue
		}
		s := titleScore(title, h.Name)
		if s < 0 {
			continue
		}
		s *= 2
		if h.Single {
			s++
		}
		if s > bestScore {
			best, bestScore = i, s
		}
	}
	if best < 0 {
		return -1, -1
	}
	return best, bestScore / 2
}

// songSearches: what to send to a source for one clue, best first. The search is broad
// (no featured artists, typos fixed, the remix part left off, or no artist at all);
// pickSong still checks every result against the clue itself.
func songSearches(a songAsk) []songAsk {
	var out []songAsk
	seen := map[string]bool{}
	add := func(t, ar string) {
		t, ar = strings.TrimSpace(t), strings.TrimSpace(ar)
		k := strings.ToLower(t + "\x00" + ar)
		if t == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, songAsk{t, ar, a.from})
	}
	ma := mainArtist(a.artist)
	first := ma // "Kanye West and Jamie Foxx" -> "Kanye West"
	for _, sep := range []string{" & ", ", ", " and ", " And ", " AND "} {
		if x, _, ok := strings.Cut(first, sep); ok && strings.TrimSpace(x) != "" {
			first = strings.TrimSpace(x)
		}
	}
	t := strings.TrimSpace(reFeatPart.ReplaceAllString(a.title, ""))
	plain := strings.NewReplacer("'", "", "’", "").Replace(first)
	add(t, ma)
	add(naming.Correct(t), first)
	add(reLetterNum.ReplaceAllString(t, "$1 $2"), first) // "Summerof69" -> "Summer of '69"
	if base, _ := songParts(a.title); base != "" {
		add(base, plain)
	}
	if ma != "" {
		add(t, "")
		// last: everything by the artist, each result checked against the title
		k := strings.ToLower("\x00" + first)
		if !seen[k] && first != "" {
			seen[k] = true
			out = append(out, songAsk{"", first, a.from})
		}
	}
	return out
}
