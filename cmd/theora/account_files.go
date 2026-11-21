package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

type accountOrderDoc map[string][]string

type accountOrderCache struct {
	stamp time.Time
	order accountOrderDoc
}

func accountNumberFromFile(provider, file, suffix string) (string, int, bool) {
	if provider == "" || strings.ContainsAny(provider, `/\\`) || strings.Contains(provider, "-") {
		return "", 0, false
	}
	if filepath.Base(file) != file || strings.ContainsAny(file, `/\\`) {
		return "", 0, false
	}
	base := file
	prefix := provider + "-auth"
	if !strings.HasPrefix(base, prefix) || !strings.HasSuffix(base, suffix) {
		return "", 0, false
	}
	middle := strings.TrimSuffix(strings.TrimPrefix(base, prefix), suffix)
	if middle == "" {
		return provider, 1, true
	}
	return numberedAccount(provider, middle)
}

func numberedAccount(provider, middle string) (string, int, bool) {
	if !strings.HasPrefix(middle, "-") {
		return "", 0, false
	}
	digits := strings.TrimPrefix(middle, "-")
	if digits == "" || digits[0] == '0' {
		return "", 0, false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return "", 0, false
		}
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 2 {
		return "", 0, false
	}
	return provider + "-" + digits, n, true
}

func parseAccountOrder(data []byte) (accountOrderDoc, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return nil, fmt.Errorf("invalid accounts order document")
	}
	order := make(accountOrderDoc, len(raw))
	for provider, value := range raw {
		var keys []string
		if err := json.Unmarshal(value, &keys); err != nil || keys == nil {
			return nil, fmt.Errorf("invalid account order for %s", provider)
		}
		seen := make(map[string]bool, len(keys))
		for _, key := range keys {
			if _, _, ok := accountNumberFromKey(provider, key); !ok || seen[key] {
				return nil, fmt.Errorf("invalid account key in order for %s", provider)
			}
			seen[key] = true
		}
		order[provider] = keys
	}
	return order, nil
}

func accountNumberFromKey(provider, key string) (string, int, bool) {
	if key == provider {
		return provider, 1, true
	}
	if !strings.HasPrefix(key, provider+"-") || strings.ContainsAny(key, `/\\`) {
		return "", 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(key, provider+"-"))
	if err != nil || n < 2 || strconv.Itoa(n) != strings.TrimPrefix(key, provider+"-") {
		return "", 0, false
	}
	return key, n, true
}

func accountFiles(dir, provider string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type item struct {
		key string
		num int
	}
	items := make([]item, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		key, number, ok := accountNumberFromFile(provider, entry.Name(), ".json")
		if ok {
			items = append(items, item{key, number})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].num < items[j].num })
	keys := make([]string, len(items))
	for i := range items {
		keys[i] = items[i].key
	}
	return keys
}

func usedAccountNumbers(dir, provider string) []int {
	entries, _ := os.ReadDir(dir)
	used := make([]int, 0)
	for _, entry := range entries {
		if _, n, ok := accountNumberFromFile(provider, entry.Name(), ".used"); ok {
			used = append(used, n)
		}
	}
	sort.Ints(used)
	return used
}

func orderAccounts(keys []string, doc accountOrderDoc, provider string) []string {
	ordered := make([]string, 0, len(keys))
	present := make(map[string]bool, len(keys))
	for _, key := range keys {
		present[key] = true
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range doc[provider] {
		if present[key] && !seen[key] {
			ordered = append(ordered, key)
			seen[key] = true
		}
	}
	for _, key := range keys {
		if !seen[key] {
			ordered = append(ordered, key)
			seen[key] = true
		}
	}
	return ordered
}

func readAccountOrder(dir, provider string, logger *slog.Logger) []string {
	data, err := fileio.ReadFile(filepath.Join(dir, "accounts.json"))
	if os.IsNotExist(err) {
		return accountFiles(dir, provider)
	}
	if err != nil {
		warnAccountOrder(logger, err)
		return accountFiles(dir, provider)
	}
	doc, err := parseAccountOrder(data)
	if err != nil {
		warnAccountOrder(logger, err)
		return accountFiles(dir, provider)
	}
	return orderAccounts(accountFiles(dir, provider), doc, provider)
}

func readAccountOrderIfChanged(dir, provider string, cache *accountOrderCache, logger *slog.Logger) []string {
	if slices.Contains(config.CLIProviders, provider) {
		if gate.LookPath(cliBinary(provider)) != nil {
			return nil
		}
		if provider == "agy" && codex.CLISlotSupported {
			return agyAccountOrder(dir, logger)
		}
		return []string{provider}
	}
	path := filepath.Join(dir, "accounts.json")
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		cache.stamp = time.Time{}
		cache.order = nil
		return accountFiles(dir, provider)
	}
	if err != nil {
		warnAccountOrder(logger, err)
		return accountFiles(dir, provider)
	}
	if !info.ModTime().Equal(cache.stamp) {
		data, readErr := fileio.ReadFile(path)
		if readErr != nil {
			warnAccountOrder(logger, readErr)
			cache.order = nil
		} else {
			doc, parseErr := parseAccountOrder(data)
			if parseErr != nil {
				warnAccountOrder(logger, parseErr)
				cache.order = nil
			} else {
				cache.order = doc
			}
		}
		cache.stamp = info.ModTime()
	}
	return orderAccounts(accountFiles(dir, provider), cache.order, provider)
}

