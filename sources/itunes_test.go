package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeITunes answers like itunes.apple.com, with replies shaped as Apple documents them.
func fakeITunes(t *testing.T) func() {
	t.Helper()
	mux := http.NewServeMux()
	send := func(w http.ResponseWriter, items ...map[string]any) {
		json.NewEncoder(w).Encode(map[string]any{"resultCount": len(items), "results": items})
	}
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("entity") {
		case "tvSeason":
			send(w,
				map[string]any{"wrapperType": "collection", "collectionType": "TV Season", "artistId": 111, "collectionId": 201, "artistName": "Friends", "collectionName": "Friends, Season 1", "releaseDate": "1994-09-22T07:00:00Z", "primaryGenreName": "Comedy"},
				map[string]any{"wrapperType": "collection", "collectionType": "TV Season", "artistId": 111, "collectionId": 202, "artistName": "Friends", "collectionName": "Friends, Season 2", "releaseDate": "1995-09-21T07:00:00Z", "primaryGenreName": "Comedy"},
				map[string]any{"wrapperType": "collection", "collectionType": "TV Season", "artistId": 999, "collectionId": 301, "artistName": "Friends with Benefits", "collectionName": "Friends with Benefits, Season 1", "releaseDate": "2011-08-09T07:00:00Z"})
		case "album":
			send(w,
				map[string]any{"wrapperType": "collection", "collectionId": 51, "artistName": "Radiohead", "collectionName": "OK Computer", "trackCount": 12, "releaseDate": "1997-05-21T07:00:00Z", "primaryGenreName": "Alternative"},
				map[string]any{"wrapperType": "collection", "collectionId": 52, "artistName": "Radiohead", "collectionName": "OK Computer OKNOTOK 1997 2017", "trackCount": 23, "releaseDate": "2017-06-23T07:00:00Z", "primaryGenreName": "Alternative"})
		case "song":
			send(w,
				map[string]any{"wrapperType": "track", "kind": "song", "trackId": 71, "trackName": "Angel", "artistName": "Massive Attack", "collectionName": "Mezzanine", "releaseDate": "1998-04-20T07:00:00Z", "trackNumber": 1},
				map[string]any{"wrapperType": "track", "kind": "song", "trackId": 72, "trackName": "Angel", "artistName": "Sarah McLachlan", "collectionName": "Surfacing", "releaseDate": "1997-07-15T07:00:00Z", "trackNumber": 9},
				map[string]any{"wrapperType": "track", "kind": "song", "trackId": 73, "trackName": "Angel", "artistName": "Sarah McLachlan", "collectionName": "Surfacing", "releaseDate": "1997-07-15T07:00:00Z", "trackNumber": 9})
		case "movie":
			send(w, map[string]any{"wrapperType": "track", "kind": "feature-movie", "trackId": 81, "trackName": "Heat", "releaseDate": "1995-12-15T08:00:00Z", "primaryGenreName": "Action & Adventure", "shortDescription": "A crew of thieves."})
		default:
			send(w)
		}
	})
	mux.HandleFunc("/lookup", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("id") + "|" + q.Get("entity") {
		case "111|tvSeason":
			send(w,
				map[string]any{"wrapperType": "artist", "artistType": "TV Show", "artistId": 111, "artistName": "Friends"},
				map[string]any{"wrapperType": "collection", "artistId": 111, "collectionId": 202, "artistName": "Friends", "collectionName": "Friends, Season 2", "releaseDate": "1995-09-21T07:00:00Z"},
				map[string]any{"wrapperType": "collection", "artistId": 111, "collectionId": 201, "artistName": "Friends", "collectionName": "Friends, Season 1", "releaseDate": "1994-09-22T07:00:00Z"},
				map[string]any{"wrapperType": "collection", "artistId": 111, "collectionId": 211, "artistName": "Friends", "collectionName": "Friends, Season 1 (HD)", "releaseDate": "1994-09-22T07:00:00Z"})
		case "201|tvEpisode":
			send(w,
				map[string]any{"wrapperType": "collection", "collectionId": 201},
				map[string]any{"wrapperType": "track", "kind": "tv-episode", "trackNumber": 1, "trackName": "The One Where Monica Gets a Roommate", "releaseDate": "1994-09-22T07:00:00Z"},
				map[string]any{"wrapperType": "track", "kind": "tv-episode", "trackNumber": 2, "trackName": "The One with the Sonogram at the End", "releaseDate": "1994-09-29T07:00:00Z"})
		case "202|tvEpisode":
			send(w,
				map[string]any{"wrapperType": "collection", "collectionId": 202},
				map[string]any{"wrapperType": "track", "kind": "tv-episode", "trackNumber": 1, "trackName": "The One with Ross's New Girlfriend", "releaseDate": "1995-09-21T07:00:00Z"})
		case "51|song":
			send(w,
				map[string]any{"wrapperType": "collection", "collectionId": 51, "artistName": "Radiohead", "collectionName": "OK Computer", "releaseDate": "1997-05-21T07:00:00Z", "primaryGenreName": "Alternative"},
				map[string]any{"wrapperType": "track", "kind": "song", "trackName": "Paranoid Android", "trackNumber": 2, "discNumber": 1, "discCount": 1, "artistName": "Radiohead"},
				map[string]any{"wrapperType": "track", "kind": "song", "trackName": "Airbag", "trackNumber": 1, "discNumber": 1, "discCount": 1, "artistName": "Radiohead"})
		case "71|":
			send(w, map[string]any{"wrapperType": "track", "kind": "song", "trackId": 71, "trackName": "Angel", "artistName": "Massive Attack", "collectionName": "Mezzanine", "releaseDate": "1998-04-20T07:00:00Z", "primaryGenreName": "Electronic", "trackNumber": 1, "discNumber": 1})
		default:
			send(w)
		}
	})
	srv := httptest.NewServer(mux)
	oldBase, oldGap := ITunesBase, itunesLim.gap
	ITunesBase, itunesLim.gap = srv.URL, time.Millisecond
	return func() { srv.Close(); ITunesBase, itunesLim.gap = oldBase, oldGap }
}

