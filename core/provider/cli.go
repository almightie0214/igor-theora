package provider

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agentcli"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func cliHome(dir, id string) string { return filepath.Join(dir, "cli-accounts", id, id) }
func cliAccounts(dir string, p codex.Provider) ([]accountFile, int, error) {
	f := accountFile{key: p.ID, number: 1, revision: p.CatalogKey()}
	if !strings.HasPrefix(p.ID, "acp:") {
		f.path = cliHome(dir, p.ID)
		info, err := os.Lstat(f.path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, err
		}
		if !info.IsDir() {
			return nil, 0, fmt.Errorf("CLI 계정 폴더가 아님: %s", f.path)
		}
		generation, err := os.ReadFile(f.path + ".used")
		if errors.Is(err, os.ErrNotExist) || err == nil && len(generation) == 0 {
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, err
		}
		f.revision += "@" + string(generation)
	}
	return []accountFile{f}, 1, nil
}
func (f accountFile) command(p codex.Provider) agentcli.Command {
	return agentcli.Command{Provider: p, Home: f.path, Revision: f.revision}
}
func (f accountFile) cliInfo(p codex.Provider) AccountInfo {
	info := AccountInfo{Provider: p.ID, Key: f.key, Kind: "cli", Revision: f.revision}
	if _, err := exec.LookPath(p.Command); err != nil {
		info.AuthError = err.Error()
	}
	return info
}

// Probe official commands only on user status requests. Custom agents authenticate externally.
func (registry Registry) AccountStatus(ctx context.Context, dir string) ([]AccountInfo, string, error) {
	rows, warning, err := registry.Accounts(dir)
	for i, v := range rows {
		if v.Kind != "cli" || strings.HasPrefix(v.Provider, "acp:") || v.AuthError != "" {
			continue
		}
		p, _ := registry.Find(v.Provider)
		if e := (agentcli.Command{Provider: p, Home: cliHome(dir, p.ID)}).Status(ctx); e != nil {
			rows[i].AuthError = p.ID + " 로그인 상태 확인 실패: " + e.Error()
		}
	}
	return rows, warning, err
}

func loginCLI(ctx context.Context, dir string, p codex.Provider, out io.Writer) (err error) {
	if strings.HasPrefix(p.ID, "acp:") {
		return errors.New("사용자 지정 ACP는 해당 에이전트에서 로그인하세요")
	}
	if err = fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	release, err := fileio.LockFile(ctx, filepath.Join(dir, "accounts.lock"), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	home := cliHome(dir, p.ID)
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
	if err != nil && errors.Is(statErr, os.ErrNotExist) {
		err = errors.Join(err, fileio.RemoveAll(home))
	}
	return err
}
func removeCLI(ctx context.Context, dir string, p codex.Provider, key string) error {
	if p.ID != key || strings.HasPrefix(p.ID, "acp:") {
		return ErrNoAccount
	}
	home := cliHome(dir, key)
	if _, err := os.Stat(home); errors.Is(err, os.ErrNotExist) {
		if _, err = os.Stat(home + ".used"); err != nil {
			return ErrNoAccount
		}
		return nil
	} else if err != nil {
		return err
	}
	cmd := agentcli.Command{Provider: p, Home: home}
	if err := cmd.Logout(ctx); err != nil {
		return err
	}
	if err := fileio.WriteFile(home+".used", nil, 0600); err != nil {
		return err
	}
	return fileio.RemoveAll(home)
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
	if a.windowFull(t.Model) {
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
		return codex.Response{Provider: t.Provider, Model: t.Model}, err, a.pool.skipTarget(err)
	}
	req.Destination = codex.Destination{Provider: t.Provider, Model: t.Model, Account: f.key}
	if restart && req.Stream != nil {
		req.Stream(codex.StreamEvent{Restart: true})
	}
	finish, err := codex.BeginAttempt(ctx, req.Destination)
	if err != nil {
		return codex.Response{}, err, false
	}
	res, err := run(ctx, f.command(p), req)
	res.Provider, res.Model, res.Account, res.Effort = t.Provider, t.Model, f.key, t.Effort
	res.AuthRevision = f.revision
	if res.ExternalSession != "" {
		res.ExternalRevision = f.revision
	}
	receipt := &res
	if err != nil && res.Usage == (codex.Usage{}) {
		receipt = nil
	}
	if e := finish(receipt); e != nil {
		return res, errors.Join(err, e), false
	}
	if ctx.Err() != nil {
		return res, err, false
	}
	advance, query := a.outcome(t.Model, res, err)
	if query {
		if e := refreshQuota(ctx, p, f, nil, a.pool.states); e != nil {
			fmt.Fprintln(a.pool.progress, p.ID, e)
		}
	}
	return res, err, advance || errors.Is(err, codex.ErrProviderUnavailable)
}
