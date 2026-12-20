package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/sources"
)

func TestSubtitleSearchAndDownload(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	src, err := os.ReadFile("testdata/clip.mp4") // 2 minutes at 25 fps
	if err != nil {
		t.Skip("test clip missing")
	}
	movie := filepath.Join(dir, "Films", "Some Film (2001)")
	os.MkdirAll(movie, 0o755)
	os.WriteFile(filepath.Join(movie, "Some Film (2001).mp4"), src, 0o644)
	ids := addAll(t, "movie", filepath.Join(dir, "Films"))
	id := ids["Some Film (2001).mp4"]

	srt := map[int]string{
		1: "1\n00:00:01,000 --> 00:01:50,500\nHi\n",     // fits 2 minutes
		2: "1\n00:00:01,000 --> 00:00:40,000\nПривет\n", // foreign parts: short is fine
		3: "1\n00:00:01,000 --> 00:09:00,000\nLate\n",   // runs far past the end
	}
	file := func(id int, lang string, fps float64, fpo, hi bool, cds int) map[string]any {
		f := []any{}
		for i := 0; i < cds; i++ {
			f = append(f, map[string]any{"file_id": id + i, "file_name": "x.srt", "cd_number": i + 1})
		}
		return map[string]any{"attributes": map[string]any{"language": lang, "release": fmt.Sprint("rel", id), "fps": fps,
			"feature_details": map[string]any{"title": "Some Film", "year": 2001},
			"download_count":  100 - id, "foreign_parts_only": fpo, "hearing_impaired": hi, "files": f}}
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	var langsSent string
	mux.HandleFunc("/subtitles", func(w http.ResponseWriter, r *http.Request) {
		langsSent = r.URL.Query().Get("languages")
		if r.URL.Query().Get("query") != "some film" || r.URL.Query().Get("year") != "2001" {
			json.NewEncoder(w).Encode(map[string]any{"total_pages": 1, "data": []any{}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"total_pages": 1, "data": []any{
			file(1, "en", 25, false, false, 1), file(2, "en", 25.0, true, false, 1), file(3, "fr", 0, false, true, 1),
			file(4, "de", 23.976, false, false, 1), file(5, "es", 25, false, false, 2), file(7, "pt-BR", 24.99, false, false, 1),
		}})
	})
	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		json.NewEncoder(w).Encode(map[string]any{"link": fmt.Sprintf("%s/file/%v", srv.URL, b["file_id"]), "remaining": 17})
	})
	mux.HandleFunc("/file/", func(w http.ResponseWriter, r *http.Request) {
		var n int
		fmt.Sscan(strings.TrimPrefix(r.URL.Path, "/file/"), &n)
		w.Write([]byte(srt[n]))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	old := sources.OSBase
	sources.OSBase = srv.URL
	defer func() { sources.OSBase = old }()

	ctx := context.Background()
	if _, err := searchSubs(ctx, SubsReq{ID: id, Query: "Some Film", Year: 2001}); err == nil {
		t.Fatal("expected a missing-key error")
	}
	s := currentSettings()
	s.OSKey = "k"
	saveSettings(s)
	found, err := searchSubs(ctx, SubsReq{ID: id, Query: "Some Film", Year: 2001})
	if err != nil {
		t.Fatal(err)
	}
	if found.FPS != 25 || found.Duration < 119 || found.Duration > 121 {
		t.Errorf("fps %v duration %v", found.FPS, found.Duration)
	}
	fits := map[int64]string{}
	for _, o := range found.Options {
		fits[o.FileID] = o.Fit
	}
	want := map[int64]string{1: "fps", 2: "fps", 3: "unknown", 4: "otherfps", 5: "multicd", 7: "fps"}
	for k, v := range want {
		if fits[k] != v {
			t.Errorf("file %d fit %q, want %q", k, fits[k], v)
		}
	}
	if found.Matching != 4 || strings.Join(found.FPOLangs, ",") != "en" || found.Langs[0] != "en" || len(found.Langs) != 3 {
		t.Errorf("summary: %+v", found)
	}
	if found.Options[len(found.Options)-1].FileID != 5 {
		t.Error("multi-part subtitle should sort last")
	}

	// only the ticked languages
	s = currentSettings()
	s.SubLangs = []string{"pt-BR", "en"}
	saveSettings(s)
	few, _ := searchSubs(ctx, SubsReq{ID: id, Query: "Some Film", Year: 2001})
	if langsSent != "en,pt-br" || len(few.Options) != 3 || strings.Join(few.Langs, ",") != "en,pt-BR" {
		t.Errorf("language filter: sent %q, got %+v", langsSent, few)
	}
	s.SubLangs = nil
	saveSettings(s)

	res, left := downloadSubs(ctx, id, []SubPick{{FileID: 1, Language: "en"}, {FileID: 2, Language: "en", FPO: true}, {FileID: 3, Language: "fr", HI: true}, {FileID: 1, Language: "en"}, {FileID: 7, Language: "pt-BR"}})
	if left != 17 {
		t.Errorf("remaining %d", left)
	}
	names := []string{"Some Film (2001).en.srt", "Some Film (2001).en.forced.srt", "Some Film (2001).fr.sdh.srt", "", "Some Film (2001).pt-BR.srt"}
	status := []string{"done", "done", "warn", "error", "done"}
	for i, r := range res {
		if r.Status != status[i] || (names[i] != "" && filepath.Base(r.Path) != names[i]) {
			t.Errorf("download %d: %+v", i, r)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(movie, "Some Film (2001).en.srt")); string(b) != srt[1] {
		t.Error("first download overwritten or wrong")
	}
	// and they follow the movie when it's renamed
	s = currentSettings()
	s.RenameSidecars = true
	saveSettings(s)
	doRenames([]RenameReq{{ID: id, NewName: "Some Film, The (2001)"}}, false, "movie")
	for _, n := range []string{"Some Film, The (2001).en.forced.srt", "Some Film, The (2001).fr.sdh.srt"} {
		if _, err := os.Stat(filepath.Join(dir, "Films", "Some Film, The (2001)", n)); err != nil {
			ents, _ := os.ReadDir(movie)
			for _, e := range ents {
				t.Log(e.Name())
			}
			t.Errorf("%s not renamed with the movie", n)
		}
	}
}

func TestTimingNote(t *testing.T) {
	sub := []byte("5\n01:29:58,120 --> 01:30:01,900\nEnd\n")
	if lastCue(sub) != 5401.9 {
		t.Errorf("lastCue %v", lastCue(sub))
	}
	if timingNote(sub, 5460, false) != "" || timingNote(sub, 5200, false) == "" || timingNote(sub, 9600, false) == "" || timingNote(sub, 9600, true) != "" {
		t.Error("timing rules wrong")
	}
	if timingNote([]byte("WEBVTT\n\n00:01.000 --> 00:02.000\nx"), 3000, true) != "" {
		t.Error("vtt-style timing should parse")
	}
}

func TestPasswordKeptOutOfWindow(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	in := currentSettings()
	in.OSUser, in.OSPass = "me", "secret"
	s, err := mergeFromWindow(in)
	if err != nil || s.OSPass == "secret" || s.OSPass == "" {
		t.Fatalf("password not protected: %q %v", s.OSPass, err)
	}
	saveSettings(s)
	w := currentSettings().forWindow()
	if w.OSPass != "" || !w.OSPassSet {
		t.Error("password sent to the window")
	}
	// saving again with an empty box keeps it
	w.OSPass = ""
	s2, _ := mergeFromWindow(w)
	if s2.OSPass != s.OSPass {
		t.Error("empty box lost the password")
	}
	if openSubs(s2).Pass != "secret" {
		t.Error("password doesn't decrypt")
	}
	raw, _ := os.ReadFile(filepath.Join(dataDir(), "settings.json"))
	if strings.Contains(string(raw), "secret") {
		t.Error("plain password in settings.json")
	}
	// clearing the user name forgets the password
	w.OSUser = ""
	s3, _ := mergeFromWindow(w)
	if s3.OSPass != "" {
		t.Error("password kept without a user name")
	}
}
