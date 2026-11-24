package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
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
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleQuotaRoutes() []consoleRoute {
	return []consoleRoute{{path: "/api/quotas", method: http.MethodGet, api: func(r *http.Request, _ *store.Store, project string) (any, error, int) {
		value, err := consoleQuotas(r.Context(), project)
		return consoleRouteResult(value, err)
	}}}
}

type consoleQuotaWindow struct {
	store.QuotaWindow
	LabelText string `json:"label_text"`
}

func consoleQuotas(ctx context.Context, project string) ([]consoleRow, error) {
	quotas, err := homeQuotas(ctx)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	states := consoleAccountStates(project)
	dir := secretsDir()
	for _, provider := range append(append([]string{}, accountProviders...), "agy") {
		keys := readAccountOrder(dir, provider, nil)
		// Retain the last observation for disconnected accounts, after live keys.
		for _, saved := range quotas {
			if _, _, ok := accountNumberFromKey(provider, saved.Provider); provider != "agy" && ok && !containsAccount(keys, saved.Provider) {
				keys = append(keys, saved.Provider)
			}
		}
		if len(keys) == 0 && provider != "agy" {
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
			if provider == "agy" {
				q.Error = localizeAgyText(lang.Current(), q.Error)
			}
			windows := []consoleQuotaWindow{}
			for _, window := range q.Windows {
				windows = append(windows, consoleQuotaWindow{QuotaWindow: window, LabelText: quotaLabelText(window.Label)})
			}
			rows = append(rows, consoleRow{"provider": provider, "key": key, "name": account["name"], "kind": account["kind"], "tracked": account["tracked"], "active": account["active"], "reason": account["reason"], "rank": i + 1, "state": account["state"], "until": account["until"], "connected": account["connected"], "account": account["account_id"], "plan": q.Plan, "credits": q.Credits, "credit_state": q.CreditState, "windows": windows, "observed_at": q.ObservedAt, "error": q.Error, "error_at": q.ErrorAt})
		}
	}
	return rows, nil
}

func homeQuotas(ctx context.Context) (rows []store.Quota, err error) {
	home, err := config.HomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, "data", "core.sqlite3")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	s, err := store.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	return s.Quotas(ctx)
}

