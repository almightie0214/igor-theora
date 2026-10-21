package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/policy"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleQuotas(ctx context.Context, s *store.Store, project string) ([]consoleRow, error) {
	quotas, err := s.Quotas(ctx)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	states := consoleAccountStates(project)
	dir := filepath.Join(project, ".theora", "config")
	for _, provider := range accountProviders {
		keys := readAccountOrder(dir, provider, nil)
		// Retain the last observation for disconnected accounts, after live keys.
		for _, saved := range quotas {
			if _, _, ok := accountNumberFromKey(provider, saved.Provider); ok && !containsAccount(keys, saved.Provider) {
				keys = append(keys, saved.Provider)
			}
		}
		if len(keys) == 0 {
			keys = []string{provider}
		}
		for i, key := range keys {
			account := consoleAccount(project, provider, key, i+1, states[key])
			q := store.Quota{Windows: []store.QuotaWindow{}}
			for _, saved := range quotas {
				if saved.Provider == key {
					q = saved
				}
			}
			rows = append(rows, consoleRow{"provider": provider, "key": key, "name": account["name"], "kind": account["kind"], "tracked": account["tracked"], "reason": account["reason"], "rank": i + 1, "state": account["state"], "until": account["until"], "connected": account["connected"], "account": account["account_id"], "plan": q.Plan, "credits": q.Credits, "credit_state": q.CreditState, "windows": q.Windows, "observed_at": q.ObservedAt, "error": q.Error, "error_at": q.ErrorAt})
		}
	}
	return rows, nil
}

