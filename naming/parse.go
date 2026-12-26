// Package naming works out what a media file is from its filename and
// builds the new filename from looked-up details.
package naming

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// TVInfo is what could be read from a TV episode's filename.
type TVInfo struct {
	Show     string `json:"show"`
	Year     int    `json:"year,omitempty"`
	Season   int    `json:"season"`   // 0 when only an absolute number was found
	Episodes []int  `json:"episodes"` // one or more episode numbers
	Absolute bool   `json:"absolute"` // true when Episodes are absolute (anime style) numbers
	Date     string `json:"date"`     // YYYY-MM-DD for a daily show named by air date
	OK       bool   `json:"ok"`
}

// MovieInfo is what could be read from a movie's filename.
type MovieInfo struct {
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
	Part  int    `json:"part,omitempty"` // CD1 / Part 2 etc.
	// Edition is a cut named in the file name ("Unrated", "Director's Cut"), or ""
	Edition string `json:"edition,omitempty"`
	OK      bool   `json:"ok"`
}

var (
	reBrackets   = regexp.MustCompile(`\[[^\]]*\]|\{[^}]*\}`)
	reSpaces     = regexp.MustCompile(`\s+`)
	reSxxEyy     = regexp.MustCompile(`(?i)\bS(\d{1,2})[ ._-]*EP?(\d{1,3})((?:[ ._-]*-?[ ._-]*E?\d{1,3}\b)*)`)
	reMoreEps    = regexp.MustCompile(`\d{1,3}`)
	reNxNN       = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{1,3})\b((?:[ ._-]*-?[ ._-]*(?:\d{1,2}x)?\d{2,3}\b)*)`)
	reMoreNx     = regexp.MustCompile(`(?i)(?:\d{1,2}x)?(\d{2,3})`)
	reSeasonEp   = regexp.MustCompile(`(?i)\b(?:Season|Series)[ ._-]*(\d{1,2})[ ._-]*(?:-[ ._-]*)?Episode[ ._-]*(\d{1,3})\b`)
	reEpOnly     = regexp.MustCompile(`(?i)\b(?:E|EP|Ep\.?|Episode|Part|Pt\.?)[ ._-]*(\d{1,4})\b`)
	reAirDate    = regexp.MustCompile(`\b(19|20)(\d\d)[-_. ](0[1-9]|1[0-2])[-_. ](0[1-9]|[12]\d|3[01])\b`)
	reThreeDigit = regexp.MustCompile(`\b([1-9])(\d\d)\b`)
	reDashNumber = regexp.MustCompile(`\s-\s#?(\d{1,4})(?:v\d)?(?:\s|$|\()`)
	reTrailNum   = regexp.MustCompile(`^(.*?\D)\s(\d{2}|\d{4,})(?:v\d)?$`)
	reYear       = regexp.MustCompile(`\b(19\d{2}|20\d{2})\b`)
	rePart       = regexp.MustCompile(`(?i)\b(?:cd|disc|disk|part|pt)[ ._-]?(\d{1,2})\b`)
	reJunk       = regexp.MustCompile(`(?i)\b(2160p|1080p|1080i|720p|576p|480p|4k|uhd|hdr10\+?|hdr|hlg|dv|dolby.?vision|bluray|blu-ray|bdrip|brrip|bdremux|remux|web-?dl|webrip|web|hdtv|pdtv|dvdrip|dvdscr|dvd|hdrip|xvid|divx|x264|x265|x266|h\.?264|h\.?265|h\.?266|hevc|avc|av1|vp9|aac\d?(\.\d)?|ac3|eac3|e-ac-3|ddp?5\.1|ddp|dd\+?|dts(-hd)?|truehd|atmos|5\.1|7\.1|hi10p|10bit|8bit|proper|repack|internal|limited|extended|unrated|uncut|remastered|directors\.?cut|imax|multi|dual|subbed|dubbed|nf|amzn|dsnp|hmax|max|atvp|pcok|stan|roku|hulu)\b`)
)

