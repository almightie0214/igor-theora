package provider

import (
	"math/big"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// Payable tells whether calls of a provider are paid by the token, with a key of the person. A subscription and the
// agents of others are not.
func Payable(id string) bool { return !codex.IsCLI(id) && !codex.IsSubscription(id) }

// Countable tells whether a usage has the tokens it took, and those that a price needs to tell cached input apart.
// Chat Completions, Gemini and OpenAI do not request separate cache creation. A missing
// hit count is priceable only when a hit and a fresh input cost the same.
func Countable(id string, u codex.Usage, p config.Price) (counts, cache bool) {
	counts = u.Known.Input && u.Known.Output && u.Input >= 0 && u.Output >= 0
	if id == "google" || id == "typesafe" {
		return counts, true
	}
	read := u.Known.CachedInput
	if !read && p.Input != "" {
		input, _ := config.Micros(p.Input)
		hit, _ := config.Micros(p.Cached)
		read = input == hit
	}
	writes := u.Known.CacheWrite || implicitCacheWrites(id)
	return counts, read && writes && u.CachedInput >= 0 && u.CacheWrite >= 0 && u.CachedInput <= u.Input-u.CacheWrite
}

// CacheKept is how long a provider keeps what a model took in for the next request, or zero when that is not known.
func CacheKept(id, model string) time.Duration {
	if id == "claude" || id == "anthropic" {
		return claude.CacheKept
	}
	return codex.CacheKept(id, model)
}

// Reread is what it costs to read tokens that no cache holds any more, which a provider that bills cache writes writes again.
func Reread(id string, tokens int, p config.Price) *big.Rat {
	if implicitCacheWrites(id) {
		return p.Cost(tokens, 0, 0, 0)
	}
	return p.Cost(0, 0, tokens, 0)
}

// Compatible APIs use the same accounting as their native protocols. The
// Messages decoder already requires cache creation counts for known input.
func implicitCacheWrites(id string) bool {
	switch id {
	case "openai", "meta", "hive", "vertex", "gemini":
		return true
	}
	return strings.HasPrefix(id, "custom:")
}
