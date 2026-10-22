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

// Tick calls reload serially. The hash records even rejected file versions and
// covers both files that supply one version, so a change in the shared file
// alone is a change (§4).
type settingsReader struct {
	path      string
	last      string
	project   config.Project
	judge     *config.Judge
	logger    *slog.Logger
	client    func(context.Context, string) (*codex.Client, error)
	applyTTL  func(string)
	afterRead func() // test hook: a save between reading and parsing
}

func newSettingsReader(cfg config.Config, logger *slog.Logger, client func(context.Context, string) (*codex.Client, error)) *settingsReader {
	return &settingsReader{path: projectConfigPath(cfg.Project.Path), project: cfg.Project, judge: cfg.Judge, logger: logger, client: client}
}

// withCacheTTL publishes a new Claude cache time to the provider, so the next
// Claude request after the reload uses it (§11.6).
func (r *settingsReader) withCacheTTL(apply func(string)) *settingsReader {
	r.applyTTL = apply
	return r
}

func (r *settingsReader) reload(ctx context.Context) (*engine.Settings, error) {
	own, shared, err := config.Sources(r.path)
	if err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	if r.afterRead != nil {
		r.afterRead()
	}
	hash := fmt.Sprintf("%x/%x", sha256.Sum256(own), sha256.Sum256(shared))
	if hash == r.last {
		return nil, nil
	}
	r.last = hash
	cfg, err := config.ParseWith(r.path, own, shared)
	if err != nil {
		return nil, err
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
		return nil, err
	}
	if r.applyTTL != nil {
		r.applyTTL(cfg.Cache.ClaudeTTL)
	}
	return &engine.Settings{Roles: roles, Retro: cfg.Retro, Limits: engineLimits(cfg), RunAllow: cfg.Tools.RunAllow}, nil
}
