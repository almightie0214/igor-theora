package agent

import (
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type skipTarget struct {
	provider, model, account string
}

type skipState struct {
	reason, window string
	resetsAt       time.Time
}

func (a skipState) equal(b skipState) bool {
	return a.reason == b.reason && a.window == b.window && a.resetsAt.Equal(b.resetsAt)
}

func (l *loop) addUsage(usage codex.Usage) {
	l.result.Usage.Input += usage.Input
	l.result.Usage.CachedInput += usage.CachedInput
	l.result.Usage.Output += usage.Output
}

func (l *loop) countTried(resp codex.Response, err error) error {
	for _, tried := range resp.Tried {
		l.addUsage(tried.Usage)
	}
	if noteErr := l.recordSkipped(resp.Skipped); noteErr != nil {
		return noteErr
	}
	if err != nil && len(resp.Tried) > 0 {
		return l.emit(Note, map[string]any{"provider_tried": resp.Tried})
	}
	return nil
}

type skippedPlan struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (l *loop) recordSkipped(skipped []codex.Skipped) error {
	if len(skipped) == 0 {
		return nil
	}
	if l.skipped == nil {
		l.skipped = make(map[skipTarget]skipState)
	}
	var fresh []codex.Skipped
	for _, entry := range skipped {
		key := skipTarget{provider: entry.Provider, model: entry.Model, account: entry.Account}
		next := skipState{reason: entry.Reason, window: entry.Window, resetsAt: entry.ResetsAt}
		if prev, seen := l.skipped[key]; seen && prev.equal(next) {
			continue
		}
		l.skipped[key] = next
		fresh = append(fresh, entry)
	}
	if len(fresh) == 0 {
		return nil
	}
	note := map[string]any{"provider_skipped": fresh}
	if l.frame.Model != "" {
		provider := l.frame.Provider
		if provider == "" {
			provider = "codex"
		}
		note["planned"] = skippedPlan{Provider: provider, Model: l.frame.Model}
	}
	return l.emit(Note, note)
}
