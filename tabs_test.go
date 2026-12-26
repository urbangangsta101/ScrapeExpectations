package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestTabsKeepApart(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Setenv("APPDATA", dir)
	loadSettings()
	root := filepath.Join(dir, "Downloads")
	mk(t, root, "Family Guy - 1x01 - Death Has a Shadow.mkv", "Breaking.Bad.S01E02.mkv", "The.Daily.Show.2023.05.01.mkv", "familyguy1x02.mkv",
		"Howling, The (1981).mkv", "1917 (2019).mkv", "District.9.2009.mkv", "Naruto - 005.mkv", "random clip.mkv")
	names := func(mode string) string {
		list, _, _, err := addPathsEx([]string{root}, true, mode)
		if err != nil {
			t.Fatal(err)
		}
		var o []string
		for _, it := range list {
			o = append(o, it.Name)
		}
		sort.Strings(o)
		return strings.Join(o, ", ")
	}
	if got := names("movie"); got != "1917 (2019).mkv, District.9.2009.mkv, Howling, The (1981).mkv, Naruto - 005.mkv, random clip.mkv" || otherTabCount != 4 {
		t.Errorf("movies tab: %s (%d left out)", got, otherTabCount)
	}
	if got := names("tv"); got != "Breaking.Bad.S01E02.mkv, Family Guy - 1x01 - Death Has a Shadow.mkv, Naruto - 005.mkv, The.Daily.Show.2023.05.01.mkv, familyguy1x02.mkv, random clip.mkv" || otherTabCount != 3 {
		t.Errorf("tv tab: %s (%d left out)", got, otherTabCount)
	}
}
