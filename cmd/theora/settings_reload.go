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
	ignored     ignoredKeyLog
	afterRead   func() // test hook: a save between reading and parsing
	catalogs    map[string]catalogResult
}

type catalogResult struct {
	windows map[string]int
	err     error
}

// liveWindows fetches each provider's model list once and every project shares it; a settings or account change clears it.
// ponytail: a replaced key on an already-available provider keeps the cached result until restart; the context table covers it.
func (r *settingsReader) liveWindows(ctx context.Context) func(string) (map[string]int, error) {
	fetch := liveRoleWindows(ctx, func(name string) (*codex.Client, error) { return r.client(ctx, name) })
	return func(provider string) (map[string]int, error) {
		r.cacheMu.Lock()
		got, ok := r.catalogs[provider]
		r.cacheMu.Unlock()
		if ok {
			return got.windows, got.err
		}
		windows, err := fetch(provider)
		if ctx.Err() != nil {
			return windows, err
		}
		r.cacheMu.Lock()
		if r.catalogs == nil {
			r.catalogs = map[string]catalogResult{}
		}
		r.catalogs[provider] = catalogResult{windows, err}
		r.cacheMu.Unlock()
		return windows, err
	}
}

// ignoredKeyLog warns about ignored settings keys once per file content; the host shares it across projects.
type ignoredKeyLog struct {
	mu     sync.Mutex
	logger *slog.Logger
	seen   map[string][sha256.Size]byte
}

// Unparsable bytes are noted with no keys so that restoring the earlier content warns again.
func (l *ignoredKeyLog) note(file string, data []byte, keys []string) {
	sum := sha256.Sum256(data)
	l.mu.Lock()
	defer l.mu.Unlock()
	if prior, ok := l.seen[file]; ok && prior == sum {
		return
	}
	if l.seen == nil {
		l.seen = make(map[string][sha256.Size]byte)
	}
	l.seen[file] = sum
	if len(keys) > 0 {
		l.logger.Warn("settings: unknown keys ignored", "file", file, "keys", keys)
	}
}

func newSettingsReader(logger *slog.Logger, client func(context.Context, string) (*codex.Client, error)) *settingsReader {
	return &settingsReader{path: settingsPath(), logger: logger, client: client, chatMinutes: 10, ignored: ignoredKeyLog{logger: logger}}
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
	r.cacheMu.Lock()
	r.catalogs = nil
	r.cacheMu.Unlock()
	cfg, err := config.ParseWith(r.path, []byte("{}"), shared)
	r.ignored.note(r.path, shared, cfg.Ignored.Home)
	if err != nil {
		return r.current, r.version, err
	}
	roles, err := runRoles(ctx, cfg.Roles, cfg.Models, available, r.liveWindows(ctx), r.logger)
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
