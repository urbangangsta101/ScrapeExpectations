package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Episode orders: the same episodes numbered another way (DVD, absolute, a streaming
// service's order...). The default (aired) order is what GetShow returns.

// OrderInfo names one order a source offers for a show. ID "" is the default (aired) order.
type OrderInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OrderSource is a TV source that knows other episode orders.
type OrderSource interface {
	ListOrders(ctx context.Context, showID string) ([]OrderInfo, error)
	OrderEpisodes(ctx context.Context, showID, orderID string) ([]Episode, error)
}

func sortEpisodes(eps []Episode) {
	sort.SliceStable(eps, func(i, j int) bool {
		if eps[i].Season != eps[j].Season {
			return eps[i].Season < eps[j].Season
		}
		return eps[i].Number < eps[j].Number
	})
}

// ---------- TVMaze: alternate lists (no key needed) ----------

func (TVMaze) ListOrders(ctx context.Context, showID string) ([]OrderInfo, error) {
	var lists []struct {
		ID         int  `json:"id"`
		DVD        bool `json:"dvd_release"`
		Verbatim   bool `json:"verbatim_order"`
		Country    bool `json:"country_premiere"`
		Streaming  bool `json:"streaming_premiere"`
		Broadcast  bool `json:"broadcast_premiere"`
		LangPrem   bool `json:"language_premiere"`
		Language   *string
		Network    *struct{ Name string } `json:"network"`
		WebChannel *struct{ Name string } `json:"webChannel"`
	}
	if err := getJSON(ctx, request{url: "https://api.tvmaze.com/shows/" + url.PathEscape(showID) + "/alternatelists", lim: tvmazeLim}, &lists); err != nil {
		if err == errNotFound {
			return nil, nil
		}
		return nil, err
	}
	out := []OrderInfo{}
	for _, l := range lists {
		where := ""
		switch {
		case l.WebChannel != nil && l.WebChannel.Name != "":
			where = l.WebChannel.Name
		case l.Network != nil && l.Network.Name != "":
			where = l.Network.Name
		case l.Language != nil && *l.Language != "":
			where = *l.Language
		}
		name := "Alternate order"
		switch {
		case l.DVD:
			name = "DVD order"
		case l.Verbatim:
			name = "Verbatim order"
		case l.Streaming:
			name = "Streaming order"
		case l.Broadcast:
			name = "Broadcast premiere order"
		case l.Country:
			name = "Country premiere order"
		case l.LangPrem:
			name = "Language premiere order"
		}
		if where != "" {
			name += " (" + where + ")"
		}
		out = append(out, OrderInfo{ID: strconv.Itoa(l.ID), Name: name})
	}
	return out, nil
}

func (TVMaze) OrderEpisodes(ctx context.Context, showID, orderID string) ([]Episode, error) {
	var eps []struct {
		Season   int    `json:"season"`
		Number   *int   `json:"number"`
		Name     string `json:"name"`
		Runtime  *int   `json:"runtime"`
		Embedded struct {
			Episodes []struct {
				ID      int    `json:"id"`
				Name    string `json:"name"`
				AirDate string `json:"airdate"`
			} `json:"episodes"`
		} `json:"_embedded"`
	}
	if err := getJSON(ctx, request{url: "https://api.tvmaze.com/alternatelists/" + url.PathEscape(orderID) + "/alternateepisodes?embed=episodes", lim: tvmazeLim}, &eps); err != nil {
		return nil, err
	}
	out := []Episode{}
	for _, e := range eps {
		if e.Number == nil {
			continue
		}
		ep := Episode{Season: e.Season, Number: *e.Number, Title: e.Name, Runtime: deref(e.Runtime)}
		for i, x := range e.Embedded.Episodes {
			if i == 0 {
				ep.ID, ep.AirDate = strconv.Itoa(x.ID), x.AirDate
				if ep.Title == "" {
					ep.Title = x.Name
				}
			} else {
				ep.Also = append(ep.Also, strconv.Itoa(x.ID))
			}
		}
		out = append(out, ep)
	}
	sortEpisodes(out)
	FillAbsolute(out)
	return out, nil
}

// ---------- TheTVDB: season types ----------

var tvdbOrderNames = map[string]string{"official": "Aired order", "dvd": "DVD order", "absolute": "Absolute order", "alternate": "Alternate order", "regional": "Regional order", "altdvd": "Alternate DVD order"}

func (t *TVDB) ListOrders(ctx context.Context, showID string) ([]OrderInfo, error) {
	var res struct {
		Data struct {
			Seasons []struct {
				Type struct {
					Type          string  `json:"type"`
					Name          string  `json:"name"`
					AlternateName *string `json:"alternateName"`
				} `json:"type"`
			} `json:"seasons"`
		} `json:"data"`
	}
	if err := t.get(ctx, "/series/"+url.PathEscape(showID)+"/extended?short=true", &res); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []OrderInfo{}
	for _, s := range res.Data.Seasons {
		ty := s.Type.Type
		if ty == "" || ty == "official" || ty == "default" || seen[ty] {
			continue // the aired order is the default one
		}
		seen[ty] = true
		name := tvdbOrderNames[ty]
		if name == "" {
			name = s.Type.Name
		}
		if s.Type.AlternateName != nil && *s.Type.AlternateName != "" {
			name += " (" + *s.Type.AlternateName + ")" // e.g. "Alternate order (Netflix)"
		}
		out = append(out, OrderInfo{ID: ty, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (t *TVDB) OrderEpisodes(ctx context.Context, showID, orderID string) ([]Episode, error) {
	out := []Episode{}
	lang := "/eng"
	for page := 0; page < 100; page++ {
		var res struct {
			Data struct {
				Episodes []struct {
					ID       int    `json:"id"`
					Season   int    `json:"seasonNumber"`
					Number   int    `json:"number"`
					Absolute int    `json:"absoluteNumber"`
					Name     string `json:"name"`
					Aired    string `json:"aired"`
					Runtime  *int   `json:"runtime"`
				} `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next json.RawMessage `json:"next"`
			} `json:"links"`
		}
		err := t.get(ctx, fmt.Sprintf("/series/%s/episodes/%s%s?page=%d", url.PathEscape(showID), url.PathEscape(orderID), lang, page), &res)
		if err == errNotFound && page == 0 && lang != "" {
			lang, page = "", -1 // no English titles: use the original language
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range res.Data.Episodes {
			out = append(out, Episode{ID: strconv.Itoa(e.ID), Season: e.Season, Number: e.Number, Absolute: e.Absolute, Title: e.Name, AirDate: e.Aired, Runtime: deref(e.Runtime)})
		}
		next := strings.TrimSpace(string(res.Links.Next))
		if len(res.Data.Episodes) == 0 || next == "" || next == "null" || next == `""` {
			break
		}
	}
	if orderID == "absolute" { // one long run: number it as season 1
		for i := range out {
			if out[i].Season > 0 {
				out[i].Season = 1
			}
		}
	}
	sortEpisodes(out)
	FillAbsolute(out)
	return out, nil
}

// ---------- TheMovieDB: episode groups ----------

var tmdbGroupTypes = map[int]string{1: "Original air date order", 2: "Absolute order", 3: "DVD order", 4: "Digital order", 5: "Story arc order", 6: "Production order", 7: "TV order"}

func (t *TMDb) ListOrders(ctx context.Context, showID string) ([]OrderInfo, error) {
	r, err := t.req("/tv/"+url.PathEscape(showID)+"/episode_groups", nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Results []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Type  int    `json:"type"`
			Count int    `json:"episode_count"`
		} `json:"results"`
	}
	if err := getJSON(ctx, r, &res); err != nil {
		return nil, err
	}
	out := []OrderInfo{}
	for _, g := range res.Results {
		name := tmdbGroupTypes[g.Type]
		if name == "" {
			name = "Alternate order"
		}
		if g.Name != "" && !strings.EqualFold(g.Name, name) {
			name += ": " + g.Name
		}
		out = append(out, OrderInfo{ID: g.ID, Name: fmt.Sprintf("%s (%d episodes)", name, g.Count)})
	}
	return out, nil
}

func (t *TMDb) OrderEpisodes(ctx context.Context, showID, orderID string) ([]Episode, error) {
	r, err := t.req("/tv/episode_group/"+url.PathEscape(orderID), nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Groups []struct {
			Name     string `json:"name"`
			Order    int    `json:"order"`
			Episodes []struct {
				ID      int    `json:"id"`
				Name    string `json:"name"`
				Order   int    `json:"order"`
				AirDate string `json:"air_date"`
				Runtime *int   `json:"runtime"`
			} `json:"episodes"`
		} `json:"groups"`
	}
	if err := getJSON(ctx, r, &res); err != nil {
		return nil, err
	}
	// each group is a season: "Season 2", "Volume 2", "Specials"... When names don't say,
	// groups are numbered by their order, from 1
	shift := 0
	for _, g := range res.Groups {
		if g.Order == 0 && !strings.EqualFold(strings.TrimSpace(g.Name), "specials") && GroupNumber(g.Name) < 0 {
			shift = 1
		}
	}
	out := []Episode{}
	for _, g := range res.Groups {
		season := g.Order + shift
		if n := GroupNumber(g.Name); n >= 0 {
			season = n
		} else if strings.EqualFold(strings.TrimSpace(g.Name), "specials") {
			season = 0
		}
		for _, e := range g.Episodes {
			out = append(out, Episode{ID: strconv.Itoa(e.ID), Season: season, Number: e.Order + 1, Title: e.Name, AirDate: e.AirDate, Runtime: deref(e.Runtime)})
		}
	}
	sortEpisodes(out)
	FillAbsolute(out)
	return out, nil
}

var reGroupNum = regexp.MustCompile(`(?i)^\s*(?:season|series|volume|vol\.?|part|staffel|saison|temporada|book|chapter)\s*(\d{1,3})\b`)

// GroupNumber reads "Season 3" style group names; -1 when the name has no number.
func GroupNumber(name string) int {
	if m := reGroupNum.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return -1
}
