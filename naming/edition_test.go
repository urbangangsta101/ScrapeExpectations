package naming

import "testing"

func TestEditions(t *testing.T) {
	cases := []struct{ file, title, ed string }{
		{"Alien.1979.Directors.Cut.1080p.BluRay.mkv", "Alien", "Director's Cut"},
		{"Blade Runner (1982) Final Cut.mkv", "Blade Runner", "Final Cut"},
		{"the.howling.1981.unrated.mkv", "the howling", "Unrated"},
		{"Aliens.1986.Special.Edition.mkv", "Aliens", "Special Edition"},
		{"The.Lord.of.the.Rings.2001.EXTENDED.2160p.mkv", "The Lord of the Rings", "Extended"},
		{"Uncut.Gems.2019.1080p.mkv", "Uncut Gems", ""},
		{"Alien Directors Cut.mkv", "Alien", "Director's Cut"},
		{"Apocalypse.Now.1979.Redux.mkv", "Apocalypse Now", "Redux"},
		{"Movie.2010.Theatrical.Cut.mkv", "Movie", "Theatrical"},
		{"The.Extended.Family.2020.mkv", "The Extended Family", ""},
	}
	for _, c := range cases {
		p := ParseMovie(c.file)
		if p.Edition != c.ed || !eqFold(p.Title, c.title) {
			t.Errorf("%s: got title %q edition %q, want %q %q", c.file, p.Title, p.Edition, c.title, c.ed)
		}
	}
	if n := MovieNameEdition("{title} ({year})", "Alien", 1979, 0, "Director's Cut", "", Options{}); n != "Alien (1979) (Director's Cut)" {
		t.Error(n)
	}
	if n := MovieNameEdition("{title} ({year})", "Alien", 1979, 1, "Director's Cut", "plex", Options{}); n != "Alien (1979) {edition-Director's Cut} - Part 1" {
		t.Error(n)
	}
	for in, want := range map[string]string{"Alien (1979) (Director's Cut)": "Alien (1979)", "Alien (1979) {edition-Unrated}": "Alien (1979)", "Alien (1979)": "Alien (1979)", "Ocean's Eleven (2001)": "Ocean's Eleven (2001)"} {
		if got := StripEdition(in); got != want {
			t.Errorf("StripEdition(%q) = %q", in, got)
		}
	}
}

func eqFold(a, b string) bool { return len(a) == len(b) && (a == b || lower(a) == lower(b)) }
func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