func TestITunes(t *testing.T) {
	defer fakeITunes(t)()
	ctx := context.Background()
	it := ITunes{}

	shows, err := it.SearchShows(ctx, "Friends", 0)
	if err != nil || len(shows) != 2 || shows[0].ID != "111" || shows[0].Name != "Friends" || shows[0].Year != 1994 {
		t.Fatalf("SearchShows: %v %+v", err, shows)
	}
	if BestHit(shows, "Friends", 0) != 0 {
		t.Fatal("Friends should be picked over Friends with Benefits")
	}
	sh, err := it.GetShow(ctx, "111")
	if err != nil || sh.Name != "Friends" || len(sh.Episodes) != 3 {
		t.Fatalf("GetShow: %v %+v", err, sh)
	}
	if e := sh.Episodes[2]; e.Season != 2 || e.Number != 1 || e.Absolute != 3 || e.AirDate != "1995-09-21" {
		t.Fatalf("episode order/numbering: %+v", sh.Episodes)
	}

	albums, err := it.SearchAlbums(ctx, "OK Computer", "Radiohead", 12)
	if err != nil || len(albums) != 2 || albums[0].ID != "51" {
		t.Fatalf("SearchAlbums: %v %+v", err, albums)
	}
	alb, err := it.GetAlbum(ctx, "51")
	if err != nil || alb.Title != "OK Computer" || alb.Year != 1997 || alb.Genre != "Alternative" || len(alb.Tracks) != 2 || alb.Tracks[0].Title != "Airbag" {
		t.Fatalf("GetAlbum: %v %+v", err, alb)
	}

	recs, err := it.SearchRecordings(ctx, "Angel", "")
	if err != nil || len(recs) != 2 || recs[0].Extra != "Massive Attack" || recs[1].Extra != "Sarah McLachlan" {
		t.Fatalf("SearchRecordings (duplicates should collapse): %v %+v", err, recs)
	}
	rec, err := it.GetRecording(ctx, "71")
	if err != nil || rec.Artist != "Massive Attack" || rec.Genre != "Electronic" || rec.Track != 1 || rec.Releases[0].Title != "Mezzanine" {
		t.Fatalf("GetRecording: %v %+v", err, rec)
	}

	movies, err := it.SearchMovies(ctx, "Heat", 1995)
	if err != nil || len(movies) != 1 || movies[0].Name != "Heat" || movies[0].Year != 1995 {
		t.Fatalf("SearchMovies: %v %+v", err, movies)
	}
	if cleanAlbum("Creep - Single") != "Creep" || cleanAlbum("My Iron Lung - EP") != "My Iron Lung" {
		t.Fatal("store suffixes not removed")
	}
}
