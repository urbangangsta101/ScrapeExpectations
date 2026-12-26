package main

import (
	"strings"
	"testing"

	"mediarenamer/sources"
)

func TestGaps(t *testing.T) {
	sh := &sources.Show{Name: "Breaking Bad", Episodes: []sources.Episode{
		{Season: 0, Number: 1, Title: "Special"},
		{Season: 1, Number: 1, AirDate: "2020-01-01"}, {Season: 1, Number: 2, AirDate: "2020-01-08"}, {Season: 1, Number: 3, AirDate: "2020-01-15"},
		{Season: 1, Number: 4, AirDate: "2020-01-22"}, {Season: 1, Number: 5},
		{Season: 2, Number: 1, AirDate: "2026-12-01"}, {Season: 2, Number: 2, AirDate: "2026-12-08"}, {Season: 2, Number: 3, AirDate: "2027-01-05"},
	}}
	ep := func(s, n int) *sources.Episode {
		for i := range sh.Episodes {
			if sh.Episodes[i].Season == s && sh.Episodes[i].Number == n {
				return &sh.Episodes[i]
			}
		}
		return nil
	}
	// 1x02 and 1x03 in one file count as two; 1x04 missing; 2x03 not aired yet; specials ignored
	note, warn := seasonGaps(sh, []*sources.Episode{ep(1, 1), ep(1, 2), ep(1, 3), ep(1, 5), ep(2, 1), ep(2, 2), ep(0, 1)}, "2026-12-18")
	if !warn || note != "Breaking Bad - Season 01: Missing 1 of 5 (1x04) · Breaking Bad - Season 02: Complete (2 episodes)" {
		t.Errorf("got %q %v", note, warn)
	}
	note, warn = seasonGaps(sh, []*sources.Episode{ep(2, 1), ep(2, 2)}, "2026-12-18")
	if warn || note != "Breaking Bad - Season 02: Complete (2 episodes)" {
		t.Errorf("got %q %v", note, warn)
	}
	alb := &sources.Album{Title: "Rumours", Artist: "Fleetwood Mac", Year: 1977, Discs: 1,
		Tracks: []sources.Track{{Number: 1, Title: "Second Hand News"}, {Number: 2, Title: "Dreams"}, {Number: 3, Title: "Never Going Back Again"}}}
	note, warn = albumGaps(alb, map[int]bool{0: true, 2: true})
	if !warn || note != "Fleetwood Mac - Rumours (1977): Missing 1 of 3 tracks (02 Dreams)" {
		t.Errorf("album: %q", note)
	}
	note, _ = albumGaps(alb, map[int]bool{0: true, 1: true, 2: true})
	if note != "Fleetwood Mac - Rumours (1977): Complete (3 tracks)" {
		t.Errorf("album complete: %q", note)
	}
	if !strings.HasSuffix(shortList([]string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}), "and 4 more") {
		t.Error("shortList")
	}
}
