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
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type AccountInfo struct {
	Name      string
	AuthError error
	Provider  string
	Kind      string
	Key       string
	Email     string
	Revision  string
}

var ErrNoAccount = lang.Errorf("없는 계정")

func (registry Registry) eachAccount(dir string, visit func(codex.Provider, accountFile)) (warning, err error) {
	order, warning, err := readOrder(dir)
	if err != nil {
		return nil, err
	}
	// Accounts come group by group, each group in the order calls try it.
	visited := map[string]bool{}
	for _, p := range registry {
		if visited[p.Group()] {
			continue
		}
		visited[p.Group()] = true
		all, err := registry.groupAccounts(dir, p, order)
		if err != nil {
			return nil, err
		}
		for _, a := range all {
			visit(a.provider, a.file)
		}
	}
	return warning, nil
}

// Accounts carries on past an account order it cannot read; warning says why.
func (registry Registry) Accounts(dir string) (list []AccountInfo, warning, err error) {
	list = []AccountInfo{}
	warning, err = registry.eachAccount(dir, func(provider codex.Provider, file accountFile) {
		if info, ok := file.info(provider); ok {
			list = append(list, info)
		}
	})
	return list, warning, err
}

func (file accountFile) info(provider codex.Provider) (AccountInfo, bool) {
	if provider.Transport() == "cli" {
		return file.cliInfo(provider), true
	}
	info := AccountInfo{Provider: provider.ID, Key: file.key, Name: file.name}
	auth, err := file.auth(provider)
	if errors.Is(err, codex.ErrNotLoggedIn) {
		return info, false
	}
	if err != nil {
		info.AuthError = err
	} else {
		info.Revision = auth.Revision()
		switch {
		case codex.IsSubscription(provider.ID):
			info.Kind, info.Email = "subscription", auth.Email
		case len(auth.ServiceAccount) > 0:
			info.Kind = "service_account"
			var service struct {
				Email string `json:"client_email"`
			}
			_ = json.Unmarshal(auth.ServiceAccount, &service)
			info.Email = service.Email
		case auth.APIKey == "":
			info.Kind = "no_key"
		default:
			info.Kind = "key"
		}
	}
	return info, true
}

func (file accountFile) auth(provider codex.Provider) (*codex.Auth, error) {
	auth, err := codex.LoadAuth(file.path, provider)
	if err != nil {
		return nil, lang.Errorf("인증 파일을 읽을 수 없습니다 (%s): %w", file.path, err)
	}
	return auth, nil
}

func (registry Registry) Logout(ctx context.Context, dir, key string, states StateStore) (id string, err error) {
	missing := fmt.Errorf("%w: %s", ErrNoAccount, key)
	var base string
	var selected codex.Provider
	for _, p := range registry {
		if n, ok := number(p.ID, key); ok {
			id, base, selected = p.ID, credentialBase(dir, p, n), p
			break
		}
	}
	if base == "" {
		return "", missing
	}
	// Match the lock order in catalog publication, including for an in-flight lookup.
	var catalog *Catalog
	if states != nil {
		catalog = states.Catalog(selected.CatalogKey())
		catalog.mu.Lock()
		defer catalog.mu.Unlock()
	}
	release, err := fileio.LockFile(ctx, filepath.Join(dir, "accounts.lock"), true)
	if errors.Is(err, os.ErrNotExist) {
		return "", missing
	}
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	if selected.Transport() == "cli" {
		err = removeCLI(ctx, dir, selected, key)
	} else {
		err = removeCredential(dir, base, id, key)
	}
	if err != nil {
		return "", err
	}
	if states != nil {
		remaining, _, err := accountFiles(dir, selected, orderDoc{})
		if err != nil {
			return "", err
		}
		catalog.at, catalog.accounts, catalog.problem = time.Time{}, nil, nil
		if err := states.DeleteAccount(selected, key, len(remaining) == 0); err != nil {
			return "", lang.Errorf("%s 인증 파일 제거 후 상태 정리 실패 (같은 계정으로 다시 로그아웃하세요): %w", key, err)
		}
	}
	return id, nil
}

