package naming

import (
	"reflect"
	"testing"
)

func TestParseTV(t *testing.T) {
	cases := []struct {
		in   string
		show string
		year int
		s    int
		eps  []int
		abs  bool
	}{
		{"Breaking.Bad.S01E03.720p.BluRay.x264.mkv", "Breaking Bad", 0, 1, []int{3}, false},
		{"The Office (US) - 2x05 - Halloween.avi", "The Office (US)", 0, 2, []int{5}, false},
		{"Doctor.Who.2005.S10E01.HDTV.mp4", "Doctor Who", 2005, 10, []int{1}, false},
		{"friends.s05e01e02.mkv", "friends", 0, 5, []int{1, 2}, false},
		{"Lost - S01E01-E03.mkv", "Lost", 0, 1, []int{1, 2, 3}, false},
		{"Lost 1x01-1x02 Pilot.mkv", "Lost", 0, 1, []int{1, 2}, false},
		{"[SubsPlease] Frieren - 12 (1080p) [ABCD1234].mkv", "Frieren", 0, 0, []int{12}, true},
		{"One Piece Episode 1071.mkv", "One Piece", 0, 0, []int{1071}, true},
		{"Breaking Bad Season 1 Episode 4.mp4", "Breaking Bad", 0, 1, []int{4}, false},
		{"Show_Name_S2E7.mkv", "Show Name", 0, 2, []int{7}, false},
		{`C:\TV\The Wire\Season 3\S03E04.mkv`, "The Wire", 0, 3, []int{4}, false},
	}
	for _, c := range cases {
		got := ParseTV(c.in)
		if !got.OK || got.Show != c.show || got.Year != c.year || got.Season != c.s || !reflect.DeepEqual(got.Episodes, c.eps) || got.Absolute != c.abs {
			t.Errorf("ParseTV(%q) = %+v", c.in, got)
		}
	}
}

func TestParseTVExtra(t *testing.T) {
	// date-based (daily shows)
	dates := map[string][2]string{
		"The.Daily.Show.2023.05.01.1080p.WEB.mkv":      {"The Daily Show", "2023-05-01"},
		"Jimmy Kimmel Live 2024-11-05 HDTV.mp4":        {"Jimmy Kimmel Live", "2024-11-05"},
		"Late Night with Seth Meyers - 2022 03 14.mkv": {"Late Night with Seth Meyers", "2022-03-14"},
	}
	for in, want := range dates {
		got := ParseTV(in)
		if !got.OK || got.Show != want[0] || got.Date != want[1] || len(got.Episodes) != 0 {
			t.Errorf("date ParseTV(%q) = %+v", in, got)
		}
	}
	// 3-digit SEE and Part
	more := []struct {
		in   string
		show string
		s    int
		eps  []int
		abs  bool
	}{
		{"Knight Rider 102.avi", "Knight Rider", 1, []int{2}, false},
		{"Columbo.305.mkv", "Columbo", 3, []int{5}, false},
		{"Band of Brothers - Part 3.mkv", "Band of Brothers", 0, []int{3}, true},
		{"Sherlock S01E01 1080p HEVC EAC3.mkv", "Sherlock", 1, []int{1}, false},
	}
	for _, c := range more {
		got := ParseTV(c.in)
		if !got.OK || got.Show != c.show || got.Season != c.s || !reflect.DeepEqual(got.Episodes, c.eps) || got.Absolute != c.abs {
			t.Errorf("ParseTV(%q) = %+v", c.in, got)
		}
	}
	// a 3-digit number that is really a year or ep-0 must not be taken as SEE
	if g := ParseTV("Movie 300.mkv"); len(g.Episodes) != 0 {
		t.Errorf("300 wrongly parsed: %+v", g)
	}
}

