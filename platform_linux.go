//go:build linux

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

static void se_set_prgname(const char* n) { g_set_prgname(n); g_set_application_name("Scrape Expectations"); }

static int se_gtk_ok(void) { return gtk_init_check(NULL, NULL); }

static void se_set_icon(void* win, const char* path) {
	gtk_window_set_icon_from_file(GTK_WINDOW(win), path, NULL);
	gtk_window_set_default_icon_from_file(path, NULL);
}

// se_pick runs a GTK file chooser. kind: 0 folder, 1 files. Returns a newline-separated list
// (caller frees) or NULL when cancelled.
static char* se_pick(void* parent, int kind, const char* title) {
	GtkWidget* d = gtk_file_chooser_dialog_new(title, GTK_WINDOW(parent),
		kind == 0 ? GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER : GTK_FILE_CHOOSER_ACTION_OPEN,
		"_Cancel", GTK_RESPONSE_CANCEL, kind == 0 ? "_Select" : "_Open", GTK_RESPONSE_ACCEPT, NULL);
	gtk_file_chooser_set_select_multiple(GTK_FILE_CHOOSER(d), TRUE);
	char* out = NULL;
	if (gtk_dialog_run(GTK_DIALOG(d)) == GTK_RESPONSE_ACCEPT) {
		GSList* list = gtk_file_chooser_get_filenames(GTK_FILE_CHOOSER(d));
		GString* s = g_string_new(NULL);
		for (GSList* l = list; l; l = l->next) {
			if (s->len) g_string_append_c(s, '\n');
			g_string_append(s, (const char*)l->data);
			g_free(l->data);
		}
		g_slist_free(list);
		out = strdup(s->str);
		g_string_free(s, TRUE);
	}
	gtk_widget_destroy(d);
	while (gtk_events_pending()) gtk_main_iteration();
	return out;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	_ "embed"

	webview "github.com/webview/webview_go"
)

//go:embed assets/icon-256.png
var iconPNG []byte

var (
	viewMu sync.Mutex
	view   webview.WebView
)

// openWindow shows the app in a native GTK window using WebKitGTK, the system web view
// that Linux desktops ship (the counterpart of WebView2 on Windows). When the window
// closes, Run returns and the program exits.
func openWindow(addr string) {
	// keep everything the web view stores inside ~/.config/ScrapeExpectations (the Trash
	// still goes by the real data folder)
	os.Setenv("XDG_DATA_HOME_ORIG", os.Getenv("XDG_DATA_HOME"))
	os.Setenv("XDG_DATA_HOME", filepath.Join(dataDir(), "webkit", "data"))
	os.Setenv("XDG_CACHE_HOME", filepath.Join(cacheDir(), "webkit"))
	n := C.CString("scrape-expectations") // matches the .desktop file, so the dock shows the hat
	C.se_set_prgname(n)
	C.free(unsafe.Pointer(n))

	if C.se_gtk_ok() == 0 { // no desktop session to show a window on
		fatal("Couldn't open a window: no graphical display was found. Start Scrape Expectations from your desktop.")
	}
	w := webview.New(false)
	if w == nil {
		fatal("Couldn't open a window. Scrape Expectations needs WebKitGTK 4.1 (libwebkit2gtk-4.1).")
	}
	defer w.Destroy()
	viewMu.Lock()
	view = w
	viewMu.Unlock()
	w.SetTitle("Scrape Expectations")
	w.SetSize(1380, 880, webview.HintNone)
	icon := filepath.Join(cacheDir(), "icon.png")
	if err := os.WriteFile(icon, iconPNG, 0o644); err == nil {
		p := C.CString(icon)
		C.se_set_icon(w.Window(), p)
		C.free(unsafe.Pointer(p))
	}
	go func() {
		<-quitCh
		w.Dispatch(w.Terminate)
	}()
	w.Navigate(addr)
	w.Run()
	signalQuit()
}

// onUI runs f on the GTK thread and waits for it.
func onUI(f func()) error {
	viewMu.Lock()
	w := view
	viewMu.Unlock()
	if w == nil {
		return errors.New("no window")
	}
	done := make(chan struct{})
	w.Dispatch(func() { f(); close(done) })
	select {
	case <-done:
		return nil
	case <-time.After(30 * time.Minute):
		return errors.New("the file picker didn't answer")
	}
}

func pickPaths(kind, mode string) ([]string, error) {
	title := "Choose folders"
	k := C.int(0)
	if kind == "files" {
		title, k = "Choose files", 1
	}
	var out []string
	err := onUI(func() {
		t := C.CString(title)
		defer C.free(unsafe.Pointer(t))
		r := C.se_pick(view.Window(), k, t)
		if r != nil {
			out = strings.Split(C.GoString(r), "\n")
			C.free(unsafe.Pointer(r))
		}
	})
	if err != nil {
		return nil, errors.New("the file picker isn't available; paste a folder path instead")
	}
	return out, nil
}

