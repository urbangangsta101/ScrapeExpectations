package tags

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ClearOptions controls what Clear removes.
type ClearOptions struct {
	KeepArt bool // keep embedded cover art
}

// ClearSupported reports whether Clear handles this file type.
func ClearSupported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov", ".m4a", ".m4b", ".3gp", ".mkv", ".mka", ".mk3d", ".webm", ".avi",
		".mp3", ".aac", ".flac", ".ogg", ".oga", ".opus":
		return true
	}
	return false
}

// Clear removes descriptive metadata (titles, comments, tags, track names) from a media
// file. The audio and video data are never touched. It returns a short description of
// what was removed; nothing is written when there is nothing to remove.
func Clear(path string, opt ClearOptions) (string, error) {
	var n int
	var err error
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov", ".m4a", ".m4b", ".3gp":
		n, err = clearMP4(path, opt)
	case ".mkv", ".mka", ".mk3d", ".webm":
		n, err = clearMKV(path, opt)
	case ".avi":
		n, err = clearAVI(path)
	case ".mp3", ".aac":
		n, err = clearID3(path, opt)
	case ".flac":
		n, err = clearFLAC(path, opt)
	case ".ogg", ".oga", ".opus":
		n, err = clearOgg(path, opt)
	default:
		return "", ErrUnsupported
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if n == 0 {
		return "No metadata to remove", nil
	}
	return fmt.Sprintf("Removed %d metadata item%s", n, plural(n)), nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ---- MP4 / MOV / M4A ----

// QuickTime/3GPP user-data atoms that only hold descriptive text
var mp4TextAtoms = map[string]bool{
	"name": true, "XMP_": true, "ID32": true, "auth": true, "titl": true, "dscp": true, "cprt": true,
	"perf": true, "gnre": true, "rtng": true, "clsf": true, "kywd": true, "loci": true, "albm": true, "yrrc": true,
}

func isTextAtom(t string) bool {
	return (len(t) == 4 && t[0] == 0xA9) || mp4TextAtoms[t]
}

func clearMP4(path string, opt ClearOptions) (int, error) {
	removed := 0
	cleanUdta := func(u *mp4Atom) {
		kids := u.Children[:0]
		for _, c := range u.Children {
			if isTextAtom(c.Type) {
				removed++
				continue
			}
			if c.Type == "meta" {
				if ilst := c.child("ilst"); ilst != nil {
					items := ilst.Children[:0]
					for _, it := range ilst.Children {
						if opt.KeepArt && it.Type == "covr" {
							items = append(items, it)
							continue
						}
						removed++
					}
					ilst.Children = items
				}
			}
			kids = append(kids, c)
		}
		u.Children = kids
	}
	err := editMoov(path, func(moov *mp4Atom) bool {
		kids := moov.Children[:0]
		for _, c := range moov.Children {
			switch c.Type {
			case "meta": // QuickTime keyed metadata (title, comments...) lives here
				removed++
				continue
			case "udta":
				cleanUdta(c)
			case "trak":
				if u := c.child("udta"); u != nil {
					cleanUdta(u)
				}
			}
			kids = append(kids, c)
		}
		moov.Children = kids
		return removed > 0
	})
	return removed, err
}

// ---- Matroska / WebM ----

const (
	ebmlHeaderID   = 0x1A45DFA3
	mkvSegment     = 0x18538067
	mkvSeekHead    = 0x114D9B74
	mkvSeek        = 0x4DBB
	mkvSeekID      = 0x53AB
	mkvInfo        = 0x1549A966
	mkvTitle       = 0x7BA9
	mkvTracks      = 0x1654AE6B
	mkvTrack       = 0xAE
	mkvName        = 0x536E
	mkvTags        = 0x1254C367
	mkvCluster     = 0x1F43B675
	mkvAttachments = 0x1941A469
	mkvAttached    = 0x61A7
	mkvFileMime    = 0x4660
)

type ebmlEl struct {
	ID      uint64
	Off     int64 // where the element starts
	DataOff int64
	Size    int64 // -1 when unknown
}

func (e ebmlEl) end() int64 { return e.DataOff + e.Size }

func readEBML(r io.ReaderAt, off int64) (ebmlEl, error) {
	el := ebmlEl{Off: off}
	var b [8]byte
	if _, err := r.ReadAt(b[:1], off); err != nil {
		return el, err
	}
	n := 1
	for n <= 4 && b[0]&(0x80>>(n-1)) == 0 {
		n++
	}
	if n > 4 {
		return el, errors.New("bad Matroska element ID")
	}
	if _, err := r.ReadAt(b[:n], off); err != nil {
		return el, err
	}
	for i := 0; i < n; i++ {
		el.ID = el.ID<<8 | uint64(b[i])
	}
	off += int64(n)
	if _, err := r.ReadAt(b[:1], off); err != nil {
		return el, err
	}
	m := 1
	for m <= 8 && b[0]&(0x80>>(m-1)) == 0 {
		m++
	}
	if m > 8 {
		return el, errors.New("bad Matroska element size")
	}
	if _, err := r.ReadAt(b[:m], off); err != nil {
		return el, err
	}
	size := uint64(b[0] & (0xFF >> m))
	allOnes := size == uint64(0xFF>>m)
	for i := 1; i < m; i++ {
		size = size<<8 | uint64(b[i])
		allOnes = allOnes && b[i] == 0xFF
	}
	el.DataOff = off + int64(m)
	if allOnes {
		el.Size = -1
	} else {
		el.Size = int64(size)
	}
	return el, nil
}

// children lists the elements inside a parent with a known size.
func ebmlChildren(r io.ReaderAt, parent ebmlEl) []ebmlEl {
	var out []ebmlEl
	for p := parent.DataOff; p < parent.end(); {
		el, err := readEBML(r, p)
		if err != nil || el.Size < 0 || el.end() > parent.end() {
			break
		}
		out = append(out, el)
		p = el.end()
	}
	return out
}

// mkvScan finds the metadata elements in a Matroska file: the title, track names, tag
// blocks and the seek entries that point at tag blocks.
func mkvScan(r io.ReaderAt, size int64, titleOnly bool) (title *ebmlEl, voids []ebmlEl, images []ebmlEl, err error) {
	head, err := readEBML(r, 0)
	if err != nil || head.ID != ebmlHeaderID || head.Size < 0 {
		return nil, nil, nil, errors.New("not a Matroska file")
	}
	seg, err := readEBML(r, head.end())
	if err != nil || seg.ID != mkvSegment {
		return nil, nil, nil, errors.New("Matroska segment not found")
	}
	segEnd := size
	if seg.Size >= 0 && seg.end() < size {
		segEnd = seg.end()
	}
	var seekHeads []ebmlEl
	tagsFound := false
	for p := seg.DataOff; p < segEnd; {
		el, err := readEBML(r, p)
		if err != nil || el.Size < 0 {
			break // an unknown-size cluster: nothing after it can be found without reading it all
		}
		if el.end() > segEnd || (titleOnly && el.ID == mkvCluster) {
			break
		}
		switch el.ID {
		case mkvSeekHead:
			seekHeads = append(seekHeads, el)
		case mkvInfo:
			for _, c := range ebmlChildren(r, el) {
				if c.ID == mkvTitle {
					cc := c
					title = &cc
					voids = append(voids, c)
				}
			}
		case mkvTracks:
			for _, t := range ebmlChildren(r, el) {
				if t.ID != mkvTrack {
					continue
				}
				for _, c := range ebmlChildren(r, t) {
					if c.ID == mkvName {
						voids = append(voids, c)
					}
				}
			}
		case mkvTags:
			voids = append(voids, el)
			tagsFound = true
		case mkvAttachments:
			// cover images; other attachments (such as subtitle fonts) are never touched
			for _, a := range ebmlChildren(r, el) {
				if a.ID != mkvAttached {
					continue
				}
				for _, c := range ebmlChildren(r, a) {
					if c.ID == mkvFileMime && c.Size > 0 && c.Size < 256 {
						b := make([]byte, c.Size)
						if _, err := r.ReadAt(b, c.DataOff); err == nil && strings.HasPrefix(strings.ToLower(string(b)), "image/") {
							images = append(images, a)
						}
					}
				}
			}
		}
		p = el.end()
	}
	if tagsFound {
		tagsID := []byte{0x12, 0x54, 0xC3, 0x67}
		for _, sh := range seekHeads {
			for _, s := range ebmlChildren(r, sh) {
				if s.ID != mkvSeek {
					continue
				}
				for _, c := range ebmlChildren(r, s) {
					if c.ID == mkvSeekID && c.Size == 4 {
						b := make([]byte, 4)
						if _, err := r.ReadAt(b, c.DataOff); err == nil && bytes.Equal(b, tagsID) {
							voids = append(voids, s)
						}
					}
				}
			}
		}
	}
	return title, voids, images, nil
}

// voidBytes builds an EBML Void element exactly total bytes long.
func voidBytes(total int64) []byte {
	for l := int64(1); l <= 8; l++ {
		data := total - 1 - l
		if data < 0 || data >= (int64(1)<<(7*l))-1 {
			continue
		}
		out := make([]byte, total)
		out[0] = 0xEC
		v := uint64(data) | uint64(1)<<(7*l)
		for i := int64(0); i < l; i++ {
			out[1+i] = byte(v >> (8 * (l - 1 - i)))
		}
		return out
	}
	return nil
}

func clearMKV(path string, opt ClearOptions) (int, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	_, voids, images, err := mkvScan(f, st.Size(), false)
	if err != nil {
		return 0, err
	}
	if !opt.KeepArt {
		voids = append(voids, images...)
	}
	for _, v := range voids {
		b := voidBytes(v.end() - v.Off)
		if b == nil {
			return 0, errors.New("couldn't blank a Matroska element")
		}
		if _, err := f.WriteAt(b, v.Off); err != nil {
			return 0, err
		}
	}
	return len(voids), f.Sync()
}

// ---- AVI ----

// aviScan finds the INFO lists and stream names in the first RIFF AVI block.
func aviScan(r io.ReaderAt, size int64) (info []int64, names []int64, title string, err error) {
	h := make([]byte, 12)
	if _, err := r.ReadAt(h, 0); err != nil || string(h[:4]) != "RIFF" || string(h[8:12]) != "AVI " {
		return nil, nil, "", errors.New("not an AVI file")
	}
	end := 8 + int64(binary.LittleEndian.Uint32(h[4:]))
	if end > size {
		end = size
	}
	var walk func(from, to int64, depth int)
	walk = func(from, to int64, depth int) {
		c := make([]byte, 12)
		for p := from; p+8 <= to; {
			if _, err := r.ReadAt(c[:8], p); err != nil {
				return
			}
			id := string(c[:4])
			n := int64(binary.LittleEndian.Uint32(c[4:8]))
			if p+8+n > to {
				return
			}
			switch {
			case id == "LIST" && n >= 4:
				r.ReadAt(c[8:12], p+8)
				switch string(c[8:12]) {
				case "INFO":
					info = append(info, p)
					if title == "" {
						title = aviInfoTitle(r, p+12, p+8+n)
					}
				case "hdrl", "strl":
					if depth < 3 {
						walk(p+12, p+8+n, depth+1)
					}
				}
			case id == "strn":
				names = append(names, p)
			}
			p += 8 + n + n%2
		}
	}
	walk(12, end, 0)
	return info, names, title, nil
}

func aviInfoTitle(r io.ReaderAt, from, to int64) string {
	c := make([]byte, 8)
	for p := from; p+8 <= to; {
		if _, err := r.ReadAt(c, p); err != nil {
			return ""
		}
		n := int64(binary.LittleEndian.Uint32(c[4:]))
		if string(c[:4]) == "INAM" && n > 0 && n < 4096 && p+8+n <= to {
			b := make([]byte, n)
			r.ReadAt(b, p+8)
			return strings.TrimRight(string(b), "\x00 ")
		}
		p += 8 + n + n%2
	}
	return ""
}

func clearAVI(path string) (int, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	info, names, _, err := aviScan(f, st.Size())
	if err != nil {
		return 0, err
	}
	// turn each chunk into a JUNK chunk of the same size, so nothing else moves
	for _, p := range append(info, names...) {
		h := make([]byte, 8)
		if _, err := f.ReadAt(h, p); err != nil {
			return 0, err
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		out := make([]byte, 8+n)
		copy(out, "JUNK")
		copy(out[4:8], h[4:8])
		if _, err := f.WriteAt(out, p); err != nil {
			return 0, err
		}
	}
	return len(info) + len(names), f.Sync()
}

// ---- MP3 (ID3v2, ID3v1, APEv2) ----

func clearID3(path string, opt ClearOptions) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	t, err := readID3Tag(f)
	if err != nil {
		f.Close()
		return 0, err
	}
	st, _ := f.Stat()
	end := st.Size()
	removed := 0
	tail := make([]byte, 32)
	if end >= 128 {
		b := make([]byte, 3)
		f.ReadAt(b, end-128)
		if string(b) == "TAG" {
			end -= 128
			removed++
		}
	}
	if end >= 32 {
		if _, err := f.ReadAt(tail, end-32); err == nil && string(tail[:8]) == "APETAGEX" {
			n := int64(binary.LittleEndian.Uint32(tail[12:16]))
			if binary.LittleEndian.Uint32(tail[20:24])&(1<<31) != 0 {
				n += 32 // header present too
			}
			if n > 0 && n <= end {
				end -= n
				removed++
			}
		}
	}
	f.Close()
	var start int64
	var keep *id3Tag
	if t != nil {
		start = t.AreaSize
		var pics []id3Frame
		for _, fr := range t.Frames {
			if opt.KeepArt && fr.ID == "APIC" {
				pics = append(pics, fr)
			} else {
				removed++
			}
		}
		if len(pics) > 0 {
			keep = &id3Tag{Version: t.Version, Frames: pics}
		}
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, rewrite(path, func(out *os.File) error {
		if keep != nil {
			if _, err := out.Write(keep.bytes(1024)); err != nil {
				return err
			}
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(out, io.NewSectionReader(in, start, end-start))
		return err
	})
}

// ---- FLAC and Ogg (Vorbis comments) ----

func isArtField(f string) bool {
	k, _, _ := strings.Cut(f, "=")
	k = strings.ToUpper(k)
	return k == "METADATA_BLOCK_PICTURE" || k == "COVERART" || k == "COVERARTMIME"
}

func clearComments(vc *vorbisComment, keepArt bool) int {
	kept := vc.Fields[:0:0]
	for _, f := range vc.Fields {
		if keepArt && isArtField(f) {
			kept = append(kept, f)
		}
	}
	n := len(vc.Fields) - len(kept)
	vc.Fields = kept
	return n
}

func clearFLAC(path string, opt ClearOptions) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	blocks, _, _, err := readFLACBlocks(f)
	f.Close()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, b := range blocks {
		switch b.Type {
		case 4:
			if vc, err := parseVorbisComment(b.Data); err == nil {
				n += len(vc.Fields)
			}
		case 6:
			if !opt.KeepArt {
				n++
			}
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, editFLAC(path, func(vc *vorbisComment) { clearComments(vc, false) }, !opt.KeepArt)
}

func clearOgg(path string, opt ClearOptions) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	h, err := readOggHeaders(f)
	f.Close()
	if err != nil {
		return 0, err
	}
	vc, err := h.comment()
	if err != nil {
		return 0, err
	}
	if n := clearComments(&vc, opt.KeepArt); n == 0 {
		return 0, nil
	}
	n := 0
	err = editOgg(path, func(vc *vorbisComment) { n = clearComments(vc, opt.KeepArt) })
	return n, err
}

// ---- reading the title stored inside a video ----

// EmbeddedTitle returns the title stored inside a video file, or "" if there is none.
// Media players often show this instead of the file name.
func EmbeddedTitle(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".mk3d", ".webm":
		title, _, _, err := mkvScan(f, st.Size(), true)
		if err != nil || title == nil || title.Size <= 0 || title.Size > 4096 {
			return ""
		}
		b := make([]byte, title.Size)
		f.ReadAt(b, title.DataOff)
		return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
	case ".avi":
		_, _, title, _ := aviScan(f, st.Size())
		return strings.TrimSpace(title)
	case ".mp4", ".m4v", ".mov", ".3gp":
		moov, _, _, err := loadMoov(f)
		if err != nil {
			return ""
		}
		if ilst := ilstOf(moov, false); ilst != nil {
			for _, it := range ilst.Children {
				if it.Type == mp4Name {
					return strings.TrimSpace(string(itemData(it)))
				}
			}
		}
		if u := moov.child("udta"); u != nil {
			if n := u.child(mp4Name); n != nil && len(n.Data) > 4 {
				// QuickTime text atom: 2-byte length, 2-byte language, then the text
				l := int(binary.BigEndian.Uint16(n.Data))
				if 4+l <= len(n.Data) {
					return strings.TrimSpace(string(n.Data[4 : 4+l]))
				}
			}
		}
	}
	return ""
}
