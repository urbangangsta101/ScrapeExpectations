package naming

import "testing"

func TestSegment(t *testing.T) {
	cases := map[string]string{
		"savingprivateryan":      "saving private ryan",
		"casinoroyal":            "casino royal",
		"casinoroyale":           "casino royale",
		"theshawshankredemption": "the shawshank redemption",
		"familyguy":              "family guy",
		"breakingbad":            "breaking bad",
		"thewalkingdead":         "the walking dead",
		"gameofthrones":          "game of thrones",
		"Saving Private Ryan":    "Saving Private Ryan",
		"Inception":              "Inception",
		"Avatar":                 "Avatar",
		"strangerthings 2016":    "stranger things 2016",
		"Up":                     "Up",
	}
	for in, want := range cases {
		if got := Segment(in); got != want {
			t.Errorf("Segment(%q) = %q, want %q", in, got, want)
		}
	}
}
