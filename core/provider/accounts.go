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
	Name      string `json:"name,omitempty"`
	AuthError string `json:"auth_error,omitempty"`
	Provider  string `json:"provider"`
	Kind      string `json:"kind"`
	Key       string `json:"key"`
	Email     string `json:"email"`
	Revision  string `json:"-"`
}

var ErrNoAccount = errors.New("없는 계정")

func eachAccount(dir string, visit func(string, accountFile)) (string, error) {
	order, warning, err := readOrder(dir)
	if err != nil {
		return "", err
	}
	for _, p := range codex.Providers {
		files, _, err := accountFiles(dir, p.ID, order)
		if err != nil {
			return "", err
		}
		for _, file := range files {
			visit(p.ID, file)
		}
	}
	return warning, nil
}

func Accounts(dir string) ([]AccountInfo, string, error) {
	list := []AccountInfo{}
	warning, err := eachAccount(dir, func(provider string, file accountFile) {
		if info, ok := file.info(provider); ok {
			list = append(list, info)
		}
	})
	return list, warning, err
}

func (file accountFile) info(provider string) (AccountInfo, bool) {
	info := AccountInfo{Provider: provider, Key: file.key, Name: file.name}
	auth, err := file.auth(provider)
	if errors.Is(err, codex.ErrNotLoggedIn) {
		return info, false
	}
	if err != nil {
		info.AuthError = err.Error()
	} else {
		info.Revision = auth.Revision()
		info.Email = auth.Email
		info.Kind = "subscription"
		if auth.IsAPIKey() {
			info.Kind = "key"
		}
		if len(auth.ServiceAccount) > 0 {
			info.Kind = "service_account"
			var service struct {
				Email string `json:"client_email"`
			}
			_ = json.Unmarshal(auth.ServiceAccount, &service)
			info.Email = service.Email
		}
	}
	return info, true
}

func (file accountFile) auth(provider string) (*codex.Auth, error) {
	auth, err := codex.LoadAuth(file.path)
	if err == nil && auth.Provider != provider {
		err = errors.New("인증 파일의 provider가 일치하지 않습니다")
	}
	if err != nil {
		return nil, fmt.Errorf("인증 파일을 읽을 수 없습니다 (%s): %w", file.path, err)
	}
	return auth, nil
}

func Logout(ctx context.Context, dir, key string, states StateStore) (id string, err error) {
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
	// Match the lock order in catalog publication, including for an in-flight lookup.
	var catalog *Catalog
	if states != nil {
		catalog = states.Catalog(id)
		catalog.mu.Lock()
		defer catalog.mu.Unlock()
	}
	release, err := codex.LockFile(ctx, filepath.Join(dir, "accounts.lock"))
	if errors.Is(err, os.ErrNotExist) {
		return "", missing
	}
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	if err := removeCredential(ctx, dir, base, id, key); err != nil {
		return "", err
	}
	if states != nil {
		remaining, _, err := accountFiles(dir, id, orderDoc{})
		if err != nil {
			return "", err
		}
		catalog.at, catalog.accounts, catalog.problem = time.Time{}, nil, nil
		if err := states.DeleteAccount(id, key, len(remaining) == 0); err != nil {
			return "", fmt.Errorf("%s 인증 파일 제거 후 상태 정리 실패 (같은 계정으로 다시 로그아웃하세요): %w", key, err)
		}
	}
	return id, nil
}

func removeCredential(ctx context.Context, dir, base, id, key string) (err error) {
	missing := fmt.Errorf("%w: %s", ErrNoAccount, key)
	info, err := os.Stat(base + ".json")
	switch {
	case errors.Is(err, os.ErrNotExist):
		// Numbers are never reused. Retrying a reserved key finishes pending DB cleanup.
		if _, err := os.Stat(base + ".used"); errors.Is(err, os.ErrNotExist) {
			return missing
		} else if err != nil {
			return err
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return missing
	default:
		unlock, e := codex.LockFile(ctx, base+".json.lock")
		if e != nil {
			return e
		}
		defer func() { err = errors.Join(err, unlock()) }()
		return removeAccount(dir, base, id, key)
	}

	return nil
}

func removeAccount(dir, base, provider, key string) error {
	order, err := readOrderForUpdate(dir)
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
	prior := order.keys[provider]
	idx := slices.Index(prior, key)
	name, named := order.names[key]
	if idx < 0 && !named {
		return os.Remove(base + ".json")
	}
	if idx >= 0 {
		order.keys[provider] = slices.Delete(slices.Clone(prior), idx, idx+1)
	}
	delete(order.names, key)
	if err := writeOrder(dir, order); err != nil {
		return err
	}
	if err := os.Remove(base + ".json"); err != nil {
		if idx >= 0 {
			order.keys[provider] = prior
		}
		if named {
			order.names[key] = name
		}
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
	_, err := eachAccount(dir, func(provider string, file accountFile) {
		if err := refreshQuota(ctx, provider, file, client, states); err != nil {
			failures[file.key] = err.Error()
		}
	})
	return failures, err
}

func refreshQuota(ctx context.Context, provider string, file accountFile, client *http.Client, states StateStore) error {
	auth, err := file.auth(provider)
	if err != nil {
		return err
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
	saved, _, _ := states.Load(provider, file.key)
	codex.MergeQuota(&saved, q)
	if err := states.Save(provider, file.key, saved, nil); err != nil {
		return errors.New("한도·잔액을 저장할 수 없습니다")
	}
	return nil
}
