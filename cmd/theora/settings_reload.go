package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
)

// The host calls reload serially; consumers each track the returned version (§15.5).
type settingsReader struct {
	path        string
	last        string
	providers   map[string]bool
	current     engine.Settings
	version     uint64
	shared      []byte
	logger      *slog.Logger
	client      func(context.Context, string) (*codex.Client, error)
	cacheMu     sync.Mutex
	chatMinutes int
	judge       *config.Judge
	retrieval   *config.Retrieval
	afterRead   func() // test hook: a save between reading and parsing
}

func newSettingsReader(logger *slog.Logger, client func(context.Context, string) (*codex.Client, error)) *settingsReader {
	return &settingsReader{path: settingsPath(), logger: logger, client: client, chatMinutes: 10}
}

func (r *settingsReader) chatKeepMinutes() int {
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	return r.chatMinutes
}

func (r *settingsReader) judgeSettings() *config.Judge {
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	return judgeSettings(r.judge)
}

func (r *settingsReader) retrievalSettings() *config.Retrieval {
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	return retrievalSettings(r.retrieval)
}

func (r *settingsReader) reload(ctx context.Context) (engine.Settings, uint64, error) {
	shared, err := fileio.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		shared, err = []byte("{}"), nil
	}
	if err != nil {
		return r.current, r.version, fmt.Errorf("read settings: %w", err)
	}
	if r.afterRead != nil {
		r.afterRead()
	}
	available := roleProviders(ctx, r.client)
	hash := fmt.Sprintf("%x", sha256.Sum256(shared))
	if hash == r.last && reflect.DeepEqual(available, r.providers) {
		return r.current, r.version, nil
	}
	r.last, r.providers = hash, available
	cfg, err := config.ParseWith(r.path, []byte("{}"), shared)
	if err != nil {
		return r.current, r.version, err
	}
	roles, err := runRoles(ctx, cfg.Roles, cfg.Models, available, liveRoleWindows(ctx, func(name string) (*codex.Client, error) { return r.client(ctx, name) }), r.logger)
	if err != nil {
		return r.current, r.version, err
	}
	r.current = engine.Settings{Roles: roles, Retro: cfg.Retro, Limits: engineLimits(cfg), RunIdleTimeout: time.Duration(cfg.Tools.RunIdleTimeout)}
	r.shared = shared
	r.cacheMu.Lock()
	r.chatMinutes = cfg.Cache.ChatMinutes
	r.judge = judgeSettings(cfg.Judge)
	r.retrieval = retrievalSettings(cfg.Retrieval)
	r.cacheMu.Unlock()
	r.version++
	return r.current, r.version, nil
}
