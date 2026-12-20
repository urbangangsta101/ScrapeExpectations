package tags

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"
)

type id3Frame struct {
	ID    string
	Flags [2]byte
	Data  []byte
}

type id3Tag struct {
	Version  byte // 3 or 4 (2.2 tags are converted to 2.3)
	Frames   []id3Frame
	AreaSize int64 // bytes the tag takes up in the file, header and padding included
}

func syncsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

func putSyncsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}

func deunsync(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte{0xff, 0x00}, []byte{0xff})
}

// v2.2 frame ids for the frames this app uses
var id3v22 = map[string]string{"TT2": "TIT2", "TP1": "TPE1", "TAL": "TALB", "TRK": "TRCK", "TYE": "TYER", "TCO": "TCON", "TPA": "TPOS", "TP2": "TPE2", "COM": "COMM"}

// readID3Tag reads the ID3v2 tag at the start of a file. A nil tag means none.
func readID3Tag(f *os.File) (*id3Tag, error) {
	hdr := make([]byte, 10)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return nil, nil
	}
	if string(hdr[:3]) != "ID3" || hdr[3] < 2 || hdr[3] > 4 {
		return nil, nil
	}
	ver, flags := hdr[3], hdr[5]
	size := syncsafe(hdr[6:10])
	area := int64(10 + size)
	if flags&0x10 != 0 {
		area += 10 // footer
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(f, body); err != nil {
		return nil, errors.New("ID3 tag is cut short")
	}
	if flags&0x80 != 0 && ver < 4 {
		body = deunsync(body)
	}
	p := 0
	if flags&0x40 != 0 && len(body) >= 4 { // extended header
		if ver == 3 {
			p = 4 + int(binary.BigEndian.Uint32(body))
		} else {
			p = syncsafe(body)
		}
	}
	t := &id3Tag{Version: ver, AreaSize: area}
	if ver == 2 {
		t.Version = 3
		for p+6 <= len(body) && body[p] != 0 {
			id := string(body[p : p+3])
			n := int(body[p+3])<<16 | int(body[p+4])<<8 | int(body[p+5])
			p += 6
			if n < 0 || p+n > len(body) {
				break
			}
			if nid, ok := id3v22[id]; ok {
				t.Frames = append(t.Frames, id3Frame{ID: nid, Data: append([]byte(nil), body[p:p+n]...)})
			}
			p += n
		}
		return t, nil
	}
	for p+10 <= len(body) && body[p] != 0 {
		id := string(body[p : p+4])
		var n int
		if ver == 4 {
			n = syncsafe(body[p+4 : p+8])
		} else {
			n = int(binary.BigEndian.Uint32(body[p+4 : p+8]))
		}
		fl := [2]byte{body[p+8], body[p+9]}
		p += 10
		if n < 0 || p+n > len(body) {
			break
		}
		data := append([]byte(nil), body[p:p+n]...)
		if ver == 4 && fl[1]&0x02 != 0 { // frame-level unsynchronisation
			data = deunsync(data)
			fl[1] &^= 0x02
			if fl[1]&0x01 != 0 && len(data) >= 4 { // data length indicator
				data = data[4:]
				fl[1] &^= 0x01
			}
		}
		t.Frames = append(t.Frames, id3Frame{ID: id, Flags: fl, Data: data})
		p += n
	}
	return t, nil
}

func decodeText(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	enc, b := data[0], data[1:]
	var s string
	switch enc {
	case 0:
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		s = string(r)
	case 1, 2:
		be := enc == 2
		if len(b) >= 2 {
			if b[0] == 0xff && b[1] == 0xfe {
				be, b = false, b[2:]
			} else if b[0] == 0xfe && b[1] == 0xff {
				be, b = true, b[2:]
			}
		}
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			if be {
				u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
			} else {
				u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
			}
		}
		s = string(utf16.Decode(u))
	default:
		s = string(b)
	}
	// several values are separated by NUL; show the first
	if i := strings.IndexByte(s, 0); i >= 0 {
		rest := strings.Trim(s[i:], "\x00")
		s = s[:i]
		if s == "" {
			s = rest
		}
	}
	return strings.TrimSpace(s)
}

