package main

import (
	"context"
	"math"
	"strings"
	"time"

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
	prices := map[string]struct{ read, write float64 }{
		"claude/claude-fable-5-1":                   {0.025, 1.25},
		"claude/claude-opus-5-5":                    {0.05, 1.25},
		"claude/claude-sonnet-5-5":                  {0.05, 1.25},
		"claude/claude-haiku-5-5":                   {0.1, 1.25},
		"xai/grok-4.7":                              {0.25, 1},
		"hive/deepseek-ai/deepseek-v4.1-flash-1017": {0.03, 1},
		"hive/zai-org/glm-5.3-flash":                {0.2, 1},
		"codex/gpt-6.1-sol":                         {0.05, 1},
	}
	price, known := prices[row.ID]
	counts := row.Counts
	if !known || counts["ka_reads"] == 0 {
		return nil
	}
	cost := func(prefix string) float64 {
		input, cached, write := float64(counts[prefix+"input"]), float64(counts[prefix+"cached"]), float64(counts[prefix+"write"])
		return input - cached - write + write*price.write + cached*price.read
	}
	main := cost("")
	without := main + float64(counts["ka_kept_tokens"])*(price.write-price.read)
	if without == 0 {
		return nil
	}
	return math.Round((main+cost("ka_")-without)/without*1000) / 10
}
