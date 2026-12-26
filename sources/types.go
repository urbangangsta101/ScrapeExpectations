package sources

import (
	"context"
	"sort"
	"strings"
	"unicode"
)

// Hit is one search result: a show or a movie.
type Hit struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Year     int    `json:"year,omitempty"`
	Overview string `json:"overview,omitempty"`
	Extra    string `json:"extra,omitempty"`  // shown in the chooser, e.g. alternative title
	Single   bool   `json:"single,omitempty"` // music: a song from a single release
}

// Episode is one episode of a show.
type Episode struct {
	ID       string   `json:"id,omitempty"`   // the source's own ID, the same in every episode order
	Also     []string `json:"also,omitempty"` // other episode IDs this entry covers (two aired episodes cut as one)
	Season   int      `json:"season"`
	Number   int      `json:"number"`
	Absolute int      `json:"absolute,omitempty"`
	Title    string   `json:"title"`
	AirDate  string   `json:"airDate,omitempty"` // YYYY-MM-DD, used to match daily shows
	Runtime  int      `json:"runtime,omitempty"` // minutes, when the source gives it
}

// Show is a show with its episodes.
type Show struct {
	Name     string    `json:"name"`
	Year     int       `json:"year,omitempty"`
	Episodes []Episode `json:"episodes"`
}

// TVSource finds shows and their episodes.
type TVSource interface {
	SearchShows(ctx context.Context, query string, year int) ([]Hit, error)
	GetShow(ctx context.Context, id string) (*Show, error)
}

// MusicSource finds albums (for a folder of tracks) and single tracks (for Fix match).
type MusicSource interface {
	SearchAlbums(ctx context.Context, album, artist string, trackCount int) ([]Hit, error)
	GetAlbum(ctx context.Context, id string) (*Album, error)
	SearchRecordings(ctx context.Context, title, artist string) ([]Hit, error)
	GetRecording(ctx context.Context, id string) (*Recording, error)
}

// MovieSource finds movies.
type MovieSource interface {
	SearchMovies(ctx context.Context, query string, year int) ([]Hit, error)
}

// Config carries API keys and options from Settings.
type Config struct {
	TMDbKey   string
	TVDBKey   string
	TVDBPin   string
	OMDbKey   string
	Language  string
	CacheDir  string
	MBContact string
}

// FillAbsolute numbers regular episodes 1..n in airing order when a source has no absolute numbers.
func FillAbsolute(eps []Episode) {
	sort.SliceStable(eps, func(i, j int) bool {
		if eps[i].Season != eps[j].Season {
			return eps[i].Season < eps[j].Season
		}
		return eps[i].Number < eps[j].Number
	})
	n := 0
	for i := range eps {
		if eps[i].Season > 0 {
			n++
			if eps[i].Absolute == 0 {
				eps[i].Absolute = n
			}
		}
	}
}

