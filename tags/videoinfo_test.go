package tags

import (
	"os"
	"testing"
)

func TestReadVideoInfo(t *testing.T) {
	if _, err := os.Stat("testdata/video/m.mp4"); err != nil {
		t.Skip("sample files missing (made with ffmpeg)")
	}
	if v := ReadVideoInfo("testdata/video/m.mp4"); v.Title != "Evil Dead Burn" || v.Year != 2026 {
		t.Errorf("mp4: %+v", v)
	}
	if v := ReadVideoInfo("testdata/video/t.m4v"); v.Show != "Firefly" || v.Season != 1 || v.Episode != 1 {
		t.Errorf("m4v: %+v", v)
	}
	if v := ReadVideoInfo("testdata/video/k.mkv"); v.Title != "Evil.Dead.Burn.2026.1080p.WEB-GROUP" {
		t.Errorf("mkv: %+v", v)
	}
}
