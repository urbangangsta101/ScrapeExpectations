package naming

import "testing"

func TestGluedNames(t *testing.T) {
	for in, want := range map[string][2]any{
		"savingprivateryan1998.mkv":       {"savingprivateryan", 1998},
		"SavingPrivateRyan1998.1080p.mkv": {"SavingPrivateRyan", 1998},
		"District9.mkv":                   {"District9", 0},
		"1917.2019.mkv":                   {"1917", 2019},
		"Blade.Runner.2049.2017.mkv":      {"Blade Runner 2049", 2017},
	} {
		p := ParseMovie(in)
		if p.Title != want[0] || p.Year != want[1] {
			t.Errorf("%s: %q %d", in, p.Title, p.Year)
		}
	}
	for in, want := range map[string]string{"familyguy1x01.mkv": "familyguy", "familyguys01e01.mkv": "familyguy", "Family.Guy.S01E01.mkv": "Family Guy"} {
		if p := ParseTV(in); !p.OK || p.Show != want || p.Season != 1 || p.Episodes[0] != 1 {
			t.Errorf("%s: %+v", in, p)
		}
	}
	for in, want := range map[string]string{"savingprivateryan1998": "saving private ryan 1998", "savingprivateryan": "saving private ryan", "District9": "District 9"} {
		if got := Segment(in); got != want {
			t.Errorf("Segment(%q) = %q, want %q", in, got, want)
		}
	}
}