func TestParseMovie(t *testing.T) {
	cases := []struct {
		in    string
		title string
		year  int
		part  int
	}{
		{"The.Howling.1981.1080p.BluRay.x264.mkv", "The Howling", 1981, 0},
		{"Alien Romulus (2024).mp4", "Alien Romulus", 2024, 0},
		{"2001.A.Space.Odyssey.1968.REMASTERED.mkv", "2001 A Space Odyssey", 1968, 0},
		{"Blade Runner 2049 (2017) [1080p].mkv", "Blade Runner 2049", 2017, 0},
		{"Heat.CD1.avi", "Heat", 0, 1},
		{"Some Movie 720p WEB-DL.mkv", "Some Movie", 0, 0},
	}
	for _, c := range cases {
		got := ParseMovie(c.in)
		if got.Title != c.title || got.Year != c.year || got.Part != c.part {
			t.Errorf("ParseMovie(%q) = %+v", c.in, got)
		}
	}
}

func TestNames(t *testing.T) {
	on := Options{ArticleLast: true}
	off := Options{}
	check := func(got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
	check(MovieName(DefaultMovieTemplate, "The Howling", 1981, 0, on), "Howling, The (1981)")
	check(MovieName(DefaultMovieTemplate, "The Howling", 1981, 0, off), "The Howling (1981)")
	check(MovieName(DefaultMovieTemplate, "Alien: Romulus", 2024, 0, on), "Alien - Romulus (2024)")
	check(MovieName(DefaultMovieTemplate, "The Lord of the Rings: The Two Towers", 2002, 0, on), "Lord of the Rings, The - The Two Towers (2002)")
	check(MovieName(DefaultMovieTemplate, "Theodore Rex", 1995, 0, on), "Theodore Rex (1995)")
	check(MovieName(DefaultMovieTemplate, "Mystery Movie", 0, 0, on), "Mystery Movie")
	check(MovieName(DefaultMovieTemplate, "What? Why/How", 2000, 2, off), "What Why-How (2000) - Part 2")
	check(TVName(DefaultTVTemplate, "The Office", 0, []Episode{{2, 5, "Halloween"}}, on), "Office, The - 2x05 - Halloween")
	check(TVName(DefaultTVTemplate, "Lost", 0, []Episode{{1, 1, "Pilot (1)"}, {1, 2, "Pilot (2)"}}, on), "Lost - 1x01 & 1x02 - Pilot (1) & Pilot (2)")
	check(TVName(DefaultTVTemplate, "Lost", 0, []Episode{{1, 23, "Exodus (1)"}, {1, 24, "Exodus (2)"}, {1, 25, "Exodus (3)"}}, on), "Lost - 1x23 & 1x24 & 1x25 - Exodus (1) & Exodus (2) & Exodus (3)")
	check(TVName("S{season:00}E{episode:00} - {title}", "Lost", 0, []Episode{{1, 1, "Pilot (1)"}, {1, 2, "Pilot (2)"}}, on), "S01E01 & S01E02 - Pilot (1) & Pilot (2)")
	check(TVName(DefaultTVTemplate, "Star Wars: Andor", 0, []Episode{{1, 10, "One Way Out"}}, off), "Star Wars - Andor - 1x10 - One Way Out")
	check(TVName(DefaultTVTemplate, "The Mandalorian", 0, []Episode{{2, 2, "Chapter 10: The Passenger"}}, off), "The Mandalorian - 2x02 - Chapter 10 - The Passenger")
	check(TVName(DefaultTVTemplate, "Frieren", 0, []Episode{{1, 112, ""}}, off), "Frieren - 1x112")
	check(MusicName(DefaultMusicTemplate, 3, 1, "Paranoid Android", "Radiohead", "OK Computer", 1997), "03 - Paranoid Android")
}

func TestParseMovieFile(t *testing.T) {
	cases := map[string][2]any{
		`D:\Movies\The Matrix (1999)\tm-1080p.mkv`:                {"The Matrix", 1999},
		`D:\Movies\Heat (1995)\movie.mkv`:                         {"Heat", 1995},
		`D:\Movies\Heat (1995)\Heat.1995.1080p.mkv`:               {"Heat", 1995},
		`D:\Movies\Misc\Alien.Romulus.2024.mkv`:                   {"Alien Romulus", 2024},
		`D:\Movies\Blade Runner 2049 (2017)\br2049-2160p-WEB.mkv`: {"Blade Runner 2049", 2017},
	}
	for in, want := range cases {
		got := ParseMovieFile(in)
		if got.Title != want[0] || got.Year != want[1] {
			t.Errorf("ParseMovieFile(%q) = %+v", in, got)
		}
	}
}

func TestSeasonFolder(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		rest string
		ok   bool
	}{
		{"S01", 1, "", true},
		{"Season 1", 1, "", true},
		{"season 02", 2, "", true},
		{"Series 3", 3, "", true},
		{"S01 (2008)", 1, "", true},
		{"Breaking.Bad.S01.1080p.BluRay.x264", 1, "Breaking Bad", true},
		{"The Office (US) Season 2 Complete", 2, "The Office (US)", true},
		{"Breaking Bad", 0, "", false},
		{"Specials", 0, "", false},
		{"S01 Bonus Disc", 0, "", false},
		{"Sopranos", 0, "", false},
	}
	for _, c := range cases {
		n, rest, ok := SeasonFolder(c.in)
		if ok != c.ok || n != c.n || rest != c.rest {
			t.Errorf("SeasonFolder(%q) = %d %q %v", c.in, n, rest, ok)
		}
	}
}

