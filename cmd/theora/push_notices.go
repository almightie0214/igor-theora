package main

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/store"
)

// pushProjectNotices reads a complete set, rather than a turn-id watermark: completion can be out of order.
func pushProjectNotices(ctx context.Context, s *store.Store, source consoleProjectSource) ([]pushNotice, error) {
	rows, err := s.DesignNotices(ctx)
	if err != nil {
		return nil, err
	}
	notices := make([]pushNotice, 0, len(rows))
	for _, row := range rows {
		notices = append(notices, pushNotice{Key: row.Key, Project: source.ID, Baseline: row.Baseline})
	}
	cycles, err := pushCycleNotices(ctx, s, source)
	if err != nil {
		return nil, err
	}
	return append(notices, cycles...), nil
}

func pushSystemNotices(row consoleRow) []pushNotice {
	var notices []pushNotice
	for _, n := range []consoleRow{consoleRestartNotice(row), consoleStopNotice(row)} {
		if n != nil {
			notices = append(notices, pushNotice{Key: n["key"].(string)})
		}
	}
	return notices
}

// recordNotices commits the keys and reports whether a new key that is not a baseline asked for a push.
func (p *pushStore) recordNotices(notices []pushNotice) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.data()
	if err != nil {
		return false, err
	}
	changed, fresh := false, false
	for _, n := range notices {
		key := n.Project + "\x00" + n.Key
		if d.Keys[key] {
			continue
		}
		if n.Key == "" {
			return false, errors.New("empty notice key")
		}
		d.Keys[key] = true
		changed, fresh = true, fresh || !n.Baseline
	}
	if !changed {
		return false, nil
	}
	if err := p.saveData(d); err != nil {
		return false, err
	}
	return fresh, nil
}
