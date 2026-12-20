package tags

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

var oggCRCTable = func() [256]uint32 {
	var t [256]uint32
	for i := range t {
		r := uint32(i) << 24
		for j := 0; j < 8; j++ {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return t
}()

func oggCRC(b []byte) uint32 {
	var crc uint32
	for _, c := range b {
		crc = crc<<8 ^ oggCRCTable[byte(crc>>24)^c]
	}
	return crc
}

type oggPage struct {
	Flags   byte
	Granule uint64
	Serial  uint32
	Seq     uint32
	Lacing  []byte
	Body    []byte
	Off     int64
	Size    int64
}

func readOggPage(r io.ReaderAt, off int64) (*oggPage, error) {
	h := make([]byte, 27)
	if _, err := r.ReadAt(h, off); err != nil {
		return nil, err
	}
	if string(h[:4]) != "OggS" {
		return nil, errors.New("not an Ogg page")
	}
	p := &oggPage{Flags: h[5], Granule: binary.LittleEndian.Uint64(h[6:]), Serial: binary.LittleEndian.Uint32(h[14:]),
		Seq: binary.LittleEndian.Uint32(h[18:]), Off: off}
	n := int(h[26])
	p.Lacing = make([]byte, n)
	if _, err := r.ReadAt(p.Lacing, off+27); err != nil {
		return nil, err
	}
	total := 0
	for _, l := range p.Lacing {
		total += int(l)
	}
	p.Body = make([]byte, total)
	if _, err := r.ReadAt(p.Body, off+27+int64(n)); err != nil {
		return nil, err
	}
	p.Size = int64(27 + n + total)
	return p, nil
}

func (p *oggPage) bytes() []byte {
	b := make([]byte, 27, 27+len(p.Lacing)+len(p.Body))
	copy(b, "OggS")
	b[5] = p.Flags
	binary.LittleEndian.PutUint64(b[6:], p.Granule)
	binary.LittleEndian.PutUint32(b[14:], p.Serial)
	binary.LittleEndian.PutUint32(b[18:], p.Seq)
	b[26] = byte(len(p.Lacing))
	b = append(b, p.Lacing...)
	b = append(b, p.Body...)
	binary.LittleEndian.PutUint32(b[22:], oggCRC(b))
	return b
}

// oggHeaders reads the header packets of the first stream.
type oggHeaders struct {
	Codec   string // "vorbis" or "opus"
	Packets [][]byte
	Serial  uint32
	EndOff  int64  // where the first page after the header pages starts
	EndSeq  uint32 // sequence number of the last header page
	Pages   int
}

func readOggHeaders(f *os.File) (*oggHeaders, error) {
	first, err := readOggPage(f, 0)
	if err != nil {
		return nil, errors.New("not an Ogg file")
	}
	h := &oggHeaders{Serial: first.Serial}
	need := 0
	switch {
	case bytes.HasPrefix(first.Body, []byte("\x01vorbis")):
		h.Codec, need = "vorbis", 3
	case bytes.HasPrefix(first.Body, []byte("OpusHead")):
		h.Codec, need = "opus", 2
	default:
		return nil, errors.New("only Ogg Vorbis and Opus files are supported")
	}
	var cur []byte
	off := int64(0)
	for pages := 0; pages < 500; pages++ {
		p, err := readOggPage(f, off)
		if err != nil {
			return nil, errors.New("Ogg header is cut short")
		}
		off += p.Size
		if p.Serial != h.Serial {
			continue
		}
		h.Pages++
		h.EndSeq = p.Seq
		pos := 0
		for _, l := range p.Lacing {
			cur = append(cur, p.Body[pos:pos+int(l)]...)
			pos += int(l)
			if l < 255 {
				h.Packets = append(h.Packets, cur)
				cur = nil
			}
		}
		if len(h.Packets) >= need {
			if cur != nil || len(h.Packets) > need {
				return nil, errors.New("unusual Ogg layout; tags not changed")
			}
			h.EndOff = off
			return h, nil
		}
	}
	return nil, errors.New("Ogg header is too long")
}

func (h *oggHeaders) comment() (vorbisComment, error) {
	pk := h.Packets[1]
	if h.Codec == "vorbis" {
		if !bytes.HasPrefix(pk, []byte("\x03vorbis")) {
			return vorbisComment{}, errors.New("missing Vorbis comment")
		}
		return parseVorbisComment(pk[7:])
	}
	if !bytes.HasPrefix(pk, []byte("OpusTags")) {
		return vorbisComment{}, errors.New("missing Opus tags")
	}
	return parseVorbisComment(pk[8:])
}

func readOgg(path string) (Tags, error) {
	f, err := os.Open(path)
	if err != nil {
		return Tags{}, err
	}
	defer f.Close()
	h, err := readOggHeaders(f)
	if err != nil {
		return Tags{}, err
	}
	vc, err := h.comment()
	if err != nil {
		return Tags{}, err
	}
	return vc.tags(), nil
}

// paginate lays packets out on pages, starting a new page for each packet as
// the Ogg mapping for Vorbis/Opus headers expects (setup may share the comment's page).
func paginate(packets [][]byte, serial uint32, seq uint32, together bool) []*oggPage {
	var pages []*oggPage
	cur := &oggPage{Serial: serial, Seq: seq}
	flush := func(cont bool) {
		pages = append(pages, cur)
		seq++
		cur = &oggPage{Serial: serial, Seq: seq}
		if cont {
			cur.Flags = 1
		}
	}
	for i, pk := range packets {
		for {
			n := len(pk)
			if n >= 255 && len(cur.Lacing) == 255 {
				flush(true)
				continue
			}
			if len(cur.Lacing) == 255 {
				flush(true)
			}
			if n >= 255 {
				cur.Lacing = append(cur.Lacing, 255)
				cur.Body = append(cur.Body, pk[:255]...)
				pk = pk[255:]
				continue
			}
			cur.Lacing = append(cur.Lacing, byte(n))
			cur.Body = append(cur.Body, pk...)
			break
		}
		if !together || i == len(packets)-1 {
			flush(false)
		}
	}
	return pages[:len(pages)]
}

// editOgg changes the comment header of an Ogg Vorbis/Opus file and saves it.
func editOgg(path string, change func(vc *vorbisComment)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	h, err := readOggHeaders(f)
	f.Close()
	if err != nil {
		return err
	}
	vc, err := h.comment()
	if err != nil {
		return err
	}
	change(&vc)
	var pk []byte
	if h.Codec == "vorbis" {
		pk = append([]byte("\x03vorbis"), vc.bytes()...)
		pk = append(pk, 1) // framing bit
	} else {
		pk = append([]byte("OpusTags"), vc.bytes()...)
	}
	first, err := readOggPageFile(path)
	if err != nil {
		return err
	}
	rest := [][]byte{pk}
	if h.Codec == "vorbis" {
		rest = append(rest, h.Packets[2])
	}
	newPages := paginate(rest, h.Serial, 1, h.Codec == "vorbis")
	seqShift := int64(len(newPages)) - int64(h.Pages-1)
	return rewrite(path, func(out *os.File) error {
		if _, err := out.Write(first.bytes()); err != nil {
			return err
		}
		for _, p := range newPages {
			if _, err := out.Write(p.bytes()); err != nil {
				return err
			}
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		if seqShift == 0 {
			if _, err := in.Seek(h.EndOff, io.SeekStart); err != nil {
				return err
			}
			_, err = io.Copy(out, in)
			return err
		}
		// page numbers after the headers move, so renumber them and fix their checksums
		st, _ := in.Stat()
		for off := h.EndOff; off < st.Size(); {
			p, err := readOggPage(in, off)
			if err != nil {
				// copy anything unreadable at the end as it is
				if _, err := in.Seek(off, io.SeekStart); err != nil {
					return err
				}
				_, err = io.Copy(out, in)
				return err
			}
			if p.Serial == h.Serial {
				p.Seq = uint32(int64(p.Seq) + seqShift)
			}
			if _, err := out.Write(p.bytes()); err != nil {
				return err
			}
			off += p.Size
		}
		return nil
	})
}

func readOggPageFile(path string) (*oggPage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readOggPage(f, 0)
}
