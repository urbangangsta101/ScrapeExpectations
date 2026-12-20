package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Deezer: music, no key needed (its public catalogue API allows about 50 requests per
// 5 seconds; we stay well under that).

var (
	DeezerBase = "https://api.deezer.com"
	deezerLim  = &limiter{gap: 250 * time.Millisecond}
)

type Deezer struct{}

type deezerErr struct {
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

type dzArtist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type dzAlbum struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	Artist      dzArtist `json:"artist"`
	NbTracks    int      `json:"nb_tracks"`
	RecordType  string   `json:"record_type"`
	ReleaseDate string   `json:"release_date"`
	Genres      struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	} `json:"genres"`
}

type dzTrack struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	Position    int      `json:"track_position"`
	Disc        int      `json:"disk_number"`
	ReleaseDate string   `json:"release_date"`
	Artist      dzArtist `json:"artist"`
	Album       dzAlbum  `json:"album"`
}

// get fetches a Deezer path; Deezer reports errors inside a normal reply.
func (Deezer) get(ctx context.Context, path string, q url.Values, v any) error {
	u := DeezerBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	b, err := fetch(ctx, request{url: u, lim: deezerLim})
	if err != nil {
		return err
	}
	var e deezerErr
	if json.Unmarshal(b, &e) == nil && e.Error != nil {
		if e.Error.Code == 800 { // "no data"
			return errNotFound
		}
		if e.Error.Code == 4 { // quota
			return fmt.Errorf("Deezer says too many requests; wait a few seconds and try again")
		}
		return fmt.Errorf("Deezer: %s", e.Error.Message)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("unexpected reply from Deezer: %v", err)
	}
	return nil
}

// dzQuery builds Deezer's advanced search: artist:"..." album:"...".
func dzQuery(parts map[string]string, free string) string {
	var q []string
	for _, k := range []string{"artist", "album", "track"} {
		if v := strings.TrimSpace(parts[k]); v != "" {
			q = append(q, k+`:"`+strings.ReplaceAll(v, `"`, "")+`"`)
		}
	}
	if len(q) == 0 {
		return strings.TrimSpace(free)
	}
	return strings.Join(q, " ")
}

