package tags

import (
	"os"
	"testing"
)

func TestAlbumArtistRead(t *testing.T) {
	for _, e := range []string{"mp3", "flac", "m4a", "ogg", "opus"} {
		if _, err := os.Stat("testdata/albumartist/t." + e); err != nil {
			t.Skip("sample files missing (made with ffmpeg)")
		}
		tg, err := Read("testdata/albumartist/t." + e)
		if err != nil || tg.AlbumArtist != "Various Artists" || tg.Artist != "Track Guy" || tg.Disc != 2 {
			t.Errorf("%s: %v %+v", e, err, tg)
		}
	}
}