func removeCredential(dir, base, id, key string) error {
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
	return forgetAccount(dir, order, codex.GroupOf(provider), key, func() error { return os.Remove(base + ".json") })
}

func forgetAccount(dir string, order orderDoc, group, key string, remove func() error) error {
	prior := order.keys[group]
	idx := slices.Index(prior, key)
	name, named := order.names[key]
	if idx < 0 && !named {
		return remove()
	}
	if idx >= 0 {
		order.keys[group] = slices.Delete(slices.Clone(prior), idx, idx+1)
	}
	delete(order.names, key)
	if err := writeOrder(dir, order); err != nil {
		return err
	}
	if err := remove(); err != nil {
		if idx >= 0 {
			order.keys[group] = prior
		}
		if named {
			order.names[key] = name
		}
		return errors.Join(err, writeOrder(dir, order))
	}
	return nil
}

// RefreshQuotas asks every account at once, so it takes as long as the slowest one. A CLI takes seconds to start and
// answer; early tells that the accounts asked directly are saved while CLIs may still be answering.
func (registry Registry) RefreshQuotas(ctx context.Context, dir string, client *http.Client, states StateStore, early func()) (map[string]error, error) {
	if states == nil {
		return nil, errors.New("provider account state store is required")
	}
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
	}
	var mu sync.Mutex
	failures := map[string]error{}
	consoles, consoleErr := readConsole(dir)
	var direct, cli sync.WaitGroup
	var asked, started bool
	_, err := registry.eachAccount(dir, func(provider codex.Provider, file accountFile) {
		refresh := func() error {
			if provider.ID == "anthropic" && consoleErr != nil {
				return consoleErr
			}
			return refreshQuota(ctx, provider, file, client, states, consoles)
		}
		group, ask := &direct, refresh
		if provider.Transport() == "cli" {
			group, started = &cli, true
			ask = func() error { return withCLIAccount(ctx, file.command(provider), refresh) }
		} else {
			asked = true
		}
		group.Go(func() {
			if err := ask(); err != nil {
				mu.Lock()
				defer mu.Unlock()
				failures[file.key] = err
			}
		})
	})
	direct.Wait()
	if asked && started {
		early()
	}
	cli.Wait()
	return failures, err
}

func readQuota(ctx context.Context, provider codex.Provider, file accountFile, client *http.Client, consoles []consoleRecord) (codex.Quota, error) {
	if provider.Transport() == "cli" {
		return file.command(provider).Quota(ctx)
	}
	auth, err := file.auth(provider)
	if err != nil {
		return codex.Quota{}, &shownError{err}
	}
	c := codex.NewClient(auth, options(provider), client)
	if provider.ID != "anthropic" || len(consoles) == 0 {
		return c.Quota(ctx)
	}
	// Anthropic serves no balance to an API key; the console login of the key's organization reads it.
	return anthropicQuota(ctx, c, client, consoles)
}

func refreshQuota(ctx context.Context, provider codex.Provider, file accountFile, client *http.Client, states StateStore, consoles []consoleRecord) error {
	q, err := readQuota(ctx, provider, file, client, consoles)
	switch {
	case errors.Is(err, codex.ErrQuotaUnsupported):
		return nil
	case errors.As(err, new(*shownError)):
		if q.OrganizationID == "" {
			return err
		}
	case err != nil:
		if rejected, ok := errors.AsType[*codex.ErrProviderRejected](err); ok && rejected.Status > 0 {
			return lang.Errorf("한도 조회 거부됨 · HTTP %d", rejected.Status)
		}
		// Transport errors and response bodies may contain credentials.
		return lang.Errorf("한도·잔액을 조회할 수 없습니다")
	}
	saved, _, _ := states.Load(provider.ID, file.key)
	if len(q.Windows) > 0 {
		// Replace the previous window snapshot so renamed or removed buckets do not linger.
		saved.Windows = nil
	}
	codex.MergeQuota(&saved, q)
	if saveErr := states.Save(provider.ID, file.key, saved, nil); saveErr != nil {
		return errors.Join(err, lang.Errorf("한도·잔액을 저장할 수 없습니다"))
	}
	return err
}
