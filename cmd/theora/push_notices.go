package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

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
		link := fmt.Sprintf("/design/%d?project=%s", row.ChatID, url.QueryEscape(source.ID))
		notices = append(notices, pushNotice{Key: row.Key, Project: source.ID, Title: designListPreview(row.Title), Body: designListPreview(row.Text), URL: link, Baseline: row.Baseline})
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
			notices = append(notices, pushNotice{Key: n["key"].(string), Title: n["title"].(string), Body: designListPreview(n["text"].(string)), URL: "/"})
		}
	}
	return notices
}

// recordNotices commits the keys and their journal entries together; baseline keys do not create entries.
func (p *pushStore) recordNotices(notices []pushNotice, baseline bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.data()
	if err != nil {
		return err
	}
	changed, err := linkJudgeNotices(&d)
	if err != nil {
		return err
	}
	for _, n := range notices {
		key := n.Project + "\x00" + n.Key
		if d.Keys[key] {
			continue
		}
		if n.Key == "" {
			return errors.New("empty notice key")
		}
		d.Keys[key] = true
		changed = true
		if !n.Baseline && (!baseline || strings.HasPrefix(n.Key, "approval:")) {
			if d.Seq == int64(^uint64(0)>>1) {
				return errors.New("push sequence exhausted")
			}
			d.Seq++
			n.Seq, n.Target = d.Seq, ""
			d.Journal = append(d.Journal, n)
		}
	}
	if changed {
		return p.saveData(d)
	}
	return nil
}
