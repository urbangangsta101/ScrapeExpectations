//go:build !windows && !linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// On other systems (used for development only) the app just prints its address and
// waits for the quit signal, mirroring how the Windows build returns when the window closes.
func openWindow(url string) {
	fmt.Println("Open", url)
	<-quitCh
}

func pickPaths(kind, mode string) ([]string, error) {
	return nil, errors.New("the file picker is only available on Windows; paste a folder path instead")
}

func showInExplorer(path string) error { return nil }

func readTheme() (bool, string) { return false, "" }

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func systemProxy() string { return "" }

// isCrossDevice reports a rename that failed because the target is on another drive.
func isCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// recycle deletes files (development builds have no Recycle Bin to use).
func recycle(paths []string) (int, []string) {
	n := 0
	var errs []string
	for _, p := range paths {
		if err := os.RemoveAll(p); err != nil {
			errs = append(errs, filepath.Base(p)+": "+friendlyErr(err))
			continue
		}
		n++
	}
	return n, errs
}
