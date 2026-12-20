//go:build windows

package main

import (
	"encoding/base64"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	webview "github.com/jchv/go-webview2"
)

const createNoWindow = 0x08000000

func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

func findBrowser() string {
	var cands []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			cands = append(cands, filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`))
		}
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			cands = append(cands, filepath.Join(base, `Google\Chrome\Application\chrome.exe`))
		}
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// openWindow shows the app in its own native window. It uses the WebView2 runtime
// that is built into Windows 10 and 11 (a system component, not the Edge browser), so
// no browser is launched and nothing lingers in the background: when the window closes,
// Run returns and the program exits. If the WebView2 runtime is somehow missing, it
// falls back to opening the page in a browser so the app still works.
func openWindow(url string) {
	// WebView2 and its message loop must run on one fixed OS thread.
	runtime.LockOSThread()
	profile := filepath.Join(cacheDir(), "webview")
	os.MkdirAll(profile, 0o755)

	w := webview.NewWithOptions(webview.WebViewOptions{
		Debug:     false,
		DataPath:  profile,
		AutoFocus: true,
		WindowOptions: webview.WindowOptions{
			Title:  "Scrape Expectations",
			IconId: 1, // the top hat (icon group 1 in rsrc_windows_amd64.syso)
			Width:  1380,
			Height: 880,
			Center: true,
		},
	})
	if w == nil {
		log.Printf("WebView2 runtime not available; falling back to a browser window")
		launchBrowser(url)
		return
	}
	defer w.Destroy()
	// let /api/quit (the page's Close path) stop the loop from any thread
	go func() {
		<-quitCh
		w.Terminate()
	}()
	w.Navigate(url)
	w.Run() // blocks until the window is closed or Terminate is called
	signalQuit()
}

// launchBrowser is the fallback when WebView2 is unavailable: it opens the page in Edge
// or Chrome in app mode and returns once that window is gone.
func launchBrowser(url string) {
	var cmd *exec.Cmd
	if exe := findBrowser(); exe != "" {
		profile := filepath.Join(filepath.Dir(cacheDir()), "window")
		cmd = exec.Command(exe, "--app="+url, "--user-data-dir="+profile, "--window-size=1380,880",
			"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-extensions",
			"--disable-background-mode", "--no-service-autorun",
			"--disable-features=msEdgeSidebarV2,msHubApps,EdgeStartupBoost")
		if err := cmd.Start(); err != nil {
			log.Printf("couldn't start browser: %v", err)
			cmd = nil
		}
	}
	if cmd == nil {
		hidden(exec.Command("rundll32", "url.dll,FileProtocolHandler", url)).Start()
	}

	browserDone := make(chan struct{})
	if cmd != nil {
		go func() { cmd.Wait(); close(browserDone) }()
	}
	start := time.Now()
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-quitCh: // the page asked to close (Close button or tab closed)
			return
		case <-browserDone:
			browserDone = nil // a nil channel never fires again
			if time.Since(start) > 8*time.Second {
				return
			}
			// exited at once: it handed the window to an already-running copy, so
			// keep going and watch the pings from that window instead
			log.Printf("browser handed off to an existing window; watching pings")
		case <-t.C:
			last := lastPing.Load()
			if last == 0 {
				if time.Since(start) > 90*time.Second {
					return // the window never loaded
				}
			} else if time.Since(time.Unix(last, 0)) > 18*time.Second {
				return // the window was there and has gone quiet
			}
		}
	}
}

// readTheme reads whether Windows is in dark mode and the user's accent colour, so the
// app can match the rest of the system.
func readTheme() (dark bool, accent string) {
	dark = regDWORD(`HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "AppsUseLightTheme", 1) == 0
	if v, ok := regDWORDok(`HKCU\Software\Microsoft\Windows\DWM`, "AccentColor"); ok {
		// AccentColor is stored as 0xAABBGGRR
		accent = rgbHex(v&0xff, (v>>8)&0xff, (v>>16)&0xff)
	} else if v, ok := regDWORDok(`HKCU\Software\Microsoft\Windows\DWM`, "ColorizationColor"); ok {
		// ColorizationColor is 0xAARRGGBB
		accent = rgbHex((v>>16)&0xff, (v>>8)&0xff, v&0xff)
	}
	return dark, accent
}