// showInExplorer opens the folder in the desktop's file manager.
func showInExplorer(path string) error {
	dir := path
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		dir = filepath.Dir(path)
	}
	cmd := exec.Command("xdg-open", dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("couldn't open the folder: %v", err)
	}
	go cmd.Wait()
	return nil
}

// readTheme follows the desktop's light/dark setting (GNOME, and others that use the same
// setting) and its accent colour where there is one.
func readTheme() (bool, string) {
	get := func(key string) string {
		out, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", key).Output()
		if err != nil {
			return ""
		}
		return strings.Trim(strings.TrimSpace(string(out)), "'")
	}
	dark := get("color-scheme") == "prefer-dark" || strings.Contains(strings.ToLower(get("gtk-theme")), "dark") ||
		strings.Contains(strings.ToLower(os.Getenv("GTK_THEME")), "dark")
	accent := map[string]string{"blue": "#3584e4", "teal": "#2190a4", "green": "#3a944a", "yellow": "#c88800",
		"orange": "#ed5b00", "red": "#e62d42", "pink": "#d56199", "purple": "#9141ac", "slate": "#6f8396"}[get("accent-color")]
	return dark, accent
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	if _, err := exec.LookPath("zenity"); err == nil {
		exec.Command("zenity", "--error", "--title=Scrape Expectations", "--text="+msg).Run()
	}
	os.Exit(1)
}

// systemProxy: Linux proxies come from the usual environment variables (handled already).
func systemProxy() string { return "" }

func isCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// recycle moves files to the desktop's Trash (the freedesktop.org Trash that Files,
// Dolphin and others use), so they can be restored from there. Nothing is deleted
// outright: a file that can't be put in a Trash is left where it is and reported.
func recycle(paths []string) (int, []string) {
	n := 0
	var errs []string
	for _, p := range paths {
		if err := trash(p); err != nil {
			errs = append(errs, filepath.Base(p)+": "+err.Error())
			continue
		}
		n++
	}
	return n, errs
}

func trash(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir, err := trashDirFor(abs)
	if err != nil {
		return err
	}
	for _, sub := range []string{"files", "info"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return errors.New("couldn't use the Trash")
		}
	}
	base := filepath.Base(abs)
	name := base
	var info *os.File
	for i := 2; ; i++ { // claim a unique name by creating its .trashinfo first
		info, err = os.OpenFile(filepath.Join(dir, "info", name+".trashinfo"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			break
		}
		if !os.IsExist(err) || i > 9999 {
			return errors.New("couldn't use the Trash")
		}
		ext := filepath.Ext(base)
		name = fmt.Sprintf("%s.%d%s", strings.TrimSuffix(base, ext), i, ext)
	}
	stored := abs
	if top := filepath.Dir(filepath.Dir(dir)); dir != homeTrash() && strings.HasPrefix(abs, top+"/") {
		stored = strings.TrimPrefix(abs, top+"/") // trash on another drive: path relative to its top
	}
	fmt.Fprintf(info, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", (&url.URL{Path: stored}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))
	info.Close()
	if err := os.Rename(abs, filepath.Join(dir, "files", name)); err != nil {
		os.Remove(filepath.Join(dir, "info", name+".trashinfo"))
		return errors.New("couldn't be moved to the Trash")
	}
	return nil
}

func homeTrash() string {
	d := os.Getenv("XDG_DATA_HOME_ORIG")
	if d == "" {
		home, _ := os.UserHomeDir()
		d = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(d, "Trash")
}

// trashDirFor picks the Trash on the same drive as the file: the home Trash, or
// <drive>/.Trash-<uid> on other drives.
func trashDirFor(abs string) (string, error) {
	dev := func(p string) (uint64, bool) {
		var st syscall.Stat_t
		if syscall.Stat(p, &st) != nil {
			return 0, false
		}
		return uint64(st.Dev), true
	}
	home := homeTrash()
	os.MkdirAll(home, 0o700)
	fd, ok1 := dev(abs)
	hd, ok2 := dev(home)
	if !ok1 {
		return "", errors.New("not found")
	}
	if ok2 && fd == hd {
		return home, nil
	}
	// find the top of the file's drive
	top := filepath.Dir(abs)
	for {
		parent := filepath.Dir(top)
		pd, ok := dev(parent)
		if parent == top || !ok || pd != fd {
			break
		}
		top = parent
	}
	d := filepath.Join(top, fmt.Sprintf(".Trash-%d", os.Getuid()))
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", errors.New("no Trash on that drive")
	}
	return d, nil
}

func init() { log.SetFlags(log.LstdFlags) }
