package main

import (
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"mediarenamer/naming"
	"mediarenamer/sources"
)

// keysJSON holds optional API keys bundled at build time (see keys.json). When a key
// is set here and the user hasn't entered their own, the bundled one is used, so the
// app can be given to others without them needing to register for a key.
//
//go:embed keys.json
var keysJSON []byte

type bundledKeys struct {
	TMDb    string `json:"tmdb"`
	TVDB    string `json:"tvdb"`
	TVDBPin string `json:"tvdbPin"`
	OMDb    string `json:"omdb"`
}

var bundled bundledKeys

func loadBundledKeys() {
	json.Unmarshal(keysJSON, &bundled)
}

// orBundled returns the user's value, or the bundled key when the user left it blank.
func orBundled(userValue, bundledValue string) string {
	if strings.TrimSpace(userValue) != "" {
		return userValue
	}
	return bundledValue
}

// Settings are saved as JSON in the user's app data folder.
type Settings struct {
	TMDbKey       string            `json:"tmdbKey"`
	TVDBKey       string            `json:"tvdbKey"`
	TVDBPin       string            `json:"tvdbPin"`
	OMDbKey       string            `json:"omdbKey"`
	MBContact     string            `json:"mbContact"`
	OSKey         string            `json:"osKey"`         // OpenSubtitles.com API key
	OSUser        string            `json:"osUser"`        // optional account, for more downloads a day
	OSPass        string            `json:"osPass"`        // stored encrypted (see secret_windows.go); never sent to the window
	OSPassSet     bool              `json:"osPassSet"`     // tells the window a password is saved
	SubsCheck     bool              `json:"subsCheck"`     // check OpenSubtitles after Look up
	Junk          map[string]bool   `json:"junk"`          // per tab: remove junk files after renaming
	JunkList      string            `json:"junkList"`      // what counts as junk
	ITunesFirst   bool              `json:"itunesFirst"`   // marks the move of iTunes to the top of the music sources as done
	KeepEmptyDirs bool              `json:"keepEmptyDirs"` // don't remove folders emptied by moving to the library
	SkipConfirm   map[string]bool   `json:"skipConfirm"`   // confirmation boxes switched off with "Don't ask again"
	EditionStyle  string            `json:"editionStyle"`  // "" "(Unrated)", or "plex" "{edition-Unrated}"
	SubLangs      []string          `json:"subLangs"`      // subtitle languages to search; empty = all
	StartFolders  map[string]string `json:"startFolders"`  // per tab: folder scanned when the app opens
	Language      string            `json:"language"`

	ArticleLast    bool   `json:"articleLast"`
	RenameSidecars bool   `json:"renameSidecars"`
	AlwaysAsk      bool   `json:"alwaysAsk"`
	WriteTags      bool   `json:"writeTags"`
	Recursive      bool   `json:"recursive"`
	TVTemplate     string `json:"tvTemplate"`
	MovieTemplate  string `json:"movieTemplate"`
	MusicTemplate  string `json:"musicTemplate"`
	TVSource       string `json:"tvSource"`
	MovieSource    string `json:"movieSource"`
	MusicSource    string `json:"musicSource"`

	RenameSeasonFolders bool   `json:"renameSeasonFolders"`
	RenameMovieFolders  bool   `json:"renameMovieFolders"`
	RenameAlbumFolders  bool   `json:"renameAlbumFolders"` // a folder of one album's tracks is renamed for the album
	AlbumFolder         string `json:"albumFolder"`        // its name, e.g. "{artist} - {album}"
	ClearOnRename       bool   `json:"clearOnRename"`      // clear embedded titles/tags from videos when renaming
	RenameMovieSubs     bool   `json:"renameMovieSubs"`    // subtitles in a one-movie folder follow the movie's name
	KeepCoverArt        bool   `json:"keepCoverArt"`
	RemoveMusicArt      bool   `json:"removeMusicArt"`     // writing music tags takes out embedded cover art too
	ClearMusicOnRename  bool   `json:"clearMusicOnRename"` // music files' tags are cleared when renamed (then filled in, with Write tags)

	// Organise moves or copies renamed files into a library folder, per tab.
	Organise map[string]OrganiseOpt `json:"organise"`

	// SourceOrder lists each tab's sources from most to least preferred. A look-up on
	// "auto" tries them in this order, skipping ones that are off or need a missing key.
	SourceOrder map[string][]SourceEntry `json:"sourceOrder"`
}

