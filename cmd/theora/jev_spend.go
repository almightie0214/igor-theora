package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

// The snapshot belongs to one logical call, including its batches and retry.
type jevCall struct {
	home        string
	now         func() time.Time
	homeErr     error
	spend       *store.JudgeSpend
	withTimeout func(context.Context, time.Duration) (context.Context, context.CancelFunc)
}

func (j judgeSnapshot) JudgeSpend() *store.JudgeSpend {
	if j.spending == nil || j.spending.spend == nil {
		return nil
	}
	copy := *j.spending.spend
	return &copy
}

func (j liveJudge) spendHome() (string, error) {
	if j.home != "" {
		return filepath.Abs(j.home)
	}
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Abs(home)
}

func (c *jevCall) admit(ctx context.Context, settings *config.Judge) error {
	if c.homeErr != nil {
		return fmt.Errorf("%w: Jev home: %w", engine.ErrJudgeOff, c.homeErr)
	}
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	at := now().UTC()
	month, err := c.observe(ctx, settings, at, nil)
	if err != nil {
		return fmt.Errorf("%w: read PC Jev spending: %w", engine.ErrJudgeOff, err)
	}
	if settings.MonthlyUSDCap > 0 && month.EstimatedUSD >= settings.MonthlyUSDCap {
		return fmt.Errorf("%w: PC Jev monthly cap reached", engine.ErrJudgeOff)
	}
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		return fmt.Errorf("%w: Jev call key: %w", engine.ErrJudgeOff, err)
	}
	c.spend = &store.JudgeSpend{Key: fmt.Sprintf("jev:%x", key), At: at}
	return nil
}

func (c *jevCall) record(ctx context.Context, settings *config.Judge, usage codex.JudgeUsage) error {
	c.spend.EstimatedUSD = settings.Cost(int64(usage.InputTokens))
	row := store.JevSpend{Key: c.spend.Key, Kind: "usage", Source: "jev", At: c.spend.At,
		InputTokens: int64(usage.InputTokens), EstimatedUSD: c.spend.EstimatedUSD, CapUSD: settings.MonthlyUSDCap}
	withTimeout := c.withTimeout
	if withTimeout == nil {
		withTimeout = context.WithTimeout
	}
	// Usage survives caller cancellation, but recording must not hold shutdown indefinitely.
	writing, cancel := withTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_, err := c.observe(writing, settings, c.spend.At, []store.JevSpend{row})
	if err != nil {
		return fmt.Errorf("record PC Jev spending: %w", err)
	}
	return nil
}

// Serialize import lookup and posting so competing prices cannot reprice a first import.
// The lock and every DB connection are released before the network request.
func (c *jevCall) observe(ctx context.Context, settings *config.Judge, at time.Time, rows []store.JevSpend) (month store.JevSpendMonth, err error) {
	path := filepath.Join(c.home, "data", "core.sqlite3")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return month, err
	}
	release, err := codex.LockFile(ctx, path+".jev.lock")
	if err != nil {
		return month, err
	}
	defer func() { err = errors.Join(err, release()) }()
	s, err := store.Open(path)
	if err != nil {
		return month, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	paths, err := jevAuditPaths(c.home, path)
	if err != nil {
		return month, err
	}
	for _, path := range paths {
		imported, err := jevAuditRows(ctx, s, path, settings, at)
		if err != nil {
			return month, err
		}
		rows = append(rows, imported...)
	}
	return s.RecordJevSpend(ctx, rows, at, settings.MonthlyUSDCap)
}

func jevAuditPaths(home, database string) ([]string, error) {
	registry, err := projectRegistryReadFile(filepath.Join(home, "projects.json"))
	if err != nil {
		return nil, err
	}
	paths := []string{database}
	for _, entry := range registry.Projects {
		root, err := consoleProjectPath(entry.Path)
		if err != nil {
			return nil, err
		}
		path, err := consoleProjectDatabase(root)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	unique := []string{}
	seen := map[string]bool{}
	for _, path := range paths {
		path, err := gitops.PhysicalPath(path)
		if err != nil {
			return nil, err
		}
		if !seen[path] {
			seen[path] = true
			unique = append(unique, path)
		}
	}
	return unique, nil
}

func jevAuditRows(ctx context.Context, s *store.Store, path string, settings *config.Judge, at time.Time) ([]store.JevSpend, error) {
	audit, err := store.ReadJudgeAudit(ctx, path)
	if err != nil {
		return nil, err
	}
	rows := []store.JevSpend{}
	for _, u := range audit {
		posted := u.At
		if u.Spend != nil {
			posted = u.Spend.At
		}
		if posted.UTC().Format("2006-01") != at.UTC().Format("2006-01") || strings.Contains(u.Model, ":") && !strings.HasPrefix(u.Model, "typesafe:") {
			continue
		}
		row := store.JevSpend{Kind: "import", Source: path, At: posted, InputTokens: u.InputTokens, CapUSD: settings.MonthlyUSDCap}
		if u.Spend != nil {
			row.Key, row.EstimatedUSD, row.Source = u.Spend.Key, u.Spend.EstimatedUSD, "jev"
		} else {
			row.Key = "jev-import:" + keyRevision(filepath.ToSlash(path)) + fmt.Sprintf(":%d", u.ID)
			row.EstimatedUSD = settings.Cost(u.InputTokens)
			old, err := s.FindJevSpend(ctx, row.Key)
			if err != nil {
				return nil, err
			}
			if old != nil {
				row.EstimatedUSD = old.EstimatedUSD
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}
