package tags

import (
	"os"
	"testing"
)

func TestReadVideoInfo(t *testing.T) {
	if _, err := os.Stat("testdata/video/m.mp4"); err != nil {
		t.Skip("sample files missing (made with ffmpeg)")
	}
	if v := ReadVideoInfo("testdata/video/m.mp4"); v.Title != "Saving Private Ryan" || v.Year != 1998 {
		t.Errorf("mp4: %+v", v)
	}
	if v := ReadVideoInfo("testdata/video/t.m4v"); v.Show != "Breaking Bad" || v.Season != 1 || v.Episode != 1 {
		t.Errorf("m4v: %+v", v)
	}
	if v := ReadVideoInfo("testdata/video/k.mkv"); v.Title != "Saving.Private.Ryan.1998.1080p.WEB-GROUP" {
		t.Errorf("mkv: %+v", v)
	}
}
