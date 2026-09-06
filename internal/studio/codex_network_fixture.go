//go:build theora_fixture

package studio

import "net/http"

// This seam is absent from production binaries. Install before any operation,
// only on a temporary fixture Store. It does not activate or seed accounts.
type codexNetwork struct{ fixtureClient *http.Client }

func UseCodexFixtureTransport(s *Store, client *http.Client) { s.fixtureClient = client }

func (s *Store) codexClient(production *http.Client) *http.Client {
	if s.fixtureClient != nil {
		return s.fixtureClient
	}
	return production
}
