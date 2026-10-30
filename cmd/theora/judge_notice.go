package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Observation shares admission's import and pricing boundary; the journal only consumes fixed events.
func (c *consoleControl) recordJudgeNotices(ctx context.Context, p *pushStore) error {
	cfg, observed := config.Load(projectConfigPath(c.home))
	if observed == nil {
		settings := judgeSettings(cfg.Judge)
		if settings.IsJev() {
			_, observed = (&jevCall{home: p.home}).observe(ctx, settings, c.now(), nil)
		}
	}
	// Already recorded events survive mode, cap and source changes, even an observation failure.
	notices, err := judgeNotices(ctx, p.home)
	if err != nil {
		return errors.Join(observed, err)
	}
	return errors.Join(observed, p.recordNotices(notices, false))
}

func judgeNotices(ctx context.Context, home string) ([]pushNotice, error) {
	path := filepath.Join(home, "data", "core.sqlite3")
	s, err := store.OpenReadOnly(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	warnings, err := s.JevWarnings(ctx)
	if err = errors.Join(err, s.Close()); err != nil {
		return nil, err
	}
	language := lang.Current()
	notices := make([]pushNotice, 0, len(warnings))
	for _, warning := range warnings {
		notices = append(notices, pushNotice{Key: warning.Key, Title: lang.Text(language, "Jev 사용량 알림"),
			Body: fmt.Sprintf(lang.Text(language, "PC 전체 UTC 월 추정 비용이 월 상한의 90%%에 도달했습니다 (%s / %s)"), judgeCostText(warning.EstimatedUSD), judgeCostText(warning.CapUSD)), URL: "/settings"})
	}
	return notices, nil
}

// An alias adds no journal row, so existing tags, sequence numbers and device positions stay valid.
func linkJudgeNotices(d *pushData) (bool, error) {
	aliases := map[string]bool{}
	for key, present := range d.Keys {
		if !present {
			continue
		}
		_, event, paired := strings.Cut(key, "\x00")
		if !paired {
			event = key
		}
		alias, err := judgeNoticeAlias(event)
		if err != nil || alias != "" && !paired {
			return false, errors.New("invalid push state")
		}
		if alias != "" {
			aliases[alias] = true
		}
	}
	for _, n := range d.Journal {
		alias, err := judgeNoticeAlias(n.Key)
		if err != nil {
			return false, err
		}
		if alias != "" {
			aliases[alias] = true
		}
	}
	changed := false
	for alias := range aliases {
		if !d.Keys[alias] {
			d.Keys[alias], changed = true, true
		}
	}
	return changed, nil
}

func judgeNoticeAlias(key string) (string, error) {
	month, found := strings.CutPrefix(key, "judge-90:")
	if !found {
		return "", nil
	}
	at, err := time.Parse("2006-01", month)
	if err != nil || at.Format("2006-01") != month {
		return "", errors.New("invalid push state")
	}
	return "\x00jev-warning:" + month, nil
}
