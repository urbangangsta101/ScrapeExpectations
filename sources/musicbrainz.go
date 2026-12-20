package sources

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
)

// MusicBrainz looks up albums on musicbrainz.org. No key needed, but no more than one
// request a second.
type MusicBrainz struct{ Contact string }

var mbLim = &limiter{gap: 1100 * time.Millisecond}

// Album is a looked-up release with its tracks.
type Album struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Year   int     `json:"year"`
	Genre  string  `json:"genre"`
	Discs  int     `json:"discs"`
	Tracks []Track `json:"tracks"`
}

// Track is one track of an album.
type Track struct {
	Disc   int    `json:"disc"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}

func (m MusicBrainz) get(ctx context.Context, path string, q url.Values, v any) error {
	q.Set("fmt", "json")
	ua := UserAgent
	if c := strings.TrimSpace(m.Contact); c != "" {
		ua += " ( " + c + " )"
	} else {
		ua += " ( personal file renamer )"
	}
	return getJSON(ctx, request{url: "https://musicbrainz.org/ws/2" + path + "?" + q.Encode(), lim: mbLim,
		headers: map[string]string{"User-Agent": ua}}, v)
}

type mbCredit []struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
}

func (c mbCredit) String() string {
	var b strings.Builder
	for _, x := range c {
		b.WriteString(x.Name + x.JoinPhrase)
	}
	return strings.TrimSpace(b.String())
}

// luceneEscape escapes characters that have meaning in a MusicBrainz search query.
func luceneEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`+-&|!(){}[]^"~*?:\/`, r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// SearchAlbums finds releases by album title and artist.
func (m MusicBrainz) SearchAlbums(ctx context.Context, album, artist string, trackCount int) ([]Hit, error) {
	parts := []string{}
	if album != "" {
		parts = append(parts, `release:"`+luceneEscape(album)+`"`)
	}
	if artist != "" {
		parts = append(parts, `artist:"`+luceneEscape(artist)+`"`)
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("need an album or artist name to search")
	}
	var res struct {
		Releases []struct {
			ID      string   `json:"id"`
			Score   int      `json:"score"`
			Title   string   `json:"title"`
			Date    string   `json:"date"`
			Country string   `json:"country"`
			Count   int      `json:"track-count"`
			Credit  mbCredit `json:"artist-credit"`
			Media   []struct {
				Format string `json:"format"`
			} `json:"media"`
			Disambiguation string `json:"disambiguation"`
		} `json:"releases"`
	}
	if err := m.get(ctx, "/release/", url.Values{"query": {strings.Join(parts, " AND ")}, "limit": {"25"}}, &res); err != nil {
		return nil, err
	}
	type ranked struct {
		h     Hit
		score int
	}
	var list []ranked
	for _, r := range res.Releases {
		formats := []string{}
		for _, md := range r.Media {
			if md.Format != "" && (len(formats) == 0 || formats[len(formats)-1] != md.Format) {
				formats = append(formats, md.Format)
			}
		}
		info := []string{fmt.Sprintf("%d tracks", r.Count)}
		if len(formats) > 0 {
			info = append(info, strings.Join(formats, "+"))
		}
		if r.Country != "" {
			info = append(info, r.Country)
		}
		if r.Date != "" {
			info = append(info, r.Date)
		}
		if r.Disambiguation != "" {
			info = append(info, r.Disambiguation)
		}
		h := Hit{ID: r.ID, Name: r.Title, Year: yearOf(r.Date), Extra: r.Credit.String(), Overview: strings.Join(info, " · ")}
		s := r.Score
		if trackCount > 0 && r.Count == trackCount {
			s += 50
		}
		list = append(list, ranked{h, s})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	hits := []Hit{}
	for _, x := range list {
		hits = append(hits, x.h)
	}
	return hits, nil
}

// GetAlbum fetches a release with its tracks, year and genre.
func (m MusicBrainz) GetAlbum(ctx context.Context, id string) (*Album, error) {
	var r struct {
		ID     string   `json:"id"`
		Title  string   `json:"title"`
		Date   string   `json:"date"`
		Credit mbCredit `json:"artist-credit"`
		Genres []mbTag  `json:"genres"`
		Group  struct {
			ID        string  `json:"id"`
			FirstDate string  `json:"first-release-date"`
			Genres    []mbTag `json:"genres"`
		} `json:"release-group"`
		Media []struct {
			Position int `json:"position"`
			Tracks   []struct {
				Position int      `json:"position"`
				Title    string   `json:"title"`
				Credit   mbCredit `json:"artist-credit"`
			} `json:"tracks"`
		} `json:"media"`
	}
	inc := "recordings+artist-credits+genres+release-groups"
	if err := m.get(ctx, "/release/"+url.PathEscape(id), url.Values{"inc": {inc}}, &r); err != nil {
		return nil, err
	}
	a := &Album{ID: r.ID, Title: r.Title, Artist: r.Credit.String(), Discs: len(r.Media)}
	a.Year = yearOf(r.Group.FirstDate)
	if a.Year == 0 {
		a.Year = yearOf(r.Date)
	}
	genres := r.Genres
	if len(genres) == 0 {
		genres = r.Group.Genres
	}
	if len(genres) == 0 && r.Group.ID != "" {
		var g struct {
			Genres []mbTag `json:"genres"`
		}
		if err := m.get(ctx, "/release-group/"+url.PathEscape(r.Group.ID), url.Values{"inc": {"genres"}}, &g); err == nil {
			genres = g.Genres
		}
	}
	a.Genre = topGenre(genres)
	for _, md := range r.Media {
		for _, t := range md.Tracks {
			artist := t.Credit.String()
			if artist == "" {
				artist = a.Artist
			}
			a.Tracks = append(a.Tracks, Track{Disc: md.Position, Number: t.Position, Title: t.Title, Artist: artist})
		}
	}
	return a, nil
}

type mbTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func topGenre(g []mbTag) string {
	if len(g) == 0 {
		return ""
	}
	sort.SliceStable(g, func(i, j int) bool { return g[i].Count > g[j].Count })
	return titleCase(g[0].Name)
}

// titleCase turns "alternative rock" into "Alternative Rock" and "hip hop" into "Hip Hop".
func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		for k := 1; k < len(r); k++ {
			if r[k-1] == '-' || r[k-1] == '&' {
				r[k] = unicode.ToUpper(r[k])
			}
		}
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
