package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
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
	for _, provider := range []string{"codex", "claude", "xai"} {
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
			rows = append(rows, consoleRow{"provider": provider, "key": key, "name": account["name"], "rank": i + 1, "state": account["state"], "until": account["until"], "connected": account["connected"], "account": account["account_id"], "plan": q.Plan, "credits": q.Credits, "windows": q.Windows, "observed_at": q.ObservedAt, "error": q.Error, "error_at": q.ErrorAt})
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
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	accounts := consoleAccounts(project)
	roleLists := consoleRoleLists(cfg.Roles)
	choices := consoleModelChoices(roleLists, nil)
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
	return consoleRow{"roles": roleLists, "roles_inherited": consoleRolesInherited(data), "revision": hex.EncodeToString(digest[:]), "accounts": accounts, "login_error": nil, "models": choices, "telegram": telegram}, nil
}

func consoleSettingsModels(ctx context.Context, project string, models func(context.Context, string, string) []string) (map[string][]string, error) {
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, err
	}
	choices := map[string][]string{}
	for _, provider := range []string{"codex", "xai"} {
		choices[provider] = models(ctx, project, provider)
	}
	return consoleModelChoices(consoleRoleLists(cfg.Roles), choices), nil
}

func consoleModelChoices(roles map[string][]config.Role, choices map[string][]string) map[string][]string {
	if choices == nil {
		choices = map[string][]string{}
	}
	for _, role := range consoleRoleEntries(roles) {
		choices[role.Provider] = append(choices[role.Provider], role.Model)
	}
	for _, provider := range []string{"codex", "claude", "xai"} {
		list := []string{}
		for _, name := range choices[provider] {
			if !containsAccount(list, name) {
				list = append(list, name)
			}
		}
		sort.Strings(list)
		choices[provider] = list
	}
	return choices
}

func consoleModels(ctx context.Context, project, provider string) []string {
	names := []string{}
	auth, err := codex.LoadAuth(filepath.Join(project, ".theora", "config", provider+"-auth.json"))
	if err != nil {
		return names
	}
	opts := codex.CodexOptions(auth)
	if provider == "xai" {
		opts = codex.XAIOptions()
	}
	return consoleModelNames(ctx, provider, auth, opts)
}

func consoleModelNames(ctx context.Context, provider string, auth *codex.Auth, opts codex.Options) []string {
	names := []string{}
	opts.NoRefresh = true
	client := codex.NewClient(auth, opts)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if provider == "xai" {
		if ids, err := client.ModelIDs(ctx); err == nil {
			names = append(names, ids...)
		}
	} else {
		if catalog, err := client.Catalog(ctx); err == nil {
			for name := range catalog {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names
}
