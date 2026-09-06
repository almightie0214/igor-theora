//go:build !theora_fixture

package studio

import "net/http"

// Production has no configurable transport or endpoint. The separate fixture
// build substitutes HTTP responses only; all lifecycle commands still execute.
type codexNetwork struct{}

func (*Store) codexClient(production *http.Client) *http.Client { return production }
