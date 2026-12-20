package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Junk clean-up: after renaming, unwanted files (images, shortcuts, programs, .nfo, Windows
// thumbnail caches and so on) are removed from the folders the renamed files are in.
// Files go to the Recycle Bin on Windows, so a mistake can be put right from there.

const defaultJunk = "*.jpg *.jpeg *.png *.gif *.bmp *.webp *.tbn *.url *.lnk *.website *.exe *.com *.bat *.cmd *.scr *.msi " +
	"*.nfo *.txt *.sfv *.md5 *.nzb *.torrent *.par2 *.htm *.html *.log " +
	// Windows thumbnail caches and folder settings
	"Thumbs.db ehthumbs.db ehthumbs_vista.db desktop.ini " +
	// macOS: Finder settings, AppleDouble "._" files, Icon\r, and the hidden folders macOS leaves on drives
	".DS_Store ._* .localized Icon\\r __MACOSX/ .AppleDouble/ .Spotlight-V100/ .Trashes/ .fseventsd/ .TemporaryItems/ .DocumentRevisions-V100/"

var audioExt = map[string]bool{".mp3": true, ".flac": true, ".m4a": true, ".m4b": true, ".aac": true, ".ogg": true, ".oga": true,
	".opus": true, ".wav": true, ".wma": true, ".ape": true, ".wv": true, ".alac": true, ".aiff": true, ".aif": true, ".mka": true}

// junkPatterns splits the list in Settings ("*.jpg, Thumbs.db; *.nfo") into patterns.
func junkPatterns(list string) []string {
	f := strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' })
	out := []string{}
	for _, p := range f {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" || p == "*" || p == "*.*" || p == "*/" { // never everything
			continue
		}
		if p == `icon\r` { // macOS custom-folder-icon file, really named "Icon" + carriage return
			p = "icon\r"
		}
		if strings.HasPrefix(p, ".") && !strings.ContainsAny(p[1:], ".*?/_-") && !macDotFiles[p] {
			p = "*" + p // ".nfo" means "*.nfo"
		}
		out = append(out, p)
	}
	return out
}

var macDotFiles = map[string]bool{".ds_store": true, ".localized": true}

// isJunk says whether a file name matches the list. Media and subtitles never count,
// except macOS "._name.mkv" copies, which only hold Finder data (and are small).
func isJunk(name string, size int64, pats []string) bool {
	low := strings.ToLower(name)
	ext := filepath.Ext(low)
	apple := strings.HasPrefix(low, "._") && size < 1<<20
	if (videoExt[ext] || audioExt[ext] || subtitleExt[ext]) && !apple {
		return false
	}
	for _, p := range pats {
		if strings.HasSuffix(p, "/") {
			continue
		}
		if ok, _ := filepath.Match(p, low); ok {
			return true
		}
	}
	return false
}

// isJunkDir is for folder patterns ("__MACOSX/"); only those named in the list are removed.
func isJunkDir(name string, pats []string) bool {
	low := strings.ToLower(name)
	for _, p := range pats {
		if !strings.HasSuffix(p, "/") {
			continue
		}
		if ok, _ := filepath.Match(strings.TrimSuffix(p, "/"), low); ok {
			return true
		}
	}
	return false
}

// JunkFile is one file the clean-up removes.
type JunkFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Dir  bool   `json:"dir,omitempty"`
}

// junkIn lists junk files directly inside the given folders (sub-folders aren't searched).
func junkIn(dirs []string, pats []string) []JunkFile {
	out := []JunkFile{}
	seen := map[string]bool{}
	for _, d := range dirs {
		key := strings.ToLower(filepath.Clean(d))
		if seen[key] || isRoot(d) { // never clean the top of a drive
			continue
		}
		seen[key] = true
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			p := filepath.Join(d, e.Name())
			switch {
			case e.IsDir():
				if isJunkDir(e.Name(), pats) {
					out = append(out, JunkFile{Path: p, Size: treeSize(p), Dir: true})
				}
			case e.Type().IsRegular():
				var size int64
				if fi, err := e.Info(); err == nil {
					size = fi.Size()
				}
				if isJunk(e.Name(), size, pats) {
					out = append(out, JunkFile{Path: p, Size: size})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func junkOn(s Settings, mode string) bool { return s.Junk[mode] }

// junkSoon returns a test for entries the junk clean-up will remove, or nil when it's off,
// so folder checks can ignore them.
func junkSoon(mode string) func(os.DirEntry) bool {
	s := currentSettings()
	if !junkOn(s, mode) {
		return nil
	}
	pats := junkPatterns(s.JunkList)
	return func(e os.DirEntry) bool {
		if e.IsDir() {
			return isJunkDir(e.Name(), pats)
		}
		var size int64
		if fi, err := e.Info(); err == nil {
			size = fi.Size()
		}
		return e.Type().IsRegular() && isJunk(e.Name(), size, pats)
	}
}

// planJunk lists what would be removed for these files (before renaming; folders may be renamed after).
func planJunk(mode string, reqs []RenameReq) []JunkFile {
	s := currentSettings()
	if !junkOn(s, mode) {
		return []JunkFile{}
	}
	dirs := []string{}
	for _, rq := range reqs {
		if it, err := getItem(rq.ID); err == nil {
			dirs = append(dirs, it.Dir)
		}
	}
	return junkIn(dirs, junkPatterns(s.JunkList))
}

// removeJunk cleans the folders the files ended up in and returns how many were removed and any problems.
func removeJunk(mode string, paths []string) (int, []string) {
	s := currentSettings()
	if !junkOn(s, mode) {
		return 0, nil
	}
	dirs := []string{}
	for _, p := range paths {
		dirs = append(dirs, filepath.Dir(p))
	}
	files := junkIn(dirs, junkPatterns(s.JunkList))
	if len(files) == 0 {
		return 0, nil
	}
	list := make([]string, len(files))
	for i, f := range files {
		list[i] = f.Path
	}
	return recycle(list)
}