// OrganiseOpt is a tab's "after renaming" choice.
type OrganiseOpt struct {
	Action string `json:"action"` // "" (leave files), "move" or "copy"
	Path   string `json:"path"`   // the library folder
	// music only
	ArtistFolder bool `json:"artistFolder,omitempty"` // albums go inside a folder for the artist
	DiscFolders  bool `json:"discFolders,omitempty"`  // "Disc 1", "Disc 2" for albums with more than one disc
	// songs found as singles go loose into one "Singles" folder in the library, no sub-folders
	SinglesFolder     bool `json:"singlesFolder,omitempty"`
	SinglesNoNumber   bool `json:"singlesNoNumber,omitempty"`   // singles' names lose the track number
	SinglesArtistSong bool `json:"singlesArtistSong,omitempty"` // singles are named "Artist - Song"
}

// SourceEntry is one source in a tab's preferred order.
type SourceEntry struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}

var defaultOrder = map[string][]SourceEntry{
	// anime-only sources start switched off, so they aren't tried for ordinary shows
	"tv":    {{"tvmaze", true}, {"tmdb", true}, {"tvdb", true}, {"itunes", true}, {"imdb", true}, {"anilist", false}, {"kitsu", false}},
	"movie": {{"tmdb", true}, {"itunes", true}, {"imdb", true}, {"tvdb", true}, {"anilist", false}, {"kitsu", false}},
	"music": {{"itunes", true}, {"musicbrainz", true}, {"deezer", true}},
}

func copyOrder(m map[string][]SourceEntry) map[string][]SourceEntry {
	out := map[string][]SourceEntry{}
	for k, v := range m {
		out[k] = append([]SourceEntry(nil), v...)
	}
	return out
}

// fixOrder keeps a saved order valid: unknown sources are dropped, duplicates removed,
// and sources added in a newer version are appended (switched on).
func fixOrder(saved map[string][]SourceEntry) map[string][]SourceEntry {
	out := map[string][]SourceEntry{}
	for mode, def := range defaultOrder {
		known := map[string]bool{}
		for _, e := range def {
			known[e.ID] = true
		}
		seen := map[string]bool{}
		for _, e := range saved[mode] {
			if known[e.ID] && !seen[e.ID] {
				seen[e.ID] = true
				out[mode] = append(out[mode], e)
			}
		}
		for i, e := range def {
			if seen[e.ID] {
				continue
			}
			// a source added in a newer version goes after the one it follows by default
			at := 0
			for j := i - 1; j >= 0; j-- {
				if k := indexOf(out[mode], def[j].ID); k >= 0 {
					at = k + 1
					break
				}
			}
			list := append([]SourceEntry(nil), out[mode][:at]...)
			list = append(list, e)
			out[mode] = append(list, out[mode][at:]...)
			seen[e.ID] = true
		}
	}
	return out
}

func defaultSettings() Settings {
	return Settings{
		ITunesFirst: true,
		Language:    "en-US", ArticleLast: true, RenameSidecars: true,
		WriteTags: true, Recursive: true,
		TVTemplate: naming.DefaultTVTemplate, MovieTemplate: naming.DefaultMovieTemplate, MusicTemplate: naming.DefaultMusicTemplate,
		TVSource: "auto", MovieSource: "auto", MusicSource: "auto",
		RenameSeasonFolders: true, RenameMovieFolders: true, RenameAlbumFolders: true, AlbumFolder: defaultAlbumFolder, KeepCoverArt: true, RenameMovieSubs: true, SubsCheck: true, JunkList: defaultJunk,
		SourceOrder: copyOrder(defaultOrder),
	}
}

