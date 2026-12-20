// Scrape Expectations: renames TV episodes, movies and music using online databases.
// It runs a small local web server that only this computer can reach and shows its
// window through Microsoft Edge's app mode (or the default browser as a fallback).
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mediarenamer/sources"
	"mediarenamer/tags"
)

//go:embed ui
var uiFiles embed.FS

const version = "1.0"

var (
	token    string
	lastPing atomic.Int64
	quitCh   = make(chan struct{})
	quitOnce sync.Once
)

// signalQuit tells openWindow to stop waiting and let the program exit. Safe to call
// more than once.
func signalQuit() { quitOnce.Do(func() { close(quitCh) }) }

func main() {
	logFile, err := os.OpenFile(filepath.Join(dataDir(), "log.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		log.SetOutput(logFile)
	}
	log.Printf("Scrape Expectations %s starting", version)
	sources.UserAgent = "ScrapeExpectations/" + version
	if p := systemProxy(); p != "" {
		log.Printf("using the Windows proxy setting for look-ups: %s", p)
		sources.SystemProxy = func() string { return p }
	}
	loadBundledKeys()
	loadSettings()

	b := make([]byte, 16)
	rand.Read(b)
	token = hex.EncodeToString(b)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal("Couldn't start: " + err.Error())
	}
	addr := ln.Addr().String()
	mux := http.NewServeMux()
	ui, _ := fs.Sub(uiFiles, "ui")
	mux.Handle("/", http.FileServer(http.FS(ui)))
	routes(mux)
	srv := &http.Server{Handler: guard(addr, mux), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)

	url := fmt.Sprintf("http://%s/#%s", addr, token)
	log.Printf("listening on %s", addr)
	if os.Getenv("MEDIARENAMER_NOWINDOW") != "" {
		fmt.Println(url)
		<-quitCh // headless mode: wait for an explicit /api/quit
	} else {
		openWindow(url) // returns when the window is closed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	srv.Shutdown(ctx)
	cancel()
}

// guard only answers requests made to this exact address, and API calls must carry
// the session token, so web pages open in other tabs can't use the app.
func guard(addr string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" && r.Header.Get("X-Token") != token {
			// the quit beacon fired when the window closes can't set a header, so it
			// carries the token as a query parameter instead
			if !(r.URL.Path == "/api/quit" && r.URL.Query().Get("t") == token) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(v)
}

func decode(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<20)).Decode(v)
}

func routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Unix())
		reply(w, map[string]string{"version": version}, nil)
	})
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		reply(w, currentSettings().forWindow(), nil)
	})
	mux.HandleFunc("GET /api/bundled", func(w http.ResponseWriter, r *http.Request) {
		reply(w, bundledKeyFlags(), nil)
	})
	mux.HandleFunc("GET /api/theme", func(w http.ResponseWriter, r *http.Request) {
		dark, accent := readTheme()
		reply(w, map[string]any{"dark": dark, "accent": accent, "version": version}, nil)
	})
	mux.HandleFunc("POST /api/testsources", func(w http.ResponseWriter, r *http.Request) {
		s := currentSettings()
		decode(r, &s) // keys typed in Settings but not saved yet
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		reply(w, map[string]any{"results": testSources(ctx, s)}, nil)
	})
	mux.HandleFunc("POST /api/orders", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Source string `json:"source"`
			Show   string `json:"show"`
		}
		decode(r, &req)
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		list, err := listOrders(ctx, req.Source, req.Show)
		msg := ""
		if err != nil { // the aired order still works; say why others are missing
			msg = err.Error()
		}
		reply(w, map[string]any{"orders": list, "problem": msg}, nil)
	})
	mux.HandleFunc("POST /api/reorder", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Source   string `json:"source"`
			Show     string `json:"show"`
			ShowName string `json:"showName"`
			IDs      []int  `json:"ids"`
			OrderReq
		}
		decode(r, &req)
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		res, err := matchTVOrder(ctx, req.Source, sources.Hit{ID: req.Show, Name: req.ShowName}, req.IDs, req.OrderReq)
		reply(w, map[string]any{"results": res}, err)
	})
	mux.HandleFunc("POST /api/songmatch", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Source string `json:"source"`
			IDs    []int  `json:"ids"`
		}
		decode(r, &req)
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		reply(w, map[string]any{"results": matchSongs(ctx, req.Source, req.IDs)}, nil)
	})
	mux.HandleFunc("POST /api/minicheck", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID int `json:"id"`
		}
		decode(r, &req)
		reply(w, findMiniseries(r.Context(), req.ID), nil)
	})
	mux.HandleFunc("POST /api/dupes", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode  string  `json:"mode"`
			Items []dupIn `json:"items"`
		}
		decode(r, &req)
		if req.Mode == "" {
			req.Mode = "music"
		}
		reply(w, map[string]any{"marks": findDupes(req.Mode, req.Items)}, nil)
	})
	mux.HandleFunc("POST /api/dupesmove", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs   []int    `json:"ids"`
			Roots []string `json:"roots"`
		}
		decode(r, &req)
		moved, notes := moveDupes(req.IDs, req.Roots)
		reply(w, map[string]any{"moved": moved, "notes": notes}, nil)
	})
	mux.HandleFunc("GET /api/junkdefault", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]string{"list": defaultJunk}, nil)
	})
	mux.HandleFunc("POST /api/subs/search", func(w http.ResponseWriter, r *http.Request) {
		var req SubsReq
		decode(r, &req)
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		res, err := searchSubs(ctx, req)
		reply(w, res, err)
	})
	mux.HandleFunc("POST /api/subs/download", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID    int       `json:"id"`
			Picks []SubPick `json:"picks"`
		}
		decode(r, &req)
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		res, left := downloadSubs(ctx, req.ID, req.Picks)
		reply(w, map[string]any{"results": res, "remaining": left}, nil)
	})
	mux.HandleFunc("POST /api/log", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Msg string }
		decode(r, &req)
		log.Printf("window error: %s", req.Msg)
		reply(w, map[string]bool{"ok": true}, nil)
	})
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		signalQuit()
	})
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var s Settings
		if err := decode(r, &s); err != nil {
			reply(w, nil, err)
			return
		}
		s, err := mergeFromWindow(s)
		if err != nil {
			reply(w, nil, err)
			return
		}
		err = saveSettings(s)
		reply(w, currentSettings().forWindow(), err)
	})
	mux.HandleFunc("POST /api/pick", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Kind, Mode string }
		decode(r, &req)
		paths, err := pickPaths(req.Kind, req.Mode)
		reply(w, map[string]any{"paths": paths}, err)
	})
	mux.HandleFunc("POST /api/add", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Paths     []string `json:"paths"`
			Recursive bool     `json:"recursive"`
			Mode      string   `json:"mode"`
			Exclude   []string `json:"exclude"`     // files removed from the list by hand
			Missing   bool     `json:"skipMissing"` // a refresh: folders that have gone are skipped
		}
		if err := decode(r, &req); err != nil {
			reply(w, nil, err)
			return
		}
		paths, gone := req.Paths, []string{}
		if req.Missing {
			paths = nil
			for _, p := range req.Paths {
				if _, err := os.Stat(strings.Trim(strings.TrimSpace(p), `"`)); err == nil {
					paths = append(paths, p)
				} else {
					gone = append(gone, p)
				}
			}
		}
		list, skipped, extras, err := addPathsEx(paths, req.Recursive, req.Mode)
		if len(req.Exclude) > 0 && err == nil {
			ex := map[string]bool{}
			for _, p := range req.Exclude {
				ex[strings.ToLower(p)] = true
			}
			kept, drop := []*Item{}, []int{}
			for _, it := range list {
				if ex[strings.ToLower(it.Path)] {
					drop = append(drop, it.ID)
				} else {
					kept = append(kept, it)
				}
			}
			removeItems(drop)
			list = kept
		}
		if list == nil {
			list = []*Item{}
		}
		reply(w, map[string]any{"items": list, "skipped": skipped, "extras": extras, "otherTab": otherTabCount, "missing": gone}, err)
	})
	mux.HandleFunc("POST /api/prune", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ IDs []int }
		decode(r, &req)
		gone := []int{}
		for _, id := range req.IDs {
			it, err := getItem(id)
			if err == nil {
				_, err = os.Stat(it.Path)
			}
			if err != nil {
				gone = append(gone, id)
			}
		}
		removeItems(gone)
		reply(w, map[string]any{"gone": gone}, nil)
	})
	mux.HandleFunc("POST /api/remove", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ IDs []int }
		decode(r, &req)
		removeItems(req.IDs)
		reply(w, map[string]bool{"ok": true}, nil)
	})
	mux.HandleFunc("POST /api/groups", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode string `json:"mode"`
			IDs  []int  `json:"ids"`
		}
		decode(r, &req)
		reply(w, map[string]any{"groups": makeGroups(req.Mode, req.IDs)}, nil)
	})
	mux.HandleFunc("POST /api/search", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode, Source, Query, Artist string
			Year, TrackCount            int
		}
		decode(r, &req)
		ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
		defer cancel()
		hits, best, err := search(ctx, req.Mode, req.Source, req.Query, req.Artist, req.Year, req.TrackCount)
		reply(w, map[string]any{"hits": hits, "best": best}, err)
	})
	mux.HandleFunc("POST /api/match", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode   string      `json:"mode"`
			Source string      `json:"source"`
			Hit    sources.Hit `json:"hit"`
			IDs    []int       `json:"ids"`
		}
		if err := decode(r, &req); err != nil {
			reply(w, nil, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
		defer cancel()
		var res []Result
		var err error
		switch req.Mode {
		case "tv":
			res, err = matchTV(ctx, req.Source, req.Hit, req.IDs)
		case "movie":
			res = matchMovie(ctx, req.Source, req.Hit, req.IDs)
		case "music":
			res, err = matchMusic(ctx, req.Source, req.Hit.ID, req.IDs)
		}
		reply(w, map[string]any{"results": res}, err)
	})
	mux.HandleFunc("POST /api/fixseed", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode string `json:"mode"`
			ID   int    `json:"id"`
		}
		decode(r, &req)
		reply(w, map[string]any{"group": groupForFile(req.Mode, req.ID)}, nil)
	})
	mux.HandleFunc("POST /api/fixsearch", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode, Source, Scope, Query, Artist string
			Year                               int
		}
		decode(r, &req)
		ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
		defer cancel()
		hits, err := fixSearch(ctx, req.Mode, req.Source, req.Scope, req.Query, req.Artist, req.Year)
		reply(w, map[string]any{"hits": hits}, err)
	})
	mux.HandleFunc("POST /api/fixapply", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode   string      `json:"mode"`
			Source string      `json:"source"`
			Hit    sources.Hit `json:"hit"`
			ID     int         `json:"id"`
		}
		if err := decode(r, &req); err != nil {
			reply(w, nil, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
		defer cancel()
		res, err := fixApply(ctx, req.Mode, req.Source, req.Hit, req.ID)
		reply(w, map[string]any{"result": res}, err)
	})
	mux.HandleFunc("POST /api/musicname", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tags  tags.Tags `json:"tags"`
			Discs int       `json:"discs"`
		}
		decode(r, &req)
		reply(w, map[string]string{"name": musicName(req.Tags, req.Discs)}, nil)
	})
	mux.HandleFunc("POST /api/rename", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode      string      `json:"mode"`
			WriteTags bool        `json:"writeTags"`
			Items     []RenameReq `json:"items"`
			Roots     []string    `json:"roots"` // the folders scanned: never removed when emptied
		}
		if err := decode(r, &req); err != nil {
			reply(w, nil, err)
			return
		}
		results, folders, batch := doRenames(req.Items, req.WriteTags, req.Mode)
		out := map[string]any{"results": results, "folders": folders, "junk": junkReport}
		if opt := currentSettings().Organise[req.Mode]; opt.Action != "" {
			// files that renamed fine (or were already right) go on to the library
			failed := map[int]bool{}
			for _, r := range results {
				if r.Status == "error" {
					failed[r.ID] = true
				}
			}
			var ok []RenameReq
			for _, rq := range req.Items {
				if !failed[rq.ID] {
					ok = append(ok, rq)
				}
			}
			if len(ok) > 0 {
				scanRoots = req.Roots
				if job, err := startOrganise(req.Mode, ok, opt, batch); err != nil {
					out["organiseError"] = err.Error()
				} else {
					out["job"] = job.ID
				}
			}
		}
		reply(w, out, nil)
	})
	mux.HandleFunc("POST /api/clear", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs     []int `json:"ids"`
			KeepArt bool  `json:"keepArt"`
		}
		if err := decode(r, &req); err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]any{"results": clearFiles(req.IDs, req.KeepArt)}, nil)
	})
	mux.HandleFunc("GET /api/job", func(w http.ResponseWriter, r *http.Request) {
		j, ok := jobs.Load(r.URL.Query().Get("id"))
		if !ok {
			reply(w, nil, fmt.Errorf("that task has finished"))
			return
		}
		reply(w, j.(*Job).status(), nil)
	})
	mux.HandleFunc("POST /api/jobcancel", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID string }
		decode(r, &req)
		if j, ok := jobs.Load(req.ID); ok {
			j.(*Job).cancel()
		}
		reply(w, map[string]bool{"ok": true}, nil)
	})
	mux.HandleFunc("POST /api/folderplan", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode  string      `json:"mode"`
			Items []RenameReq `json:"items"`
		}
		decode(r, &req)
		subs := []SubPlan{}
		if req.Mode == "movie" && currentSettings().RenameMovieSubs {
			subs = planMovieSubs(req.Items)
		}
		if req.Mode == "tv" && currentSettings().RenameMovieSubs {
			var whole []RenameReq
			for _, rq := range req.Items {
				if _, ok := wholeShow(rq.ID); ok {
					whole = append(whole, rq)
				}
			}
			if len(whole) > 0 {
				subs = planMovieSubs(whole)
			}
		}
		reply(w, map[string]any{"folders": planFolders(req.Mode, req.Items), "subs": subs, "organise": organiseCount(req.Mode, req.Items), "junk": planJunk(req.Mode, req.Items)}, nil)
	})
	mux.HandleFunc("POST /api/undo", func(w http.ResponseWriter, r *http.Request) {
		n, errs, moves, err := undoLast()
		reply(w, map[string]any{"restored": n, "errors": errs, "moves": moves}, err)
	})
	mux.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Path string }
		decode(r, &req)
		reply(w, map[string]bool{"ok": true}, showInExplorer(req.Path))
	})
}
