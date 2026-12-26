package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitJob(t *testing.T, j *Job) []OrgResult {
	t.Helper()
	for i := 0; i < 500; i++ {
		j.mu.Lock()
		done := j.done
		j.mu.Unlock()
		if done {
			return j.results
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("job didn't finish")
	return nil
}

func familyGuy(t *testing.T, root string) []RenameReq {
	t.Helper()
	mk(t, root,
		"Downloads/Family Guy/S01/Family.Guy.S01E01.mkv", "Downloads/Family Guy/S01/Family.Guy.S01E01.en.srt",
		"Downloads/Family Guy/S01/Family.Guy.S01E02.mkv", "Downloads/Family Guy/S01/folder.jpg")
	os.WriteFile(filepath.Join(root, "Downloads/Family Guy/S01/Family.Guy.S01E01.mkv"), bytes.Repeat([]byte("v"), 3<<20), 0o644)
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	os.Chtimes(filepath.Join(root, "Downloads/Family Guy/S01/Family.Guy.S01E01.mkv"), old, old)
	ids := addAll(t, "tv", filepath.Join(root, "Downloads"))
	return []RenameReq{
		{ID: ids["Family.Guy.S01E01.mkv"], NewName: "Family Guy - 1x01 - Death Has a Shadow", Season: 1, Show: "Family Guy", Year: 1997},
		{ID: ids["Family.Guy.S01E02.mkv"], NewName: "Family Guy - 1x02 - I Never Met the Dead Man", Season: 1, Show: "Family Guy", Year: 1997},
	}
}

func setLib(t *testing.T, mode, action, lib string) {
	s := currentSettings()
	s.Organise = map[string]OrganiseOpt{mode: {Action: action, Path: lib}}
	if err := saveSettings(s); err != nil {
		t.Fatal(err)
	}
}

func renameAndOrganise(t *testing.T, mode string, reqs []RenameReq) []OrgResult {
	t.Helper()
	_, _, batch := doRenames(reqs, false, mode)
	j, err := startOrganise(mode, reqs, currentSettings().Organise[mode], batch)
	if err != nil {
		t.Fatal(err)
	}
	return waitJob(t, j)
}

func TestOrganise(t *testing.T) {
	setup := func(t *testing.T) string {
		dir := t.TempDir()
		os.Setenv("XDG_CONFIG_HOME", dir)
		os.Setenv("APPDATA", dir)
		loadSettings()
		return dir
	}
	season := "Family Guy (1997)/Season 01/"
	ep1 := "Family Guy - 1x01 - Death Has a Shadow"

	t.Run("move: season folder goes into the show folder (same drive)", func(t *testing.T) {
		root := setup(t)
		lib := filepath.Join(root, "TV")
		os.MkdirAll(lib, 0o755)
		setLib(t, "tv", "move", lib)
		res := renameAndOrganise(t, "tv", familyGuy(t, root))
		for _, f := range []string{ep1 + ".mkv", ep1 + ".en.srt", "Family Guy - 1x02 - I Never Met the Dead Man.mkv", "folder.jpg"} {
			if !exists(filepath.Join(lib, season, f)) {
				t.Errorf("missing in library: %s", f)
			}
		}
		if exists(filepath.Join(root, "Downloads/Family Guy/S01")) || exists(filepath.Join(root, "Downloads/Family Guy/Season 01")) {
			t.Error("season folder still in Downloads")
		}
		for _, r := range res {
			if r.Status != "done" || !strings.Contains(r.Path, "Season 01") {
				t.Errorf("result: %+v", r)
			}
		}
	})

	t.Run("move to another drive, then undo", func(t *testing.T) {
		shm := "/dev/shm"
		if st, err := os.Stat(shm); err != nil || !st.IsDir() {
			t.Skip("no second drive here")
		}
		root := setup(t)
		lib, _ := os.MkdirTemp(shm, "lib")
		defer os.RemoveAll(lib)
		setLib(t, "tv", "move", lib)
		renameAndOrganise(t, "tv", familyGuy(t, root))
		got := filepath.Join(lib, season, ep1+".mkv")
		st, err := os.Stat(got)
		if err != nil || st.Size() != 3<<20 {
			t.Fatalf("copy across drives wrong: %v", err)
		}
		if st.ModTime().Year() != 2001 {
			t.Error("modification time not kept")
		}
		if exists(filepath.Join(root, "Downloads/Family Guy/Season 01")) {
			t.Error("original not removed after the copy")
		}
		if _, errs, _, err := undoLast(); err != nil || len(errs) > 0 {
			t.Fatalf("undo: %v %v", err, errs)
		}
		if !exists(filepath.Join(root, "Downloads/Family Guy/S01/Family.Guy.S01E01.mkv")) || !exists(filepath.Join(root, "Downloads/Family Guy/S01/Family.Guy.S01E01.en.srt")) {
			t.Error("undo didn't bring the files back")
		}
		if entries, _ := os.ReadDir(lib); len(entries) != 0 {
			t.Errorf("undo left things in the library: %v", entries)
		}
	})

	t.Run("copy keeps the originals", func(t *testing.T) {
		root := setup(t)
		lib := filepath.Join(root, "TV")
		os.MkdirAll(lib, 0o755)
		setLib(t, "tv", "copy", lib)
		res := renameAndOrganise(t, "tv", familyGuy(t, root))
		if !exists(filepath.Join(lib, season, ep1+".mkv")) || !exists(filepath.Join(root, "Downloads/Family Guy/Season 01", ep1+".mkv")) {
			t.Error("copy should leave the renamed original and add a copy")
		}
		for _, r := range res {
			if r.Status != "done" || r.Path != "" || !strings.HasPrefix(r.Detail, "Copied") {
				t.Errorf("result: %+v", r)
			}
		}
		undoLast()
		if exists(filepath.Join(lib, season, ep1+".mkv")) || !exists(filepath.Join(root, "Downloads/Family Guy/S01/Family.Guy.S01E01.mkv")) {
			t.Error("undo of a copy should remove the copy and put the original name back")
		}
	})

	t.Run("merge into a season already in the library", func(t *testing.T) {
		root := setup(t)
		lib := filepath.Join(root, "TV")
		mk(t, lib, season+ep1+".mkv") // episode 1 already there
		setLib(t, "tv", "move", lib)
		res := renameAndOrganise(t, "tv", familyGuy(t, root))
		if !exists(filepath.Join(lib, season, "Family Guy - 1x02 - I Never Met the Dead Man.mkv")) {
			t.Error("episode 2 should be merged in")
		}
		if !exists(filepath.Join(root, "Downloads/Family Guy/Season 01", ep1+".mkv")) {
			t.Error("episode 1 must stay put rather than overwrite")
		}
		if b, _ := os.ReadFile(filepath.Join(lib, season, ep1+".mkv")); string(b) != "x" {
			t.Error("the library's copy was overwritten")
		}
		notes := ""
		for _, r := range res {
			notes += r.Status + ":" + r.Detail + " | "
		}
		if !strings.Contains(notes, "already in the library") {
			t.Errorf("clash not reported: %s", notes)
		}
	})

	t.Run("movie folder moved whole", func(t *testing.T) {
		root := setup(t)
		lib := filepath.Join(root, "Films")
		os.MkdirAll(lib, 0o755)
		mk(t, root, "Downloads/The.Matrix.1999.1080p/The.Matrix.1999.1080p.mkv", "Downloads/The.Matrix.1999.1080p/eng.srt", "Downloads/The.Matrix.1999.1080p/Sample/s.mkv")
		ids := addAll(t, "movie", filepath.Join(root, "Downloads"))
		setLib(t, "movie", "move", lib)
		renameAndOrganise(t, "movie", []RenameReq{{ID: ids["The.Matrix.1999.1080p.mkv"], NewName: "The Matrix (1999)"}})
		for _, f := range []string{"The Matrix (1999).mkv", "The Matrix (1999).en.srt", "Sample/s.mkv"} {
			if !exists(filepath.Join(lib, "The Matrix (1999)", f)) {
				t.Errorf("missing: %s", f)
			}
		}
	})

	t.Run("a stopped copy leaves nothing half-written", func(t *testing.T) {
		root := setup(t)
		src := filepath.Join(root, "big.mkv")
		os.WriteFile(src, bytes.Repeat([]byte("v"), 9<<20), 0o644)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := moveFile(ctx, nil, src, filepath.Join(root, "out/big.mkv"), true); err == nil {
			t.Fatal("expected the stop to fail the copy")
		}
		if exists(filepath.Join(root, "out/big.mkv")) || !exists(src) {
			t.Error("partial copy left behind or original touched")
		}
	})
}
