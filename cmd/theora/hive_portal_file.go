package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// portalPollInterval is how often a session account's balance is read. The
// request is also what keeps the portal session alive (§8.5).
const portalPollInterval = 30 * time.Second

// portalLockWait is how long a writer waits for the portal lock. A login holds
// it for its whole run and writes the new session itself.
const portalLockWait = time.Second

// portalLoginError is the stored line for a rejected session. The words are
// fixed and carry no cookie or response body (§13).
const portalLoginError = "포털 로그인 필요"

// portalEndpoint is the portal API host. Tests point it at a fake server.
var portalEndpoint = codex.HivePortalBase

// portalSessionPath is the session file of one Hive key account: the auth
// file's stem with ".portal.json" appended, in the same settings directory.
// Other providers and invalid keys have no session file.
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

// portalLockPath is the one lock a login, a deletion, and this writer share.
// The OS lock disappears with its owner, so a dead one never blocks (§8.1).
func portalLockPath(session string) string {
	return strings.TrimSuffix(session, ".json") + ".lock"
}

// portalSessionExists reports whether key has a saved portal session.
func portalSessionExists(dir, provider, key string) bool {
	_, err := readPortalSession(dir, provider, key)
	return err == nil
}

// readPortalSession returns the saved session bytes of one Hive key account.
func readPortalSession(dir, provider, key string) ([]byte, error) {
	session, ok := portalSessionPath(dir, provider, key)
	if !ok {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(session)
}

// portalQuota reads one Hive key account's balance with its saved session and
// stores the cookies the response refreshed. The third result says the account
// has a session file, so the answer replaces the API key query.
func portalQuota(ctx context.Context, dir, key string, now time.Time) (codex.Quota, error, bool) {
	session, ok := portalSessionPath(dir, "hive", key)
	if !ok {
		return codex.Quota{}, nil, false
	}
	seen, err := os.ReadFile(session)
	if err != nil {
		return codex.Quota{}, nil, false
	}
	var portal codex.HivePortal
	if json.Unmarshal(seen, &portal) != nil {
		return codex.Quota{}, nil, false
	}
	q, err := portal.Balance(ctx, nil, portalEndpoint, now)
	if err == nil {
		savePortalCookies(ctx, session, &portal, seen)
	}
	return q, err, true
}

// savePortalCookies writes refreshed cookies when the file this round read is
// still the one on disk and no login holds the portal lock. A login in progress
// writes the session itself, and a file another owner changed or deleted stays
// that owner's, so both skip this write.
func savePortalCookies(ctx context.Context, session string, portal *codex.HivePortal, seen []byte) {
	ctx, cancel := context.WithTimeout(ctx, portalLockWait)
	defer cancel()
	release, err := codex.LockFile(ctx, portalLockPath(session))
	if err != nil {
		return
	}
	defer func() { _ = release() }()
	current, err := os.ReadFile(session)
	if err != nil || !bytes.Equal(current, seen) {
		return
	}
	_ = writeConfigJSON(filepath.Dir(session), filepath.Base(session), portal)
}
