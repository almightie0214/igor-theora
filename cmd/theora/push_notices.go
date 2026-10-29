package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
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

type pushJudgeSource struct {
	Path  string
	Store *store.Store
}

func pushJudgeNotice(ctx context.Context, judge *config.Judge, sources []pushJudgeSource, now time.Time) ([]pushNotice, error) {
	if judge == nil || !judge.IsJev() || judge.MonthlyUSDCap <= 0 {
		return nil, nil
	}
	var tokens int64
	seen := make(map[string]bool)
	for _, source := range sources {
		key := noticeProjectKey(source.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		totals, err := source.Store.JudgeTotals(ctx, now.UTC())
		if err != nil {
			return nil, err
		}
		tokens += totals.Month.TypeSafeInputTokens
	}
	cost := judge.Cost(tokens)
	if cost < .9*judge.MonthlyUSDCap {
		return nil, nil
	}
	language := lang.Current()
	return []pushNotice{{Key: "judge-90:" + now.UTC().Format("2006-01"), Title: lang.Text(language, "Jev 사용량 알림"), Body: fmt.Sprintf(lang.Text(language, "월 상한의 90%%에 도달했습니다 (%s / %s)"), judgeCostText(cost), judgeCostText(judge.MonthlyUSDCap)), URL: "/settings"}}, nil
}

// recordNotices commits the keys and their journal entries together; baseline keys do not create entries.
func (p *pushStore) recordNotices(notices []pushNotice, baseline bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.data()
	if err != nil {
		return err
	}
	changed := false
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
