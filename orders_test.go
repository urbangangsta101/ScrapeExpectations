package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mediarenamer/sources"
)

// Firefly: aired order differs from the DVD (intended) order.
func fakeFirefly() {
	aired := []sources.Episode{
		{ID: "a2", Season: 1, Number: 1, Title: "The Train Job"},
		{ID: "a3", Season: 1, Number: 2, Title: "Bushwhacked"},
		{ID: "a6", Season: 1, Number: 3, Title: "Our Mrs. Reynolds"},
		{ID: "a1", Season: 1, Number: 11, Title: "Serenity"},
		{ID: "a14", Season: 1, Number: 12, Title: "Heart of Gold"},
		{ID: "x1", Season: 0, Number: 1, Title: "Here's How It Was"},
	}
	dvd := []sources.Episode{
		{ID: "a1", Season: 1, Number: 1, Title: "Serenity"},
		{ID: "a2", Season: 1, Number: 2, Title: "The Train Job"},
		{ID: "a3", Season: 1, Number: 3, Title: "Bushwhacked"},
		{ID: "a6", Season: 1, Number: 6, Title: "Our Mrs. Reynolds"},
		{ID: "a14", Season: 1, Number: 14, Title: "Heart of Gold"},
	}
	showCacheMu.Lock()
	showCache[showKey{"tvmaze", "180"}] = &sources.Show{Name: "Firefly", Year: 2002, Episodes: aired}
	showCache[showKey{"tvmaze", "180\x00" + "1"}] = &sources.Show{Name: "Firefly", Year: 2002, Episodes: dvd}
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
	fakeFirefly()
	mk(t, filepath.Join(dir, "FF"), "Firefly.S01E01.mkv", "Firefly.S01E02.mkv", "Firefly.S01E06.mkv", "Firefly - 1x14 - Heart of Gold.mkv")
	ids := addAll(t, "tv", filepath.Join(dir, "FF"))
	all := []int{ids["Firefly.S01E01.mkv"], ids["Firefly.S01E02.mkv"], ids["Firefly.S01E06.mkv"], ids["Firefly - 1x14 - Heart of Gold.mkv"]}
	hit := sources.Hit{ID: "180", Name: "Firefly"}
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
		"Firefly - 1x01 - The Train Job | Firefly - 1x02 - Bushwhacked | ERR(Not found in Firefly: S01E06) | ERR(Not found in Firefly: S01E14)")
	// 2. files are in DVD order, keep DVD numbering
	check("dvd->dvd", OrderReq{From: "1", To: "1"},
		"Firefly - 1x01 - Serenity | Firefly - 1x02 - The Train Job | Firefly - 1x06 - Our Mrs. Reynolds | Firefly - 1x14 - Heart of Gold")
	// 3. files are in DVD order, rename to aired numbering
	check("dvd->aired", OrderReq{From: "1", To: ""},
		"Firefly - 1x11 - Serenity [was 1x01] | Firefly - 1x01 - The Train Job [was 1x02] | Firefly - 1x03 - Our Mrs. Reynolds [was 1x06] | Firefly - 1x12 - Heart of Gold [was 1x14]")
	// 4. numbers read as aired but titles in names win where present
	check("aired by title", OrderReq{ByTitle: true},
		"Firefly - 1x01 - The Train Job | Firefly - 1x02 - Bushwhacked | ERR(Not found in Firefly: S01E06) | Firefly - 1x12 - Heart of Gold")
	// 5. aired files renamed into DVD order
	check("aired->dvd", OrderReq{From: "", To: "1"},
		"Firefly - 1x02 - The Train Job [was 1x01] | Firefly - 1x03 - Bushwhacked [was 1x02] | ERR(Not found in Firefly: S01E06) | ERR(Not found in Firefly: S01E14)")
	// an episode missing from the target order
	res, _ := matchTVOrder(ctx, "tvmaze", hit, all[:1], OrderReq{From: "", To: "1"})
	_ = res
	mk(t, filepath.Join(dir, "SP"), "Firefly.S00E01.mkv")
	sp := addAll(t, "tv", filepath.Join(dir, "SP"))
	res, _ = matchTVOrder(ctx, "tvmaze", hit, []int{sp["Firefly.S00E01.mkv"]}, OrderReq{From: "", To: "1"})
	if res[0].Status != "error" || !strings.Contains(res[0].Message, "isn't in the order") {
		t.Errorf("special not in DVD order: %+v", res[0])
	}
}

func TestFileTitle(t *testing.T) {
	cases := map[string]string{
		"Firefly - 1x01 - The Train Job.mkv":                "The Train Job",
		"Firefly.S01E02.Bushwhacked.720p.HDTV.x264-GRP.mkv": "Bushwhacked",
		"Firefly.S01E03.720p.BluRay.mkv":                    "",
		"Firefly S01E11 Serenity [1080p].mkv":               "Serenity",
		"Show - S02E05E06 - Exodus (1) & Exodus (2).mkv":    "Exodus (1) & Exodus (2)",
		"South.Park.S01E01.Cartman.Gets.an.Anal.Probe.mkv":  "Cartman Gets an Anal Probe",
		"no numbers here.mkv":                               "",
		"Show 1x01.mkv":                                     "",
	}
	for in, want := range cases {
		if got := fileTitle(in); got != want {
			t.Errorf("fileTitle(%q) = %q, want %q", in, got, want)
		}
	}
	sh := &sources.Show{Episodes: []sources.Episode{
		{Season: 1, Number: 1, Title: "Pilot"}, {Season: 1, Number: 2, Title: "Pilot"}, {Season: 0, Number: 1, Title: "Gag Reel"},
		{Season: 2, Number: 1, Title: "Our Mrs. Reynolds"}, {Season: 2, Number: 2, Title: "Out of Gas"}, {Season: 2, Number: 3, Title: "Out of Gas Again"},
	}}
	for in, want := range map[string]string{"our mrs reynolds": "2x01", "Out of Gas": "2x02", "Out.of.Gas.Again": "2x03", "Out of gas, again (extended)": "2x03", "Pilot": "", "gag reel": "0x01", "Gag": ""} {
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
