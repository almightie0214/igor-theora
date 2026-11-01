package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type jevCall struct {
	home string
	now  func() time.Time
}

func (c *jevCall) admit(ctx context.Context, settings *config.Judge) error {
	home := c.home
	if home == "" {
		var err error
		home, err = config.HomeDir()
		if err != nil {
			return fmt.Errorf("%w: Jev home: %w", engine.ErrJudgeOff, err)
		}
	}
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	at := now().UTC()
	total, err := jevMonth(ctx, home, at)
	if err != nil {
		return fmt.Errorf("%w: read PC Jev spending: %w", engine.ErrJudgeOff, err)
	}
	if len(judgeNotices(at, total, settings.MonthlyUSDCap)) != 0 {
		sendChangeNotice(filepath.Join(home, "ui-changes.addr"), changeNotice{Jev: &jevWarning{Month: at.Format("2006-01"), Total: total, Cap: settings.MonthlyUSDCap}})
	}
	if settings.MonthlyUSDCap > 0 && total >= settings.MonthlyUSDCap {
		return fmt.Errorf("%w: PC Jev monthly cap reached", engine.ErrJudgeOff)
	}
	return nil
}

// Only currently registered project databases contribute to the PC's UTC month.
func jevMonth(ctx context.Context, home string, now time.Time) (float64, error) {
	registry, err := projectRegistryReadFile(filepath.Join(home, "projects.json"))
	if err != nil {
		return 0, err
	}
	var total float64
	seen := map[string]bool{}
	for _, entry := range registry.Projects {
		root, err := consoleProjectPath(entry.Path)
		if err != nil {
			return 0, err
		}
		path, err := consoleProjectDatabase(root)
		if err != nil {
			return 0, err
		}
		path, err = gitops.PhysicalPath(path)
		if err != nil {
			return 0, err
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		s, err := store.OpenReadOnly(path)
		if err != nil {
			return 0, err
		}
		usd, err := s.JudgeMonthUSD(ctx, now)
		if err = errors.Join(err, s.Close()); err != nil {
			return 0, err
		}
		total += usd
	}
	return total, nil
}
