package main

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// Since is the earliest model-statistics run, not the period start, so an empty window still differs from no records.
func consoleCacheAPI(ctx context.Context, s *store.Store, raw string) (consoleRow, error) {
	if raw != "" {
		return nil, consoleInvalid("cache statistics do not accept query arguments")
	}
	report, err := s.CacheStats(ctx, time.Now().Add(-7*24*time.Hour))
	if err != nil {
		return nil, err
	}
	rows := make([]consoleRow, len(report.Rows))
	for i, row := range report.Rows {
		provider, model, _ := strings.Cut(row.ID, "/")
		rows[i] = consoleRow{"provider": provider, "model": model, "counts": row.Counts, "effect": consoleCacheEffect(row)}
	}
	var since any
	if !report.Since.IsZero() {
		since = report.Since
	}
	return consoleRow{"days": 7, "since": since, "rows": rows}, nil
}

func consoleCacheEffect(row store.CacheRow) any {
	provider, model, _ := strings.Cut(row.ID, "/")
	read, write, known := codex.CacheRates(provider, model)
	counts := row.Counts
	if provider != "claude" || !known || counts["ka_reads"] == 0 {
		return nil
	}
	cost := func(prefix string) float64 {
		input, cached, written := float64(counts[prefix+"input"]), float64(counts[prefix+"cached"]), float64(counts[prefix+"write"])
		return input - cached - written + written*write + cached*read
	}
	main := cost("")
	without := main + float64(counts["ka_kept_tokens"])*(write-read)
	if without == 0 {
		return nil
	}
	return math.Round((main+cost("ka_")-without)/without*1000) / 10
}
