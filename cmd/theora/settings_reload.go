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

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

// The host calls reload serially; consumers each track the returned version (§15.5).
type settingsReader struct {
	path           string
	last           string
	current        engine.Settings
	version        uint64
	cfg            config.Config
	shared         []byte
	logger         *slog.Logger
	client         func(context.Context, string) (*codex.Client, error)
	applyKeepAlive func(map[string]bool)
	cacheMu        sync.Mutex
	chatMinutes    int
	afterRead      func() // test hook: a save between reading and parsing
}

func newSettingsReader(logger *slog.Logger, client func(context.Context, string) (*codex.Client, error)) *settingsReader {
	return &settingsReader{path: settingsPath(), logger: logger, client: client, chatMinutes: 10}
}

func (r *settingsReader) withKeepAlive(apply func(map[string]bool)) *settingsReader {
	r.applyKeepAlive = apply
	return r
}

func (r *settingsReader) chatKeepMinutes() int {
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	return r.chatMinutes
}

func (r *settingsReader) reload(ctx context.Context) (engine.Settings, uint64, error) {
	shared, err := os.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		shared, err = []byte("{}"), nil
	}
	if err != nil {
		return r.current, r.version, fmt.Errorf("read settings: %w", err)
	}
	if r.afterRead != nil {
		r.afterRead()
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(shared))
	if hash == r.last {
		return r.current, r.version, nil
	}
	r.last = hash
	cfg, err := config.ParseWith(r.path, []byte("{}"), shared)
	if err != nil {
		return r.current, r.version, err
	}
	roles, err := runRoles(ctx, cfg.Roles, cfg.Models, liveRoleWindows(ctx, func(name string) (*codex.Client, error) { return r.client(ctx, name) }), r.logger)
	if err != nil {
		return r.current, r.version, err
	}
	for _, path := range cfg.Unknown {
		r.logger.Warn("config unknown key", "path", path)
	}
	if r.version != 0 && !reflect.DeepEqual(cfg.Judge, r.cfg.Judge) {
		r.logger.Warn("settings change needs restart", "key", "judge")
		cfg.Judge = r.cfg.Judge
	}
	if r.applyKeepAlive != nil {
		r.applyKeepAlive(cfg.Cache.KeepAlive)
	}
	r.current = engine.Settings{Roles: roles, Retro: cfg.Retro, Limits: engineLimits(cfg), RunAllow: cfg.Tools.RunAllow}
	r.cfg, r.shared = cfg, shared
	r.cacheMu.Lock()
	r.chatMinutes = cfg.Cache.ChatMinutes
	r.cacheMu.Unlock()
	r.version++
	return r.current, r.version, nil
}
