package naming

import (
	"regexp"
	"strings"
)

// Movie editions: the same film in another cut. Read from file names and written into new
// names as "Alien (1979) (Director's Cut)" or, Plex's way, "Alien (1979) {edition-Director's Cut}".

var editions = []struct {
	re   *regexp.Regexp
	name string
}{
	{regexp.MustCompile(`(?i)\bdirector'?s?[\s._-]*cut\b|\bdc\b`), "Director's Cut"},
	{regexp.MustCompile(`(?i)\bfinal[\s._-]*cut\b`), "Final Cut"},
	{regexp.MustCompile(`(?i)\bultimate[\s._-]*(?:edition|cut)\b`), "Ultimate Edition"},
	{regexp.MustCompile(`(?i)\bspecial[\s._-]*edition\b`), "Special Edition"},
	{regexp.MustCompile(`(?i)\bcollector'?s?[\s._-]*edition\b`), "Collector's Edition"},
	{regexp.MustCompile(`(?i)\b(?:\d+(?:st|nd|rd|th)[\s._-]*)?anniversary[\s._-]*edition\b`), "Anniversary Edition"},
	{regexp.MustCompile(`(?i)\bextended(?:[\s._-]*(?:edition|cut|version))?\b`), "Extended"},
	{regexp.MustCompile(`(?i)\bunrated(?:[\s._-]*(?:edition|cut|version))?\b`), "Unrated"},
	{regexp.MustCompile(`(?i)\buncut\b`), "Uncut"},
	{regexp.MustCompile(`(?i)\btheatrical(?:[\s._-]*(?:edition|cut|version|release))?\b`), "Theatrical"},
	{regexp.MustCompile(`(?i)\bredux\b`), "Redux"},
	{regexp.MustCompile(`(?i)\bimax(?:[\s._-]*edition)?\b`), "IMAX"},
	{regexp.MustCompile(`(?i)\bopen[\s._-]*matte\b`), "Open Matte"},
	{regexp.MustCompile(`(?i)\bremastered\b`), "Remastered"},
	{regexp.MustCompile(`(?i)\bdespecialized\b`), "Despecialized"},
	{regexp.MustCompile(`(?i)\b(?:alternate|alternative)[\s._-]*(?:cut|version|ending)\b`), "Alternate Cut"},
}

// Editions lists the edition names the app knows, for the window.
func Editions() []string {
	out := make([]string, len(editions))
	for i, e := range editions {
		out[i] = e.name
	}
	return out
}

// FindEdition reads an edition from a file or folder name ("" when there isn't one).
// Only text after the title counts, so a film called "Uncut Gems" isn't an edition.
func FindEdition(name, title string) string {
	s := stem(name)
	if t := strings.TrimSpace(title); t != "" {
		low := strings.ToLower(clean(s))
		if i := strings.Index(low, strings.ToLower(t)); i >= 0 {
			s = clean(s)[i+len(t):]
		}
	}
	for _, e := range editions {
		if e.re.MatchString(s) {
			return e.name
		}
	}
	return ""
}

// stripEditionWords takes edition words out of a title read from a file name that had no
// year to stop at ("Alien Directors Cut" -> "Alien").
func stripEditionWords(title string) string {
	for _, e := range editions {
		if loc := e.re.FindStringIndex(title); loc != nil && loc[0] > 0 {
			return strings.TrimSpace(title[:loc[0]])
		}
	}
	return title
}

// EditionTag is how an edition is written into a name.
func EditionTag(edition, style string) string {
	if strings.TrimSpace(edition) == "" {
		return ""
	}
	if style == "plex" {
		return " {edition-" + edition + "}"
	}
	return " (" + edition + ")"
}

var reEditionTail = regexp.MustCompile(`\s*(?:\{edition-[^}]*\}|\((?:` + editionAlternatives() + `)\))\s*$`)

func editionAlternatives() string {
	var alts []string
	for _, e := range editions {
		alts = append(alts, regexp.QuoteMeta(e.name))
	}
	return "(?:" + strings.Join(alts, "|") + `)(?: \d+)?`
}

// StripEdition takes the edition off a new name: "Alien (1979) (Director's Cut)" -> "Alien (1979)",
// for the movie's folder, which all its versions share.
func StripEdition(name string) string {
	for {
		n := reEditionTail.ReplaceAllString(name, "")
		if n == name {
			return n
		}
		name = n
	}
}
