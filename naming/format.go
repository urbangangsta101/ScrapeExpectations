package naming

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Options controls how names are written.
type Options struct {
	ArticleLast bool // "Evil Dead, The (1981)" instead of "The Evil Dead (1981)"
}

// Default name templates. Tokens are written as {name} or {name:00} for zero padding.
const (
	DefaultTVTemplate    = "{show} - {season}x{episode:00} - {title}"
	DefaultMovieTemplate = "{title} ({year})"
	DefaultMusicTemplate = "{track:00} - {title}"
)

var reIllegal = strings.NewReplacer(
	"\\", "-", "/", "-", "*", "", "?", "", "\"", "'", "<", "", ">", "", "|", "-",
	"\t", " ", "\r", "", "\n", " ",
)

// CleanTitle makes a title safe for a Windows filename and turns colons into dashes:
// "Alien: Romulus" -> "Alien - Romulus", "10:30" -> "10-30".
func CleanTitle(s string) string {
	s = strings.ReplaceAll(s, " : ", " - ")
	s = strings.ReplaceAll(s, ": ", " - ")
	s = strings.ReplaceAll(s, " :", " -")
	s = strings.ReplaceAll(s, ":", "-")
	s = reIllegal.Replace(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 32 {
			b.WriteRune(r)
		}
	}
	s = reSpaces.ReplaceAllString(b.String(), " ")
	return strings.TrimSpace(s)
}

var reThe = regexp.MustCompile(`^(?i)(the)\s+(.+)$`)

// ArticleLast moves a leading "The" to the end of the main title:
// "The Evil Dead" -> "Evil Dead, The"
// "The Lord of the Rings - The Two Towers" -> "Lord of the Rings, The - The Two Towers"
func ArticleLast(title string) string {
	main, sub := title, ""
	if i := strings.Index(title, " - "); i > 0 {
		main, sub = title[:i], title[i:]
	}
	m := reThe.FindStringSubmatch(main)
	if m == nil {
		return title
	}
	return m[2] + ", " + m[1] + sub
}

// Fields holds the values a template can use.
type Fields map[string]any

var reToken = regexp.MustCompile(`\{(\w+)(?::(0+))?\}`)

// Render fills a template. Text around a token that is empty is tidied away,
// so "{title} ({year})" with no year gives "Title" rather than "Title ()".
func Render(tmpl string, f Fields) string {
	out := reToken.ReplaceAllStringFunc(tmpl, func(tok string) string {
		m := reToken.FindStringSubmatch(tok)
		v, ok := f[strings.ToLower(m[1])]
		if !ok || v == nil {
			return ""
		}
		switch x := v.(type) {
		case int:
			if x == 0 && m[1] != "season" {
				return ""
			}
			if m[2] != "" {
				return fmt.Sprintf("%0*d", len(m[2]), x)
			}
			return strconv.Itoa(x)
		case string:
			return x
		default:
			return fmt.Sprint(x)
		}
	})
	out = strings.ReplaceAll(out, "()", "")
	out = strings.ReplaceAll(out, "[]", "")
	out = reSpaces.ReplaceAllString(out, " ")
	out = strings.TrimSpace(out)
	for strings.Contains(out, " -  - ") || strings.Contains(out, " - - ") {
		out = strings.ReplaceAll(strings.ReplaceAll(out, " -  - ", " - "), " - - ", " - ")
	}
	out = strings.Trim(out, " -")
	return strings.TrimRight(out, ". ") // Windows does not allow names ending in a dot or space
}

// Episode is one looked-up episode.
type Episode struct {
	Season int
	Number int
	Title  string
}

