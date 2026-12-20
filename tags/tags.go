// Package tags reads and writes the basic tags of music files: MP3 (ID3v2),
// FLAC, MP4/M4A and Ogg Vorbis/Opus. Tags it does not manage are left as they are.
package tags

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Tags are the fields the app edits.
type Tags struct {
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Title  string `json:"title"`
	Genre  string `json:"genre"`
	Track  int    `json:"track"`
	Disc   int    `json:"disc"`
	// the album's artist ("Various Artists" on compilations), also used for library folders
	AlbumArtist string `json:"albumArtist,omitempty"`
	Year        int    `json:"year"`
	TrackTotal  int    `json:"trackTotal,omitempty"` // tracks on the disc
	DiscTotal   int    `json:"discTotal,omitempty"`
}

// WriteOptions: how Write treats what's already in the file.
type WriteOptions struct {
	RemoveArt bool // take out embedded cover art as well
}

// keptFields: tag fields that describe the audio rather than the song (loudness levels,
// gapless playback), so they survive a rewrite of the tags.
func keptField(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(n, "replaygain") || strings.HasPrefix(n, "r128_") || n == "itunsmpb" || n == "itunnorm"
}

// ErrUnsupported means the file type has no tag support here.
var ErrUnsupported = errors.New("tags can't be edited for this file type")

// Supported reports whether tags can be read and written for a file.
func Supported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3", ".flac", ".m4a", ".m4b", ".mp4", ".aac", ".alac", ".ogg", ".oga", ".opus":
		return true
	}
	return false
}

// Read reads the tags of a music file.
func Read(path string) (Tags, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3", ".aac":
		return readID3(path)
	case ".flac":
		return readFLAC(path)
	case ".m4a", ".m4b", ".mp4", ".alac":
		return readMP4(path)
	case ".ogg", ".oga", ".opus":
		return readOgg(path)
	}
	return Tags{}, ErrUnsupported
}

// Write replaces a music file's tags with t: every field t has is written, and every other
// descriptive field (comments, web addresses, "encoded by", lyrics, ratings...) is
// blanked. Loudness and gapless-playback fields are kept, and embedded cover art too
// unless RemoveArt is set.
func Write(path string, t Tags, opts ...WriteOptions) error {
	var o WriteOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	var err error
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3", ".aac":
		err = writeID3(path, t, o)
	case ".flac":
		err = editFLAC(path, func(vc *vorbisComment) { vc.set(t, o) }, o.RemoveArt)
	case ".m4a", ".m4b", ".mp4", ".alac":
		err = editMoov(path, func(moov *mp4Atom) bool { setMP4(ilstOf(moov, true), t, o); return true })
	case ".ogg", ".oga", ".opus":
		err = editOgg(path, func(vc *vorbisComment) { vc.set(t, o) })
	default:
		return ErrUnsupported
	}
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

// rewrite builds a new copy of a file next to it and swaps it in, so a failure
// never leaves a half-written file.
func rewrite(path string, build func(out *os.File) error) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp := path + ".mrtmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_RDWR, st.Mode().Perm())
	if err != nil {
		return err
	}
	if err := build(out); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// copyFrom copies the rest of a file from an offset.
func copyFrom(out io.Writer, path string, offset int64) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	if _, err := in.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return err
}

func atoi(s string) int {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "/-"); i > 0 && !strings.HasPrefix(s, "-") {
		s = s[:i]
	}
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// ---- Vorbis comments (FLAC and Ogg) ----

type vorbisComment struct {
	Vendor string
	Fields []string // "KEY=value"
}

func parseVorbisComment(b []byte) (vorbisComment, error) {
	var vc vorbisComment
	if len(b) < 8 {
		return vc, errors.New("comment block too short")
	}
	n := int(binary.LittleEndian.Uint32(b))
	if 4+n > len(b) {
		return vc, errors.New("bad vendor length")
	}
	vc.Vendor = string(b[4 : 4+n])
	p := 4 + n
	if p+4 > len(b) {
		return vc, errors.New("bad comment count")
	}
	count := int(binary.LittleEndian.Uint32(b[p:]))
	p += 4
	for i := 0; i < count; i++ {
		if p+4 > len(b) {
			return vc, errors.New("comment cut short")
		}
		l := int(binary.LittleEndian.Uint32(b[p:]))
		p += 4
		if l < 0 || p+l > len(b) {
			return vc, errors.New("comment cut short")
		}
		vc.Fields = append(vc.Fields, string(b[p:p+l]))
		p += l
	}
	return vc, nil
}

