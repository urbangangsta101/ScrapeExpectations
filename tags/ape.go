package tags

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
)

// readAPE reads an APEv2 (or v1) tag at the end of a file, as some rippers write on MP3s.
// Only used to fill in what ID3 tags don't say.
func readAPE(f *os.File) *Tags {
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	end := fi.Size()
	tail := make([]byte, 128)
	if end >= 128 {
		f.ReadAt(tail, end-128)
		if string(tail[:3]) == "TAG" { // an ID3v1 tag sits after the APE tag
			end -= 128
		}
	}
	if end < 32 {
		return nil
	}
	foot := make([]byte, 32)
	if _, err := f.ReadAt(foot, end-32); err != nil || string(foot[:8]) != "APETAGEX" {
		return nil
	}
	size := int64(binary.LittleEndian.Uint32(foot[12:]))
	count := int(binary.LittleEndian.Uint32(foot[16:]))
	if size < 32 || size > end || size > 1<<20 || count > 1000 {
		return nil
	}
	body := make([]byte, size-32)
	if _, err := f.ReadAt(body, end-size); err != nil {
		return nil
	}
	var t Tags
	for i := 0; i < count && len(body) > 8; i++ {
		n := int(binary.LittleEndian.Uint32(body))
		flags := binary.LittleEndian.Uint32(body[4:])
		body = body[8:]
		k := bytes.IndexByte(body, 0)
		if k < 0 || k+1+n > len(body) {
			break
		}
		key, val := strings.ToLower(string(body[:k])), string(body[k+1:k+1+n])
		body = body[k+1+n:]
		if flags&0x6 != 0 { // binary item (cover art) or link
			continue
		}
		val = strings.TrimSpace(strings.SplitN(val, "\x00", 2)[0])
		switch key {
		case "title":
			t.Title = val
		case "artist":
			t.Artist = val
		case "album":
			t.Album = val
		case "album artist", "albumartist":
			t.AlbumArtist = val
		case "genre":
			t.Genre = val
		case "year", "date":
			if len(val) >= 4 {
				t.Year = atoi(val[:4])
			}
		case "track":
			t.Track = atoi(val)
		case "disc":
			t.Disc = atoi(val)
		}
	}
	return &t
}
