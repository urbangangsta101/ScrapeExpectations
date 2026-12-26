package sources

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OpenSubtitles uses the OpenSubtitles.com REST API (the replacement for the retired
// opensubtitles.org API). Searching needs only an API key and has no daily limit;
// downloads are limited per day, more with a (free) account signed in.
type OpenSubtitles struct {
	Key, User, Pass string
	AppVersion      string
}

var (
	OSBase  = "https://api.opensubtitles.com/api/v1"
	osLim   = &limiter{gap: 250 * time.Millisecond}
	osTokMu sync.Mutex
	osTok   = map[string]osSession{}
)

type osSession struct {
	token, base string
	at          time.Time
}

// SubQuery describes the video to find subtitles for.
type SubQuery struct {
	Hash    string // OpenSubtitles movie hash of the file
	Query   string // title (movie) or show name (TV)
	Year    int
	Season  int // TV: season and episode
	Episode int
	// The film's (or, for an episode, the show's) database IDs. With one of these the search
	// is exact; the title is only used when there are none.
	IMDbID string // "tt0083907" or "83907"
	TMDbID string
	// Languages limits the search (OpenSubtitles codes such as "en", "pt-BR"); empty means all
	Languages []string
}

// SubResult is one subtitle OpenSubtitles knows for the video.
type SubResult struct {
	FileID    int64   `json:"fileId"`
	Language  string  `json:"language"`
	Release   string  `json:"release"`
	FileName  string  `json:"fileName"`
	FPS       float64 `json:"fps"`
	Downloads int     `json:"downloads"`
	HashMatch bool    `json:"hashMatch"` // made for this exact file
	FPO       bool    `json:"fpo"`       // foreign parts only
	HI        bool    `json:"hi"`        // hearing impaired
	MT        bool    `json:"mt"`        // machine translated
	AI        bool    `json:"ai"`        // AI translated
	Trusted   bool    `json:"trusted"`
	CDs       int     `json:"cds"`
	Title     string  `json:"title"`
	Year      int     `json:"year,omitempty"`
	Show      string  `json:"show,omitempty"` // for episodes
	Season    int     `json:"season,omitempty"`
	Episode   int     `json:"episode,omitempty"`
	feature   string  // the film or episode's own title
}

func (o OpenSubtitles) ua() string {
	v := o.AppVersion
	if v == "" {
		v = "1.0"
	}
	return "ScrapeExpectations v" + v
}

func (o OpenSubtitles) headers(tok string) map[string]string {
	h := map[string]string{"Api-Key": strings.TrimSpace(o.Key), "User-Agent": o.ua()}
	if tok != "" {
		h["Authorization"] = "Bearer " + tok
	}
	return h
}

// session signs in when an account is set, returning a token and the API address to
// use (VIP accounts get their own); with no account it returns no token.
func (o OpenSubtitles) session(ctx context.Context) (string, string, error) {
	if strings.TrimSpace(o.User) == "" || o.Pass == "" {
		return "", OSBase, nil
	}
	osTokMu.Lock()
	defer osTokMu.Unlock()
	key := o.Key + "\x00" + o.User + "\x00" + o.Pass
	if s, ok := osTok[key]; ok && time.Since(s.at) < 20*time.Hour {
		return s.token, s.base, nil
	}
	var res struct {
		Token   string `json:"token"`
		BaseURL string `json:"base_url"`
	}
	err := getJSON(ctx, request{method: "POST", url: OSBase + "/login", lim: osLim, headers: o.headers(""),
		body: map[string]string{"username": strings.TrimSpace(o.User), "password": o.Pass}}, &res)
	if err != nil {
		return "", "", fmt.Errorf("OpenSubtitles sign-in failed: %v", err)
	}
	base := OSBase
	if b := strings.TrimSpace(res.BaseURL); b != "" {
		if !strings.HasPrefix(b, "http") {
			b = "https://" + b
		}
		base = strings.TrimRight(b, "/") + "/api/v1"
	}
	osTok[key] = osSession{res.Token, base, time.Now()}
	return res.Token, base, nil
}

type osSearchReply struct {
	TotalPages int `json:"total_pages"`
	Data       []struct {
		Attributes struct {
			Language          string  `json:"language"`
			DownloadCount     int     `json:"download_count"`
			HearingImpaired   bool    `json:"hearing_impaired"`
			FPS               float64 `json:"fps"`
			FromTrusted       bool    `json:"from_trusted"`
			ForeignPartsOnly  bool    `json:"foreign_parts_only"`
			AITranslated      bool    `json:"ai_translated"`
			MachineTranslated bool    `json:"machine_translated"`
			MoviehashMatch    bool    `json:"moviehash_match"`
			Release           string  `json:"release"`
			Feature           struct {
				Title       string `json:"title"`
				MovieName   string `json:"movie_name"`
				Year        int    `json:"year"`
				ParentTitle string `json:"parent_title"` // the show, for an episode
				Season      int    `json:"season_number"`
				Episode     int    `json:"episode_number"`
				FeatureType string `json:"feature_type"`
			} `json:"feature_details"`
			Files []struct {
				FileID   int64  `json:"file_id"`
				FileName string `json:"file_name"`
			} `json:"files"`
		} `json:"attributes"`
	} `json:"data"`
}

// Search lists subtitles for a video in every language: first by the file's hash, then
// (if OpenSubtitles doesn't know the hash) by title, season and episode.
func (o OpenSubtitles) Search(ctx context.Context, q SubQuery) ([]SubResult, error) {
	if strings.TrimSpace(o.Key) == "" {
		return nil, ErrNeedKey{"OpenSubtitles"}
	}
	base := url.Values{
		"ai_translated": {"include"}, "machine_translated": {"include"}, "foreign_parts_only": {"include"},
		"hearing_impaired": {"include"}, "order_by": {"download_count"}, "order_direction": {"desc"},
	}
	if len(q.Languages) > 0 {
		l := make([]string, 0, len(q.Languages))
		for _, x := range q.Languages {
			if x = strings.ToLower(strings.TrimSpace(x)); x != "" {
				l = append(l, x)
			}
		}
		sort.Strings(l) // OpenSubtitles asks for them sorted
		base.Set("languages", strings.Join(l, ","))
	}
	if q.Season > 0 || q.Episode > 0 {
		base.Set("type", "episode")
		base.Set("season_number", strconv.Itoa(q.Season))
		base.Set("episode_number", strconv.Itoa(q.Episode))
	}
	// Both searches run and are combined: the file's hash finds subtitles made for this exact
	// release; the ID search (or, without IDs, the title search) finds everything else for
	// the film or episode. Every result must then be for the right film or episode: OpenSubtitles'
	// title search is loose ("saving private ryan" also brings back Howling and Howling Rise).
	// Which ones fit the file is decided afterwards by frame rate, never by resolution.
	seen := map[int64]int{}
	out := []SubResult{}
	add := func(res []SubResult, trusted bool) {
		for _, r := range res {
			if !r.HashMatch && !trusted && !q.sameFeature(r) {
				continue
			}
			if !r.HashMatch && !q.sameEpisode(r) {
				continue
			}
			if i, ok := seen[r.FileID]; ok {
				out[i].HashMatch = out[i].HashMatch || r.HashMatch
				continue
			}
			seen[r.FileID] = len(out)
			out = append(out, r)
		}
	}
	if q.Hash != "" {
		v := cloneValues(base)
		v.Set("moviehash", strings.ToLower(q.Hash))
		res, err := o.searchPages(ctx, v, osMaxPages)
		if err != nil {
			return nil, err
		}
		add(res, false)
	}
	episode := base.Get("type") == "episode"
	if id := imdbNum(q.IMDbID); id != "" || strings.TrimSpace(q.TMDbID) != "" {
		v := cloneValues(base)
		switch {
		case id != "" && episode:
			v.Set("parent_imdb_id", id)
		case id != "":
			v.Set("imdb_id", id)
		case episode:
			v.Set("parent_tmdb_id", strings.TrimSpace(q.TMDbID))
		default:
			v.Set("tmdb_id", strings.TrimSpace(q.TMDbID))
		}
		res, err := o.searchPages(ctx, v, osMaxPages)
		if err != nil {
			return nil, err
		}
		add(res, true)
		return out, nil
	}
	if query := strings.ToLower(strings.TrimSpace(q.Query)); query != "" { // OpenSubtitles wants lower case
		v := cloneValues(base)
		v.Set("query", query)
		if q.Year > 0 && !episode {
			v.Set("year", strconv.Itoa(q.Year))
		}
		res, err := o.searchPages(ctx, v, osMaxPages)
		if err != nil {
			return nil, err
		}
		add(res, false)
	}
	return out, nil
}

// imdbNum turns "tt0083907" into "83907", the form OpenSubtitles takes.
func imdbNum(s string) string {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "tt")
	s = strings.TrimLeft(s, "0")
	for _, c := range s {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return s
}

// sameFeature checks a title-search result is for the film or show asked about: the same
// title (ignoring case, punctuation and a leading "The") and, for films, the same year
// give or take one.
func (q SubQuery) sameFeature(r SubResult) bool {
	want := normFeat(q.Query)
	if want == "" {
		return false
	}
	if q.Season > 0 || q.Episode > 0 {
		return normFeat(r.Show) == want || normFeat(stripYear(r.Show)) == want
	}
	got := normFeat(r.feature)
	if got == "" {
		got = normFeat(r.Title)
	}
	if got != want && normFeat(stripYear(r.feature)) != want {
		return false
	}
	if q.Year > 0 && r.Year > 0 && (r.Year < q.Year-1 || r.Year > q.Year+1) {
		return false
	}
	return true
}

// sameEpisode: for an episode search, results must be that season and episode when they say.
func (q SubQuery) sameEpisode(r SubResult) bool {
	if q.Season == 0 && q.Episode == 0 {
		return true
	}
	if r.Season > 0 && r.Season != q.Season {
		return false
	}
	if r.Episode > 0 && r.Episode != q.Episode {
		return false
	}
	return true
}

var reYearTail = regexp.MustCompile(`\s*\(\d{4}\)\s*$`)

func stripYear(s string) string { return reYearTail.ReplaceAllString(s, "") }

// osMaxPages: OpenSubtitles returns up to 60 a page, most downloaded first
const osMaxPages = 10

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, x := range v {
		out[k] = append([]string(nil), x...)
	}
	return out
}

