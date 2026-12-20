package tags

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

// VideoInfo is what a video file says about itself in its own tags, used when its file name
// doesn't identify it. iTunes-style MP4s carry show, season and episode; MKV files usually
// only a title (often the release name, which still has the title and year in it).
type VideoInfo struct {
	Title   string `json:"title,omitempty"`
	Show    string `json:"show,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Year    int    `json:"year,omitempty"`
}

// ReadVideoInfo reads a video's own tags; empty when it has none or the format isn't known.
func ReadVideoInfo(path string) VideoInfo {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return mp4VideoInfo(path)
	case ".mkv", ".webm":
		return mkvVideoInfo(path)
	}
	return VideoInfo{}
}

func mp4VideoInfo(path string) VideoInfo {
	var vi VideoInfo
	f, err := os.Open(path)
	if err != nil {
		return vi
	}
	defer f.Close()
	moov, _, _, err := loadMoov(f)
	if err != nil {
		return vi
	}
	ilst := ilstOf(moov, false)
	if ilst == nil {
		return vi
	}
	num := func(v []byte) int {
		switch len(v) {
		case 1:
			return int(v[0])
		case 2:
			return int(binary.BigEndian.Uint16(v))
		case 4:
			return int(binary.BigEndian.Uint32(v))
		}
		return 0
	}
	for _, it := range ilst.Children {
		v := itemData(it)
		switch it.Type {
		case mp4Name:
			vi.Title = strings.TrimSpace(string(v))
		case "tvsh":
			vi.Show = strings.TrimSpace(string(v))
		case "tvsn":
			vi.Season = num(v)
		case "tves":
			vi.Episode = num(v)
		case mp4Year:
			if len(v) >= 4 {
				vi.Year = atoi(string(v[:4]))
			}
		}
	}
	return vi
}

func mkvVideoInfo(path string) VideoInfo {
	var vi VideoInfo
	f, err := os.Open(path)
	if err != nil {
		return vi
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return vi
	}
	head, err := readEBML(f, 0)
	if err != nil || head.ID != ebmlHeaderID || head.Size < 0 {
		return vi
	}
	seg, err := readEBML(f, head.end())
	if err != nil || seg.ID != mkvSegment {
		return vi
	}
	for p := seg.DataOff; p < fi.Size(); {
		el, err := readEBML(f, p)
		if err != nil || el.Size < 0 || el.ID == mkvCluster {
			break
		}
		if el.ID == mkvInfo {
			for _, c := range ebmlChildren(f, el) {
				if c.ID == mkvTitle && c.Size > 0 && c.Size < 4096 {
					b := make([]byte, c.Size)
					f.ReadAt(b, c.DataOff)
					vi.Title = strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
				}
			}
			break
		}
		p = el.end()
	}
	return vi
}