// TVName builds an episode filename (without extension).
func TVName(tmpl, show string, year int, eps []Episode, opt Options) string {
	if len(eps) == 0 {
		return ""
	}
	show = CleanTitle(show)
	if opt.ArticleLast {
		show = ArticleLast(show)
	}
	first := eps[0]
	f := Fields{"show": show, "season": first.Season, "episode": first.Number, "year": year, "title": CleanTitle(first.Title)}
	name := Render(tmpl, f)
	if len(eps) == 1 {
		return name
	}
	// Several episodes in one file: "Show - 1x01 & 1x02 - Title A & Title B"
	titles := []string{}
	for _, e := range eps {
		t := CleanTitle(e.Title)
		if t != "" && (len(titles) == 0 || titles[len(titles)-1] != t) {
			titles = append(titles, t)
		}
	}
	f2 := Fields{}
	for k, v := range f {
		f2[k] = v
	}
	f2["title"] = strings.Join(titles, " & ")
	// render the episode code once for the first and once for the last episode
	codeTmpl := episodeCode(tmpl)
	if codeTmpl != "" {
		// every episode's code, joined the way Plex reads them: "1x01 & 1x02 & 1x03"
		codes := make([]string, len(eps))
		for i, e := range eps {
			codes[i] = Render(codeTmpl, Fields{"season": e.Season, "episode": e.Number})
		}
		marker := "\x00CODE\x00"
		t := strings.Replace(tmpl, codeTmpl, marker, 1)
		return strings.Replace(Render(t, f2), marker, strings.Join(codes, " & "), 1)
	}
	return Render(tmpl, f2)
}

var reCode = regexp.MustCompile(`(S?\{season(?::0+)?\}\s*[xXeE]?\s*\{episode(?::0+)?\})`)

func episodeCode(tmpl string) string {
	return reCode.FindString(tmpl)
}

// MovieName builds a movie filename (without extension).
func MovieName(tmpl, title string, year, part int, opt Options) string {
	return MovieNameEdition(tmpl, title, year, part, "", "", opt)
}

// MovieNameEdition is MovieName with an edition: "Alien (1979) (Director's Cut) - Part 1".
func MovieNameEdition(tmpl, title string, year, part int, edition, style string, opt Options) string {
	title = CleanTitle(title)
	if opt.ArticleLast {
		title = ArticleLast(title)
	}
	name := Render(tmpl, Fields{"title": title, "year": year}) + EditionTag(edition, style)
	if part > 0 {
		name += fmt.Sprintf(" - Part %d", part)
	}
	return name
}

// MusicName builds a track filename (without extension).
func MusicName(tmpl string, track, disc int, title, artist, album string, year int) string {
	return Render(tmpl, Fields{
		"track": track, "disc": disc, "title": CleanTitle(title),
		"artist": CleanTitle(artist), "album": CleanTitle(album), "year": year,
	})
}

var rePartMarker = regexp.MustCompile(`(?i)^(.*?)[\s,:;-]*(?:\(\s*(?:part\s+|pt\.?\s*)?([0-9]{1,2}|one|two|three|four|five|six|i{1,3}|iv|vi?)\s*\)|(?:part|pt\.?)\s+([0-9]{1,2}|one|two|three|four|five|six|i{1,3}|iv|vi?))\s*$`)

var partWords = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6,
	"i": 1, "ii": 2, "iii": 3, "iv": 4, "v": 5, "vi": 6}

// PartMarker reads a multi-part episode title such as "Pilot (1)", "Exodus (Part 2)" or
// "The Fight: Part One", returning the shared title and the part number.
func PartMarker(title string) (base string, part int, ok bool) {
	m := rePartMarker.FindStringSubmatch(strings.TrimSpace(title))
	if m == nil || strings.TrimSpace(m[1]) == "" {
		return "", 0, false
	}
	v := strings.ToLower(m[2] + m[3])
	if n, err := strconv.Atoi(v); err == nil {
		part = n
	} else {
		part = partWords[v]
	}
	if part < 1 {
		return "", 0, false
	}
	return strings.TrimSpace(m[1]), part, true
}

// ShowFolder is the folder a show's seasons go in: "South Park (1997)".
func ShowFolder(show string, year int, opt Options) string {
	show = CleanTitle(show)
	if opt.ArticleLast {
		show = ArticleLast(show)
	}
	if year > 0 {
		show += fmt.Sprintf(" (%d)", year)
	}
	return strings.TrimRight(show, ". ")
}

// SeasonFolderName is a season's folder name: "Season 01", or "Specials" for season 0.
func SeasonFolderName(season int) string {
	if season == 0 {
		return "Specials"
	}
	return fmt.Sprintf("Season %02d", season)
}
