package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOpenSubtitles(t *testing.T) {
	var calls []string
	var dlAuth string
	downloads := 0
	mux := http.NewServeMux()
	sub := func(lang string, fileID int64, fps float64, hash, fpo, hi bool, files int, release string) map[string]any {
		fs := []map[string]any{}
		for i := 0; i < files; i++ {
			fs = append(fs, map[string]any{"file_id": fileID + int64(i), "cd_number": i + 1, "file_name": release + ".srt"})
		}
		return map[string]any{"id": "x", "type": "subtitle", "attributes": map[string]any{
			"language": lang, "download_count": 100, "hearing_impaired": hi, "fps": fps, "from_trusted": false,
			"foreign_parts_only": fpo, "ai_translated": false, "machine_translated": false, "moviehash_match": hash,
			"release": release, "nb_cd": files, "feature_details": map[string]any{"title": "Inglourious Basterds", "movie_name": "2009 - Inglourious Basterds"},
			"files": fs}}
	}
	mux.HandleFunc("/subtitles", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Api-Key") != "k" || !strings.HasPrefix(r.Header.Get("User-Agent"), "ScrapeExpectations v") {
			w.WriteHeader(401)
			json.NewEncoder(w).Encode(map[string]string{"message": "Invalid API key"})
			return
		}
		q := r.URL.Query()
		// parameters must arrive sorted, values in lower case
		keys := strings.Split(r.URL.RawQuery, "&")
		sorted := append([]string(nil), keys...)
		sort.Strings(sorted)
		if strings.Join(keys, "&") != strings.Join(sorted, "&") {
			t.Errorf("parameters not sorted: %s", r.URL.RawQuery)
		}
		calls = append(calls, "search:"+q.Get("moviehash")+q.Get("query")+"/s"+q.Get("season_number")+"e"+q.Get("episode_number")+"/p"+q.Get("page"))
		var data []any
		pages := 1
		switch {
		case q.Get("moviehash") == "0000000000000001": // a hash OpenSubtitles doesn't know
		case q.Get("moviehash") != "":
			pages = 2
			if q.Get("page") == "2" {
				data = []any{sub("de", 30, 23.976, false, false, false, 1, "Inglourious.Basterds.2009.German")}
			} else {
				data = []any{
					sub("en", 10, 23.976, true, false, false, 1, "Inglourious.Basterds.2009.1080p.BluRay"),
					sub("en", 11, 23.976, true, true, false, 1, "Inglourious.Basterds.2009.1080p.BluRay.FPO"),
					sub("fr", 12, 25, false, false, true, 1, "Inglourious.Basterds.2009.PAL"),
					sub("es", 13, 23.976, false, false, false, 2, "Inglourious.Basterds.2009.2CD"),
				}
			}
		case q.Get("query") != "":
			if q.Get("query") != strings.ToLower(q.Get("query")) {
				t.Errorf("title not lower case: %q", q.Get("query"))
			}
			feat := func(m map[string]any, title string, year int, show string, se, ep int) map[string]any {
				m["attributes"].(map[string]any)["feature_details"] = map[string]any{"title": title, "year": year, "parent_title": show, "season_number": se, "episode_number": ep}
				return m
			}
			switch q.Get("query") {
			case "the show": // loose: another show and another episode come back too
				data = []any{
					feat(sub("en", 40, 25, false, false, false, 1, "Show.S02E03"), "Ep 3", 2010, "The Show", 2, 3),
					feat(sub("en", 41, 25, false, false, false, 1, "Showgirls.S02E03"), "Ep", 2011, "The Showgirls", 2, 3),
					feat(sub("en", 42, 25, false, false, false, 1, "Show.S02E04"), "Ep 4", 2010, "The Show", 2, 4),
				}
			case "saving private ryan": // OpenSubtitles' title search is loose
				data = []any{
					feat(sub("en", 70, 23.976, false, false, false, 1, "The.Howling.1981.1080p"), "The Howling", 1981, "", 0, 0),
					feat(sub("en", 71, 23.976, false, false, false, 1, "Howling.II.1985"), "Howling II", 1985, "", 0, 0),
					feat(sub("en", 72, 23.976, false, false, false, 1, "Saving.Private.Ryan.1998.WEB"), "Saving Private Ryan", 1998, "", 0, 0),
					feat(sub("fr", 73, 23.976, false, false, false, 1, "Saving.Private.Ryan.1998.FR"), "Saving Private Ryan", 1998, "", 0, 0),
					feat(sub("en", 74, 23.976, false, false, false, 1, "Saving.Private.Ryan.1972"), "Saving Private Ryan", 1972, "", 0, 0),
				}
			}
		case q.Get("tmdb_id") == "1000":
			data = []any{sub("en", 80, 23.976, false, false, false, 1, "Anything.Goes"), sub("de", 81, 23.976, false, false, false, 1, "Ebenso")}
		case q.Get("parent_imdb_id") == "182576" && q.Get("season_number") == "2" && q.Get("episode_number") == "3":
			data = []any{sub("en", 90, 25, false, false, false, 1, "FG.S02E03")}
		}
		json.NewEncoder(w).Encode(map[string]any{"total_pages": pages, "total_count": len(data), "page": 1, "data": data})
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		if b["username"] != "me" || b["password"] != "secret" {
			w.WriteHeader(401)
			json.NewEncoder(w).Encode(map[string]any{"message": "Invalid username/password", "status": 401})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"token": "TOK", "status": 200})
	})
	var srv *httptest.Server
	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		dlAuth = r.Header.Get("Authorization")
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		downloads++
		if downloads > 2 {
			w.WriteHeader(406)
			json.NewEncoder(w).Encode(map[string]any{"message": "You have downloaded your allowed 2 subtitles for 24h", "remaining": 0, "reset_time": "5 hours"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"link": srv.URL + "/file/" + "10", "file_name": "x.srt", "remaining": 2 - downloads, "requests": downloads})
	})
	mux.HandleFunc("/file/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	oldBase, oldGap := OSBase, osLim.gap
	OSBase, osLim.gap = srv.URL, time.Millisecond
	defer func() { OSBase, osLim.gap = oldBase, oldGap }()
	ctx := context.Background()

	o := OpenSubtitles{Key: "k", AppVersion: "1.5.0"}
	ids := func(res []SubResult) string {
		var o []string
		for _, r := range res {
			o = append(o, strconv.FormatInt(r.FileID, 10))
		}
		return strings.Join(o, ",")
	}
	// hash results (5, over 2 pages) are kept as they are; the title search adds nothing here
	res, err := o.Search(ctx, SubQuery{Hash: "8E245D9679D31E12", Query: "Inglourious Basterds", Year: 2009})
	if err != nil || ids(res) != "10,11,12,13,30" {
		t.Fatalf("hash search: %v %s", err, ids(res))
	}
	if !res[0].HashMatch || !res[1].FPO || !res[2].HI || res[3].CDs != 2 || res[4].Language != "de" || res[0].FPS != 23.976 {
		t.Errorf("fields mapped wrong: %+v", res)
	}
	// a title search keeps only the film asked about, in its year (give or take one)
	res, _ = o.Search(ctx, SubQuery{Query: "Saving Private Ryan", Year: 1998})
	if ids(res) != "72,73" {
		t.Errorf("Saving Private Ryan: got %s, want 72,73", ids(res))
	}
	// with a database ID, that's what is searched, and the title isn't needed
	calls = nil
	res, _ = o.Search(ctx, SubQuery{Query: "whatever", Year: 1998, TMDbID: "1000"})
	if ids(res) != "80,81" || len(calls) != 1 {
		t.Errorf("tmdb id: %s %v", ids(res), calls)
	}
	res, _ = o.Search(ctx, SubQuery{Query: "Family Guy", Season: 2, Episode: 3, IMDbID: "tt0182576"})
	if ids(res) != "90" {
		t.Errorf("show imdb id: %s", ids(res))
	}
	// an episode by title: same show, same season and episode only
	calls = nil
	res, err = o.Search(ctx, SubQuery{Hash: "0000000000000001", Query: "The Show", Season: 2, Episode: 3})
	if err != nil || ids(res) != "40" || len(calls) != 2 || !strings.Contains(calls[1], "the show/s2e3") {
		t.Errorf("episode: %v %s %v", err, ids(res), calls)
	}
	if imdbNum("tt0083907") != "83907" || imdbNum("x1") != "" {
		t.Error("imdbNum")
	}
	// bad key
	if _, err := (OpenSubtitles{Key: "nope"}).Search(ctx, SubQuery{Query: "x"}); err == nil || !strings.Contains(err.Error(), "Invalid API key") {
		t.Errorf("bad key error: %v", err)
	}
	// downloads: signed in, token sent; third one hits the daily limit
	o.User, o.Pass = "me", "secret"
	data, _, left, err := o.Download(ctx, 10)
	if err != nil || !strings.Contains(string(data), "Hello") || left != 1 || dlAuth != "Bearer TOK" {
		t.Fatalf("download: %v %q %d %q", err, data, left, dlAuth)
	}
	o.Download(ctx, 11)
	if _, _, _, err := o.Download(ctx, 12); err == nil || !strings.Contains(err.Error(), "allowed 2 subtitles") {
		t.Errorf("limit error: %v", err)
	}
	// wrong password
	if _, _, _, err := (OpenSubtitles{Key: "k", User: "me", Pass: "bad"}).Download(ctx, 10); err == nil || !strings.Contains(err.Error(), "sign-in failed") {
		t.Errorf("bad login: %v", err)
	}
}
