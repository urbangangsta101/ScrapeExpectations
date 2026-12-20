package tags

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

// VideoFPS returns a video's frame rate read from its container header, or 0 when it
// can't be read (variable frame rate files may report their average).
func VideoFPS(path string) float64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov", ".3gp":
		return mp4FPS(f)
	case ".mkv", ".mk3d", ".webm":
		return mkvFPS(f, st.Size())
	case ".avi":
		return aviFPS(f, st.Size())
	}
	return 0
}

func mp4FPS(f *os.File) float64 {
	moov, _, _, err := loadMoov(f)
	if err != nil {
		return 0
	}
	for _, trak := range moov.Children {
		if trak.Type != "trak" {
			continue
		}
		mdia := trak.child("mdia")
		if mdia == nil {
			continue
		}
		hdlr, mdhd := mdia.child("hdlr"), mdia.child("mdhd")
		if hdlr == nil || len(hdlr.Data) < 12 || string(hdlr.Data[8:12]) != "vide" || mdhd == nil || len(mdhd.Data) < 16 {
			continue
		}
		var scale uint32
		if mdhd.Data[0] == 1 {
			if len(mdhd.Data) < 24 {
				continue
			}
			scale = binary.BigEndian.Uint32(mdhd.Data[20:])
		} else {
			scale = binary.BigEndian.Uint32(mdhd.Data[12:])
		}
		var stts *mp4Atom
		if minf := mdia.child("minf"); minf != nil {
			if stbl := minf.child("stbl"); stbl != nil {
				stts = stbl.child("stts")
			}
		}
		if stts == nil || len(stts.Data) < 8 || scale == 0 {
			continue
		}
		// the most common frame length decides the rate
		n := int(binary.BigEndian.Uint32(stts.Data[4:]))
		var bestCount, bestDelta uint32
		for i := 0; i < n && 8+i*8+8 <= len(stts.Data); i++ {
			c := binary.BigEndian.Uint32(stts.Data[8+i*8:])
			d := binary.BigEndian.Uint32(stts.Data[12+i*8:])
			if c > bestCount && d > 0 {
				bestCount, bestDelta = c, d
			}
		}
		if bestDelta > 0 {
			return float64(scale) / float64(bestDelta)
		}
	}
	return 0
}

const (
	mkvTrackType       = 0x83
	mkvDefaultDuration = 0x23E383
)

func mkvFPS(f *os.File, size int64) float64 {
	head, err := readEBML(f, 0)
	if err != nil || head.ID != ebmlHeaderID || head.Size < 0 {
		return 0
	}
	seg, err := readEBML(f, head.end())
	if err != nil || seg.ID != mkvSegment {
		return 0
	}
	readUint := func(c ebmlEl) uint64 {
		if c.Size <= 0 || c.Size > 8 {
			return 0
		}
		b := make([]byte, c.Size)
		f.ReadAt(b, c.DataOff)
		var v uint64
		for _, x := range b {
			v = v<<8 | uint64(x)
		}
		return v
	}
	for p := seg.DataOff; p < size; {
		el, err := readEBML(f, p)
		if err != nil || el.Size < 0 || el.ID == mkvCluster {
			return 0
		}
		if el.ID == mkvTracks {
			for _, t := range ebmlChildren(f, el) {
				if t.ID != mkvTrack {
					continue
				}
				var typ, dur uint64
				for _, c := range ebmlChildren(f, t) {
					switch c.ID {
					case mkvTrackType:
						typ = readUint(c)
					case mkvDefaultDuration:
						dur = readUint(c)
					}
				}
				if typ == 1 && dur > 0 {
					return 1e9 / float64(dur)
				}
			}
			return 0
		}
		p = el.end()
	}
	return 0
}

func aviFPS(f *os.File, size int64) float64 {
	h := make([]byte, 12)
	if _, err := f.ReadAt(h, 0); err != nil || string(h[:4]) != "RIFF" || string(h[8:12]) != "AVI " {
		return 0
	}
	var fps, fallback float64
	var walk func(from, to int64, depth int)
	walk = func(from, to int64, depth int) {
		c := make([]byte, 12)
		for p := from; p+8 <= to && fps == 0; {
			if _, err := f.ReadAt(c[:8], p); err != nil {
				return
			}
			id := string(c[:4])
			n := int64(binary.LittleEndian.Uint32(c[4:8]))
			if p+8+n > to {
				return
			}
			switch {
			case id == "avih" && n >= 4:
				b := make([]byte, 4)
				f.ReadAt(b, p+8)
				if us := binary.LittleEndian.Uint32(b); us > 0 {
					fallback = 1e6 / float64(us)
				}
			case id == "strh" && n >= 28:
				b := make([]byte, 28)
				f.ReadAt(b, p+8)
				scale, rate := binary.LittleEndian.Uint32(b[20:]), binary.LittleEndian.Uint32(b[24:])
				if string(b[:4]) == "vids" && scale > 0 && rate > 0 {
					fps = float64(rate) / float64(scale)
				}
			case id == "LIST" && n >= 4 && depth < 3:
				f.ReadAt(c[8:12], p+8)
				if t := string(c[8:12]); t == "hdrl" || t == "strl" {
					walk(p+12, p+8+n, depth+1)
				} else if t == "movi" {
					return
				}
			}
			p += 8 + n + n%2
		}
	}
	end := 8 + int64(binary.LittleEndian.Uint32(h[4:]))
	if end > size {
		end = size
	}
	walk(12, end, 0)
	if fps == 0 {
		fps = fallback
	}
	return fps
}
