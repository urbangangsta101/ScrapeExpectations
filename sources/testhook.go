package sources

import (
	"net/http"
	"net/url"
)

// SendAllTo points every source at one test server (for tests in other packages); the
// returned function puts things back.
func SendAllTo(base string) func() {
	u, err := url.Parse(base)
	if err != nil {
		return func() {}
	}
	old := httpClient.Transport
	httpClient.Transport = roundTrip(func(q *http.Request) (*http.Response, error) {
		q = q.Clone(q.Context())
		q.URL.Scheme, q.URL.Host = u.Scheme, u.Host
		return http.DefaultTransport.RoundTrip(q)
	})
	return func() { httpClient.Transport = old }
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }
