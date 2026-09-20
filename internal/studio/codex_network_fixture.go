//go:build theora_fixture

package studio

import (
	"errors"
	"net/http"
	"net/url"
	"os"
)

// This seam is absent from production binaries. Install before any operation,
// only on a temporary fixture Store. It does not activate or seed accounts.
type codexNetwork struct{ fixtureClient *http.Client }

func UseCodexFixtureTransport(s *Store, client *http.Client) { s.fixtureClient = client }

func (s *Store) codexClient(production *http.Client) *http.Client {
	if s.fixtureClient != nil {
		return s.fixtureClient
	}
	if address := os.Getenv("THEORA_CODEX_FIXTURE_URL"); address != "" {
		endpoint, err := url.Parse(address)
		if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" || endpoint.Port() == "" {
			return &http.Client{Transport: fixtureProxyTransport{}}
		}
		return &http.Client{Transport: fixtureProxyTransport{endpoint, &http.Transport{Proxy: nil}}}
	}
	return production
}

// A test-tagged process can use the same isolated wire fixture as an in-process Store.
type fixtureProxyTransport struct {
	endpoint *url.URL
	base     http.RoundTripper
}

func (p fixtureProxyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if p.endpoint == nil || request.URL.Scheme != "https" {
		return nil, errors.New("fixture blocked network destination")
	}
	forwarded := request.Clone(request.Context())
	forwarded.URL = p.endpoint
	forwarded.Host = p.endpoint.Host
	forwarded.Header.Set("X-Theora-Fixture-Target", request.URL.String())
	return p.base.RoundTrip(forwarded)
}