var reTechJunk = regexp.MustCompile(`(?i)\b(2160p|1080p|1080i|720p|576p|480p|uhd|hdr10\+?|bluray|blu-ray|bdrip|brrip|bdremux|remux|web-?dl|webrip|hdtv|dvdrip|hdrip|xvid|x264|x265|h\.?264|h\.?265|hevc|10bit)\b`)

// clean turns "The.Show_Name.2019" into "The Show Name 2019".
func clean(s string) string {
	s = reBrackets.ReplaceAllString(s, " ")
	s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	// hyphens standing in for spaces: "Stephen-King's-The-Stand-1994-1080p" (but "Spider-Man" keeps its)
	if !strings.Contains(strings.TrimSpace(s), " ") && strings.Count(s, "-") >= 2 {
		s = strings.ReplaceAll(s, "-", " ")
	}
	s = reSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// trimName strips separators and empty brackets left at the ends of a name.
func trimName(s string) string {
	s = strings.TrimSpace(s)
	for {
		t := strings.Trim(s, " -_.,~(")
		t = strings.TrimSuffix(t, "()")
		t = strings.TrimSpace(t)
		if t == s {
			return s
		}
		s = t
	}
}

// splitYear takes "Show Name (2019)" or "Show Name 2019" and returns the name and year.
func splitYear(name string) (string, int) {
	m := reYear.FindAllStringIndex(name, -1)
	if len(m) == 0 {
		return name, 0
	}
	last := m[len(m)-1]
	// a year at the very start is part of the title ("2001 A Space Odyssey")
	if last[0] == 0 {
		return name, 0
	}
	rest := strings.TrimSpace(name[last[1]:])
	rest = strings.Trim(rest, ") ")
	if rest != "" { // only treat it as a year when it ends the name
		return name, 0
	}
	y, _ := strconv.Atoi(name[last[0]:last[1]])
	return trimName(name[:last[0]]), y
}

// ParseTV reads show name, season and episode numbers from a filename.
func ParseTV(filename string) TVInfo {
	base := reGluedEp.ReplaceAllString(stem(filename), "$1 $2")
	// work on the original (dots kept) for SxxEyy so "S01E01.E02" is caught, then clean the show part
	src := strings.ReplaceAll(reBrackets.ReplaceAllString(base, " "), "_", " ")
	info := TVInfo{}

	// a daily show named by air date, e.g. "The Daily Show 2023.05.01"
	if m := reAirDate.FindStringSubmatchIndex(src); m != nil {
		info.Date = src[m[2]:m[3]] + src[m[4]:m[5]] + "-" + src[m[6]:m[7]] + "-" + src[m[8]:m[9]]
		info.Show = trimName(clean(src[:m[0]]))
		if info.Show == "" {
			info.Show = showFromFolder(filename)
		}
		info.Show, info.Year = splitYear(info.Show)
		info.OK = info.Show != ""
		return info
	}

	if m := reSxxEyy.FindStringSubmatchIndex(src); m != nil {
		info.Season, _ = strconv.Atoi(src[m[2]:m[3]])
		e, _ := strconv.Atoi(src[m[4]:m[5]])
		info.Episodes = []int{e}
		if m[6] >= 0 {
			for _, x := range reMoreEps.FindAllString(src[m[6]:m[7]], -1) {
				n, _ := strconv.Atoi(x)
				info.Episodes = appendRange(info.Episodes, n)
			}
		}
		info.Show = trimName(clean(src[:m[0]]))
	} else if m := reNxNN.FindStringSubmatchIndex(src); m != nil && !looksLikeResolution(src, m[0], m[1]) {
		info.Season, _ = strconv.Atoi(src[m[2]:m[3]])
		e, _ := strconv.Atoi(src[m[4]:m[5]])
		info.Episodes = []int{e}
		if m[6] >= 0 {
			for _, x := range reMoreNx.FindAllStringSubmatch(src[m[6]:m[7]], -1) {
				n, _ := strconv.Atoi(x[1])
				info.Episodes = appendRange(info.Episodes, n)
			}
		}
		info.Show = trimName(clean(src[:m[0]]))
	} else if m := reSeasonEp.FindStringSubmatchIndex(src); m != nil {
		info.Season, _ = strconv.Atoi(src[m[2]:m[3]])
		e, _ := strconv.Atoi(src[m[4]:m[5]])
		info.Episodes = []int{e}
		info.Show = trimName(clean(src[:m[0]]))
	} else {
		c := clean(src)
		c = trimName(reJunk.Split(c, 2)[0])
		if m := reEpOnly.FindStringSubmatchIndex(c); m != nil {
			e, _ := strconv.Atoi(c[m[2]:m[3]])
			info.Episodes, info.Absolute = []int{e}, true
			info.Show = trimName(c[:m[0]])
		} else if m := reDashNumber.FindStringSubmatchIndex(c + " "); m != nil {
			e, _ := strconv.Atoi(c[m[2]:m[3]])
			info.Episodes, info.Absolute = []int{e}, true
			info.Show = trimName(c[:m[0]])
		} else if all := reThreeDigit.FindAllStringSubmatchIndex(c, -1); all != nil {
			// old-style "Show 102" meaning season 1, episode 02; take the last 3-digit run
			m := all[len(all)-1]
			ep, _ := strconv.Atoi(c[m[4]:m[5]])
			if ep >= 1 { // a round hundred like "300" (episode 00) is not an episode
				info.Season, _ = strconv.Atoi(c[m[2]:m[3]])
				info.Episodes = []int{ep}
				info.Show = trimName(c[:m[0]])
			}
		} else if m := reTrailNum.FindStringSubmatch(c); m != nil && !reYear.MatchString(m[2]) {
			e, _ := strconv.Atoi(m[2])
			info.Episodes, info.Absolute = []int{e}, true
			info.Show = trimName(m[1])
		}
	}
	if len(info.Episodes) == 0 {
		return TVInfo{Show: trimName(clean(reJunk.Split(clean(base), 2)[0]))}
	}
	if info.Show == "" { // e.g. "S01E02.mkv" inside a "Show Name/Season 1" folder
		info.Show = showFromFolder(filename)
	}
	info.Show, info.Year = splitYear(info.Show)
	info.OK = info.Show != ""
	return info
}

var reSeasonFolder = regexp.MustCompile(`(?i)^(season|series|s)[ ._-]*\d+$|^specials$`)

// parts splits a path on both / and \ so Windows paths work everywhere.
func parts(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
}

// stem is the filename without folder or extension.
func stem(path string) string {
	p := parts(path)
	if len(p) == 0 {
		return ""
	}
	b := p[len(p)-1]
	return strings.TrimSuffix(b, filepath.Ext(b))
}

func showFromFolder(path string) string {
	p := parts(path)
	for i := len(p) - 2; i >= 0 && i >= len(p)-3; i-- {
		name := strings.TrimSpace(p[i])
		if strings.HasSuffix(name, ":") {
			break
		}
		if !reSeasonFolder.MatchString(name) {
			return trimName(clean(name))
		}
	}
	return ""
}

func looksLikeResolution(s string, a, b int) bool {
	part := strings.ToLower(s[a:b])
	return part == "1920x1080" || part == "1280x720" || strings.HasPrefix(part, "19") && len(part) > 6
}

// appendRange adds n; "E01-E03" means 1,2,3.
func appendRange(eps []int, n int) []int {
	last := eps[len(eps)-1]
	if n <= last {
		return eps
	}
	if n-last > 1 && n-last <= 10 {
		for i := last + 1; i < n; i++ {
			eps = append(eps, i)
		}
	}
	return append(eps, n)
}

// ParseMovie reads a movie's title and year from a filename.
// reGluedYear finds a year run onto the title: "savingprivateryan1998" -> "savingprivateryan 1998"
var reGluedYear = regexp.MustCompile(`([A-Za-z])((?:19|20)\d{2})(?:$|([^0-9]))`)

// reGluedEp finds an episode number run onto the show: "familyguy1x01", "familyguys01e01"
var reGluedEp = regexp.MustCompile(`(?i)([a-z])(s\d{1,2}e\d{1,3}|\d{1,2}x\d{2,3})\b`)

func ParseMovie(filename string) MovieInfo {
	base := reGluedYear.ReplaceAllString(stem(filename), "$1 $2$3")
	c := clean(base)
	info := MovieInfo{}
	if m := rePart.FindStringSubmatchIndex(c); m != nil {
		info.Part, _ = strconv.Atoi(c[m[2]:m[3]])
		c = strings.TrimSpace(c[:m[0]] + " " + c[m[1]:])
	}
	// the year is the last 19xx/20xx that is not at the start of the name
	years := reYear.FindAllStringSubmatchIndex(c, -1)
	for i := len(years) - 1; i >= 0; i-- {
		y := years[i]
		if y[0] == 0 {
			continue
		}
		info.Year, _ = strconv.Atoi(c[y[2]:y[3]])
		c = c[:y[0]]
		break
	}
	if info.Year > 0 {
		// the title stops at the year, so words like "Uncut" or "Extended" before it are the
		// title's own ("Uncut Gems", "The Extended Family"); only technical tags cut it short
		c = reTechJunk.Split(c, 2)[0]
	} else {
		c = reJunk.Split(c, 2)[0]
	}
	if info.Year == 0 { // with a year, the title already stops there
		c = stripEditionWords(c)
	}
	info.Title = trimName(c)
	info.Edition = FindEdition(filename, info.Title)
	info.OK = info.Title != ""
	return info
}

var genericNames = map[string]bool{"movie": true, "film": true, "video": true, "main": true, "feature": true, "sample": true}

// ParseMovieFile reads a movie's title and year, using the parent folder's name when it
// is clearly better than the file name (e.g. "The Matrix (1999)/tm-1080p.mkv").
func ParseMovieFile(path string) MovieInfo {
	file := ParseMovie(path)
	p := parts(path)
	if len(p) < 2 {
		return file
	}
	folder := ParseMovie(p[len(p)-2] + ".x")
	if !folder.OK || folder.Year == 0 {
		return file
	}
	short := len([]rune(strings.ReplaceAll(file.Title, " ", ""))) < 4
	if file.Edition == "" {
		file.Edition = folder.Edition // "Alien (1979) Director's Cut/alien.mkv"
	}
	if file.Year == 0 || short || genericNames[strings.ToLower(file.Title)] {
		folder.Part = file.Part
		if file.Edition != "" {
			folder.Edition = file.Edition
		}
		return folder
	}
	return file
}

var reSeasonMark = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s|season|series|staffel|saison|temporada)[ ._-]*0*(\d{1,3})(?:[^0-9]|$)`)

// SeasonFolder reports whether a folder name names a season ("S01", "Season 1",
// "Show.Name.S01.1080p.BluRay"), the season number, and what is left of the name once
// the season and release tags are removed ("" for a plain season folder, or the show's
// name for a season pack).
func SeasonFolder(name string) (season int, rest string, ok bool) {
	src := reBrackets.ReplaceAllString(name, " ")
	src = strings.NewReplacer(".", " ", "_", " ").Replace(src)
	m := reSeasonMark.FindStringSubmatchIndex(src)
	if m == nil {
		return 0, "", false
	}
	season, _ = strconv.Atoi(src[m[2]:m[3]])
	before := src[:m[0]]
	after := src[m[1]:]
	// anything after the marker must be release tags or a year, not more title
	tail := reJunk.ReplaceAllString(after, " ")
	tail = reYear.ReplaceAllString(tail, " ")
	tail = strings.Trim(reSpaces.ReplaceAllString(tail, " "), " -_.,()")
	if tail != "" && !strings.EqualFold(tail, "complete") {
		return 0, "", false
	}
	rest = trimName(clean(before))
	rest, _ = splitYear(rest)
	return season, rest, true
}