func (o OpenSubtitles) searchPages(ctx context.Context, v url.Values, maxPages int) ([]SubResult, error) {
	out := []SubResult{}
	for page := 1; page <= maxPages; page++ {
		if page > 1 {
			v.Set("page", strconv.Itoa(page))
		}
		var res osSearchReply
		// Encode sorts the parameters, which OpenSubtitles asks for
		if err := getJSON(ctx, request{url: OSBase + "/subtitles?" + v.Encode(), lim: osLim, headers: o.headers("")}, &res); err != nil {
			return nil, err
		}
		for _, d := range res.Data {
			a := d.Attributes
			if len(a.Files) == 0 {
				continue
			}
			title := a.Feature.MovieName
			if title == "" {
				title = a.Feature.Title
			}
			out = append(out, SubResult{
				FileID: a.Files[0].FileID, FileName: a.Files[0].FileName, Language: a.Language, Release: a.Release,
				FPS: a.FPS, Downloads: a.DownloadCount, HashMatch: a.MoviehashMatch, FPO: a.ForeignPartsOnly,
				HI: a.HearingImpaired, MT: a.MachineTranslated, AI: a.AITranslated, Trusted: a.FromTrusted,
				CDs: len(a.Files), Title: title, Year: a.Feature.Year,
				Show: a.Feature.ParentTitle, Season: a.Feature.Season, Episode: a.Feature.Episode, feature: a.Feature.Title,
			})
		}
		if page >= res.TotalPages {
			break
		}
	}
	return out, nil
}

