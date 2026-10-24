package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"reflect"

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
	project        config.Project
	judge          *config.Judge
	logger         *slog.Logger
	client         func(context.Context, string) (*codex.Client, error)
	applyKeepAlive func(map[string]bool)
	afterRead      func() // test hook: a save between reading and parsing
}

func newSettingsReader(cfg config.Config, logger *slog.Logger, client func(context.Context, string) (*codex.Client, error)) *settingsReader {
	return &settingsReader{path: projectConfigPath(cfg.Project.Path), project: cfg.Project, judge: cfg.Judge, logger: logger, client: client}
}

func (r *settingsReader) withKeepAlive(apply func(map[string]bool)) *settingsReader {
	r.applyKeepAlive = apply
	return r
}

func (r *settingsReader) reload(ctx context.Context) (engine.Settings, uint64, error) {
	own, shared, err := config.Sources(r.path)
	if err != nil {
		return r.current, r.version, fmt.Errorf("read settings: %w", err)
	}
	if r.afterRead != nil {
		r.afterRead()
	}
	hash := fmt.Sprintf("%x/%x", sha256.Sum256(own), sha256.Sum256(shared))
	if hash == r.last {
		return r.current, r.version, nil
	}
	r.last = hash
	cfg, err := config.ParseWith(r.path, own, shared)
	if err != nil {
		return r.current, r.version, err
	}
	for _, path := range cfg.Unknown {
		r.logger.Warn("config unknown key", "path", path)
	}
	if cfg.Project != r.project {
		r.logger.Warn("settings change needs restart", "key", "project")
	}
	if !reflect.DeepEqual(cfg.Judge, r.judge) {
		r.logger.Warn("settings change needs restart", "key", "judge")
	}
	roles, err := runRoles(ctx, cfg.Roles, cfg.Models, liveRoleWindows(ctx, func(name string) (*codex.Client, error) { return r.client(ctx, name) }), r.logger)
	if err != nil {
		return r.current, r.version, err
	}
	if r.applyKeepAlive != nil {
		r.applyKeepAlive(cfg.Cache.KeepAlive)
	}
	r.current = engine.Settings{Roles: roles, Retro: cfg.Retro, Limits: engineLimits(cfg), RunAllow: cfg.Tools.RunAllow}
	r.version++
	return r.current, r.version, nil
}
