# Developer notes

How Scrape Expectations is put together, how to build and test it, and how to make a release.

## Overview

Scrape Expectations is a Go program with a web-page interface. When it starts, it runs a small web
server on `127.0.0.1` (on a random port, protected by a one-off token) and shows that page in a
native window:

- **Windows:** a WebView2 window (`platform_windows.go`, via `third_party/go-webview2`). WebView2
  is part of Windows 10 and 11. The build is pure Go (`CGO_ENABLED=0`).
- **Linux:** a WebKitGTK 4.1 window (`platform_linux.go`, via `third_party/webview_go`). This
  needs cgo.

The page itself is `ui/index.html`, `ui/app.js` and `ui/app.css`, built into the program with
`go:embed`. It talks to the Go side through JSON calls to `/api/...`, which are set up in `main.go`.

### Headless mode (for testing the interface)

```sh
MEDIARENAMER_NOWINDOW=1 ./ScrapeExpectations
```

This prints the page's address instead of opening a window. Open it in any browser, or drive it
with Puppeteer or Playwright, to test the interface.

## Where things are

| File | What it does |
|---|---|
| `main.go` | Starting up, the version number, and every `/api/...` endpoint |
| `settings.go` | Settings (`settings.json`), source order and defaults, and which source handles what (`tvSource`, `movieSource`, `musicSource`) |
| `library.go` | The file list: adding folders and files, reading tags, grouping files for lookup (`makeGroups`), and which tab a file belongs on |
| `match.go` | Searching (`search`, with spelling and joined-word fallbacks) and matching groups: TV episodes (including multi-episode files), movies (editions, runtimes), albums, plus missing-episode and missing-track notes |
| `songmatch.go`, `musicmatch.go` | Looking up single songs, and comparing songs (featured artists, versions and remixes, artist punctuation) |
| `fix.go` | Fix match: picking a different result for one file |
| `orders.go` | Episode orders (aired, DVD and so on) |
| `miniseries.go` | Spotting a whole TV miniseries saved as one "movie" file |
| `rename.go` | Renaming, and Undo history (`undo-history.json`) |
| `folders.go` | Renaming season and album folders |
| `organise.go`, `transfer.go` | Moving or copying into the library folders (cross-drive copies, progress, Singles, empty-folder clean-up) |
| `extras.go` | Movie extras into the `Other` folder |
| `subs.go`, `subsearch.go` | Pairing existing subtitle files with videos; OpenSubtitles search and download |
| `junk.go`, `clearmeta.go` | Junk-file clean-up; clearing titles and tags from files |
| `dupes.go` | Duplicate detection and the Duplicates folder |
| `diag.go` | Settings → Test connections |
| `secret_*.go` | Storing the OpenSubtitles password (Windows DPAPI; encoded elsewhere) |
| `platform_*.go` | Window, file pickers, Recycle Bin / Trash, opening folders, theme |
| `naming/` | Reading file names (`parse.go`), building new names (`format.go`), editions, word splitting and spelling fixes (`segment.go`, with the word list `words.txt.gz`), subtitle languages |
| `sources/` | One file per online source, plus shared HTTP code (`http.go`: user agent, request spacing per service, retries) and shared types (`types.go`: `Hit`, `Show`, `Album`, matching helpers such as `BestHit`) |
| `tags/` | Reading and writing tags: ID3v1/v2 and APE (MP3), FLAC, Ogg and Opus, MP4/M4A; video titles (MP4, MKV); durations and frame rates |
| `packaging/` | Linux AppImage build, `.desktop` file, install and uninstall scripts |
| `assets/` | The icon (`icon.png` is the master; `icon-256.png` and `icon-512.png` are for Linux) |
| `third_party/` | Bundled dependencies (see `go.mod`: each is pulled in with a `replace` line) |

### Where the app stores its data

| | Windows | Linux |
|---|---|---|
| Settings, Undo history | `%APPDATA%\Scrape Expectations` | `~/.config/ScrapeExpectations` |
| Cache | `%LOCALAPPDATA%\Scrape Expectations\cache` | `~/.config/ScrapeExpectations/cache` |

## Adding a source