func encodeText(s string, ver byte) []byte {
	if ver == 4 {
		return append([]byte{3}, s...)
	}
	latin := true
	for _, r := range s {
		if r > 0xff {
			latin = false
			break
		}
	}
	if latin {
		b := []byte{0}
		for _, r := range s {
			b = append(b, byte(r))
		}
		return b
	}
	b := []byte{1, 0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

func (t *id3Tag) text(id string) string {
	for _, f := range t.Frames {
		if f.ID == id {
			return decodeText(f.Data)
		}
	}
	return ""
}

func readID3(path string) (Tags, error) {
	f, err := os.Open(path)
	if err != nil {
		return Tags{}, err
	}
	defer f.Close()
	t, err := readID3Tag(f)
	if err != nil {
		return Tags{}, err
	}
	var out Tags
	if t != nil {
		out = Tags{
			Artist: t.text("TPE1"), Album: t.text("TALB"), Title: t.text("TIT2"),
			Genre: genreName(t.text("TCON")), Track: atoi(t.text("TRCK")), Disc: atoi(t.text("TPOS")), AlbumArtist: t.text("TPE2"),
		}
		y := t.text("TDRC")
		if y == "" {
			y = t.text("TYER")
		}
		if len(y) >= 4 {
			out.Year = atoi(y[:4])
		}
	}
	// fill gaps from an APE tag, then an ID3v1 tag, at the end
	if ape := readAPE(f); ape != nil {
		fillGaps(&out, *ape)
	}
	if v1 := readID3v1(f); v1 != nil {
		if out.Title == "" {
			out.Title = v1.Title
		}
		if out.Artist == "" {
			out.Artist = v1.Artist
		}
		if out.Album == "" {
			out.Album = v1.Album
		}
		if out.Year == 0 {
			out.Year = v1.Year
		}
		if out.Track == 0 {
			out.Track = v1.Track
		}
		if out.Genre == "" {
			out.Genre = v1.Genre
		}
	}
	return out, nil
}

func readID3v1(f *os.File) *Tags {
	st, err := f.Stat()
	if err != nil || st.Size() < 128 {
		return nil
	}
	b := make([]byte, 128)
	if _, err := f.ReadAt(b, st.Size()-128); err != nil || string(b[:3]) != "TAG" {
		return nil
	}
	str := func(x []byte) string {
		x = bytes.TrimRight(x, "\x00 ")
		r := make([]rune, len(x))
		for i, c := range x {
			r[i] = rune(c)
		}
		return strings.TrimSpace(string(r))
	}
	t := &Tags{Title: str(b[3:33]), Artist: str(b[33:63]), Album: str(b[63:93]), Year: atoi(str(b[93:97]))}
	if b[125] == 0 && b[126] != 0 {
		t.Track = int(b[126])
	}
	if int(b[127]) < len(id3Genres) {
		t.Genre = id3Genres[b[127]]
	}
	return t
}

func (t *id3Tag) setText(id, value string) {
	out := t.Frames[:0:0]
	for _, f := range t.Frames {
		if f.ID != id {
			out = append(out, f)
		}
	}
	if strings.TrimSpace(value) != "" {
		out = append(out, id3Frame{ID: id, Data: encodeText(value, t.Version)})
	}
	t.Frames = out
}

func (t *id3Tag) bytes(padding int) []byte {
	var body bytes.Buffer
	for _, f := range t.Frames {
		if len(f.ID) != 4 {
			continue
		}
		body.WriteString(f.ID)
		if t.Version == 4 {
			body.Write(putSyncsafe(len(f.Data)))
		} else {
			binary.Write(&body, binary.BigEndian, uint32(len(f.Data)))
		}
		body.Write(f.Flags[:])
		body.Write(f.Data)
	}
	body.Write(make([]byte, padding))
	hdr := []byte{'I', 'D', '3', t.Version, 0, 0}
	hdr = append(hdr, putSyncsafe(body.Len())...)
	return append(hdr, body.Bytes()...)
}

func writeID3(path string, tg Tags, o WriteOptions) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	t, err := readID3Tag(f)
	if err != nil {
		f.Close()
		return err
	}
	if t == nil {
		t = &id3Tag{Version: 3}
	}
	// everything goes but cover art (unless asked), and the frames about the audio itself
	var kept []id3Frame
	for _, fr := range t.Frames {
		switch {
		case fr.ID == "APIC":
			if !o.RemoveArt {
				kept = append(kept, fr)
			}
		case fr.ID == "TLEN" || fr.ID == "RVA2" || fr.ID == "RVAD":
			kept = append(kept, fr)
		case fr.ID == "TXXX":
			desc, _, _ := strings.Cut(decodeText(fr.Data), "\x00")
			if keptField(desc) {
				kept = append(kept, fr)
			}
		}
	}
	t.Frames = kept
	pair := func(n, total int) string {
		if n <= 0 {
			return ""
		}
		if total > 0 {
			return strconv.Itoa(n) + "/" + strconv.Itoa(total)
		}
		return strconv.Itoa(n)
	}
	t.setText("TIT2", tg.Title)
	t.setText("TPE1", tg.Artist)
	t.setText("TPE2", tg.AlbumArtist)
	t.setText("TALB", tg.Album)
	t.setText("TCON", tg.Genre)
	t.setText("TRCK", pair(tg.Track, tg.TrackTotal))
	t.setText("TPOS", pair(tg.Disc, tg.DiscTotal))
	if tg.Year > 0 {
		if t.Version == 4 {
			t.setText("TDRC", strconv.Itoa(tg.Year))
		} else {
			t.setText("TYER", strconv.Itoa(tg.Year))
		}
	}

	// an APEv2 tag (before any ID3v1 at the end) holds its own copy of the old details
	st, _ := f.Stat()
	end := st.Size()
	v1 := int64(0)
	if end >= 128 {
		b := make([]byte, 3)
		f.ReadAt(b, end-128)
		if string(b) == "TAG" {
			v1 = 128
		}
	}
	apeAt, apeLen := int64(-1), int64(0)
	tail := make([]byte, 32)
	if end-v1 >= 32 {
		if _, err := f.ReadAt(tail, end-v1-32); err == nil && string(tail[:8]) == "APETAGEX" {
			n := int64(binary.LittleEndian.Uint32(tail[12:16]))
			if binary.LittleEndian.Uint32(tail[20:24])&(1<<31) != 0 {
				n += 32 // header too
			}
			if n > 0 && n <= end-v1-t.AreaSize {
				apeAt, apeLen = end-v1-n, n
			}
		}
	}

	need := int64(len(t.bytes(0)))
	if apeAt < 0 && t.AreaSize > 0 && need <= t.AreaSize && (t.AreaSize-need) < 1<<20 {
		// fits in the space already there: write over it, padding the rest
		data := t.bytes(int(t.AreaSize - need))
		_, err = f.WriteAt(data, 0)
		if err == nil {
			err = updateID3v1(f, tg)
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
	f.Close()
	return rewrite(path, func(out *os.File) error {
		if _, err := out.Write(t.bytes(2048)); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		audioEnd := end - v1
		if apeAt >= 0 {
			audioEnd = apeAt
		}
		if _, err := io.Copy(out, io.NewSectionReader(in, t.AreaSize, audioEnd-t.AreaSize)); err != nil {
			return err
		}
		if apeAt >= 0 && apeAt+apeLen < end-v1 { // anything between the APE tag and ID3v1
			if _, err := io.Copy(out, io.NewSectionReader(in, apeAt+apeLen, end-v1-apeAt-apeLen)); err != nil {
				return err
			}
		}
		if v1 > 0 {
			if _, err := io.Copy(out, io.NewSectionReader(in, end-v1, v1)); err != nil {
				return err
			}
		}
		return updateID3v1(out, tg)
	})
}

// updateID3v1 refreshes an existing ID3v1 tag at the end of the file so old players agree.
func updateID3v1(f *os.File, t Tags) error {
	st, err := f.Stat()
	if err != nil || st.Size() < 128 {
		return nil
	}
	b := make([]byte, 128)
	if _, err := f.ReadAt(b, st.Size()-128); err != nil || string(b[:3]) != "TAG" {
		return nil
	}
	put := func(dst []byte, s string) {
		for i := range dst {
			dst[i] = 0
		}
		i := 0
		for _, r := range s {
			if i >= len(dst) {
				break
			}
			if r > 0xff {
				r = '?'
			}
			dst[i] = byte(r)
			i++
		}
	}
	put(b[3:33], t.Title)
	put(b[33:63], t.Artist)
	put(b[63:93], t.Album)
	if t.Year > 0 {
		put(b[93:97], strconv.Itoa(t.Year))
	} else {
		put(b[93:97], "")
	}
	put(b[97:125], "") // the comment is always blanked
	if t.Track > 0 && t.Track < 256 {
		b[125], b[126] = 0, byte(t.Track)
	} else {
		b[125], b[126] = 0, 0
	}
	if g := genreIndex(t.Genre); g >= 0 {
		b[127] = byte(g)
	} else {
		b[127] = 255 // none
	}
	_, err = f.WriteAt(b, st.Size()-128)
	return err
}

// fillGaps copies fields that are empty in t from o.
func fillGaps(t *Tags, o Tags) {
	if t.Title == "" {
		t.Title = o.Title
	}
	if t.Artist == "" {
		t.Artist = o.Artist
	}
	if t.Album == "" {
		t.Album = o.Album
	}
	if t.AlbumArtist == "" {
		t.AlbumArtist = o.AlbumArtist
	}
	if t.Genre == "" {
		t.Genre = o.Genre
	}
	if t.Year == 0 {
		t.Year = o.Year
	}
	if t.Track == 0 {
		t.Track = o.Track
	}
	if t.Disc == 0 {
		t.Disc = o.Disc
	}
}
