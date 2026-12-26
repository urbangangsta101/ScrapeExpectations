package naming

import "testing"

func TestEpisodeForms(t *testing.T) {
	for name, want := range map[string][2]int{
		"Breaking Bad 1x6.mkv":                   {1, 6},
		"Breaking Bad - s1ep01.mkv":              {1, 1},
		"Breaking Bad - series 1 episode 05.mkv": {1, 5},
		"Show.S02EP10.720p.mkv":                  {2, 10},
		"Show - Series 3 - Episode 2.mkv":        {3, 2},
	} {
		p := ParseTV(name)
		if !p.OK || p.Show != "Breaking Bad" && p.Show != "Show" || p.Season != want[0] || len(p.Episodes) != 1 || p.Episodes[0] != want[1] || p.Absolute {
			t.Errorf("%q: %+v", name, p)
		}
	}
	if p := ParseTV("Movie.2010.1080p.DTS.5.1.x264.mkv"); p.OK {
		t.Errorf("codec read as an episode: %+v", p)
	}
}
