package sources

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDeezer(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		js := func(v any) { json.NewEncoder(w).Encode(v) }
		switch {
		case r.URL.Path == "/search/album":
			queries = append(queries, r.URL.Query().Get("q"))
			js(map[string]any{"data": []any{
				map[string]any{"id": 1, "title": "Discovery (Live)", "nb_tracks": 9, "record_type": "album", "artist": map[string]any{"name": "Daft Punk"}},
				map[string]any{"id": 302127, "title": "Discovery", "nb_tracks": 14, "record_type": "album", "artist": map[string]any{"name": "Daft Punk"}},
			}, "total": 2})
		case r.URL.Path == "/album/302127":
			js(map[string]any{"id": 302127, "title": "Discovery", "release_date": "2001-03-07", "nb_tracks": 3,
				"genres": map[string]any{"data": []any{map[string]any{"name": "Dance"}}}, "artist": map[string]any{"name": "Daft Punk"}, "record_type": "album"})
		case r.URL.Path == "/album/302127/tracks":
			if r.URL.Query().Get("index") == "0" {
				js(map[string]any{"data": []any{
					map[string]any{"id": 3135553, "title": "One More Time", "track_position": 1, "disk_number": 1, "artist": map[string]any{"name": "Daft Punk"}},
					map[string]any{"id": 3135555, "title": "Digital Love", "track_position": 3, "disk_number": 1, "artist": map[string]any{"name": "Daft Punk"}},
				}, "total": 3, "next": "https://api.deezer.com/album/302127/tracks?index=2"})
			} else {
				js(map[string]any{"data": []any{map[string]any{"id": 3135554, "title": "Aerodynamic", "track_position": 2, "disk_number": 1, "artist": map[string]any{"name": "Daft Punk"}}}, "total": 3})
			}
		case r.URL.Path == "/track/3135556":
			js(map[string]any{"id": 3135556, "title": "Harder Better Faster Stronger", "track_position": 4, "disk_number": 1, "release_date": "2001-03-07",
				"artist": map[string]any{"name": "Daft Punk"}, "album": map[string]any{"id": 302127, "title": "Discovery"}})
		case r.URL.Path == "/album/999":
			js(map[string]any{"error": map[string]any{"type": "DataException", "message": "no data", "code": 800}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := DeezerBase
	DeezerBase = srv.URL
	defer func() { DeezerBase = old }()
	deezerLim.gap = time.Millisecond
	ctx := context.Background()
	d := Deezer{}
	hits, err := d.SearchAlbums(ctx, "Discovery", "Daft Punk", 14)
	if err != nil || len(hits) != 2 || hits[0].ID != "302127" || hits[0].Extra != "Daft Punk" {
		t.Fatalf("search: %v %+v", err, hits)
	}
	if queries[0] != `artist:"Daft Punk" album:"Discovery"` {
		t.Errorf("query: %q", queries[0])
	}
	a, err := d.GetAlbum(ctx, "302127")
	if err != nil || a.Year != 2001 || a.Genre != "Dance" || len(a.Tracks) != 3 || a.Tracks[1].Title != "Aerodynamic" || a.Tracks[2].Number != 3 {
		t.Fatalf("album: %v %+v", err, a)
	}
	rec, err := d.GetRecording(ctx, "3135556")
	if err != nil || rec.Track != 4 || rec.Genre != "Dance" || rec.Releases[0].Title != "Discovery" || rec.Releases[0].Year != 2001 {
		t.Errorf("recording: %v %+v", err, rec)
	}
	if _, err := d.GetAlbum(ctx, "999"); err == nil || !strings.Contains(err.Error(), "no album 999") {
		t.Errorf("missing album: %v", err)
	}
}

func TestAniListAndKitsu(t *testing.T) {
	var gql []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		js := func(v any) { json.NewEncoder(w).Encode(v) }
		if r.URL.Path == "/graphql" {
			var body map[string]any
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &body)
			gql = append(gql, body)
			if strings.Contains(body["query"].(string), "Page(") {
				js(map[string]any{"data": map[string]any{"Page": map[string]any{"media": []any{
					map[string]any{"id": 1, "title": map[string]any{"romaji": "Cowboy Bebop", "english": "Cowboy Bebop"}, "format": "TV", "episodes": 26, "startDate": map[string]any{"year": 1998}, "description": "Bounty hunters."},
					map[string]any{"id": 5, "title": map[string]any{"romaji": "Cowboy Bebop: Tengoku no Tobira", "english": "Cowboy Bebop: The Movie"}, "format": "MOVIE", "episodes": 1, "startDate": map[string]any{"year": 2001}},
				}}}})
				return
			}
			js(map[string]any{"data": map[string]any{"Media": map[string]any{"id": 1, "title": map[string]any{"romaji": "Cowboy Bebop", "english": "Cowboy Bebop"},
				"episodes": 3, "startDate": map[string]any{"year": 1998}, "nextAiringEpisode": nil,
				"streamingEpisodes": []any{map[string]any{"title": "Episode 2 - Stray Dog Strut"}, map[string]any{"title": "Episode 1 - Asteroid Blues"}},
				"airingSchedule":    map[string]any{"nodes": []any{map[string]any{"episode": 1, "airingAt": 892252800}}}}}})
			return
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/anime":
			if r.URL.Query().Get("filter[text]") != "cowboy bebop" || r.URL.Query().Get("filter[subtype]") != "TV,ONA,OVA,special" {
				t.Errorf("kitsu search: %v", r.URL.Query())
			}
			js(map[string]any{"data": []any{map[string]any{"id": "1", "attributes": map[string]any{"canonicalTitle": "Cowboy Bebop", "titles": map[string]any{"en": "Cowboy Bebop"},
				"startDate": "1998-04-03", "episodeCount": 26, "subtype": "TV", "synopsis": "In the year 2071..."}}}})
		case "/anime/1":
			js(map[string]any{"data": map[string]any{"id": "1", "attributes": map[string]any{"canonicalTitle": "Cowboy Bebop", "titles": map[string]any{"en_jp": "Cowboy Bebop"}, "startDate": "1998-04-03"}}})
		case "/anime/1/episodes":
			if r.URL.Query().Get("page[offset]") == "0" {
				js(map[string]any{"data": []any{
					map[string]any{"id": "101", "attributes": map[string]any{"canonicalTitle": "Asteroid Blues", "titles": map[string]any{"en_us": "Asteroid Blues"}, "number": 1, "airdate": "1998-10-24", "length": 24}},
					map[string]any{"id": "102", "attributes": map[string]any{"canonicalTitle": "Stray Dog Strut", "titles": map[string]any{}, "number": 2, "airdate": "1998-10-31"}},
				}, "links": map[string]any{"next": "x"}})
			} else {
				js(map[string]any{"data": []any{map[string]any{"id": "103", "attributes": map[string]any{"canonicalTitle": "Honky Tonk Women", "number": 3}}}, "links": map[string]any{}})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldA, oldK := AniListURL, KitsuBase
	AniListURL, KitsuBase = srv.URL+"/graphql", srv.URL
	defer func() { AniListURL, KitsuBase = oldA, oldK }()
	anilistLim.gap, kitsuLim.gap = time.Millisecond, time.Millisecond
	ctx := context.Background()

	hits, err := AniList{}.SearchShows(ctx, "cowboy bebop", 1998)
	if err != nil || len(hits) != 2 || hits[0].Name != "Cowboy Bebop" || hits[0].Year != 1998 || !strings.Contains(hits[0].Overview, "26 episodes") {
		t.Fatalf("anilist search: %v %+v", err, hits)
	}
	if f := gql[0]["variables"].(map[string]any)["formats"].([]any); len(f) != 5 || f[0] != "TV" {
		t.Errorf("formats: %v", f)
	}
	sh, err := AniList{}.GetShow(ctx, "1")
	if err != nil || len(sh.Episodes) != 3 || sh.Episodes[0].Title != "Asteroid Blues" || sh.Episodes[1].Title != "Stray Dog Strut" || sh.Episodes[2].Title != "" ||
		sh.Episodes[0].AirDate != "1998-04-11" || sh.Episodes[2].Absolute != 3 {
		t.Errorf("anilist show: %v %+v", err, sh)
	}
	AniList{}.SearchMovies(ctx, "cowboy bebop", 0)
	if f := gql[len(gql)-1]["variables"].(map[string]any)["formats"].([]any); len(f) != 1 || f[0] != "MOVIE" {
		t.Errorf("movie formats: %v", f)
	}

	hits, err = Kitsu{}.SearchShows(ctx, "cowboy bebop", 0)
	if err != nil || len(hits) != 1 || hits[0].Name != "Cowboy Bebop" || hits[0].Year != 1998 {
		t.Fatalf("kitsu search: %v %+v", err, hits)
	}
	sh, err = Kitsu{}.GetShow(ctx, "1")
	if err != nil || sh.Year != 1998 || len(sh.Episodes) != 3 || sh.Episodes[1].Title != "Stray Dog Strut" || sh.Episodes[0].Runtime != 24 || sh.Episodes[2].Number != 3 {
		t.Errorf("kitsu show: %v %+v", err, sh)
	}
}
