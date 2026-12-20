package tags

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// what ffprobe sees in a file: its tags, and whether a cover picture is there
func probe(t *testing.T, path string) (map[string]string, bool) {
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format_tags:stream_tags:stream=codec_type,disposition", "-of", "flat", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	tags := map[string]string{}
	art := false
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"`)
		if strings.Contains(k, "codec_type") && v == "video" || strings.HasSuffix(k, "attached_pic") && v == "1" {
			art = true
		}
		if i := strings.Index(k, ".tags."); i >= 0 && (strings.HasPrefix(k, "format.") || strings.HasPrefix(k, "streams.stream.0.")) {
			tags[strings.ToLower(k[i+6:])] = v
		}
	}
	return tags, art
}

func audioMD5(t *testing.T, path string) string {
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:a", "-f", "md5", "-").Output()
	if err != nil {
		t.Fatalf("ffmpeg %s: %v", path, err)
	}
	return strings.TrimSpace(string(out))
}

func TestFullWrite(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("needs ffmpeg")
	}
	if _, err := os.Stat("testdata/fullwrite/in.mp3"); err != nil {
		t.Skip("sample files missing")
	}
	nt := Tags{Title: "Devil In I", Artist: "Slipknot", AlbumArtist: "Slipknot", Album: ".5: The Gray Chapter", Genre: "Metal",
		Track: 4, TrackTotal: 14, Disc: 1, DiscTotal: 1, Year: 2014}
	for _, ext := range []string{"mp3", "flac", "ogg", "m4a"} {
		for _, removeArt := range []bool{false, true} {
			dir := t.TempDir()
			p := filepath.Join(dir, "x."+ext)
			b, _ := os.ReadFile("testdata/fullwrite/in." + ext)
			os.WriteFile(p, b, 0o644)
			before := audioMD5(t, p)
			orig, hadArt := probe(t, p)
			hadGain := strings.Contains(strings.ToLower(strings.Join(keys(orig), " ")), "replaygain")
			if err := Write(p, nt, WriteOptions{RemoveArt: removeArt}); err != nil {
				t.Fatalf("%s: %v", ext, err)
			}
			got, art := probe(t, p)
			if audioMD5(t, p) != before {
				t.Errorf("%s: audio changed", ext)
			}
			for _, k := range []string{"comment", "encoded_by", "encodedby", "lyrics", "publisher", "organization", "label"} {
				for gk, v := range got {
					if strings.HasPrefix(gk, k) {
						t.Errorf("%s: %s left: %q", ext, gk, v)
					}
				}
			}
			if got["title"] != "Devil In I" || got["artist"] != "Slipknot" || got["album"] != ".5: The Gray Chapter" || got["genre"] != "Metal" {
				t.Errorf("%s: %v", ext, got)
			}
			aa := got["album_artist"] + got["albumartist"]
			if aa != "Slipknot" {
				t.Errorf("%s album artist: %v", ext, got)
			}
			if tr := got["track"] + got["tracknumber"]; tr != "4/14" && tr != "4" {
				t.Errorf("%s track: %v", ext, got)
			}
			if hadGain && !strings.Contains(strings.ToLower(strings.Join(keys(got), " ")), "replaygain") {
				t.Errorf("%s: replaygain lost: %v", ext, got)
			}
			if hadArt && art == removeArt {
				t.Errorf("%s removeArt=%v: art there %v", ext, removeArt, art)
			}
			if r, err := Read(p); err != nil || r.Title != "Devil In I" || r.Track != 4 || r.Year != 2014 {
				t.Errorf("%s read back: %+v %v", ext, r, err)
			}
		}
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// an MP3 with an APEv2 tag (holding a comment) before its ID3v1 tag: the APE tag goes
func TestWriteDropsAPE(t *testing.T) {
	src, err := os.ReadFile("testdata/fullwrite/in.mp3")
	if err != nil || len(src) < 128 || string(src[len(src)-128:len(src)-125]) != "TAG" {
		t.Skip("sample file missing")
	}
	item := func(k, v string) []byte {
		b := make([]byte, 8)
		binary.LittleEndian.PutUint32(b, uint32(len(v)))
		return append(append(append(b, k...), 0), v...)
	}
	items := append(item("Comment", "ape junk www.x.com"), item("Title", "Old")...)
	foot := make([]byte, 32)
	copy(foot, "APETAGEX")
	binary.LittleEndian.PutUint32(foot[8:], 2000)
	binary.LittleEndian.PutUint32(foot[12:], uint32(len(items)+32))
	binary.LittleEndian.PutUint32(foot[16:], 2)
	body := append(append(append([]byte{}, src[:len(src)-128]...), items...), foot...)
	body = append(body, src[len(src)-128:]...)
	p := filepath.Join(t.TempDir(), "ape.mp3")
	os.WriteFile(p, body, 0o644)
	before := audioMD5(t, p)
	if err := Write(p, Tags{Title: "New", Artist: "A"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "APETAGEX") || strings.Contains(string(b), "ape junk") {
		t.Error("APE tag left")
	}
	if string(b[len(b)-128:len(b)-125]) != "TAG" {
		t.Error("ID3v1 lost")
	}
	if audioMD5(t, p) != before {
		t.Error("audio changed")
	}
	if r, _ := Read(p); r.Title != "New" || r.Artist != "A" {
		t.Errorf("read back %+v", r)
	}
}
