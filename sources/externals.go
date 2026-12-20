package sources

import (
	"context"
	"net/url"
	"strings"
	"sync"
)

// IMDb IDs of shows, for exact subtitle searches. TheMovieDB IDs are used as they are.
var (
	imdbMu    sync.Mutex
	imdbCache = map[string]string{}
)

// ShowIMDb finds a TVMaze or TheTVDB show's IMDb ID ("" when it has none).
func ShowIMDb(ctx context.Context, source, id string, tvdb *TVDB) (string, error) {
	k := source + ":" + id
	imdbMu.Lock()
	v, ok := imdbCache[k]
	imdbMu.Unlock()
	if ok {
		return v, nil
	}
	switch source {
	case "tvmaze":
		var res struct {
			Externals struct {
				IMDb *string `json:"imdb"`
			} `json:"externals"`
		}
		if err := getJSON(ctx, request{url: "https://api.tvmaze.com/shows/" + url.PathEscape(id), lim: tvmazeLim}, &res); err != nil {
			return "", err
		}
		if res.Externals.IMDb != nil {
			v = *res.Externals.IMDb
		}
	case "tvdb":
		if tvdb == nil {
			return "", nil
		}
		var res struct {
			Data struct {
				RemoteIDs []struct {
					ID         string `json:"id"`
					SourceName string `json:"sourceName"`
				} `json:"remoteIds"`
			} `json:"data"`
		}
		if err := tvdb.get(ctx, "/series/"+url.PathEscape(id)+"/extended?short=true", &res); err != nil {
			return "", err
		}
		for _, r := range res.Data.RemoteIDs {
			if strings.EqualFold(r.SourceName, "IMDB") && strings.HasPrefix(r.ID, "tt") {
				v = r.ID
			}
		}
	}
	imdbMu.Lock()
	imdbCache[k] = v
	imdbMu.Unlock()
	return v, nil
}