1. Write the client in `sources/` and have it satisfy `TVSource`, `MovieSource` or `MusicSource`
   (`sources/types.go`). Send requests through the shared client in `sources/http.go`, and give
   the service a request gap there if it limits how often you can call it.
2. Add it to `defaultOrder` and to `tvSource` / `movieSource` / `musicSource` in `settings.go`.
   Saved settings pick up new sources automatically (`fixOrder`).
3. Add its name to `SOURCES` and `SOURCE_NAMES` in `ui/app.js`, and a key field in
   `ui/index.html` if it needs one.
4. Add it to Test connections in `diag.go`.
5. Add tests using `httptest` stand-ins. `sources.SendAllTo(url)` points every source at a test
   server.

## Building

You need Go 1.24 or newer. Nothing is downloaded during the build: all dependencies are in `third_party/`.

```sh
# Windows (can be built on any system)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o ScrapeExpectations.exe .

# Linux (on Linux; needs gcc, pkg-config, libgtk-3-dev and libwebkit2gtk-4.1-dev)
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o ScrapeExpectations .
```

### Windows icon and version details

`rsrc_windows_amd64.syso` holds the Windows icon, manifest and version details. The Go
compiler picks it up automatically. Regenerate it after changing `assets/icon.png` or the
version (needs Python 3 and Pillow):

```sh
python3 make_syso.py rsrc_windows_amd64.syso
```

`make_syso.py` reads the version from `main.go`. "1.0" appears as product version 1.0 and file
version 1.0.0.0.

### Linux AppImage

```sh
packaging/make-appimage.sh ScrapeExpectations <version> <output folder>
# e.g. packaging/make-appimage.sh ScrapeExpectations 1.0 dist
```

This needs `mksquashfs` from squashfs-tools, with zstd support. The AppImage runtime
(`packaging/appimage/runtime-x86_64`) was compiled from the AppImage project's source;
`packaging/appimage/RUNTIME.txt` explains how. At start-up, `AppRun` checks for WebKitGTK 4.1
and shows a clear message if it's missing.

## Tests

```sh
go test ./...
```

- The full run takes about five minutes, because tests respect each source's request spacing.
- No test touches the internet: sources are replaced by `httptest` stand-ins.
- Sample media files are in `testdata/` and `tags/testdata/`: silent audio and blank video
  with made-up tags.
- A few tag tests use `ffmpeg`/`ffprobe` to check results, and skip themselves if those aren't
  installed.

## Making a release

1. **Version:** set `const version` in `main.go`, and the user agent in `sources/http.go`
   (`ScrapeExpectations/<version>`). Update the version in the first line of `docs/Manual.txt`.
2. **Changelog:** add a section to `CHANGELOG.md` with the headline changes.
3. **Windows details:** `python3 make_syso.py rsrc_windows_amd64.syso`
4. **Test:** `go test ./...`
5. **Build** the Windows exe, the Linux binary and the AppImage (above).
6. **Zip** (`X` is the version, e.g. `v1.0`):
   - `ScrapeExpectations-X-Windows-x64.zip`: `ScrapeExpectations.exe`, `README.txt`
     (a copy of `docs/Manual.txt`) and `ScrapeExpectations-icon.png` (a copy of `assets/icon.png`)
   - `ScrapeExpectations-X-Linux-x64.zip`: the AppImage, `README.txt` and
     `ScrapeExpectations-icon.png`
7. **Commit and push**, then on GitHub draft a new release: create the tag on publish (e.g.
   `v1.0`), paste the changelog section as the description, and attach both zips.

## Conventions

- **Nothing changes without the user's say-so.** Every rename, move, copy, folder change and
  clean-up goes through the preview and confirmation, and is recorded so Undo can reverse it.
- **Files the app throws away** (junk files, clutter in emptied folders) **go to the Recycle Bin or Trash**,
  never straight to deletion. The only things removed outright are empty folders, a
  half-finished copy, and the original of a file once it has been copied to another drive.
- **Only the user's own API keys.** `keys.json` can build keys into the app; keep your own out of the
  repository (`git update-index --skip-worktree keys.json`).
- **Interface text** is plain English, in sentence case.
