package tags

import (
	"os"
	"path/filepath"
	"testing"
)

// MP3s tagged every common way (made with mutagen and by hand): ID3v2.2/2.3/2.4, UTF-8,
// UTF-16 with and without BOM, Latin-1, extended header, unsynchronised, ID3v1 only, APE only.
func TestID3Styles(t *testing.T) {
	files, _ := filepath.Glob("testdata/id3/*.mp3")
	if len(files) == 0 {
		t.Skip("sample files missing")
	}
	for _, f := range files {
		if filepath.Base(f) == "base.mp3" {
			continue
		}
		tg, err := Read(f)
		if err != nil || tg.Artist != "Slipknot" || tg.Title != "Devil In I" || tg.Album == "" {
			t.Errorf("%s: %v %+v", filepath.Base(f), err, tg)
		}
		if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
	}
}
