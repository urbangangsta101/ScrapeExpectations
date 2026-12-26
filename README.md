<p align="center">
  <img src="assets/icon.png" alt="Scrape Expectations" width="240">
</p>

<h1 align="center">Scrape Expectations</h1>

<p align="center">
  Rename and organise your TV shows, movies and music using online databases.<br>
  For Windows and Linux. No installation, no accounts, nothing renamed until you say so.
</p>

<p align="center">
  <a href="https://github.com/urbangangsta101/ScrapeExpectations/releases/latest"><b>Download the latest release</b></a>
</p>

---

<p align="center">
  <img src="docs/screenshot.png" alt="Scrape Expectations renaming a folder of badly named Breaking Bad episodes" width="900">
</p>

## What it does

Point Scrape Expectations at a folder of badly named files, such as
`breaking.bad.s01e01.720p.hdtv.mkv`, `thedarkknight.2008.1080p.mkv` or `07 eminem ft rihanna - love the way you lie.mp3`.
It works out what each one is, looks it up online, and shows you a preview of the new names:
`Breaking Bad - 1x01 - Pilot`, `The Dark Knight (2008)`, `Eminem - Love the Way You Lie (feat. Rihanna)`.
Press **Rename** and it renames them. It can also move everything into a tidy, Plex-friendly
library, fix the music tags and fetch subtitles. If you change your mind, **Undo** puts it all back.

## Features

**TV shows**
- Reads episode numbers in every common form (`S01E05`, `1x5`, `s1ep05`, `Season 1 Episode 5`, `Series 1 Episode 5`, air dates, anime absolute numbering)
- Spots files that hold two or more episodes, and whole miniseries saved as one video
- Switches between aired, DVD and other episode orders
- Season folders, and a Specials folder for Season 0
- Notes in each folder showing which episodes are missing

**Movies**
- Finds films from messy names: run-together words (`thedarkknight`), small spelling slips (`jurasic park`), junk tags and release-group names
- Uses the title stored inside the video file when the file name is wrong
- Editions such as Extended, Unrated or Director's Cut, using the film's runtime to tell versions apart
- Puts extras (featurettes, deleted scenes and so on) in an `Other` folder, the way Plex expects

**Music**
- Matches songs from file names and tags, even with featured artists, odd punctuation, remixes and typos
- Recognises singles, and keeps album tracks together as albums
- Rewrites tags in full: title, artist, album artist, album, track and disc numbers, year and genre. Comments, web addresses and other junk are cleared, and embedded artwork can be removed if you like
- Ignores web addresses that download sites stamp into tags
- Artist/Album folders (optionally by disc), and a flat Singles folder
- Notes in each folder showing which tracks are missing from an album

**Organising and tidying**
- Moves or copies everything into your TV, Movies and Music library folders, creating them if needed
- Flags duplicate songs, films and episodes, and can set the extras aside in a Duplicates folder
- Clears junk files (thumbnails, `.nfo`, `.url`, Windows and macOS clutter) and folders left empty after moving
- Searches for subtitles on OpenSubtitles by file hash, frame rate and your chosen languages, and pairs subtitle files you already have with their videos

**Safe by design**
- Nothing changes until you've checked the preview and pressed Rename
- Undo for every rename, move and clean-up
- Choose your preferred sources and their order. If one has nothing, the next is tried
- Stop a lookup at any time without losing what's already been found

## Sources

| | No key needed | Free key needed |
|---|---|---|
| **TV** | TVMaze, Apple iTunes, AniList, Kitsu | TheMovieDB, TheTVDB, IMDb (via OMDb) |
| **Movies** | Apple iTunes, AniList, Kitsu | TheMovieDB, TheTVDB, IMDb (via OMDb) |
| **Music** | Apple iTunes, MusicBrainz, Deezer | |
| **Subtitles** | | OpenSubtitles (free API key; a free account allows more downloads a day) |

It works straight away with the sources that need no key. To use the others, register for
a free key on each site and enter it in **Settings**. **Settings → Test connections**
checks each source and tells you exactly what's wrong.

## Download and run

Get the latest release from the [Releases page](https://github.com/urbangangsta101/ScrapeExpectations/releases).

**Windows 10 and 11:** unzip `ScrapeExpectations-vX-Windows-x64.zip` and double-click
`ScrapeExpectations.exe`. Nothing to install. The first time, Windows may say it protected
your PC because the program isn't signed: click **More info**, then **Run anyway**.

**Linux:** unzip `ScrapeExpectations-vX-Linux-x64.zip`, make the AppImage executable
(`chmod +x ScrapeExpectations-*.AppImage`) and run it. You need a 2021-or-later
distribution (Ubuntu 22.04, Debian 12, Fedora 35 or newer) with WebKitGTK 4.1, which most
desktops already have:

```sh
sudo apt install libwebkit2gtk-4.1-0     # Ubuntu, Mint, Debian, Pop!_OS
sudo dnf install webkit2gtk4.1           # Fedora
sudo pacman -S webkit2gtk-4.1            # Arch, Manjaro
```

Settings and cache are kept in `%APPDATA%\Scrape Expectations` on Windows and
`~/.config/ScrapeExpectations` on Linux.

The full user guide is in [`docs/Manual.txt`](docs/Manual.txt). It's also included in
each download as `README.txt`.

## Building from source

You need [Go](https://go.dev/dl/) 1.24 or newer. All other dependencies are included in `third_party/`.

```sh
# Windows build (can be built on any OS)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o ScrapeExpectations.exe .

# Linux build (on Linux; needs gcc and the WebKitGTK 4.1 development package, e.g. libwebkit2gtk-4.1-dev)
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o ScrapeExpectations .

# Linux AppImage
packaging/make-appimage.sh ScrapeExpectations <version> <output folder>

# Tests
go test ./...
```

See [docs/Development.md](docs/Development.md) for how the code is organised, the tests and the
release steps.

The Windows icon and version details are in `rsrc_windows_amd64.syso`. To regenerate it
after changing `assets/icon.png` or the version in `main.go`, run
`python3 make_syso.py rsrc_windows_amd64.syso` (needs Pillow).

API keys can optionally be built into the app through `keys.json`. Keep your own keys
out of the repository: `git update-index --skip-worktree keys.json` stops Git noticing
your local changes to it.

## Versions

**v1.0** is the first public release. See [CHANGELOG.md](CHANGELOG.md) for what's in each release.

## Full disclosure

Scrape Expectations was made almost entirely with AI. The code, tests and documentation
were written by an AI coding assistant, working from my ideas and requests. I decided
what the app should do and how it should behave, tested it on my own media, and reported
anything that went wrong so it could be fixed.

It has been tested on a lot of real-world files, but as with any software, please keep
backups of anything you care about. Every rename can be undone from within the app.

## Credits

Scrape Expectations includes:
- [go-webview2](https://github.com/jchv/go-webview2) (MIT) and [go-winloader](https://github.com/jchv/go-winloader) (ISC) by John Chadwick
- [webview_go](https://github.com/webview/webview_go) (MIT)
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) (BSD, The Go Authors)
- Word frequencies from Peter Norvig's list from the Google Web Trillion Word Corpus, as packaged by [wordsegment](https://github.com/grantjenks/python-wordsegment) (Apache 2.0)

Information comes from TVMaze, TheMovieDB, TheTVDB, OMDb, Apple iTunes, MusicBrainz, Deezer,
AniList, Kitsu and OpenSubtitles. This product uses the TMDB API but is not endorsed or
certified by TMDB. Scrape Expectations isn't affiliated with any of these services.
