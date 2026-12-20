package sources

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// OSHash computes the OpenSubtitles "movie hash" of a video: the file size plus the
// 64-bit little-endian sums of its first and last 64 KB. Subtitles uploaded for the very
// same release carry the same hash, which makes them a sure timing match.
func OSHash(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	size := st.Size()
	const chunk = 64 * 1024
	if size < chunk*2 {
		return "", size, fmt.Errorf("file too small to identify")
	}
	hash := uint64(size)
	buf := make([]byte, chunk)
	for _, off := range []int64{0, size - chunk} {
		if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
			return "", size, err
		}
		for i := 0; i < chunk; i += 8 {
			hash += binary.LittleEndian.Uint64(buf[i:])
		}
	}
	return fmt.Sprintf("%016x", hash), size, nil
}