// Caller holds the selection mutex; CLI absence is recoverable without new credentials.
func (p *fileProvider) accountOrder(provider string) ([]string, blockedTargets) {
	keys := readAccountOrderIfChanged(p.dir, provider, &p.order, p.logger)
	if provider == "agy" && p.agy != nil && gate.LookPath("agy") == nil {
		keys = agyAccountOrder(p.dir, p.logger)
	}
	var blocked blockedTargets
	if provider == "agy" && p.agy != nil && len(keys) == 0 && gate.LookPath("agy") == nil {
		blocked.slot = errAccountGone.Error()
		return keys, blocked
	}
	if len(keys) == 0 && slices.Contains(config.CLIProviders, provider) {
		blocked.missing = provider
	}
	return keys, blocked
}

func agyAccountOrder(dir string, logger *slog.Logger) []string {
	keys := readAccountOrder(dir, "agy", logger)
	if len(keys) == 0 && len(usedAccountNumbers(dir, "agy")) == 0 {
		return []string{"agy"}
	}
	return keys
}

func (p *fileProvider) agyClient(key string, base *codex.CLIClient) *codex.CLIClient {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.agyClients == nil {
		p.agyClients = make(map[string]*codex.CLIClient)
	}
	if p.agyClients[key] == nil {
		p.agyClients[key] = &codex.CLIClient{Provider: "agy", IdleTimeout: base.IdleTimeout, StartAgent: p.startAgy(key, base.StartAgent)}
	}
	return p.agyClients[key]
}

type agyModelKey struct{}

var errAgyQuotaSkip = errors.New("agy 선택 대상의 사용량 창이 소진되었습니다")

func (p *fileProvider) startAgy(key string, start codex.StartAgent) codex.StartAgent {
	return agyStart(start, func(ctx context.Context) (func() error, error) {
		release, observed, err := p.agy.acquire(ctx, key)
		if err == nil {
			p.keepAgyObservation(observed)
			if skipped := p.agyLaunchQuota(ctx, key); skipped != nil {
				if err := release(); err != nil {
					return nil, err
				}
				return nil, skipped
			}
		}
		return release, err
	})
}

func (p *fileProvider) agyLaunchQuota(ctx context.Context, key string) error {
	model, _ := ctx.Value(agyModelKey{}).(string)
	p.mu.Lock()
	window, skip := p.quotaSkip("agy", key, model, p.now())
	p.mu.Unlock()
	if !skip {
		return nil
	}
	return errors.Join(errAgyQuotaSkip, &codex.ErrQuotaReached{Quota: codex.Quota{Windows: []codex.QuotaWindow{window}}})
}

func (p *fileProvider) keepAgyObservation(observed *agyObservation) {
	if observed != nil {
		p.keepQueried(observed.Key, observed.Quota, p.now())
		p.publishAgyRefreshError("")
	}
}

func cliBinary(provider string) string {
	if provider == "claudecode" {
		return "claude"
	}
	return provider
}

func (p *fileProvider) accountClient(ctx context.Context, provider string, file *providerFile) (func(context.Context, codex.Request) (codex.Response, error), error) {
	if client := p.cli[provider]; client != nil {
		if provider == "agy" && p.agy != nil {
			key, _, _ := accountNumberFromFile("agy", filepath.Base(file.path), ".json")
			client = p.agyClient(key, client)
			return func(ctx context.Context, req codex.Request) (codex.Response, error) {
				return client.Complete(context.WithValue(ctx, agyModelKey{}, req.Model), req)
			}, nil
		}
		return client.Complete, nil
	}
	client, err := p.loadClient(provider, file)
	if err != nil {
		return nil, err
	}
	p.updateUserAgent(ctx, provider, file)
	return client.Complete, nil
}

// Stop joins stderr draining before the diagnostic tail is read.
func startCLIAgent(ctx context.Context, dir string, argv, env []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	var tail cliStderr
	process, input, output, err := gate.StartPipe(ctx, dir, argv, env, &tail)
	if err != nil {
		return input, output, nil, err
	}
	return input, output, func() error {
		err := process.Stop()
		tail.mu.Lock()
		defer tail.mu.Unlock()
		return &codex.CLIStopError{Stderr: string(tail.data), Cause: err}
	}, nil
}

type cliStderr struct {
	mu   sync.Mutex
	data []byte
}

func (w *cliStderr) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(data)
	const limit = 64 << 10
	if n >= limit {
		w.data = append(w.data[:0], data[n-limit:]...)
	} else {
		keep := min(len(w.data), limit-n)
		w.data = append(w.data[:0], w.data[len(w.data)-keep:]...)
		w.data = append(w.data, data...)
	}
	return n, nil
}

func warnAccountOrder(logger *slog.Logger, err error) {
	if logger != nil {
		logger.Warn("invalid account order; using file order", "error", err)
	}
}