// Normalize lowers case and drops punctuation so titles compare loosely.
func Normalize(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r == '&':
			b.WriteString(" and ")
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			space = false
		case !space:
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Squash drops spaces, so "familyguy" and "Family Guy" compare equal.
func Squash(s string) string { return strings.ReplaceAll(Normalize(s), " ", "") }

// AnySquashMatch reports whether a hit's title is the query, ignoring spaces and a leading "The".
func AnySquashMatch(hits []Hit, query string) bool {
	q := Normalize(query)
	keys := map[string]bool{Squash(q): true, Squash(strings.TrimPrefix(q, "the ")): true}
	for _, h := range hits {
		for _, part := range titleParts(h.Name) {
			n := Normalize(part)
			if keys[Squash(n)] || keys[Squash(strings.TrimPrefix(n, "the "))] {
				return true
			}
		}
	}
	return false
}

// BestHit returns the index of a hit that clearly matches the query, or -1 when the
// user should choose. A hit is clear when its title matches (spaces, case, punctuation
// and "The" aside; or one part of a "Name: Title" title) and, when a year is known, its
// year too, and no other hit does; or failing that, it's the one title a letter or two
// off. Being the only result isn't enough: a source can return one unrelated film.
func BestHit(hits []Hit, query string, year int) int {
	q := Normalize(query)
	qNoThe := strings.TrimPrefix(q, "the ")
	sameAs := func(name string) bool {
		n := Normalize(name)
		return n == q || strings.TrimPrefix(n, "the ") == qNoThe || Squash(n) == Squash(q) || Squash(strings.TrimPrefix(n, "the ")) == Squash(qNoThe)
	}
	pick := func(whole bool) int {
		match := -1
		for i, h := range hits {
			same := false
			if whole {
				same = sameAs(h.Name)
				if !same && h.Extra != "" {
					for _, alt := range strings.Split(h.Extra, " / ") {
						if Normalize(alt) == q {
							same = true
						}
					}
				}
			} else {
				// one part of "Name: Title" ("Star Wars: The Empire Strikes Back" is "The Empire Strikes Back"), only
				// when no whole title matches
				for _, part := range titleParts(h.Name)[1:] {
					same = same || sameAs(part)
				}
			}
			if !same {
				continue
			}
			if year > 0 && h.Year > 0 && abs(h.Year-year) > 1 {
				continue
			}
			if match >= 0 {
				if year > 0 && hits[match].Year != year && h.Year == year {
					match = i
					continue
				}
				if year > 0 && hits[match].Year == year {
					continue
				}
				return -2 // two equally good matches
			}
			match = i
		}
		return match
	}
	match := pick(true)
	if match == -1 {
		match = pick(false)
	}
	if match == -1 {
		match = nearHit(hits, q, year)
	}
	if match < 0 {
		return -1
	}
	return match
}

// titleParts: a title, and the parts either side of its first colon or " - ", when it has one.
func titleParts(name string) []string {
	parts := []string{name}
	for _, sep := range []string{": ", " - "} {
		if a, b, ok := strings.Cut(name, sep); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(b) != "" {
			parts = append(parts, a, b)
			break
		}
	}
	return parts
}

// nearHit accepts a title a letter or two off ("casinoroyal" -> "Casino Royale",
// "godfathr" -> "The Godfather") when exactly one result is that close.
func nearHit(hits []Hit, q string, year int) int {
	sq := Squash(strings.TrimPrefix(q, "the "))
	if len(sq) < 6 { // "cats" and "cars" are different films
		return -1
	}
	allowed := 1
	if len(sq) >= 9 {
		allowed = 2
	}
	// the closest; several equally close results all with the same title (one film listed
	// twice, or a remake) go by the source's own order, or the year in the file name
	match, dist := -1, allowed+1
	tie := false
	for i, h := range hits {
		if year > 0 && h.Year > 0 && abs(h.Year-year) > 1 {
			continue
		}
		n := Squash(strings.TrimPrefix(Normalize(h.Name), "the "))
		if n == "" {
			continue
		}
		d := EditDistance(n, sq)
		switch {
		case d > allowed:
		case d < dist:
			match, dist, tie = i, d, false
		case d == dist:
			if Squash(strings.TrimPrefix(Normalize(hits[match].Name), "the ")) != n {
				tie = true // two different titles equally close: let the user pick
			} else if year > 0 && hits[match].Year != year && h.Year == year {
				match = i
			}
		}
	}
	if tie {
		return -1
	}
	return match
}

// AnyClose: whether any result is the title asked for or within a letter or two of it.
func AnyClose(hits []Hit, query string) bool {
	if AnySquashMatch(hits, query) {
		return true
	}
	sq := Squash(strings.TrimPrefix(Normalize(query), "the "))
	allowed := 1
	if len(sq) >= 9 {
		allowed = 2
	}
	if len(sq) < 6 {
		allowed = 0
	}
	for _, h := range hits {
		n := Squash(strings.TrimPrefix(Normalize(h.Name), "the "))
		if n != "" && EditDistance(n, sq) <= allowed {
			return true
		}
	}
	return false
}

// EditDistance counts the letters added, dropped, changed or swapped to turn a into b.
func EditDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if abs(len(ra)-len(rb)) > 3 {
		return 4
	}
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