// Download fetches one subtitle file as SRT and reports how many downloads are left today.
func (o OpenSubtitles) Download(ctx context.Context, fileID int64) (data []byte, name string, remaining int, err error) {
	if strings.TrimSpace(o.Key) == "" {
		return nil, "", 0, ErrNeedKey{"OpenSubtitles"}
	}
	tok, base, err := o.session(ctx)
	if err != nil {
		return nil, "", 0, err
	}
	var res struct {
		Link      string `json:"link"`
		FileName  string `json:"file_name"`
		Remaining int    `json:"remaining"`
		ResetTime string `json:"reset_time"`
		Message   string `json:"message"`
	}
	err = getJSON(ctx, request{method: "POST", url: base + "/download", lim: osLim, headers: o.headers(tok),
		body: map[string]any{"file_id": fileID, "sub_format": "srt"}}, &res)
	if err != nil {
		return nil, "", 0, err
	}
	if res.Link == "" {
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = "no download link given"
		}
		if res.ResetTime != "" {
			msg += " (resets in " + res.ResetTime + ")"
		}
		return nil, "", res.Remaining, fmt.Errorf("OpenSubtitles: %s", msg)
	}
	data, err = fetch(ctx, request{url: res.Link, lim: osLim, headers: map[string]string{"Accept": "*/*", "User-Agent": o.ua()}})
	if err != nil {
		return nil, "", res.Remaining, err
	}
	return data, res.FileName, res.Remaining, nil
}

// normFeat compares titles loosely and ignores a leading "The".
func normFeat(s string) string { return strings.TrimPrefix(Normalize(s), "the ") }
