//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxTrash(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("XDG_DATA_HOME_ORIG", filepath.Join(dir, "data"))
	defer os.Unsetenv("XDG_DATA_HOME_ORIG")
	os.MkdirAll(filepath.Join(dir, "movie", "__MACOSX"), 0o755)
	a := filepath.Join(dir, "movie", "poster 1.jpg")
	b := filepath.Join(dir, "movie2", "poster 1.jpg")
	os.WriteFile(a, []byte("a"), 0o644)
	os.MkdirAll(filepath.Dir(b), 0o755)
	os.WriteFile(b, []byte("b"), 0o644)
	n, errs := recycle([]string{a, b, filepath.Join(dir, "movie", "__MACOSX")})
	if n != 3 || len(errs) != 0 {
		t.Fatal(n, errs)
	}
	tr := filepath.Join(dir, "data", "Trash")
	files, _ := os.ReadDir(filepath.Join(tr, "files"))
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	if strings.Join(names, ",") != "__MACOSX,poster 1.2.jpg,poster 1.jpg" {
		t.Errorf("trash files: %v", names)
	}
	info, _ := os.ReadFile(filepath.Join(tr, "info", "poster 1.2.jpg.trashinfo"))
	if !strings.Contains(string(info), "Path="+strings.ReplaceAll(b, " ", "%20")) || !strings.Contains(string(info), "DeletionDate=") {
		t.Errorf("trashinfo: %s", info)
	}
	if _, err := os.Stat(a); !os.IsNotExist(err) {
		t.Error("file still there")
	}
}
