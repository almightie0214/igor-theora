package session

import (
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type usageTotal struct {
	codex.Usage
	used bool
}

func (total *usageTotal) observe(resp codex.Response, failed bool) {
	for _, tried := range resp.Tried {
		if tried.Usage != nil {
			total.add(*tried.Usage)
		}
	}
	// Some providers return only Tried when every attempt failed.
	if len(resp.Tried) == 0 || !failed || resp.Status != "" || resp.Usage != (codex.Usage{}) {
		total.add(resp.Usage)
	}
}

func (s *conversation) usageLine() string {
	elapsed := time.Since(s.started).Round(time.Second)
	window, limit := s.window, s.limit()
	s.archiveReadyMemo()
	input := s.priorUsage.Input + s.usage.Input
	tokens := input + s.priorUsage.Output + s.usage.Output
	cached := s.priorUsage.CachedInput + s.usage.CachedInput
	return fmt.Sprintf("usage: input=%d/%d compact=%d%% session=%d cached=%d%% elapsed=%s",
		s.input, window, percent(s.input, limit), tokens, percent(cached, input), elapsed)
}

func percent(value, total int) int {
	if total == 0 {
		return 0
	}
	return value * 100 / total
}

func withUsage(out codex.Item, line string) codex.Item {
	if line != "" {
		out.Output += "\n" + line
	}
	return out
}

func (total *usageTotal) add(u codex.Usage) {
	if !total.used {
		total.Usage = u
		total.used = true
		return
	}
	total.Input += u.Input
	total.Output += u.Output
	total.CachedInput += u.CachedInput
	total.CacheWrite += u.CacheWrite
	total.Known.CacheWrite = total.Known.CacheWrite && u.Known.CacheWrite
	total.CacheWrite5m += u.CacheWrite5m
	total.CacheWrite1h += u.CacheWrite1h
	total.Known.Input = total.Known.Input && u.Known.Input
	total.Known.Output = total.Known.Output && u.Known.Output
	total.Known.CachedInput = total.Known.CachedInput && u.Known.CachedInput
	total.Known.CacheWrite5m = total.Known.CacheWrite5m && u.Known.CacheWrite5m
	total.Known.CacheWrite1h = total.Known.CacheWrite1h && u.Known.CacheWrite1h
}
