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

func consoleAccount(project, provider string) consoleRow {
	row := consoleRow{"provider": provider, "connected": false, "account_id": "", "expires_at": nil, "error": ""}
	data, err := os.ReadFile(filepath.Join(project, ".theora", "config", provider+"-auth.json"))
	if os.IsNotExist(err) {
		return row
	}
	if err != nil {
		row["error"] = "자격 파일을 읽을 수 없음"
		return row
	}
	row["connected"] = true
	var fields struct {
		Account string    `json:"account_id"`
		Expires time.Time `json:"expires_at"`
	}
	if json.Unmarshal(data, &fields) != nil {
		row["error"] = "자격 파일 형식 오류"
		return row
	}
	row["account_id"], row["expires_at"] = fields.Account, fields.Expires
	return row
}

func consoleQuotas(ctx context.Context, s *store.Store, project string) ([]consoleRow, error) {
	quotas, err := s.Quotas(ctx)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	for _, provider := range []string{"codex", "claude", "xai"} {
		account := consoleAccount(project, provider)
		q := store.Quota{Provider: provider, Windows: []store.QuotaWindow{}}
		for _, saved := range quotas {
			if saved.Provider == provider {
				q = saved
			}
		}
		rows = append(rows, consoleRow{"provider": provider, "connected": account["connected"], "account": account["account_id"], "plan": q.Plan, "credits": q.Credits, "windows": q.Windows, "observed_at": q.ObservedAt, "error": q.Error, "error_at": q.ErrorAt})
	}
	return rows, nil
}

func consoleSettings(ctx context.Context, project string, models func(context.Context, string, string) []string) (consoleRow, error) {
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
	accounts := []consoleRow{}
	choices := map[string][]string{}
	for _, provider := range []string{"codex", "claude", "xai"} {
		accounts = append(accounts, consoleAccount(project, provider))
		if provider != "claude" {
			choices[provider] = models(ctx, project, provider)
		}
	}
	for _, role := range []config.Role{cfg.Roles.Implementer, cfg.Roles.Reviewer, cfg.Roles.Maestro, cfg.Roles.Briefer} {
		list := choices[role.Provider]
		found := false
		for _, name := range list {
			if name == role.Model {
				found = true
			}
		}
		if !found {
			choices[role.Provider] = append(list, role.Model)
		}
	}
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
	return consoleRow{"roles": cfg.Roles, "revision": hex.EncodeToString(digest[:]), "accounts": accounts, "models": choices, "telegram": telegram}, nil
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