// systemProxy returns the proxy set in Windows' Internet settings, if one is turned on.
// Browsers use it automatically; Go programs don't, so it is applied to lookups here.
func systemProxy() string {
	const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	if regDWORD(key, "ProxyEnable", 0) != 1 {
		return ""
	}
	server := regString(key, "ProxyServer")
	if !strings.Contains(server, "=") {
		return server
	}
	// "http=host:port;https=host:port" style
	var httpP string
	for _, part := range strings.Split(server, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch strings.ToLower(k) {
		case "https":
			return v
		case "http":
			httpP = v
		}
	}
	return httpP
}

func regString(path, name string) string {
	out, err := hidden(exec.Command("reg", "query", path, "/v", name)).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if i := strings.Index(line, "REG_SZ"); i >= 0 {
			return strings.TrimSpace(line[i+len("REG_SZ"):])
		}
	}
	return ""
}

func rgbHex(r, g, b uint32) string {
	const hex = "0123456789abcdef"
	return string([]byte{'#', hex[r>>4], hex[r&0xf], hex[g>>4], hex[g&0xf], hex[b>>4], hex[b&0xf]})
}

func regDWORD(path, name string, def uint32) uint32 {
	if v, ok := regDWORDok(path, name); ok {
		return v
	}
	return def
}

func regDWORDok(path, name string) (uint32, bool) {
	out, err := hidden(exec.Command("reg", "query", path, "/v", name)).Output()
	if err != nil {
		return 0, false
	}
	s := string(out)
	i := strings.Index(s, "0x")
	if i < 0 {
		return 0, false
	}
	var v uint64
	for _, c := range s[i+2:] {
		switch {
		case c >= '0' && c <= '9':
			v = v*16 + uint64(c-'0')
		case c >= 'a' && c <= 'f':
			v = v*16 + uint64(c-'a'+10)
		case c >= 'A' && c <= 'F':
			v = v*16 + uint64(c-'A'+10)
		default:
			return uint32(v), true
		}
	}
	return uint32(v), true
}

const pickerScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
Add-Type -ReferencedAssemblies System.Windows.Forms -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
using System.Windows.Forms;

