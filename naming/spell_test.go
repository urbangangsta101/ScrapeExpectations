package naming

import "testing"

func TestCorrect(t *testing.T) {
	for in, want := range map[string]string{
		"godfathr":                "godfather",
		"the shawshak redemption": "the shawshank redemption",
		"avatr":                   "avatar",
		"casino royal":            "casino royal",
		"inception":               "inception",
		"Howling":                 "Howling",
	} {
		if got := Correct(in); got != want {
			t.Errorf("Correct(%q) = %q, want %q", in, got, want)
		}
	}
}