func consoleSettings(project string) (consoleRow, error) {
	path := filepath.Join(project, ".theora", "config", "theora.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := config.Parse(path, data)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	accounts := consoleAccounts(project)
	roleLists := consoleRoleLists(cfg.Roles)
	choices := consoleSavedModels(cfg.Models)
	telegram := consoleRow{"configured": false, "chat_title": "", "pending": nil, "error": ""}
	// Only public fields are decoded: a bot token must never reach a response.
	if raw, err := os.ReadFile(filepath.Join(project, ".theora", "config", "telegram.json")); err == nil {
		var public struct {
			ChatTitle string `json:"chat_title"`
		}
		if json.Unmarshal(raw, &public) == nil {
			telegram["configured"], telegram["chat_title"] = true, public.ChatTitle
		} else {
			telegram["error"] = "알림 파일 형식 오류"
		}
	}
	if cfg.Assistant == nil {
		cfg.Assistant = config.DefaultAssistant()
	}
	avatar := ""
	info, err := os.Stat(filepath.Join(project, ".theora", "data", "assistant-avatar"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		avatar = strconv.FormatInt(info.ModTime().UnixNano(), 10)
	}
	assistant := struct {
		*config.Assistant
		Avatar string `json:"avatar"`
	}{cfg.Assistant, avatar}
	return consoleRow{"assistant": assistant, "retro": cfg.Retro, "retro_configured": cfg.Roles.Retro.Provider != "", "limits": consoleRow{"max_parallel_tasks": cfg.Limits.MaxParallelTasks}, "cache": consoleRow{"claude_ttl": cfg.Cache.ClaudeTTL}, "roles": roleLists, "roles_inherited": consoleRolesInherited(data), "revision": hex.EncodeToString(digest[:]), "accounts": accounts, "login_error": nil, "models": choices, "models_shown": cfg.Models.Shown, "telegram": telegram, "credits": consoleCredits(filepath.Dir(path), accounts), "judge": consoleRow{"key": readJudgeKey(project) != "", "enabled": judgeEnabled(project), "url": judgeConsoleHome}}, nil
}

// consoleCacheAPI lists the period's cache rows. A missing days parameter means
// the week; an empty, repeated, unknown or extra one is refused before the read.
// Each row keeps the counts the trigger stored, and Since is the earliest
// recorded run start, independent of the period.
func consoleCacheAPI(ctx context.Context, s *store.Store, raw string) (consoleRow, error) {
	period := 7
	if raw != "" {
		query, err := url.ParseQuery(raw)
		chosen, ok := map[string]int{"1": 1, "7": 7, "30": 30}[query.Get("days")]
		if err != nil || !ok || len(query) != 1 || len(query["days"]) != 1 {
			return nil, consoleInvalid("days must be 1, 7 or 30")
		}
		period = chosen
	}
	report, err := s.CacheStats(ctx, time.Now().AddDate(0, 0, -period))
	if err != nil {
		return nil, err
	}
	rows := make([]consoleRow, len(report.Rows))
	for i, row := range report.Rows {
		provider, ttl, _ := strings.Cut(row.ID, "/")
		rows[i] = consoleRow{"provider": provider, "ttl": ttl, "counts": row.Counts}
	}
	var since any
	if !report.Since.IsZero() {
		since = report.Since
	}
	return consoleRow{"days": period, "since": since, "rows": rows}, nil
}

func consoleBudget(root string) consoleRow {
	limits, err := policy.ReadBudget(root)
	if err != nil {
		return consoleRow{"error": err.Error()}
	}
	measured, err := policy.MeasureBudget(root)
	if err != nil {
		return consoleRow{"error": err.Error()}
	}
	next := map[string]int{}
	lines := map[string]int{"core_lines": measured.CoreLines, "core_package_lines": measured.CorePackageLines, "cmd_theora_lines": measured.CmdTheoraLines}
	for key, step := range engine.LineSteps() {
		next[key] = lines[key]/step*step + step
	}
	return consoleRow{"limits": limits, "measured": measured, "next_step": next, "root": root, "error": ""}
}

type consoleModelItem struct {
	ID             string `json:"id"`
	ProviderTokens int    `json:"provider_tokens"`
	ContextTokens  int    `json:"context_tokens"`
	Listed         bool   `json:"listed"`
	codex.ModelCapabilities
	CapabilityLookupFailed bool `json:"capability_lookup_failed,omitempty"`
}

type consoleModelList struct {
	IDs          []string
	Catalog      map[string]int
	Capabilities map[string]codex.ModelCapabilities
	LookupFailed bool
}

type consoleModelStatus struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Measure bool   `json:"measure"`
}

func (c *consoleControl) settingsModels(ctx context.Context) (consoleRow, error) {
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, err
	}
	c.modelMu.Lock()
	defer c.modelMu.Unlock()
	status := map[string]consoleModelStatus{}
	for _, provider := range accountProviders {
		before := c.savedToken(provider)
		_, err := c.queryModels(ctx, provider)
		if errors.Is(err, codex.ErrTokenExpired) && c.engineRefreshed(ctx, provider, before) {
			_, err = c.queryModels(ctx, provider)
		}
		state := consoleModelStatus{OK: err == nil, Measure: c.providerPreset(provider, nil).WindowOverflow != nil}
		if err != nil {
			state.Error = strings.Join(strings.Fields(err.Error()), " ")
		}
		status[provider] = state
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	value := consoleRow{}
	roles := consoleRoleLists(cfg.Roles)
	for _, key := range cfg.Models.Shown {
		provider, id, _ := strings.Cut(key, ":")
		roles["implementer"] = append(roles["implementer"], config.Role{Provider: provider, Model: id})
	}
	for provider, items := range consoleModelChoices(roles, cfg.Models, c.listed, c.catalogByProvider) {
		value[provider] = items
	}
	value["status"] = status
	return value, nil
}

// savedToken is the provider's saved access token, or "" when unreadable.
func (c *consoleControl) savedToken(provider string) string {
	auth, _, err := consoleModelAuth(c.project, provider)
	if err != nil || auth.IsAPIKey() {
		return ""
	}
	return auth.AccessToken
}

// engineRefreshed reports whether a token other than before, valid for another
// minute, is saved for a retry. Expiry alone is not enough: a 401 also ends a
// NoRefresh query. If none is saved and the engine runs, it sends the
// "계정 정보 새로고침" quota pass, which refreshes rejected and expired tokens,
// and waits up to 10s. The UI itself still never refreshes (§8.1).
func (c *consoleControl) engineRefreshed(ctx context.Context, provider, before string) bool {
	auth, path, err := consoleModelAuth(c.project, provider)
	if err == nil && auth.IsAPIKey() {
		return false
	}
	fresh := func() bool {
		auth, err := codex.LoadAuth(path)
		return err == nil && auth.AccessToken != before && time.Now().Add(time.Minute).Before(auth.ExpiresAt)
	}
	// A quota pass may already have refreshed it after the failed query read the file.
	if fresh() {
		return true
	}
	c.mu.Lock()
	state, err := consoleEngine(ctx, c.project)
	running := err == nil && (state["state"] == "running" || c.enginePID > 0 && processAlive(c.enginePID))
	c.mu.Unlock()
	if !running || writeRuntimeSignal(c.project, "quota") != nil {
		return false
	}
	connectProjectWake(c.project, c.wake)
	timeout := time.After(10 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timeout:
			return false
		case <-time.After(200 * time.Millisecond):
		}
		if fresh() {
			return true
		}
	}
}