var (
	settingsMu sync.Mutex
	settings   = defaultSettings()
)

// appFolder is where the app keeps its settings: %APPDATA%\Scrape Expectations on
// Windows, ~/.config/ScrapeExpectations on Linux (everything, the cache included).
func appFolder() string {
	if runtime.GOOS == "windows" {
		return "Scrape Expectations"
	}
	return "ScrapeExpectations"
}

func dataDir() string {
	base, err := os.UserConfigDir() // %APPDATA% on Windows, ~/.config on Linux
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(base, appFolder())
	os.MkdirAll(d, 0o755)
	return d
}

func cacheDir() string {
	base, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(base, "Scrape Expectations", "cache")
	if runtime.GOOS != "windows" {
		d = filepath.Join(dataDir(), "cache") // Linux: keep it all in ~/.config/ScrapeExpectations
	}
	os.MkdirAll(d, 0o755)
	return d
}

func loadSettings() {
	s := defaultSettings()
	if b, err := os.ReadFile(filepath.Join(dataDir(), "settings.json")); err == nil {
		json.Unmarshal(b, &s)
		var raw map[string]json.RawMessage
		if json.Unmarshal(b, &raw) == nil {
			if _, ok := raw["sourceOrder"]; !ok {
				// saved by a version before preferred order existed: start using it
				s.TVSource, s.MovieSource, s.MusicSource = "auto", "auto", "auto"
			}
			if _, ok := raw["keepCoverArt"]; !ok {
				s.KeepCoverArt = true
			}
			if _, ok := raw["renameMovieSubs"]; !ok {
				s.RenameMovieSubs = true
			}
			if _, ok := raw["renameAlbumFolders"]; !ok {
				s.RenameAlbumFolders = true
			}
			if strings.TrimSpace(s.AlbumFolder) == "" {
				s.AlbumFolder = defaultAlbumFolder
			}
			if _, ok := raw["subsCheck"]; !ok {
				s.SubsCheck = true
			}
			if _, ok := raw["junkList"]; !ok {
				s.JunkList = defaultJunk
			}
			if _, ok := raw["itunesFirst"]; !ok { // iTunes became the first music source: moved there once for older settings
				list := s.SourceOrder["music"]
				if k := indexOf(list, "itunes"); k > 0 {
					e := list[k]
					e.On = true
					list = append(append([]SourceEntry{e}, list[:k]...), list[k+1:]...)
					s.SourceOrder["music"] = list
				}
			}
		}
	}
	fixSettings(&s)
	settingsMu.Lock()
	settings = s
	settingsMu.Unlock()
}

func fixSettings(s *Settings) {
	d := defaultSettings()
	if s.TVTemplate == "" {
		s.TVTemplate = d.TVTemplate
	}
	if s.MovieTemplate == "" {
		s.MovieTemplate = d.MovieTemplate
	}
	if s.MusicTemplate == "" {
		s.MusicTemplate = d.MusicTemplate
	}
	if s.Language == "" {
		s.Language = d.Language
	}
	if s.TVSource == "" {
		s.TVSource = d.TVSource
	}
	if s.MusicSource == "" {
		s.MusicSource = d.MusicSource
	}
	if s.MovieSource == "" {
		s.MovieSource = d.MovieSource
	}
	s.SourceOrder = fixOrder(s.SourceOrder)
	if s.Organise == nil {
		s.Organise = map[string]OrganiseOpt{}
	}
	for _, m := range []string{"tv", "movie", "music"} {
		o := s.Organise[m]
		if o.Action != "move" && o.Action != "copy" {
			o.Action = ""
		}
		o.Path = cleanPath(o.Path)
		s.Organise[m] = o
	}
}