func (d Deezer) SearchAlbums(ctx context.Context, album, artist string, trackCount int) ([]Hit, error) {
	if strings.TrimSpace(album+artist) == "" {
		return nil, fmt.Errorf("need an album or artist name to search")
	}
	var res struct {
		Data []dzAlbum `json:"data"`
	}
	q := dzQuery(map[string]string{"album": album, "artist": artist}, "")
	if err := d.get(ctx, "/search/album", url.Values{"q": {q}, "limit": {"25"}}, &res); err != nil && err != errNotFound {
		return nil, err
	}
	if len(res.Data) == 0 && album != "" && artist != "" { // loose search as a fallback
		d.get(ctx, "/search/album", url.Values{"q": {album + " " + artist}, "limit": {"25"}}, &res)
	}
	type ranked struct {
		h     Hit
		score int
	}
	var list []ranked
	for i, a := range res.Data {
		info := []string{fmt.Sprintf("%d tracks", a.NbTracks)}
		if a.RecordType != "" && a.RecordType != "album" {
			info = append(info, a.RecordType)
		}
		score := 100 - i
		if trackCount > 0 && a.NbTracks == trackCount {
			score += 50
		}
		if Normalize(a.Title) == Normalize(album) {
			score += 30
		}
		list = append(list, ranked{Hit{ID: strconv.FormatInt(a.ID, 10), Name: a.Title, Extra: a.Artist.Name, Overview: strings.Join(info, " · ")}, score})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	hits := []Hit{}
	for _, r := range list {
		hits = append(hits, r.h)
	}
	return hits, nil
}

func (d Deezer) GetAlbum(ctx context.Context, id string) (*Album, error) {
	var al dzAlbum
	if err := d.get(ctx, "/album/"+url.PathEscape(id), nil, &al); err != nil {
		if err == errNotFound {
			return nil, fmt.Errorf("Deezer has no album %s", id)
		}
		return nil, err
	}
	a := &Album{ID: id, Title: al.Title, Artist: al.Artist.Name, Year: yearOf(al.ReleaseDate), Discs: 1}
	if len(al.Genres.Data) > 0 {
		a.Genre = al.Genres.Data[0].Name
	}
	for index := 0; index < 1000; {
		var page struct {
			Data  []dzTrack `json:"data"`
			Total int       `json:"total"`
			Next  string    `json:"next"`
		}
		if err := d.get(ctx, "/album/"+url.PathEscape(id)+"/tracks", url.Values{"index": {strconv.Itoa(index)}, "limit": {"100"}}, &page); err != nil {
			return nil, err
		}
		for _, t := range page.Data {
			disc := t.Disc
			if disc == 0 {
				disc = 1
			}
			if disc > a.Discs {
				a.Discs = disc
			}
			a.Tracks = append(a.Tracks, Track{Disc: disc, Number: t.Position, Title: t.Title, Artist: t.Artist.Name})
		}
		index += len(page.Data)
		if page.Next == "" || len(page.Data) == 0 {
			break
		}
	}
	if len(a.Tracks) == 0 {
		return nil, fmt.Errorf("Deezer has no tracks for this album")
	}
	sort.SliceStable(a.Tracks, func(i, j int) bool {
		if a.Tracks[i].Disc != a.Tracks[j].Disc {
			return a.Tracks[i].Disc < a.Tracks[j].Disc
		}
		return a.Tracks[i].Number < a.Tracks[j].Number
	})
	return a, nil
}

func (d Deezer) SearchRecordings(ctx context.Context, title, artist string) ([]Hit, error) {
	if strings.TrimSpace(title) == "" && strings.TrimSpace(artist) == "" { // an artist alone lists their songs
		return nil, fmt.Errorf("need a song title to search")
	}
	var res struct {
		Data []dzTrack `json:"data"`
	}
	q := dzQuery(map[string]string{"track": title, "artist": artist}, "")
	if err := d.get(ctx, "/search/track", url.Values{"q": {q}, "limit": {"50"}}, &res); err != nil && err != errNotFound {
		return nil, err
	}
	hits := []Hit{}
	seen := map[string]bool{}
	for _, t := range res.Data {
		key := strings.ToLower(t.Title + "|" + t.Artist.Name + "|" + t.Album.Title)
		if seen[key] {
			continue
		}
		seen[key] = true
		hits = append(hits, Hit{ID: strconv.FormatInt(t.ID, 10), Name: t.Title, Extra: t.Artist.Name, Overview: t.Album.Title, Single: Normalize(t.Album.Title) == Normalize(t.Title)})
	}
	return hits, nil
}

func (d Deezer) GetRecording(ctx context.Context, id string) (*Recording, error) {
	var t dzTrack
	if err := d.get(ctx, "/track/"+url.PathEscape(id), nil, &t); err != nil {
		if err == errNotFound {
			return nil, fmt.Errorf("Deezer has no track %s", id)
		}
		return nil, err
	}
	r := &Recording{ID: id, Title: t.Title, Artist: t.Artist.Name, Track: t.Position, Disc: t.Disc,
		Releases: []RecRelease{{Title: t.Album.Title, Year: yearOf(t.ReleaseDate), Type: "Album"}}}
	if Normalize(t.Album.Title) == Normalize(t.Title) {
		r.Releases[0].Type = "Single"
	}
	if t.Album.ID != 0 { // the genre is on the album
		var al dzAlbum
		if d.get(ctx, "/album/"+strconv.FormatInt(t.Album.ID, 10), nil, &al) == nil {
			if len(al.Genres.Data) > 0 {
				r.Genre = al.Genres.Data[0].Name
			}
			if y := yearOf(al.ReleaseDate); y > 0 {
				r.Releases[0].Year = y
			}
			if al.RecordType != "" {
				r.Releases[0].Type = strings.ToUpper(al.RecordType[:1]) + al.RecordType[1:]
			}
		}
	}
	return r, nil
}
