package main

import (
	"os"
	"path/filepath"
	"strings"

	"mediarenamer/tags"
)

// ClearResult reports what happened to one file.
type ClearResult struct {
	ID     int        `json:"id"`
	Status string     `json:"status"` // done | skipped | error
	Detail string     `json:"detail"`
	Tags   *tags.Tags `json:"tags,omitempty"`
}

// clearFiles strips titles, comments and tags from the given files.
func clearFiles(ids []int, keepArt bool) []ClearResult {
	out := []ClearResult{}
	for _, id := range ids {
		it, err := getItem(id)
		if err != nil {
			out = append(out, ClearResult{ID: id, Status: "error", Detail: err.Error()})
			continue
		}
		res := ClearResult{ID: id}
		if !tags.ClearSupported(it.Path) {
			res.Status, res.Detail = "skipped", "Metadata can't be cleared from "+it.Ext+" files"
			out = append(out, res)
			continue
		}
		if _, err := os.Stat(it.Path); err != nil {
			res.Status, res.Detail = "error", "File is missing (moved or deleted outside the app)"
			out = append(out, res)
			continue
		}
		msg, err := tags.Clear(it.Path, tags.ClearOptions{KeepArt: keepArt})
		if err != nil {
			res.Status, res.Detail = "error", friendlyErr(err)
			out = append(out, res)
			continue
		}
		res.Status, res.Detail = "done", msg
		itemsMu.Lock()
		if p, ok := items[id]; ok {
			p.Inside = ""
			if p.Mode == "music" && p.CanTag {
				if t, err := tags.Read(p.Path); err == nil {
					p.Tags = &t
					cp := t
					res.Tags = &cp
				}
			}
		}
		itemsMu.Unlock()
		out = append(out, res)
	}
	return out
}

// clearAfterRename is used by the "clear video metadata when renaming" setting.
func clearAfterRename(path string, keepArt bool) string {
	if !tags.ClearSupported(path) || isAudioPath(path) {
		return ""
	}
	msg, err := tags.Clear(path, tags.ClearOptions{KeepArt: keepArt})
	if err != nil {
		return "metadata not cleared: " + friendlyErr(err)
	}
	if msg == "No metadata to remove" {
		return ""
	}
	return "metadata cleared"
}

func isAudioPath(p string) bool { return isAudio(strings.ToLower(filepath.Ext(p))) }