func (vc vorbisComment) bytes() []byte {
	out := make([]byte, 0, 256)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(vc.Vendor)))
	out = append(out, vc.Vendor...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(vc.Fields)))
	for _, f := range vc.Fields {
		out = binary.LittleEndian.AppendUint32(out, uint32(len(f)))
		out = append(out, f...)
	}
	return out
}

func (vc vorbisComment) get(key string) string {
	for _, f := range vc.Fields {
		if i := strings.IndexByte(f, '='); i > 0 && strings.EqualFold(f[:i], key) {
			return f[i+1:]
		}
	}
	return ""
}

func (vc vorbisComment) tags() Tags {
	t := Tags{
		Artist: vc.get("ARTIST"), Album: vc.get("ALBUM"), Title: vc.get("TITLE"), Genre: vc.get("GENRE"),
		Track: atoi(vc.get("TRACKNUMBER")), Disc: atoi(vc.get("DISCNUMBER")),
		AlbumArtist: vc.get("ALBUMARTIST"),
	}
	if t.AlbumArtist == "" {
		t.AlbumArtist = vc.get("ALBUM ARTIST")
	}
	if d := vc.get("DATE"); d != "" {
		t.Year = atoi(d[:min(4, len(d))])
	} else {
		t.Year = atoi(vc.get("YEAR"))
	}
	return t
}

// set replaces the managed fields, keeping every other comment in place.
func (vc *vorbisComment) set(t Tags, o WriteOptions) {
	keep := vc.Fields[:0:0]
	for _, f := range vc.Fields {
		k, _, _ := strings.Cut(f, "=")
		if keptField(k) || (!o.RemoveArt && isArtField(f)) {
			keep = append(keep, f)
		}
	}
	add := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			keep = append(keep, k+"="+v)
		}
	}
	num := func(k string, n int) {
		if n > 0 {
			add(k, strconv.Itoa(n))
		}
	}
	add("TITLE", t.Title)
	add("ARTIST", t.Artist)
	add("ALBUMARTIST", t.AlbumArtist)
	add("ALBUM", t.Album)
	num("TRACKNUMBER", t.Track)
	num("TRACKTOTAL", t.TrackTotal)
	num("DISCNUMBER", t.Disc)
	num("DISCTOTAL", t.DiscTotal)
	num("DATE", t.Year)
	add("GENRE", t.Genre)
	vc.Fields = keep
}

// ID3v1 genre names, used for numeric genres like "(17)".
var id3Genres = []string{"Blues", "Classic Rock", "Country", "Dance", "Disco", "Funk", "Grunge", "Hip-Hop", "Jazz", "Metal",
	"New Age", "Oldies", "Other", "Pop", "R&B", "Rap", "Reggae", "Rock", "Techno", "Industrial", "Alternative", "Ska",
	"Death Metal", "Pranks", "Soundtrack", "Euro-Techno", "Ambient", "Trip-Hop", "Vocal", "Jazz+Funk", "Fusion", "Trance",
	"Classical", "Instrumental", "Acid", "House", "Game", "Sound Clip", "Gospel", "Noise", "AlternRock", "Bass", "Soul",
	"Punk", "Space", "Meditative", "Instrumental Pop", "Instrumental Rock", "Ethnic", "Gothic", "Darkwave",
	"Techno-Industrial", "Electronic", "Pop-Folk", "Eurodance", "Dream", "Southern Rock", "Comedy", "Cult", "Gangsta",
	"Top 40", "Christian Rap", "Pop/Funk", "Jungle", "Native American", "Cabaret", "New Wave", "Psychadelic", "Rave",
	"Showtunes", "Trailer", "Lo-Fi", "Tribal", "Acid Punk", "Acid Jazz", "Polka", "Retro", "Musical", "Rock & Roll",
	"Hard Rock"}

func genreName(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") {
		if i := strings.IndexByte(s, ')'); i > 1 {
			if n, err := strconv.Atoi(s[1:i]); err == nil && n < len(id3Genres) {
				if rest := strings.TrimSpace(s[i+1:]); rest != "" {
					return rest
				}
				return id3Genres[n]
			}
		}
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n < len(id3Genres) {
		return id3Genres[n]
	}
	return s
}

func genreIndex(s string) int {
	for i, g := range id3Genres {
		if strings.EqualFold(g, s) {
			return i
		}
	}
	return -1
}
