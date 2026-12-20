package tags

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
)

type mp4Atom struct {
	Type     string
	Pre      []byte // full-box version/flags for 'meta'
	Data     []byte // payload of a leaf
	Children []*mp4Atom
	Leaf     bool
}

var mp4Containers = map[string]bool{"moov": true, "trak": true, "mdia": true, "minf": true, "stbl": true, "udta": true, "meta": true, "ilst": true}

func parseMP4Atoms(b []byte, parent string) ([]*mp4Atom, error) {
	var out []*mp4Atom
	for p := 0; p < len(b); {
		if p+8 > len(b) {
			if parent == "udta" && allZero(b[p:]) { // some files end udta with a 4-byte zero terminator
				break
			}
			return nil, errors.New("MP4 atom is cut short")
		}
		size := int(binary.BigEndian.Uint32(b[p:]))
		typ := string(b[p+4 : p+8])
		hdr := 8
		if size == 1 {
			if p+16 > len(b) {
				return nil, errors.New("MP4 atom is cut short")
			}
			size, hdr = int(binary.BigEndian.Uint64(b[p+8:])), 16
		} else if size == 0 {
			size = len(b) - p
		}
		if size < hdr || p+size > len(b) {
			return nil, errors.New("MP4 atom size is wrong")
		}
		payload := b[p+hdr : p+size]
		a := &mp4Atom{Type: typ}
		// items inside ilst are kept whole; only the boxes on the way to them are opened
		if mp4Containers[typ] && parent != "ilst" {
			if typ == "meta" {
				if len(payload) >= 8 && string(payload[4:8]) == "hdlr" { // QuickTime style, no version/flags
					a.Pre = nil
				} else if len(payload) >= 4 {
					a.Pre, payload = payload[:4], payload[4:]
				}
			}
			kids, err := parseMP4Atoms(payload, typ)
			if err != nil {
				return nil, err
			}
			a.Children = kids
		} else {
			a.Leaf, a.Data = true, payload
		}
		out = append(out, a)
		p += size
	}
	return out, nil
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

func (a *mp4Atom) bytes() []byte {
	var payload []byte
	if a.Leaf {
		payload = a.Data
	} else {
		payload = append(payload, a.Pre...)
		for _, c := range a.Children {
			payload = append(payload, c.bytes()...)
		}
	}
	out := make([]byte, 8, 8+len(payload))
	binary.BigEndian.PutUint32(out, uint32(8+len(payload)))
	copy(out[4:], a.Type)
	return append(out, payload...)
}

func (a *mp4Atom) child(typ string) *mp4Atom {
	for _, c := range a.Children {
		if c.Type == typ {
			return c
		}
	}
	return nil
}

type topAtom struct {
	Type      string
	Off, Size int64
}

func scanTop(f *os.File) ([]topAtom, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var list []topAtom
	h := make([]byte, 16)
	for off := int64(0); off < st.Size(); {
		if _, err := f.ReadAt(h[:8], off); err != nil {
			return nil, errors.New("MP4 file is cut short")
		}
		size := int64(binary.BigEndian.Uint32(h))
		if size == 1 {
			if _, err := f.ReadAt(h[8:16], off+8); err != nil {
				return nil, err
			}
			size = int64(binary.BigEndian.Uint64(h[8:]))
		} else if size == 0 {
			size = st.Size() - off
		}
		if size < 8 || off+size > st.Size() {
			if len(list) > 0 && st.Size()-off < 8 { // trailing junk
				break
			}
			return nil, errors.New("MP4 atom size is wrong")
		}
		list = append(list, topAtom{string(h[4:8]), off, size})
		off += size
	}
	return list, nil
}

// loadMoov returns the parsed moov box and the top-level atom list.
func loadMoov(f *os.File) (*mp4Atom, []topAtom, int, error) {
	top, err := scanTop(f)
	if err != nil {
		return nil, nil, 0, err
	}
	for i, t := range top {
		if t.Type != "moov" {
			continue
		}
		if t.Size > 256<<20 {
			return nil, nil, 0, errors.New("MP4 header is too large")
		}
		buf := make([]byte, t.Size)
		if _, err := f.ReadAt(buf, t.Off); err != nil {
			return nil, nil, 0, err
		}
		atoms, err := parseMP4Atoms(buf, "")
		if err != nil {
			return nil, nil, 0, err
		}
		return atoms[0], top, i, nil
	}
	return nil, nil, 0, errors.New("not an MP4/M4A file (no moov box)")
}

func ilstOf(moov *mp4Atom, create bool) *mp4Atom {
	udta := moov.child("udta")
	if udta == nil {
		if !create {
			return nil
		}
		udta = &mp4Atom{Type: "udta"}
		moov.Children = append(moov.Children, udta)
	}
	meta := udta.child("meta")
	if meta == nil {
		if !create {
			return nil
		}
		hdlr := append([]byte{0, 0, 0, 0, 0, 0, 0, 0}, "mdirappl"...)
		hdlr = append(hdlr, make([]byte, 9)...)
		meta = &mp4Atom{Type: "meta", Pre: []byte{0, 0, 0, 0}, Children: []*mp4Atom{{Type: "hdlr", Leaf: true, Data: hdlr}}}
		udta.Children = append([]*mp4Atom{meta}, udta.Children...)
	}
	ilst := meta.child("ilst")
	if ilst == nil {
		if !create {
			return nil
		}
		ilst = &mp4Atom{Type: "ilst"}
		meta.Children = append(meta.Children, ilst)
	}
	return ilst
}

// itemData returns the value inside an ilst item's first 'data' atom.
func itemData(item *mp4Atom) []byte {
	b := item.Data
	for p := 0; p+16 <= len(b); {
		size := int(binary.BigEndian.Uint32(b[p:]))
		if size < 16 || p+size > len(b) {
			return nil
		}
		if string(b[p+4:p+8]) == "data" {
			return b[p+16 : p+size]
		}
		p += size
	}
	return nil
}

const (
	mp4Name   = "\xa9nam"
	mp4Artist = "\xa9ART"
	mp4Album  = "\xa9alb"
	mp4Year   = "\xa9day"
	mp4Genre  = "\xa9gen"
)

func readMP4(path string) (Tags, error) {
	f, err := os.Open(path)
	if err != nil {
		return Tags{}, err
	}
	defer f.Close()
	moov, _, _, err := loadMoov(f)
	if err != nil {
		return Tags{}, err
	}
	var t Tags
	ilst := ilstOf(moov, false)
	if ilst == nil {
		return t, nil
	}
	for _, it := range ilst.Children {
		v := itemData(it)
		switch it.Type {
		case mp4Name:
			t.Title = string(v)
		case mp4Artist:
			t.Artist = string(v)
		case mp4Album:
			t.Album = string(v)
		case mp4Genre:
			t.Genre = string(v)
		case mp4Year:
			if len(v) >= 4 {
				t.Year = atoi(string(v[:4]))
			}
		case "gnre":
			if len(v) >= 2 && t.Genre == "" {
				if n := int(binary.BigEndian.Uint16(v)) - 1; n >= 0 && n < len(id3Genres) {
					t.Genre = id3Genres[n]
				}
			}
		case "trkn":
			if len(v) >= 4 {
				t.Track = int(binary.BigEndian.Uint16(v[2:]))
			}
		case "aART":
			t.AlbumArtist = string(v)
		case "disk":
			if len(v) >= 4 {
				t.Disc = int(binary.BigEndian.Uint16(v[2:]))
			}
		}
	}
	return t, nil
}

func mp4Item(key string, typ uint32, value []byte) *mp4Atom {
	d := make([]byte, 16, 16+len(value))
	binary.BigEndian.PutUint32(d, uint32(16+len(value)))
	copy(d[4:], "data")
	binary.BigEndian.PutUint32(d[8:], typ)
	return &mp4Atom{Type: key, Leaf: true, Data: append(d, value...)}
}

func setMP4(ilst *mp4Atom, t Tags, o WriteOptions) {
	var kids []*mp4Atom
	for _, it := range ilst.Children {
		switch {
		case it.Type == "covr" && !o.RemoveArt:
			kids = append(kids, it)
		case it.Type == "----" && keptField(freeformName(it)):
			kids = append(kids, it)
		}
	}
	text := func(key, v string) {
		if strings.TrimSpace(v) != "" {
			kids = append(kids, mp4Item(key, 1, []byte(v)))
		}
	}
	pair := func(key string, n, total, size int) {
		if n > 0 {
			v := make([]byte, size)
			binary.BigEndian.PutUint16(v[2:], uint16(n))
			binary.BigEndian.PutUint16(v[4:], uint16(total))
			kids = append(kids, mp4Item(key, 0, v))
		}
	}
	text(mp4Name, t.Title)
	text(mp4Artist, t.Artist)
	text("aART", t.AlbumArtist)
	text(mp4Album, t.Album)
	text(mp4Genre, t.Genre)
	if t.Year > 0 {
		text(mp4Year, strconv.Itoa(t.Year))
	}
	pair("trkn", t.Track, t.TrackTotal, 8)
	pair("disk", t.Disc, t.DiscTotal, 6)
	ilst.Children = kids
}

// freeformName: the name of an iTunes "----" item (e.g. "replaygain_track_gain").
func freeformName(it *mp4Atom) string {
	for _, c := range it.Children {
		if c.Type == "name" && len(c.Data) > 4 {
			return string(c.Data[4:])
		}
	}
	// a leaf: walk the raw children (mean, name, data)
	b := it.Data
	for len(b) >= 8 {
		n := int(binary.BigEndian.Uint32(b))
		if n < 8 || n > len(b) {
			break
		}
		if string(b[4:8]) == "name" && n > 12 {
			return string(b[12:n])
		}
		b = b[n:]
	}
	return ""
}

// shiftChunkOffsets moves sample-data offsets that point past `from` by `delta`.
func shiftChunkOffsets(a *mp4Atom, from, delta int64) {
	if a.Leaf {
		switch a.Type {
		case "stco":
			if len(a.Data) < 8 {
				return
			}
			n := int(binary.BigEndian.Uint32(a.Data[4:]))
			for i := 0; i < n && 8+i*4+4 <= len(a.Data); i++ {
				p := a.Data[8+i*4:]
				v := int64(binary.BigEndian.Uint32(p))
				if v >= from {
					binary.BigEndian.PutUint32(p, uint32(v+delta))
				}
			}
		case "co64":
			if len(a.Data) < 8 {
				return
			}
			n := int(binary.BigEndian.Uint32(a.Data[4:]))
			for i := 0; i < n && 8+i*8+8 <= len(a.Data); i++ {
				p := a.Data[8+i*8:]
				v := int64(binary.BigEndian.Uint64(p))
				if v >= from {
					binary.BigEndian.PutUint64(p, uint64(v+delta))
				}
			}
		}
		return
	}
	for _, c := range a.Children {
		shiftChunkOffsets(c, from, delta)
	}
}

func freeAtom(size int64) []byte {
	b := make([]byte, size)
	binary.BigEndian.PutUint32(b, uint32(size))
	copy(b[4:], "free")
	return b
}

// editMoov applies a change to the parsed moov box and saves it, in place when it fits.
func editMoov(path string, change func(moov *mp4Atom) bool) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	moov, top, mi, err := loadMoov(f)
	if err != nil {
		f.Close()
		return err
	}
	if !change(moov) { // nothing to save
		return f.Close()
	}
	newMoov := moov.bytes()
	old := top[mi]
	delta := int64(len(newMoov)) - old.Size

	// 1. same size, or the change can be absorbed by a following 'free' box or by a new one
	var patch []byte
	switch {
	case delta == 0:
		patch = newMoov
	case mi+1 < len(top) && (top[mi+1].Type == "free" || top[mi+1].Type == "skip") && top[mi+1].Size-delta >= 8:
		patch = append(newMoov, freeAtom(top[mi+1].Size-delta)...)
	case delta <= -8:
		patch = append(newMoov, freeAtom(-delta)...)
	}
	if patch != nil {
		_, err = f.WriteAt(patch, old.Off)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
	f.Close()

	// 2. rewrite the file, moving the data after moov and fixing the offsets that point to it
	const pad = 2048
	shift := int64(len(newMoov)) + pad - old.Size
	moovEnd := old.Off + old.Size
	for _, a := range top[mi+1:] {
		if a.Type == "moof" {
			return errors.New("fragmented MP4 files are not supported for tag editing")
		}
	}
	shiftChunkOffsets(moov, moovEnd, shift)
	newMoov = moov.bytes()
	return rewrite(path, func(out *os.File) error {
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		if _, err := io.CopyN(out, in, old.Off); err != nil {
			return err
		}
		if _, err := out.Write(newMoov); err != nil {
			return err
		}
		if _, err := out.Write(freeAtom(pad)); err != nil {
			return err
		}
		if _, err := in.Seek(moovEnd, io.SeekStart); err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return err
	})
}
