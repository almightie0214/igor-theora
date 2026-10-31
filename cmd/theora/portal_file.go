package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Balance updates share one periodic worker (§8.5).
const portalPollInterval = 30 * time.Second

// A login holds the lock for its whole run and writes the new session itself (§8.1).
const portalLockWait = time.Second

// Fixed text: no cookie or response body (§13).
const portalLoginError = "포털 로그인 필요"

// Carries no cookie and no path (§13).
var errPortalSessionWrite = portalMessage("포털 세션을 저장할 수 없음")

// Sentinel identity stays fixed; its message is selected only when displayed.
type portalMessage string

func (e portalMessage) Error() string {
	language := lang.Current()
	return lang.Text(language, string(e))
}

type portalSpec struct {
	base    string
	login   string
	host    string
	balance func(*codex.Portal, context.Context, *http.Client, string, time.Time) (codex.Quota, error)
	org     func(*consoleControl, string, *codex.Portal, string) error
}

var portalProviders = map[string]portalSpec{
	"codex": {
		base: codex.CodexPortalBase, login: codexPortalLogin,
		balance: (*codex.Portal).CodexBalance, org: (*consoleControl).codexPortalOrg,
	},
	"hive": {
		base: codex.HivePortalBase, login: "https://portal.thehive.ai/", host: "portal-customer-api.thehive.ai",
		balance: (*codex.Portal).HiveBalance, org: (*consoleControl).hivePortalOrg,
	},
	"claude": {
		base: codex.ClaudeConsoleBase, login: "https://platform.claude.com/login", host: "platform.claude.com",
		balance: (*codex.Portal).ClaudeBalance, org: (*consoleControl).claudePortalOrg,
	},
}

func portalSessionPath(dir, provider, key string) (string, bool) {
	if _, ok := portalProviders[provider]; !ok {
		return "", false
	}
	_, number, ok := accountNumberFromKey(provider, key)
	if !ok {
		return "", false
	}
	file := accountFileName(provider, number, ".json")
	auth, err := codex.LoadAuth(filepath.Join(dir, file))
	if err != nil || auth.Provider != provider || !auth.IsAPIKey() {
		return "", false
	}
	stem := strings.TrimSuffix(file, ".json")
	return filepath.Join(dir, stem+".portal.json"), true
}

// The OS lock disappears with its owner, so a dead one never blocks (§8.1).
func portalLockPath(session string) string {
	return strings.TrimSuffix(session, ".json") + ".lock"
}

func portalSessionExists(dir, provider, key string) bool {
	_, err := readPortalSession(dir, provider, key)
	return err == nil
}

func readPortalSession(dir, provider, key string) ([]byte, error) {
	session, ok := portalSessionPath(dir, provider, key)
	if !ok {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(session)
}

// base is the caller's endpoint, so a test does not use a process-wide variable (§3.2).
// used is the session the request sent, so the stop marker is not an earlier read a login may have replaced (§8.5).
// Response cookies are stored even when balance parsing fails. ErrPortalLogin is the exception, so this engine's own write cannot clear the stop (§8.5).
func portalRound(ctx context.Context, dir, key, base string, now time.Time) (codex.Quota, []byte, error) {
	provider, _, _ := strings.Cut(key, "-")
	session, ok := portalSessionPath(dir, provider, key)
	if !ok {
		return codex.Quota{}, nil, nil
	}
	seen, err := os.ReadFile(session)
	if err != nil {
		return codex.Quota{}, nil, nil
	}
	var portal codex.Portal
	if json.Unmarshal(seen, &portal) != nil {
		return codex.Quota{}, nil, nil
	}
	spec := portalProviders[provider]
	if base == "" {
		base = spec.base
	}
	q, err := spec.balance(&portal, ctx, nil, base, now)
	if errors.Is(err, codex.ErrPortalLogin) {
		return q, seen, &portalRejected{session: seen}
	}
	if writeErr := savePortalCookies(ctx, session, &portal, seen); writeErr != nil {
		return q, seen, writeErr
	}
	return q, seen, err
}

// Carries the session this request sent, so the stop marker is not an earlier read a login may have replaced (§8.5).
type portalRejected struct {
	session []byte
}

func (e *portalRejected) Error() string {
	language := lang.Current()
	return lang.Text(language, portalLoginError)
}

func (e *portalRejected) Unwrap() error { return codex.ErrPortalLogin }

// A lock wait or another owner's file is skipped, because the file wins (§8.1).
// Every other failure is errPortalSessionWrite: a silent skip would report a session the file lacks.
func savePortalCookies(ctx context.Context, session string, portal *codex.Portal, seen []byte) error {
	wait, cancel := context.WithTimeout(ctx, portalLockWait)
	defer cancel()
	release, err := codex.LockFile(wait, portalLockPath(session))
	if err != nil {
		if wait.Err() != nil && ctx.Err() == nil {
			return nil
		}
		return errPortalSessionWrite
	}
	defer func() { _ = release() }()
	current, err := os.ReadFile(session)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errPortalSessionWrite
	}
	if !bytes.Equal(current, seen) {
		return nil
	}
	if err := writeConfigJSON(filepath.Dir(session), filepath.Base(session), portal); err != nil {
		return errPortalSessionWrite
	}
	return nil
}
