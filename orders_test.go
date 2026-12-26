package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/sources"
)

// Breaking Bad: aired order differs from the DVD (intended) order.
func fakeBreakingBad() {
	aired := []sources.Episode{
		{ID: "a2", Season: 1, Number: 1, Title: "Cancer Man"},
		{ID: "a3", Season: 1, Number: 2, Title: "Gray Matter"},
		{ID: "a6", Season: 1, Number: 3, Title: "Crazy Handful of Nothin'"},
		{ID: "a1", Season: 1, Number: 11, Title: "Pilot"},
		{ID: "a14", Season: 1, Number: 12, Title: "Heart of Gold"},
		{ID: "x1", Season: 0, Number: 1, Title: "Here's How It Was"},
	}
	dvd := []sources.Episode{
		{ID: "a1", Season: 1, Number: 1, Title: "Pilot"},
		{ID: "a2", Season: 1, Number: 2, Title: "Cancer Man"},
		{ID: "a3", Season: 1, Number: 3, Title: "Gray Matter"},
		{ID: "a6", Season: 1, Number: 6, Title: "Crazy Handful of Nothin'"},
		{ID: "a14", Season: 1, Number: 14, Title: "Heart of Gold"},
	}
	showCacheMu.Lock()
	showCache[showKey{"tvmaze", "180"}] = &sources.Show{Name: "Breaking Bad", Year: 2008, Episodes: aired}
	showCache[showKey{"tvmaze", "180\x00" + "1"}] = &sources.Show{Name: "Breaking Bad", Year: 2008, Episodes: dvd}
	showCacheMu.Unlock()
}

func TestEpisodeOrders(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	old := fileDuration
	fileDuration = func(string) float64 { return 0 }
	defer func() { fileDuration = old }()
	fakeBreakingBad()
	mk(t, filepath.Join(dir, "FF"), "Breaking.Bad.S01E01.mkv", "Breaking.Bad.S01E02.mkv", "Breaking.Bad.S01E06.mkv", "Breaking Bad - 1x14 - Heart of Gold.mkv")
	ids := addAll(t, "tv", filepath.Join(dir, "FF"))
	all := []int{ids["Breaking.Bad.S01E01.mkv"], ids["Breaking.Bad.S01E02.mkv"], ids["Breaking.Bad.S01E06.mkv"], ids["Breaking Bad - 1x14 - Heart of Gold.mkv"]}
	hit := sources.Hit{ID: "180", Name: "Breaking Bad"}
	ctx := context.Background()
	names := func(res []Result) string {
		var s []string
		for _, r := range res {
			n := r.NewName
			if r.Status == "error" {
				n = "ERR(" + r.Message + ")"
			}
			if r.Was != "" {
				n += " [was " + r.Was + "]"
			}
			s = append(s, n)
		}
		return strings.Join(s, " | ")
	}
	check := func(label string, ord OrderReq, want string) {
		t.Helper()
		res, err := matchTVOrder(ctx, "tvmaze", hit, all, ord)
		if err != nil {
			t.Fatal(err)
		}
		if got := names(res); got != want {
			t.Errorf("%s:\n got  %s\n want %s", label, got, want)
		}
	}
	// 1. normal look-up: numbers read as aired order (wrong for DVD-numbered files, as expected)
	check("aired", OrderReq{},
		"Breaking Bad - 1x01 - Cancer Man | Breaking Bad - 1x02 - Gray Matter | ERR(Not found in Breaking Bad: S01E06) | ERR(Not found in Breaking Bad: S01E14)")
	// 2. files are in DVD order, keep DVD numbering
	check("dvd->dvd", OrderReq{From: "1", To: "1"},
		"Breaking Bad - 1x01 - Pilot | Breaking Bad - 1x02 - Cancer Man | Breaking Bad - 1x06 - Crazy Handful of Nothin' | Breaking Bad - 1x14 - Heart of Gold")
	// 3. files are in DVD order, rename to aired numbering
	check("dvd->aired", OrderReq{From: "1", To: ""},
		"Breaking Bad - 1x11 - Pilot [was 1x01] | Breaking Bad - 1x01 - Cancer Man [was 1x02] | Breaking Bad - 1x03 - Crazy Handful of Nothin' [was 1x06] | Breaking Bad - 1x12 - Heart of Gold [was 1x14]")
	// 4. numbers read as aired but titles in names win where present
	check("aired by title", OrderReq{ByTitle: true},
		"Breaking Bad - 1x01 - Cancer Man | Breaking Bad - 1x02 - Gray Matter | ERR(Not found in Breaking Bad: S01E06) | Breaking Bad - 1x12 - Heart of Gold")
	// 5. aired files renamed into DVD order
	check("aired->dvd", OrderReq{From: "", To: "1"},
		"Breaking Bad - 1x02 - Cancer Man [was 1x01] | Breaking Bad - 1x03 - Gray Matter [was 1x02] | ERR(Not found in Breaking Bad: S01E06) | ERR(Not found in Breaking Bad: S01E14)")
	// an episode missing from the target order
	res, _ := matchTVOrder(ctx, "tvmaze", hit, all[:1], OrderReq{From: "", To: "1"})
	_ = res
	mk(t, filepath.Join(dir, "SP"), "Breaking Bad.S00E01.mkv")
	sp := addAll(t, "tv", filepath.Join(dir, "SP"))
	res, _ = matchTVOrder(ctx, "tvmaze", hit, []int{sp["Breaking Bad.S00E01.mkv"]}, OrderReq{From: "", To: "1"})
	if res[0].Status != "error" || !strings.Contains(res[0].Message, "isn't in the order") {
		t.Errorf("special not in DVD order: %+v", res[0])
	}
}

