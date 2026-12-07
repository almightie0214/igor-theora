package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type AccountInfo struct {
	Provider string `json:"provider"`
	Key      string `json:"key"`
	Email    string `json:"email"`
	Kind     string `json:"kind"`
}

var ErrNoAccount = errors.New("없는 계정")

func eachAccount(dir string, visit func(string, accountFile)) error {
	order, err := readOrder(dir)
	if err != nil {
		return err
	}
	for _, p := range codex.Providers {
		files, _, err := accountFiles(dir, p.ID, order)
		if err != nil {
			return err
		}
		for _, file := range files {
			visit(p.ID, file)
		}
	}
	return nil
}

func Accounts(dir string) ([]AccountInfo, error) {
	list := []AccountInfo{}
	err := eachAccount(dir, func(provider string, file accountFile) {
		info := AccountInfo{Provider: provider, Key: file.key}
		auth, err := file.auth(provider)
		if errors.Is(err, codex.ErrNotLoggedIn) {
			return
		}
		if err == nil {
			info.Email, info.Kind = auth.Email, "oauth"
			switch {
			case len(auth.ServiceAccount) > 0:
				var service struct {
					Email string `json:"client_email"`
				}
				_ = json.Unmarshal(auth.ServiceAccount, &service)
				info.Email, info.Kind = service.Email, "service_account"
			case auth.APIKey != "":
				info.Kind = "api_key"
			}
		}
		list = append(list, info)
	})
	return list, err
}

func (file accountFile) auth(provider string) (*codex.Auth, error) {
	auth, err := codex.LoadAuth(file.path)
	if err == nil && auth.Provider != provider {
		return nil, fmt.Errorf("%s: wrong provider in auth file", file.key)
	}
	return auth, err
}

func Logout(ctx context.Context, dir, key string) (id string, err error) {
	missing := fmt.Errorf("%w: %s", ErrNoAccount, key)
	var base string
	for _, p := range codex.Providers {
		if n, ok := number(p.ID, key); ok {
			id, base = p.ID, filepath.Join(dir, p.ID+"-auth"+suffix(n))
			break
		}
	}
	if base == "" {
		return "", missing
	}
	release, err := codex.LockFile(ctx, filepath.Join(dir, "accounts.lock"))
	if errors.Is(err, os.ErrNotExist) {
		return "", missing
	}
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	if info, err := os.Stat(base + ".json"); errors.Is(err, os.ErrNotExist) {
		return "", missing
	} else if err != nil {
		return "", err
	} else if !info.Mode().IsRegular() {
		return "", missing
	}
	unlock, err := codex.LockFile(ctx, base+".json.lock")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if err := removeAccount(dir, base, id, key); err != nil {
		return "", err
	}
	return id, nil
}

func removeAccount(dir, base, provider, key string) error {
	order, err := readOrder(dir)
	if err != nil {
		return err
	}
	marker, err := os.OpenFile(base+".used", os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	if err := marker.Close(); err != nil {
		return err
	}
	prior := order[provider]
	idx := slices.Index(prior, key)
	if idx < 0 {
		return os.Remove(base + ".json")
	}
	order[provider] = slices.Delete(slices.Clone(prior), idx, idx+1)
	if err := writeOrder(dir, order); err != nil {
		return err
	}
	if err := os.Remove(base + ".json"); err != nil {
		order[provider] = prior
		return errors.Join(err, writeOrder(dir, order))
	}
	return nil
}

func RefreshQuotas(ctx context.Context, dir string, client *http.Client, states StateStore) (map[string]string, error) {
	if states == nil {
		return nil, errors.New("provider account state store is required")
	}
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
	}
	failures := map[string]string{}
	err := eachAccount(dir, func(provider string, file accountFile) {
		if err := refreshQuota(ctx, provider, file, client, states); err != nil {
			failures[file.key] = err.Error()
		}
	})
	return failures, err
}

func refreshQuota(ctx context.Context, provider string, file accountFile, client *http.Client, states StateStore) error {
	auth, err := file.auth(provider)
	if err != nil {
		return errors.New("인증 파일을 읽을 수 없습니다")
	}
	q, err := codex.NewClient(auth, providerPresets[provider](auth), client).Quota(ctx)
	switch {
	case errors.Is(err, codex.ErrQuotaUnsupported):
		return nil
	case err != nil:
		if rejected, ok := errors.AsType[*codex.ErrProviderRejected](err); ok && rejected.Status > 0 {
			return fmt.Errorf("한도 조회 거부됨 · HTTP %d", rejected.Status)
		}
		// Transport errors and response bodies may contain credentials.
		return errors.New("한도·잔액을 조회할 수 없습니다")
	}
	saved, state, _ := states.Load(provider, file.key)
	codex.MergeQuota(&saved, q)
	if err := states.Save(provider, file.key, saved, state); err != nil {
		return errors.New("한도·잔액을 저장할 수 없습니다")
	}
	return nil
}