// Revision hashes the file writers rewrite, not the merged view, so a save compares those bytes (§11.1).
func consoleSettings(project string) (consoleRow, error) {
	language := lang.Current()
	path := projectConfigPath(project)
	own, shared, err := config.Sources(path)
	if err != nil {
		return nil, err
	}
	cfg, err := config.ParseWith(path, own, shared)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(shared)
	accounts := consoleAccounts(project)
	refreshError := consoleAgyRefreshError()
	roleLists := consoleRoleLists(cfg.Roles)
	choices := consoleSavedModels(cfg.Models)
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
	var designModel json.RawMessage
	if model, _, err := designInitialModel(project); err == nil {
		designModel = json.RawMessage(model)
	}
	judge, err := consoleJudge(cfg.Judge, cfg.Retrieval)
	if err != nil {
		return nil, err
	}
	return consoleRow{"language": language, "design_model": designModel, "assistant": assistant, "retro": cfg.Retro, "retro_configured": cfg.Roles.Retro.Provider != "", "limits": consoleRow{"max_parallel_tasks": cfg.Limits.MaxParallelTasks, "compaction_percent": cfg.Limits.CompactionPercent, "human_wait": cfg.Limits.HumanWait}, "tools": cfg.Tools, "cache": cfg.Cache, "roles": roleLists, "roles_inherited": map[string]string{}, "revision": hex.EncodeToString(digest[:]), "accounts": accounts, "agy_refresh_error": refreshError, "login_error": nil, "models": choices, "models_shown": cfg.Models.Shown, "credits": consoleCredits(secretsDir(), accounts), "judge": judge, "retrieval": consoleRetrieval(cfg.Retrieval)}, nil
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
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func (c *consoleControl) settingsModels(ctx context.Context) (consoleRow, error) {
	cfg, err := config.Load(projectConfigPath(c.home))
	if err != nil {
		return nil, err
	}
	c.modelMu.Lock()
	defer c.modelMu.Unlock()
	status := map[string]consoleModelStatus{}
	var statusMu sync.Mutex
	var wg sync.WaitGroup
	for _, provider := range accountProviders {
		wg.Add(1)
		go func(provider string) {
			defer wg.Done()
			item := c.lookupHTTPModels(ctx, provider)
			statusMu.Lock()
			status[provider] = item
			statusMu.Unlock()
		}(provider)
	}
	for _, provider := range config.CLIProviders {
		wg.Add(1)
		go func(provider string) {
			defer wg.Done()
			if item, ok := c.lookupCLIModels(ctx, provider); ok {
				statusMu.Lock()
				status[provider] = item
				statusMu.Unlock()
			}
		}(provider)
	}
	wg.Wait()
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

func (c *consoleControl) lookupHTTPModels(ctx context.Context, provider string) consoleModelStatus {
	before := c.savedToken(provider)
	err := c.queryModels(ctx, provider, c.httpModelLookup)
	if errors.Is(err, codex.ErrTokenExpired) && c.engineRefreshed(ctx, provider, before) {
		err = c.queryModels(ctx, provider, c.httpModelLookup)
	}
	return modelListStatus(err)
}

func (c *consoleControl) lookupCLIModels(ctx context.Context, provider string) (consoleModelStatus, bool) {
	if cliInPath(provider) != nil {
		c.mu.Lock()
		delete(c.listed, provider)
		delete(c.catalogByProvider, provider)
		c.mu.Unlock()
		return consoleModelStatus{}, false
	}
	err := c.queryModels(ctx, provider, c.cliModelLookup)
	if provider == "agy" && err != nil {
		err = localizeAgyError(lang.Current(), err)
	}
	return modelListStatus(err), true
}

func modelListStatus(err error) consoleModelStatus {
	if err != nil {
		return consoleModelStatus{Error: strings.Join(strings.Fields(err.Error()), " ")}
	}
	return consoleModelStatus{OK: true}
}

func (c *consoleControl) savedToken(provider string) string {
	auth, _, err := consoleModelAuth(c.home, provider)
	if err != nil || auth.IsAPIKey() {
		return ""
	}
	return auth.AccessToken
}

// Expiry alone is not enough: a 401 also ends a NoRefresh query. The UI never refreshes; it asks the engine and waits up to 10s (§8.1).
func (c *consoleControl) engineRefreshed(ctx context.Context, provider, before string) bool {
	auth, path, err := consoleModelAuth(c.home, provider)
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
	state, err := consoleEngine(ctx, c.home)
	running := err == nil && state["state"] == "running"
	root, rootErr := engineRoot()
	var signalErr error
	if running && rootErr == nil {
		signalErr = writeRuntimeSignal(root, "quota")
	}
	c.mu.Unlock()
	if !running || rootErr != nil || signalErr != nil {
		return false
	}
	c.wakeEngine(c.home, "")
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

// Caller holds modelMu so live list requests stay serialized.
func (c *consoleControl) queryModels(ctx context.Context, provider string, lookup func(context.Context, string) (consoleModelList, error)) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := lookup(ctx, provider)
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
	// A successful empty catalog still counts as received. A failure keeps the last good windows and leaves a never-received provider eligible for lookup.
	if err == nil {
		c.listed[provider] = list
		c.catalogByProvider[provider] = list.Catalog
	}
	return err
}

func consoleModelChoices(roles map[string][]config.Role, models config.Models, listed map[string]consoleModelList, catalog map[string]map[string]int) map[string][]consoleModelItem {
	choices := map[string][]consoleModelItem{}
	for _, provider := range config.Providers {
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

func consoleModelAuth(project, provider string) (*codex.Auth, string, error) {
	dir := secretsDir()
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

func cliInPath(provider string) error {
	return gate.LookPath(cliBinary(provider))
}

func (c *consoleControl) httpModelLookup(ctx context.Context, provider string) (consoleModelList, error) {
	if c.models == nil {
		return consoleModelList{}, errors.New("model lookup unavailable")
	}
	return c.models(ctx, c.home, provider)
}

func (c *consoleControl) cliModelLookup(ctx context.Context, provider string) (consoleModelList, error) {
	start := c.modelAgent
	if provider == "agy" && c.agy != nil {
		start = c.agy.start("", start)
	}
	caps, err := codex.CLIModels(ctx, provider, start)
	return consoleModelList{IDs: slices.Sorted(maps.Keys(caps)), Capabilities: caps}, err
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
	language := lang.Current()
	cfg, err := config.Load(projectConfigPath(c.home))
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
			return fmt.Errorf(lang.Text(language, "roles.%s[%d]: %s의 창을 모른다. 사용 모델에서 창을 적어라"), name, i, role.Model)
		}
	}
	return nil
}
