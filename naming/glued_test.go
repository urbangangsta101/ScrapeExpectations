package naming

import "testing"

func TestGluedNames(t *testing.T) {
	for in, want := range map[string][2]any{
		"evildeadburn2006.mkv":       {"evildeadburn", 2006},
		"EvilDeadBurn2026.1080p.mkv": {"EvilDeadBurn", 2026},
		"Apollo13.mkv":               {"Apollo13", 0},
		"1917.2019.mkv":              {"1917", 2019},
		"Blade.Runner.2049.2017.mkv": {"Blade Runner 2049", 2017},
	} {
		p := ParseMovie(in)
		if p.Title != want[0] || p.Year != want[1] {
			t.Errorf("%s: %q %d", in, p.Title, p.Year)
		}
	}
	for in, want := range map[string]string{"southpark1x01.mkv": "southpark", "southparks01e01.mkv": "southpark", "South.Park.S01E01.mkv": "South Park"} {
		if p := ParseTV(in); !p.OK || p.Show != want || p.Season != 1 || p.Episodes[0] != 1 {
			t.Errorf("%s: %+v", in, p)
		}
	}
	for in, want := range map[string]string{"evildeadburn2006": "evil dead burn 2006", "evildeadburn": "evil dead burn", "Apollo13": "Apollo 13"} {
		if got := Segment(in); got != want {
			t.Errorf("Segment(%q) = %q, want %q", in, got, want)
		}
	}
}
