package sources

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// Recording is a single track (a MusicBrainz "recording"), with the releases it appears on.
type Recording struct {
	ID       string
	Title    string
	Artist   string
	Genre    string
	Track    int // track number, when the source knows it (iTunes does)
	Disc     int
	Releases []RecRelease
}

// RecRelease is one album a recording appears on.
type RecRelease struct {
	Title string
	Year  int
	Type  string // Album, Single, Compilation…
}

// SearchRecordings finds individual tracks by title (and optionally artist). This is
// what "Fix match" uses for music: two different songs with the same name come back
// as separate recordings with their own artists and albums.
func (m MusicBrainz) SearchRecordings(ctx context.Context, title, artist string) ([]Hit, error) {
	parts := []string{}
	if title != "" {
		parts = append(parts, `recording:"`+luceneEscape(title)+`"`)
	}
	if artist != "" {
		parts = append(parts, `artist:"`+luceneEscape(artist)+`"`)
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("need a song title to search")
	}
	var res struct {
		Recordings []struct {
			ID       string   `json:"id"`
			Score    int      `json:"score"`
			Title    string   `json:"title"`
			Credit   mbCredit `json:"artist-credit"`
			Releases []struct {
				Title string `json:"title"`
				Date  string `json:"date"`
				Group struct {
					PrimaryType string `json:"primary-type"`
				} `json:"release-group"`
			} `json:"releases"`
		} `json:"recordings"`
	}
	if err := m.get(ctx, "/recording/", url.Values{"query": {strings.Join(parts, " AND ")}, "limit": {"25"}}, &res); err != nil {
		return nil, err
	}
	hits := []Hit{}
	seen := map[string]bool{}
	for _, r := range res.Recordings {
		artistName := r.Credit.String()
		// one line per recording+artist; the same song on many albums is collapsed
		key := strings.ToLower(r.Title + "|" + artistName)
		if seen[key] {
			continue
		}
		seen[key] = true
		h := Hit{ID: r.ID, Name: r.Title, Extra: artistName}
		albums := []string{}
		for _, rel := range r.Releases {
			if rel.Group.PrimaryType == "Single" && len(r.Releases) > 1 {
				continue
			}
			label := rel.Title
			if y := yearOf(rel.Date); y > 0 {
				label += fmt.Sprintf(" (%d)", y)
				if h.Year == 0 {
					h.Year = y
				}
			}
			if len(albums) < 3 && label != "" {
				albums = append(albums, label)
			}
		}
		h.Overview = strings.Join(albums, " · ")
		hits = append(hits, h)
	}
	return hits, nil
}

// GetRecording fetches a track's artist, genre and the albums it appears on, so the
// chosen match can fill in Album, Year and Genre.
func (m MusicBrainz) GetRecording(ctx context.Context, id string) (*Recording, error) {
	var r struct {
		ID       string   `json:"id"`
		Title    string   `json:"title"`
		Credit   mbCredit `json:"artist-credit"`
		Genres   []mbTag  `json:"genres"`
		Releases []struct {
			Title  string `json:"title"`
			Date   string `json:"date"`
			Status string `json:"status"`
			Group  struct {
				PrimaryType string  `json:"primary-type"`
				FirstDate   string  `json:"first-release-date"`
				Genres      []mbTag `json:"genres"`
			} `json:"release-group"`
		} `json:"releases"`
	}
	if err := m.get(ctx, "/recording/"+url.PathEscape(id), url.Values{"inc": {"artist-credits+releases+release-groups+genres"}}, &r); err != nil {
		return nil, err
	}
	rec := &Recording{ID: r.ID, Title: r.Title, Artist: r.Credit.String(), Genre: topGenre(r.Genres)}
	// prefer official albums over singles/compilations and bootlegs
	type scored struct {
		rel   RecRelease
		score int
	}
	var list []scored
	for _, rel := range r.Releases {
		y := yearOf(rel.Group.FirstDate)
		if y == 0 {
			y = yearOf(rel.Date)
		}
		s := 0
		switch rel.Group.PrimaryType {
		case "Album":
			s += 10
		case "Single":
			s -= 5
		}
		if rel.Status == "Official" {
			s += 3
		}
		if rec.Genre == "" {
			rec.Genre = topGenre(rel.Group.Genres)
		}
		list = append(list, scored{RecRelease{Title: rel.Title, Year: y, Type: rel.Group.PrimaryType}, s})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	for _, x := range list {
		rec.Releases = append(rec.Releases, x.rel)
	}
	return rec, nil
}
