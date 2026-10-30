package main

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleCacheRoutes() []consoleRoute {
	return []consoleRoute{{path: "/api/settings/cache", method: http.MethodGet, fetchSite: true, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
		value, err := consoleCacheAPI(r.Context(), s, r.URL.RawQuery)
		return consoleRouteResult(value, err)
	}}}
}

func consoleCacheWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/settings/cache", true, false, consoleRouteBody{media: "application/json", limit: 64 * 1024}, func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
		return c.cacheMinutes(data, target)
	})}
}

func (c *consoleControl) cacheMinutes(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		ChatMinutes int     `json:"chat_minutes"`
		Revision    *string `json:"revision"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.ChatMinutes < 1 || input.ChatMinutes > 60 {
		return nil, 400, errors.New("chat_minutes must be an integer from 1 to 60")
	}
	previous := ""
	if input.Revision != nil {
		previous = *input.Revision
	}
	if err := config.SaveChatMinutes(settingsPath(), input.ChatMinutes, input.Revision); err != nil {
		if errors.Is(err, config.ErrConfigChanged) {
			return nil, 409, err
		}
		return nil, 500, err
	}
	c.wakeEngine(c.home, target.Wake)
	row := consoleRow{"chat_minutes": input.ChatMinutes}
	if input.Revision != nil {
		row["previous_revision"], row["revision"] = previous, *input.Revision
	}
	return row, 200, nil
}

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
