package naming

import "testing"

func TestCorrect(t *testing.T) {
	for in, want := range map[string]string{
		"godfathr":                "godfather",
		"the shawshak redemption": "the shawshank redemption",
		"avatr":                   "avatar",
		"battle royal":            "battle royal",
		"inception":               "inception",
		"Evil Dead":               "Evil Dead",
	} {
		if got := Correct(in); got != want {
			t.Errorf("Correct(%q) = %q, want %q", in, got, want)
		}
	}
}
