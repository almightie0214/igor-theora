package theora

import "embed"

// Contracts keeps the harness and role instructions available without a checkout.
//
//go:embed AGENTS.md roles
var Contracts embed.FS
