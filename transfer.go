package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
)

// progress counts bytes handled by a running job; a nil *progress is allowed.
type progress struct {
	bytes   atomic.Int64
	current atomic.Value // string: the file being handled
}

func (p *progress) add(n int64) {
	if p != nil {
		p.bytes.Add(n)
	}
}

func (p *progress) at(name string) {
	if p != nil {
		p.current.Store(name)
	}
}

var errExists = errors.New("already exists")

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// copyFile copies one file. It never overwrites, keeps the modification time, and
// removes the partial copy if anything goes wrong.
func copyFile(ctx context.Context, pr *progress, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, st.Mode().Perm()|0o200)
	if err != nil {
		if os.IsExist(err) {
			return errExists
		}
		return err
	}
	fail := func(e error) error {
		out.Close()
		os.Remove(dst)
		return e
	}
	buf := make([]byte, 4<<20)
	var n int64
	for {
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		k, rerr := in.Read(buf)
		if k > 0 {
			if _, werr := out.Write(buf[:k]); werr != nil {
				return fail(werr)
			}
			n += int64(k)
			pr.add(int64(k))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fail(rerr)
		}
	}
	if err := out.Sync(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	if n != st.Size() {
		os.Remove(dst)
		return fmt.Errorf("copy of %s came out the wrong size", filepath.Base(src))
	}
	os.Chtimes(dst, st.ModTime(), st.ModTime())
	return nil
}

// copyTree copies a folder and everything in it to dst, which must not exist yet.
func copyTree(ctx context.Context, pr *progress, src, dst string) error {
	if exists(dst) {
		return errExists
	}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil // links and devices aren't copied
		}
		pr.at(d.Name())
		return copyFile(ctx, pr, p, target)
	})
	if err != nil {
		os.RemoveAll(dst) // a folder this copy created: remove what was copied so far
	}
	return err
}

func treeSize(p string) int64 {
	var n int64
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// moveFile moves (or, with copyOnly, copies) a file or folder to dst. Within one drive
// it is a plain rename; across drives it copies, checks the copy, then deletes the
// original. It never overwrites anything.
func moveFile(ctx context.Context, pr *progress, src, dst string, copyOnly bool) error {
	if exists(dst) {
		return errExists
	}
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	copyIt := func() error {
		if st.IsDir() {
			return copyTree(ctx, pr, src, dst)
		}
		return copyFile(ctx, pr, src, dst)
	}
	if copyOnly {
		return copyIt()
	}
	if err := os.Rename(src, dst); err == nil {
		if st.IsDir() {
			pr.add(treeSize(dst))
		} else {
			pr.add(st.Size())
		}
		return nil
	} else if !isCrossDevice(err) {
		return err
	}
	if err := copyIt(); err != nil {
		return err
	}
	if st.IsDir() {
		return os.RemoveAll(src)
	}
	return os.Remove(src)
}