// queryModels is called with modelMu held to serialize live list requests.
func (c *consoleControl) queryModels(ctx context.Context, provider string) (consoleModelList, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list := consoleModelList{}
	err := errors.New("model lookup unavailable")
	if c.models != nil {
		list, err = c.models(ctx, c.project, provider)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listed == nil {
		c.listed = map[string]consoleModelList{}
	}
	// Unlike windows, capabilities must describe the current connection only.
	c.listed[provider] = consoleModelList{LookupFailed: err != nil}
	if c.catalogByProvider == nil {
		c.catalogByProvider = map[string]map[string]int{}
	}
	// A successful empty catalog still counts as received. Failures keep the
	// last good windows and leave a never-received provider eligible for lookup.
	if err == nil {
		c.listed[provider] = list
		c.catalogByProvider[provider] = list.Catalog
	}
	return list, err
}

// consoleModelChoices keeps every provider's own windows: saved capabilities,
// then that provider's last good lookup, then the built-in table.
func consoleModelChoices(roles map[string][]config.Role, models config.Models, listed map[string]consoleModelList, catalog map[string]map[string]int) map[string][]consoleModelItem {
	choices := map[string][]consoleModelItem{}
	for _, provider := range accountProviders {
		list := listed[provider]
		windows := consoleSavedCatalog(models, provider)
		for model, window := range catalog[provider] {
			if windows[model] <= 0 {
				windows[model] = window
			}
		}
		names := append([]string{}, list.IDs...)
		for _, role := range consoleRoleEntries(roles) {
			if role.Provider == provider && !containsAccount(names, role.Model) {
				names = append(names, role.Model)
			}
		}
		sort.Strings(names)
		items := []consoleModelItem{}
		for _, name := range names {
			if len(items) > 0 && items[len(items)-1].ID == name {
				continue
			}
			window, _, _ := config.ResolveContextTokens("", config.Role{Provider: provider, Model: name}, windows)
			items = append(items, consoleModelItem{ID: name, ProviderTokens: list.Catalog[name], ContextTokens: window, Listed: containsAccount(list.IDs, name), ModelCapabilities: list.Capabilities[name], CapabilityLookupFailed: list.LookupFailed})
		}
		choices[provider] = items
	}
	return choices
}

// All model queries and token checks use the first readable account in priority order.
func consoleModelAuth(project, provider string) (*codex.Auth, string, error) {
	dir := filepath.Join(project, ".theora", "config")
	keys := readAccountOrder(dir, provider, nil)
	if len(keys) == 0 {
		keys = []string{provider}
	}
	lastErr := codex.ErrNotLoggedIn
	for _, key := range keys {
		_, n, _ := accountNumberFromKey(provider, key)
		path := filepath.Join(dir, accountFileName(provider, n, ".json"))
		auth, err := codex.LoadAuth(path)
		if err == nil && auth.Provider == provider {
			return auth, path, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	return nil, "", lastErr
}

func consoleModels(ctx context.Context, project, provider string) (consoleModelList, error) {
	auth, _, err := consoleModelAuth(project, provider)
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			err = fmt.Errorf("read authentication file: %v", pathErr.Err)
		}
		return consoleModelList{}, err
	}
	opts := providerOptions(provider, auth)
	return consoleModelNames(ctx, provider, auth, opts)
}

func consoleModelNames(ctx context.Context, provider string, auth *codex.Auth, opts codex.Options) (consoleModelList, error) {
	opts.NoRefresh = true
	client := codex.NewClient(auth, opts)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list := consoleModelList{IDs: []string{}, Catalog: map[string]int{}, Capabilities: map[string]codex.ModelCapabilities{}}
	var models map[string]codex.CatalogModel
	var err error
	if provider == "codex" {
		models, err = client.CatalogModels(ctx)
	} else {
		models, err = client.ListedModels(ctx)
	}
	for id, model := range models {
		if id == "" {
			continue
		}
		list.IDs = append(list.IDs, id)
		list.Capabilities[id] = model.ModelCapabilities
		if model.ContextTokens > 0 {
			list.Catalog[id] = model.ContextTokens
		}
	}
	sort.Strings(list.IDs)
	return list, err
}

func (c *consoleControl) roleWindows(ctx context.Context, name string, entries []config.Role) error {
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, role := range entries {
		windows := consoleSavedCatalog(cfg.Models, role.Provider)
		for model, window := range c.catalogByProvider[role.Provider] {
			if windows[model] <= 0 {
				windows[model] = window
			}
		}
		if _, _, err := config.ResolveContextTokens(name, role, windows); err != nil {
			return fmt.Errorf("roles.%s[%d]: %s의 창을 모른다. 사용 모델에서 창을 적어라", name, i, role.Model)
		}
	}
	return nil
}