func saveSettings(s Settings) error {
	fixSettings(&s)
	settingsMu.Lock()
	settings = s
	settingsMu.Unlock()
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(filepath.Join(dataDir(), "settings.json"), b, 0o600)
}

func currentSettings() Settings {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return settings
}

func tvSource(name string, s Settings) sources.TVSource {
	switch name {
	case "tmdb":
		return &sources.TMDb{Key: orBundled(s.TMDbKey, bundled.TMDb), Language: s.Language}
	case "tvdb":
		return &sources.TVDB{Key: orBundled(s.TVDBKey, bundled.TVDB), Pin: orBundled(s.TVDBPin, bundled.TVDBPin)}
	case "imdb":
		return sources.OMDb{Key: orBundled(s.OMDbKey, bundled.OMDb)}
	case "itunes":
		return sources.ITunes{}
	case "anilist":
		return sources.AniList{}
	case "kitsu":
		return sources.Kitsu{}
	default:
		return sources.TVMaze{}
	}
}

func movieSource(name string, s Settings) sources.MovieSource {
	switch name {
	case "itunes":
		return sources.ITunes{}
	case "tmdb":
		return &sources.TMDb{Key: orBundled(s.TMDbKey, bundled.TMDb), Language: s.Language}
	case "tvdb":
		return &sources.TVDB{Key: orBundled(s.TVDBKey, bundled.TVDB), Pin: orBundled(s.TVDBPin, bundled.TVDBPin)}
	case "imdb":
		return sources.OMDb{Key: orBundled(s.OMDbKey, bundled.OMDb)}
	case "anilist":
		return sources.AniList{}
	case "kitsu":
		return sources.Kitsu{}
	default:
		return sources.ITunes{}
	}
}

// bundledKeyFlags tells the UI which sources already have a bundled key, so it can say
// "a key is already built in" instead of asking for one.
func bundledKeyFlags() map[string]bool {
	return map[string]bool{
		"tmdb": bundled.TMDb != "", "tvdb": bundled.TVDB != "", "omdb": bundled.OMDb != "",
	}
}

func musicSource(name string, s Settings) sources.MusicSource {
	switch name {
	case "itunes":
		return sources.ITunes{}
	case "deezer":
		return sources.Deezer{}
	}
	return sources.MusicBrainz{Contact: s.MBContact}
}

// forWindow is the settings as the window sees them: the password is never sent back.
func (s Settings) forWindow() Settings {
	s.OSPassSet = s.OSPass != ""
	s.OSPass = ""
	return s
}

// mergeFromWindow takes settings saved from the window. An empty password box keeps the
// saved password; a new one is encrypted; clearing the user name forgets the password.
func mergeFromWindow(in Settings) (Settings, error) {
	cur := currentSettings()
	switch {
	case strings.TrimSpace(in.OSUser) == "":
		in.OSPass = ""
	case in.OSPass == "":
		in.OSPass = cur.OSPass
	default:
		p, err := protect(in.OSPass)
		if err != nil {
			return in, err
		}
		in.OSPass = p
	}
	in.OSPassSet = false
	return in, nil
}

func openSubs(s Settings) sources.OpenSubtitles {
	pass, _ := unprotect(s.OSPass)
	return sources.OpenSubtitles{Key: s.OSKey, User: s.OSUser, Pass: pass, AppVersion: version}
}

func indexOf(list []SourceEntry, id string) int {
	for i, e := range list {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// cleanPath tidies a folder path typed or pasted into Settings: spaces, and the quote marks
// Windows Explorer's "Copy as path" adds, are taken off the ends.
func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	for len(p) >= 2 && (p[0] == '"' && p[len(p)-1] == '"' || p[0] == '\'' && p[len(p)-1] == '\'') {
		p = strings.TrimSpace(p[1 : len(p)-1])
	}
	return strings.TrimSpace(strings.Trim(p, `"`))
}
