package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// This poll is also what keeps the portal session alive (§8.5).
const portalPollInterval = 30 * time.Second

// A login holds the lock for its whole run and writes the new session itself (§8.1).
const portalLockWait = time.Second

// Fixed text: no cookie or response body (§13).
const portalLoginError = "포털 로그인 필요"

// Carries no cookie and no path (§13).
var errPortalSessionWrite = errors.New("Hive 포털 세션을 저장할 수 없음")

func portalSessionPath(dir, provider, key string) (string, bool) {
	if provider != "hive" {
		return "", false
	}
	_, number, ok := accountNumberFromKey(provider, key)
	if !ok {
		return "", false
	}
	stem := strings.TrimSuffix(accountFileName(provider, number, ".json"), ".json")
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
// Cookies are stored even when balance parsing fails: the portal rotates the session on every reply (§8.5). ErrPortalLogin is the exception, so this engine's own write cannot clear the stop.
func portalRound(ctx context.Context, dir, key, base string, now time.Time) (codex.Quota, []byte, error) {
	session, ok := portalSessionPath(dir, "hive", key)
	if !ok {
		return codex.Quota{}, nil, nil
	}
	seen, err := os.ReadFile(session)
	if err != nil {
		return codex.Quota{}, nil, nil
	}
	var portal codex.HivePortal
	if json.Unmarshal(seen, &portal) != nil {
		return codex.Quota{}, nil, nil
	}
	if base == "" {
		base = codex.HivePortalBase
	}
	q, err := portal.Balance(ctx, nil, base, now)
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

func (e *portalRejected) Error() string { return portalLoginError }

func (e *portalRejected) Unwrap() error { return codex.ErrPortalLogin }

// A lock wait or another owner's file is skipped, because the file wins (§8.1).
// Every other failure is errPortalSessionWrite: a silent skip would report a session the file lacks.
func savePortalCookies(ctx context.Context, session string, portal *codex.HivePortal, seen []byte) error {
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
