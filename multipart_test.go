package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/sources"
)

func TestMultiPartEpisodes(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	eps := []sources.Episode{
		{Season: 1, Number: 1, Title: "Pilot (1)", Runtime: 60}, {Season: 1, Number: 2, Title: "Pilot (2)", Runtime: 60},
		{Season: 1, Number: 3, Title: "Tabula Rasa", Runtime: 60}, {Season: 1, Number: 4, Title: "Walkabout", Runtime: 60},
		{Season: 1, Number: 5, Title: "White Rabbit", Runtime: 60},
		{Season: 1, Number: 23, Title: "Exodus (1)", Runtime: 60}, {Season: 1, Number: 24, Title: "Exodus (2)", Runtime: 60},
		{Season: 1, Number: 25, Title: "Exodus (3)", Runtime: 60},
	}
	showCache[showKey{"fake", "lost"}] = &sources.Show{Name: "Lost", Year: 2004, Episodes: eps}

	minutes := map[string]float64{}
	fileDuration = func(p string) float64 { return minutes[filepath.Base(p)] * 60 }
	defer func() { fileDuration = nil }()

	run := func(t *testing.T, files map[string]float64) map[string]Result {
		t.Helper()
		d := t.TempDir()
		for n, m := range files {
			os.WriteFile(filepath.Join(d, n), []byte("x"), 0o644)
			minutes[n] = m
		}
		list, _, _ := addPaths([]string{d}, false, "tv")
		var ids []int
		byID := map[int]string{}
		for _, it := range list {
			ids = append(ids, it.ID)
			byID[it.ID] = it.Name
		}
		res, err := matchTV(context.Background(), "fake", sources.Hit{ID: "lost"}, ids)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Result{}
		for _, r := range res {
			out[byID[r.ID]] = r
		}
		return out
	}
	check := func(t *testing.T, got map[string]Result, file, name, status, msgHas string) {
		t.Helper()
		r := got[file]
		if r.NewName != name || r.Status != status || !strings.Contains(r.Message, msgHas) {
			t.Errorf("%s -> %q [%s: %s]\n   want %q [%s: ...%s...]", file, r.NewName, r.Status, r.Message, name, status, msgHas)
		}
	}

	t.Run("with other episodes to measure", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E01.mkv": 86, "Lost.S01E03.mkv": 43, "Lost.S01E04.mkv": 42, "Lost.S01E05.mkv": 44, "Lost.S01E23.mkv": 129})
		check(t, got, "Lost.S01E01.mkv", "Lost - 1x01 & 1x02 - Pilot (1) & Pilot (2)", "ok", "parts 1 to 2")
		check(t, got, "Lost.S01E23.mkv", "Lost - 1x23 & 1x24 & 1x25 - Exodus (1) & Exodus (2) & Exodus (3)", "ok", "parts 1 to 3")
		check(t, got, "Lost.S01E03.mkv", "Lost - 1x03 - Tabula Rasa", "ok", "")
	})
	t.Run("part one on its own stays one episode", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E23.mkv": 43, "Lost.S01E03.mkv": 43, "Lost.S01E04.mkv": 42})
		check(t, got, "Lost.S01E23.mkv", "Lost - 1x23 - Exodus (1)", "ok", "")
	})
	t.Run("two of three parts", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E23.mkv": 86, "Lost.S01E03.mkv": 43, "Lost.S01E04.mkv": 42})
		check(t, got, "Lost.S01E23.mkv", "Lost - 1x23 & 1x24 - Exodus (1) & Exodus (2)", "ok", "parts 1 to 2")
	})
	t.Run("next part has its own file", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E01.mkv": 86, "Lost.S01E02.mkv": 43, "Lost.S01E03.mkv": 43})
		check(t, got, "Lost.S01E01.mkv", "Lost - 1x01 - Pilot (1)", "ok", "")
		check(t, got, "Lost.S01E02.mkv", "Lost - 1x02 - Pilot (2)", "ok", "")
	})
	t.Run("only listed runtimes to go on (slot length 60, real 43)", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E23.mkv": 129})
		check(t, got, "Lost.S01E23.mkv", "Lost - 1x23 & 1x24 & 1x25 - Exodus (1) & Exodus (2) & Exodus (3)", "ok", "parts 1 to 3")
		got = run(t, map[string]float64{"Lost.S01E01.mkv": 44})
		check(t, got, "Lost.S01E01.mkv", "Lost - 1x01 - Pilot (1)", "ok", "")
	})
	t.Run("too long but doesn't fit: flagged, not guessed", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E01.mkv": 70, "Lost.S01E03.mkv": 43, "Lost.S01E04.mkv": 42})
		check(t, got, "Lost.S01E01.mkv", "Lost - 1x01 - Pilot (1)", "warn", "Longer than one episode")
	})
	t.Run("missing episode with no part titles: the file before it is checked", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E03.mkv": 43, "Lost.S01E04.mkv": 85, "Lost.S01E02.mkv": 42})
		// 1x05 has no file and 1x04 is twice as long as the others
		check(t, got, "Lost.S01E04.mkv", "Lost - 1x04 & 1x05 - Walkabout & White Rabbit", "ok", "episodes 4 to 5")
		check(t, got, "Lost.S01E03.mkv", "Lost - 1x03 - Tabula Rasa", "ok", "")
	})
	t.Run("a genuinely missing episode changes nothing", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E02.mkv": 42, "Lost.S01E04.mkv": 43, "Lost.S01E05.mkv": 44})
		check(t, got, "Lost.S01E02.mkv", "Lost - 1x02 - Pilot (2)", "ok", "")
	})
	t.Run("gap of two, file holds all three", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E02.mkv": 129, "Lost.S01E05.mkv": 43, "Lost.S01E01.mkv": 44})
		check(t, got, "Lost.S01E02.mkv", "Lost - 1x02 & 1x03 & 1x04 - Pilot (2) & Tabula Rasa & Walkabout", "ok", "episodes 2 to 4")
	})
	t.Run("length unreadable: left as one episode", func(t *testing.T) {
		got := run(t, map[string]float64{"Lost.S01E01.ts": 0})
		check(t, got, "Lost.S01E01.ts", "Lost - 1x01 - Pilot (1)", "ok", "")
	})
}