func TestFileTitle(t *testing.T) {
	cases := map[string]string{
		"Breaking Bad - 1x01 - Cancer Man.mkv":                   "Cancer Man",
		"Breaking.Bad.S01E02.Gray Matter.720p.HDTV.x264-GRP.mkv": "Gray Matter",
		"Breaking.Bad.S01E03.720p.BluRay.mkv":                    "",
		"Breaking Bad S01E11 Pilot [1080p].mkv":                  "Pilot",
		"Show - S02E05E06 - Exodus (1) & Exodus (2).mkv":         "Exodus (1) & Exodus (2)",
		"Family.Guy.S01E01.Death.Has.a.Shadow.mkv":               "Death Has a Shadow",
		"no numbers here.mkv":                                    "",
		"Show 1x01.mkv":                                          "",
	}
	for in, want := range cases {
		if got := fileTitle(in); got != want {
			t.Errorf("fileTitle(%q) = %q, want %q", in, got, want)
		}
	}
	sh := &sources.Show{Episodes: []sources.Episode{
		{Season: 1, Number: 1, Title: "Pilot"}, {Season: 1, Number: 2, Title: "Pilot"}, {Season: 0, Number: 1, Title: "Gag Reel"},
		{Season: 2, Number: 1, Title: "Crazy Handful of Nothin'"}, {Season: 2, Number: 2, Title: "Grilled"}, {Season: 2, Number: 3, Title: "Grilled Again"},
	}}
	for in, want := range map[string]string{"crazy handful of nothin": "2x01", "Grilled": "2x02", "Grilled.Again": "2x03", "Grilled, again (extended)": "2x03", "Pilot": "", "gag reel": "0x01", "Gag": ""} {
		e := findByTitle(sh, strings.ReplaceAll(in, ".", " "))
		got := ""
		if e != nil {
			got = codesOf([]*sources.Episode{e})
		}
		if got != want {
			t.Errorf("findByTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if sources.GroupNumber("Season 3") != 3 || sources.GroupNumber("Volume 2: The Return") != 2 || sources.GroupNumber("Specials") != -1 {
		t.Error("groupNumber")
	}
}
