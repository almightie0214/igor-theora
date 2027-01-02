package provider

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/agentcli"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

func cliHome(dir, id, key string) string { return filepath.Join(dir, "cli-accounts", id, key) }
func cliAccounts(dir string, p codex.Provider, order orderDoc) ([]accountFile, int, error) {
	if strings.HasPrefix(p.ID, "acp:") {
		return []accountFile{{key: p.ID, number: 1, revision: p.CatalogKey()}}, 1, nil
	}
	entries, err := os.ReadDir(cliHome(dir, p.ID, ""))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var files []accountFile
	highest := 0
	for _, entry := range entries {
		key, marker := strings.CutSuffix(entry.Name(), ".used")
		n, ok := number(p.ID, key)
		if !ok || n > 1 && !p.MultiAccount() {
			continue
		}
		highest = max(highest, n)
		if marker {
			continue
		}
		f := accountFile{key: key, name: order.names[key], number: n, revision: p.CatalogKey(), path: cliHome(dir, p.ID, key)}
		if !entry.IsDir() {
			return nil, 0, lang.Errorf("프로그램 계정 폴더가 아님: %s", f.path)
		}
		generation, err := os.ReadFile(f.path + ".used")
		if errors.Is(err, os.ErrNotExist) || err == nil && len(generation) == 0 {
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		f.revision += "@" + string(generation)
		files = append(files, f)
	}
	return files, highest, nil
}
func (f accountFile) command(p codex.Provider) agentcli.Command {
	return agentcli.Command{Provider: p, Home: f.path, Revision: f.revision}
}
func (f accountFile) cliInfo(p codex.Provider) AccountInfo {
	info := AccountInfo{Provider: p.ID, Key: f.key, Name: f.name, Kind: "cli", Revision: f.revision}
	if _, err := exec.LookPath(p.Command); err != nil {
		info.AuthError = lang.Errorf("이 PC에 %s가 없습니다 · %w", p.Name, err)
	}
	return info
}

// Probe official commands only on user status requests, all at once. Custom agents authenticate externally.
func (registry Registry) AccountStatus(ctx context.Context, dir string) (rows []AccountInfo, warning, err error) {
	rows, warning, err = registry.Accounts(dir)
	var wg sync.WaitGroup
	for i, v := range rows {
		if v.Kind != "cli" || strings.HasPrefix(v.Provider, "acp:") || v.AuthError != nil {
			continue
		}
		p, _ := registry.Find(v.Provider)
		cmd := agentcli.Command{Provider: p, Home: cliHome(dir, p.ID, v.Key)}
		wg.Go(func() {
			if e := withCLIAccount(ctx, cmd, func() error {
				var err error
				rows[i].Email, err = cmd.Status(ctx)
				return err
			}); e != nil {
				rows[i].AuthError = lang.Errorf("%s 로그인 상태 확인 실패: %w", p.ID, e)
			}
		})
	}
	wg.Wait()
	return rows, warning, err
}

func cliRegistration(dir string, p codex.Provider) (string, orderDoc, error) {
	if !p.MultiAccount() {
		return p.ID, orderDoc{}, nil
	}
	order, err := readOrderForUpdate(dir)
	if err != nil {
		return "", order, err
	}
	_, highest, err := accountFiles(dir, p, order)
	if err != nil {
		return "", order, err
	}
	if highest == math.MaxInt {
		return "", order, lang.Errorf("계정 번호가 소진되었습니다")
	}
	key := accountKey(p.ID, highest+1)
	return key, order, appendAccount(dir, p, order, key)
}

func loginCLI(ctx context.Context, dir string, p codex.Provider, out io.Writer) (err error) {
	if strings.HasPrefix(p.ID, "acp:") {
		return lang.Errorf("다른 프로그램은 그 프로그램에서 로그인하세요")
	}
	if err = fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	release, err := fileio.LockFile(ctx, filepath.Join(dir, "accounts.lock"), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	key, order, err := cliRegistration(dir, p)
	if err != nil {
		return err
	}
	home := cliHome(dir, p.ID, key)
	_, statErr := os.Lstat(home)
	for _, path := range []string{filepath.Dir(filepath.Dir(home)), filepath.Dir(home), home} {
		if err = fileio.EnsurePrivateDirectory(path); err != nil {
			return err
		}
	}
	cmd := agentcli.Command{Provider: p, Home: home}
	if err = cmd.Login(ctx, out); err == nil {
		// Only publish a completed login. Its generation also scopes session/load.
		err = fileio.WriteFile(home+".used", []byte(rand.Text()), 0600)
	}
	if err == nil && p.MultiAccount() {
		err = writeOrder(dir, order)
	}
	if err != nil && errors.Is(statErr, os.ErrNotExist) {
		err = errors.Join(err, fileio.RemoveAll(home))
	}
	return err
}
func removeCLI(ctx context.Context, dir string, p codex.Provider, key string) error {
	if !p.MultiAccount() && p.ID != key || strings.HasPrefix(p.ID, "acp:") {
		return ErrNoAccount
	}
	home := cliHome(dir, p.ID, key)
	if _, err := os.Stat(home); errors.Is(err, os.ErrNotExist) {
		if _, err = os.Stat(home + ".used"); err != nil {
			return ErrNoAccount
		}
		return nil
	} else if err != nil {
		return err
	}
	if p.MultiAccount() {
		return removeMultiCLI(dir, p.Group(), key, home)
	}
	cmd := agentcli.Command{Provider: p, Home: home}
	if _, err := exec.LookPath(p.Command); errors.Is(err, exec.ErrNotFound) {
		// A program that the person removed cannot sign out; the account still goes.
	} else if err != nil {
		return err
	} else if err := cmd.Logout(ctx); err != nil {
		return err
	}
	if err := fileio.WriteFile(home+".used", nil, 0600); err != nil {
		return err
	}
	return fileio.RemoveAll(home)
}

func removeMultiCLI(dir, group, key, home string) error {
	order, err := readOrderForUpdate(dir)
	if err != nil {
		return err
	}
	if err := agentcli.CloseIdleCodex(home); err != nil {
		return err
	}
	unlock, ok, err := fileio.TryLockFile(home + ".used")
	if err != nil {
		return err
	}
	if !ok {
		return lang.Errorf("계정을 사용 중입니다. 실행이 끝나면 다시 제거하세요: %s", home)
	}
	return errors.Join(forgetAccount(dir, order, group, key, func() error { return fileio.RemoveAll(home) }), unlock())
}

// A shared lease prevents a concurrent logout from deleting a running CLI's
// working data. Multi-account CLI numbers are never reassigned.
func withCLIAccount(ctx context.Context, cmd agentcli.Command, fn func() error) error {
	if !cmd.Provider.MultiAccount() {
		return fn()
	}
	unlock, err := fileio.LockFile(ctx, cmd.Home+".used", false)
	if err != nil {
		return err
	}
	if info, e := os.Lstat(cmd.Home); e != nil || !info.IsDir() {
		return errors.Join(codex.ErrProviderUnavailable, e, unlock())
	}
	return errors.Join(fn(), unlock())
}

func (a *account) cliReady(ctx context.Context, p codex.Provider, t config.Target, f accountFile, role string) error {
	models, err := a.pool.states.LoadModels(ctx, p)
	if err != nil {
		return err
	}
	if err = checkModel(t, role, models[t.Model]); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	q, state, _ := a.pool.states.Load(t.Provider, f.key)
	a.quota = q
	if _, full := a.fullWindow(t.Model); full {
		return &codex.ErrQuotaReached{Body: f.key}
	}
	// Custom agents authenticate outside Theora, so allow a retry after external login.
	if f.path != "" {
		rejection, err := state.CurrentRejection(a.pool.states, p.ID, f.key, f.revision)
		if err != nil {
			return err
		}
		if rejection != nil {
			return &codex.ErrProviderRejected{Status: rejection.Status, Body: rejection.Reason}
		}
	}
	return nil
}

// RunCLI runs a complete agent turn. A failed turn may have committed tools;
// the callback updates the next candidate's input from the session record.
type RunCLI func(context.Context, agentcli.Command, *codex.Request) (codex.Response, error)

func (r *Role) attemptCLI(ctx context.Context, req *codex.Request, p codex.Provider, t config.Target, f accountFile, run RunCLI, restart bool) (codex.Response, error, bool) {
	a := r.accounts.get(t.Provider, f.key)
	if err := a.cliReady(ctx, p, t, f, r.name); err != nil {
		res := codex.Response{Provider: t.Provider, Model: t.Model}
		if accountBlocked(err) {
			res.Account = f.key
		}
		return res, err, a.pool.skipTarget(err)
	}
	req.Destination = codex.Destination{Provider: t.Provider, Model: t.Model, Account: f.key}
	if restart && req.Stream != nil {
		req.Stream(codex.StreamEvent{Restart: true})
	}
	cmd := f.command(p)
	var res codex.Response
	var advance bool
	// Keep the lease through quota publication: otherwise the last response
	// could recreate a state row just deleted by a concurrent logout.
	err := withCLIAccount(ctx, cmd, func() (e error) {
		res, e, advance = a.exchangeCLI(ctx, cmd, req, t, f, run)
		return e
	})
	return res, err, advance || errors.Is(err, codex.ErrProviderUnavailable)
}

func (a *account) exchangeCLI(ctx context.Context, cmd agentcli.Command, req *codex.Request, t config.Target, f accountFile, run RunCLI) (codex.Response, error, bool) {
	finish, err := codex.BeginAttempt(ctx, req.Destination)
	if err != nil {
		return codex.Response{}, err, false
	}
	res, err := run(ctx, cmd, req)
	res.Provider, res.Model, res.Account, res.Effort = t.Provider, t.Model, f.key, t.Effort
	res.ServiceTier = t.ServiceTier
	res.AuthRevision = f.revision
	if res.ExternalSession != "" {
		res.ExternalRevision = f.revision
	}
	receipt := &res
	if err != nil && res.Usage == (codex.Usage{}) {
		receipt = nil
	} else {
		res.Usage.HostCLI = cmd.Provider.Held()
	}
	if e := finish(receipt); e != nil {
		return res, errors.Join(err, e), false
	}
	if ctx.Err() != nil {
		return res, err, false
	}
	advance, query := a.outcome(t.Model, res, err)
	if query {
		if e := refreshQuota(ctx, cmd.Provider, f, nil, a.pool.states, nil); e != nil {
			a.pool.report(fmt.Errorf("%s %w", cmd.Provider.ID, e))
		}
	}
	return res, err, advance
}
