package tags

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Duration returns a video's play length in seconds, read from the container header,
// or 0 when it can't be read.
func Duration(path string) float64 {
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
	case ".mp4", ".m4v", ".mov", ".3gp", ".m4a", ".m4b":
		return mp4Duration(f)
	case ".mkv", ".mk3d", ".webm", ".mka":
		return mkvDuration(f, st.Size())
	case ".avi":
		return aviDuration(f, st.Size())
	}
	return 0
}

func mp4Duration(f *os.File) float64 {
	moov, _, _, err := loadMoov(f)
	if err != nil {
		return 0
	}
	h := moov.child("mvhd")
	if h == nil || len(h.Data) < 20 {
		return 0
	}
	d := h.Data
	var scale, dur uint64
	if d[0] == 1 { // version 1: 64-bit times
		if len(d) < 32 {
			return 0
		}
		scale, dur = uint64(binary.BigEndian.Uint32(d[20:])), binary.BigEndian.Uint64(d[24:])
	} else {
		scale, dur = uint64(binary.BigEndian.Uint32(d[12:])), uint64(binary.BigEndian.Uint32(d[16:]))
	}
	if scale == 0 || dur == math.MaxUint32 || dur == math.MaxUint64 {
		return 0
	}
	return float64(dur) / float64(scale)
}

const (
	mkvTimecodeScale = 0x2AD7B1
	mkvDurationID    = 0x4489
)

func mkvDuration(f *os.File, size int64) float64 {
	head, err := readEBML(f, 0)
	if err != nil || head.ID != ebmlHeaderID || head.Size < 0 {
		return 0
	}
	seg, err := readEBML(f, head.end())
	if err != nil || seg.ID != mkvSegment {
		return 0
	}
	for p := seg.DataOff; p < size; {
		el, err := readEBML(f, p)
		if err != nil || el.Size < 0 || el.ID == mkvCluster {
			return 0
		}
		if el.ID == mkvInfo {
			scale, dur := 1000000.0, 0.0
			for _, c := range ebmlChildren(f, el) {
				b := make([]byte, c.Size)
				if c.Size <= 0 || c.Size > 8 {
					continue
				}
				f.ReadAt(b, c.DataOff)
				switch c.ID {
				case mkvTimecodeScale:
					var v uint64
					for _, x := range b {
						v = v<<8 | uint64(x)
					}
					if v > 0 {
						scale = float64(v)
					}
				case mkvDurationID:
					if c.Size == 4 {
						dur = float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
					} else if c.Size == 8 {
						dur = math.Float64frombits(binary.BigEndian.Uint64(b))
					}
				}
			}
			return dur * scale / 1e9
		}
		p = el.end()
	}
	return 0
}

func aviDuration(f *os.File, size int64) float64 {
	h := make([]byte, 12)
	if _, err := f.ReadAt(h, 0); err != nil || string(h[:4]) != "RIFF" || string(h[8:12]) != "AVI " {
		return 0
	}
	var usPerFrame, frames, odmlFrames uint32
	var walk func(from, to int64, depth int)
	walk = func(from, to int64, depth int) {
		c := make([]byte, 12)
		for p := from; p+8 <= to; {
			if _, err := f.ReadAt(c[:8], p); err != nil {
				return
			}
			id := string(c[:4])
			n := int64(binary.LittleEndian.Uint32(c[4:8]))
			if p+8+n > to {
				return
			}
			switch {
			case id == "avih" && n >= 20:
				b := make([]byte, 20)
				f.ReadAt(b, p+8)
				usPerFrame, frames = binary.LittleEndian.Uint32(b[0:]), binary.LittleEndian.Uint32(b[16:])
			case id == "dmlh" && n >= 4: // OpenDML (files over 1 GB) keeps the real frame count here
				b := make([]byte, 4)
				f.ReadAt(b, p+8)
				odmlFrames = binary.LittleEndian.Uint32(b)
			case id == "LIST" && n >= 4 && depth < 2:
				f.ReadAt(c[8:12], p+8)
				if t := string(c[8:12]); t == "hdrl" || t == "odml" {
					walk(p+12, p+8+n, depth+1)
				}
			}
			if id == "LIST" && depth == 0 {
				f.ReadAt(c[8:12], p+8)
				if string(c[8:12]) == "movi" {
					return // headers come before the frames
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
	if odmlFrames > frames {
		frames = odmlFrames
	}
	return float64(frames) * float64(usPerFrame) / 1e6
}
