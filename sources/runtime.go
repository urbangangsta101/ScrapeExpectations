package sources

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// RuntimeSource is a movie source that knows how long a film runs (its theatrical cut),
// used to tell cuts of a film apart.
type RuntimeSource interface {
	MovieRuntime(ctx context.Context, id string) (int, error) // minutes; 0 when unknown
}

func (t *TMDb) MovieRuntime(ctx context.Context, id string) (int, error) {
	r, err := t.req("/movie/"+url.PathEscape(id), nil)
	if err != nil {
		return 0, err
	}
	var res struct {
		Runtime int `json:"runtime"`
	}
	err = getJSON(ctx, r, &res)
	return res.Runtime, err
}

func (o OMDb) MovieRuntime(ctx context.Context, id string) (int, error) {
	var res struct {
		Runtime string `json:"Runtime"` // "117 min"
	}
	if err := o.get(ctx, url.Values{"i": {id}}, &res); err != nil {
		return 0, err
	}
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(res.Runtime), " min"))
	return n, nil
}

func (t ITunes) MovieRuntime(ctx context.Context, id string) (int, error) {
	items, err := t.lookup(ctx, id, "movie")
	if err != nil || len(items) == 0 {
		return 0, err
	}
	return int(items[0].TrackTimeMs / 60000), nil
}
