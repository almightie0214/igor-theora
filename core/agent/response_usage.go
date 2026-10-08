package agent

import "github.com/almightie0214/igor-theora/core/codex"

func (l *loop) addUsage(usage codex.Usage) {
	l.result.Usage.Input += usage.Input
	l.result.Usage.CachedInput += usage.CachedInput
	l.result.Usage.Output += usage.Output
}

func (l *loop) countTried(resp codex.Response, err error) error {
	for _, tried := range resp.Tried {
		l.addUsage(tried.Usage)
	}
	if err != nil && len(resp.Tried) > 0 {
		return l.emit(Note, map[string]any{"provider_tried": resp.Tried})
	}
	return nil
}
