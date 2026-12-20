package tags

import (
	"errors"
	"io"
	"os"
)

type flacBlock struct {
	Type byte
	Data []byte
}

// readFLACBlocks returns the metadata blocks, where "fLaC" starts (after any
// leading ID3 tag, which is kept) and where the audio starts.
func readFLACBlocks(f *os.File) ([]flacBlock, int64, int64, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, 0, 0, err
	}
	start := int64(0)
	if string(head[:3]) == "ID3" { // some tools put an ID3 tag before the FLAC stream
		rest := make([]byte, 6)
		if _, err := io.ReadFull(f, rest); err != nil {
			return nil, 0, 0, err
		}
		start = int64(10 + syncsafe(rest[2:6]))
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return nil, 0, 0, err
		}
		if _, err := io.ReadFull(f, head); err != nil {
			return nil, 0, 0, err
		}
	}
	if string(head) != "fLaC" {
		return nil, 0, 0, errors.New("not a FLAC file")
	}
	pos := start + 4
	var blocks []flacBlock
	for {
		h := make([]byte, 4)
		if _, err := io.ReadFull(f, h); err != nil {
			return nil, 0, 0, errors.New("FLAC metadata is cut short")
		}
		n := int(h[1])<<16 | int(h[2])<<8 | int(h[3])
		data := make([]byte, n)
		if _, err := io.ReadFull(f, data); err != nil {
			return nil, 0, 0, errors.New("FLAC metadata is cut short")
		}
		pos += 4 + int64(n)
		blocks = append(blocks, flacBlock{Type: h[0] & 0x7f, Data: data})
		if h[0]&0x80 != 0 {
			break
		}
		if len(blocks) > 1000 {
			return nil, 0, 0, errors.New("FLAC metadata looks damaged")
		}
	}
	return blocks, start, pos, nil
}

func readFLAC(path string) (Tags, error) {
	f, err := os.Open(path)
	if err != nil {
		return Tags{}, err
	}
	defer f.Close()
	blocks, _, _, err := readFLACBlocks(f)
	if err != nil {
		return Tags{}, err
	}
	for _, b := range blocks {
		if b.Type == 4 {
			vc, err := parseVorbisComment(b.Data)
			if err != nil {
				return Tags{}, err
			}
			return vc.tags(), nil
		}
	}
	return Tags{}, nil
}

func flacMeta(blocks []flacBlock) []byte {
	out := []byte("fLaC")
	for i, b := range blocks {
		h := b.Type
		if i == len(blocks)-1 {
			h |= 0x80
		}
		n := len(b.Data)
		out = append(out, h, byte(n>>16), byte(n>>8), byte(n))
		out = append(out, b.Data...)
	}
	return out
}

// editFLAC changes the Vorbis comment (and optionally the other metadata blocks) and
// saves the file, reusing the existing padding when it fits.
func editFLAC(path string, change func(vc *vorbisComment), dropPictures bool) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	blocks, start, audio, err := readFLACBlocks(f)
	if err != nil {
		f.Close()
		return err
	}
	vc := vorbisComment{Vendor: "ScrapeExpectations"}
	vcAt := -1
	var kept []flacBlock
	for _, b := range blocks {
		switch b.Type {
		case 1: // padding: rebuilt below
		case 6: // embedded picture
			if !dropPictures {
				kept = append(kept, b)
			}
		case 4:
			if vcAt < 0 {
				if parsed, err := parseVorbisComment(b.Data); err == nil {
					vc = parsed
				}
				vcAt = len(kept)
				kept = append(kept, b)
			}
		default:
			kept = append(kept, b)
		}
	}
	change(&vc)
	newVC := flacBlock{Type: 4, Data: vc.bytes()}
	if vcAt >= 0 {
		kept[vcAt] = newVC
	} else { // put it right after STREAMINFO
		kept = append(kept[:1], append([]flacBlock{newVC}, kept[1:]...)...)
	}
	need := int64(len(flacMeta(kept)))
	// reuse the existing space when the new metadata fits with room for a padding block
	if spare := audio - start - need; spare == 0 || (spare >= 4 && spare < 1<<20 && spare-4 < 1<<24) {
		if spare >= 4 {
			kept = append(kept, flacBlock{Type: 1, Data: make([]byte, spare-4)})
		}
		meta := flacMeta(kept)
		if int64(len(meta)) == audio-start {
			_, err = f.WriteAt(meta, start)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			return err
		}
		kept = kept[:len(kept)-1]
	}
	f.Close()
	kept = append(kept, flacBlock{Type: 1, Data: make([]byte, 4096)})
	return rewrite(path, func(out *os.File) error {
		if start > 0 { // keep the leading ID3 tag as it was
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			_, err = io.CopyN(out, in, start)
			in.Close()
			if err != nil {
				return err
			}
		}
		if _, err := out.Write(flacMeta(kept)); err != nil {
			return err
		}
		return copyFrom(out, path, audio)
	})
}