func TestPartMarker(t *testing.T) {
	cases := map[string][2]any{
		"Pilot (1)":               {"Pilot", 1},
		"Exodus (Part 2)":         {"Exodus", 2},
		"The Fight: Part 1":       {"The Fight", 1},
		"Ozymandias - Part Two":   {"Ozymandias", 2},
		"Pilot, Part 3":           {"Pilot", 3},
		"The Beginning, Pt. 2":    {"The Beginning", 2},
		"Heroes (II)":             {"Heroes", 2},
		"The Pandorica Opens (1)": {"The Pandorica Opens", 1},
	}
	for in, want := range cases {
		b, n, ok := PartMarker(in)
		if !ok || b != want[0] || n != want[1] {
			t.Errorf("PartMarker(%q) = %q %d %v", in, b, n, ok)
		}
	}
	for _, in := range []string{"Part Time Lover", "The Party", "Tabula Rasa", "(1)", "Catch-22", "District 9"} {
		if _, _, ok := PartMarker(in); ok {
			t.Errorf("PartMarker(%q) should not match", in)
		}
	}
}

func TestSubtitleSuffix(t *testing.T) {
	howling := [][]string{Tokens("The.Howling.1981.1080p.BluRay.x264-GRP"), Tokens("Howling, The"), Tokens("The Howling"), Tokens("Howling")}
	johnny := [][]string{Tokens("Johnny.English.2003.720p"), Tokens("Johnny English")}
	cases := []struct {
		stem string
		pre  [][]string
		want string
	}{
		{"the.howling.english", howling, "en"},
		{"johnny.english.fr", johnny, "fr"},
		{"johnny.english", johnny, ""},
		{"Johnny.English.2003.720p.English", johnny, "en"},
		{"The.Howling.1981.1080p.BluRay.x264-GRP.eng", howling, "en"},
		{"English", howling, "en"},
		{"2_English", howling, "en"},
		{"eng.forced", howling, "en.forced"},
		{"Howling.English.SDH", howling, "en.sdh"},
		{"the.howling.en.hi", howling, "en.sdh"},
		{"the.howling.English (Hearing Impaired)", howling, "en.sdh"},
		{"howling", howling, ""},
		{"the.howling.pt-br", howling, "pt-BR"},
		{"French", howling, "fr"},
		{"Spanish (Latin America)", howling, "es"},
		{"Chinese (Simplified)", howling, "zh"},
		{"the.howling.hi", howling, "hi"},
		{"The Howling.Deutsch.Forced", howling, "de.forced"},
	}
	for _, c := range cases {
		if got := SubtitleSuffix(c.stem, c.pre); got != c.want {
			t.Errorf("SubtitleSuffix(%q) = %q, want %q", c.stem, got, c.want)
		}
	}
}