public static class Picker {
    [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();

    class Owner : IWin32Window {
        IntPtr h; public Owner(IntPtr h) { this.h = h; }
        public IntPtr Handle { get { return h; } }
    }

    [ComImport, Guid("DC1C5A9C-E88A-4dde-A5A1-60F82A20AEF7")] class FileOpenDialogRCW { }

    [ComImport, Guid("42f85136-db7e-439c-85f1-e4075d135fc8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IFileDialog {
        [PreserveSig] int Show(IntPtr parent);
        void SetFileTypes(uint c, IntPtr f);
        void SetFileTypeIndex(uint i);
        void GetFileTypeIndex(out uint i);
        void Advise(IntPtr e, out uint c);
        void Unadvise(uint c);
        void SetOptions(uint fos);
        void GetOptions(out uint fos);
        void SetDefaultFolder(IShellItem si);
        void SetFolder(IShellItem si);
        void GetFolder(out IShellItem si);
        void GetCurrentSelection(out IShellItem si);
        void SetFileName([MarshalAs(UnmanagedType.LPWStr)] string n);
        void GetFileName([MarshalAs(UnmanagedType.LPWStr)] out string n);
        void SetTitle([MarshalAs(UnmanagedType.LPWStr)] string t);
        void SetOkButtonLabel([MarshalAs(UnmanagedType.LPWStr)] string t);
        void SetFileNameLabel([MarshalAs(UnmanagedType.LPWStr)] string t);
        void GetResult(out IShellItem si);
    }

    [ComImport, Guid("43826D1E-E718-42EE-BC55-A1E261C37BFE"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IShellItem {
        void BindToHandler(IntPtr pbc, ref Guid bhid, ref Guid riid, out IntPtr ppv);
        void GetParent(out IShellItem si);
        void GetDisplayName(uint sigdn, [MarshalAs(UnmanagedType.LPWStr)] out string name);
    }

    public static string Folder() {
        IntPtr owner = GetForegroundWindow();
        try {
            IFileDialog d = (IFileDialog)new FileOpenDialogRCW();
            d.SetOptions(0x20 | 0x40 | 0x800); // pick folders, file system only, path must exist
            d.SetTitle("Choose a folder of media files");
            int hr = d.Show(owner);
            if (hr != 0) return "";
            IShellItem item; d.GetResult(out item);
            string path; item.GetDisplayName(0x80058000, out path);
            return path;
        } catch (Exception) {
            FolderBrowserDialog f = new FolderBrowserDialog();
            f.ShowNewFolderButton = false;
            return f.ShowDialog(new Owner(owner)) == DialogResult.OK ? f.SelectedPath : "";
        }
    }

    public static string Files(string filter) {
        OpenFileDialog d = new OpenFileDialog();
        d.Multiselect = true;
        d.Title = "Choose media files";
        d.Filter = filter;
        if (d.ShowDialog(new Owner(GetForegroundWindow())) != DialogResult.OK) return "";
        return String.Join("\n", d.FileNames);
    }
}
'@
`

func pickPaths(kind, mode string) ([]string, error) {
	call := "[Picker]::Folder()"
	if kind == "files" {
		filter := "Video files|*.mkv;*.mp4;*.avi;*.m4v;*.mov;*.wmv;*.ts;*.m2ts;*.webm;*.mpg;*.mpeg;*.flv;*.divx;*.ogm|All files|*.*"
		if mode == "music" {
			filter = "Audio files|*.mp3;*.flac;*.m4a;*.m4b;*.aac;*.ogg;*.oga;*.opus;*.wav;*.wma;*.ape;*.wv;*.aiff;*.aif;*.dsf|All files|*.*"
		}
		call = "[Picker]::Files('" + strings.ReplaceAll(filter, "'", "''") + "')"
	}
	script := pickerScript + "\n" + call + "\n"
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		b[i*2], b[i*2+1] = byte(c), byte(c>>8)
	}
	cmd := hidden(exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b)))
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		log.Printf("picker failed: %s", msg)
		return nil, errors.New("couldn't open the Windows file picker; paste the folder path into the box instead")
	}
	var paths []string
	for _, line := range strings.Split(strings.TrimPrefix(string(out), "\ufeff"), "\n") {
		if l := strings.TrimSpace(line); l != "" {
			paths = append(paths, l)
		}
	}
	return paths, nil
}

func showInExplorer(path string) error {
	return exec.Command("explorer.exe", "/select,", path).Start()
}

func fatal(msg string) {
	log.Print(msg)
	user32 := syscall.NewLazyDLL("user32.dll")
	box := user32.NewProc("MessageBoxW")
	t, _ := syscall.UTF16PtrFromString(msg)
	c, _ := syscall.UTF16PtrFromString("Scrape Expectations")
	box.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x10)
	os.Exit(1)
}

// isCrossDevice reports a rename that failed because the target is on another drive
// (ERROR_NOT_SAME_DEVICE).
func isCrossDevice(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == 17
}

type shFileOpStruct struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

var procSHFileOperation = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// recycle sends files to the Recycle Bin, one at a time so one problem doesn't stop the rest.
func recycle(paths []string) (int, []string) {
	const foDelete = 3
	const flags = 0x0040 | 0x0010 | 0x0004 | 0x0400 // allow undo (Recycle Bin), no confirm, silent, no error UI
	n := 0
	var errs []string
	for _, p := range paths {
		u, err := syscall.UTF16FromString(p)
		if err != nil {
			continue
		}
		u = append(u, 0) // list ends with two NULs
		op := shFileOpStruct{wFunc: foDelete, pFrom: &u[0], fFlags: flags}
		r, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
		if r != 0 || op.fAnyOperationsAborted != 0 {
			errs = append(errs, filepath.Base(p)+": couldn't be moved to the Recycle Bin")
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			errs = append(errs, filepath.Base(p)+": still there after removing")
			continue
		}
		n++
	}
	return n, errs
}
