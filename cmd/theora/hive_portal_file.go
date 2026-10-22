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

// portalPollInterval is how often a session account's balance is read. The
// request is also what keeps the portal session alive (§8.5).
const portalPollInterval = 30 * time.Second

// portalLockWait is how long a writer waits for the portal lock. A login holds
// it for its whole run and writes the new session itself.
const portalLockWait = time.Second

// portalLoginError is the stored line for a rejected session. The words are
// fixed and carry no cookie or response body (§13).
const portalLoginError = "포털 로그인 필요"

// errPortalSessionWrite is the stored line for a session file this engine could
// not refresh. It carries no cookie and no path (§13).
var errPortalSessionWrite = errors.New("Hive 포털 세션을 저장할 수 없음")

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

// portalRound reads one Hive key account's balance with its saved session. base
// is the caller's own portal endpoint, so a test points its provider at its own
// server instead of a process-wide variable. The third result reports a saved
// session, which is what makes the answer this account's query at all.
//
// The response's cookies are stored whatever the balance parsing did: the portal
// rotates and extends the session on every reply, and dropping that on a 500 or
// a malformed body would keep sending a cookie the portal already replaced
// (§2.1). A rejected session is the exception, because that round is stopped
// until a login writes a new file, and a stop marker must not be cleared by this
// engine's own write.
func portalRound(ctx context.Context, dir, key, base string, now time.Time) (codex.Quota, error, bool) {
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
	if base == "" {
		base = codex.HivePortalBase
	}
	q, err := portal.Balance(ctx, nil, base, now)
	if errors.Is(err, codex.ErrPortalLogin) {
		return q, err, true
	}
	if writeErr := savePortalCookies(ctx, session, &portal, seen); writeErr != nil {
		return q, writeErr, true
	}
	return q, err, true
}

// savePortalCookies stores the cookies a response refreshed, or reports why it
// could not. Skipping is the case the design allows: a login holds the portal
// lock, or another owner changed or deleted the session file, so the file wins
// (adoptFileRefresh, §8.1). Every other failure is errPortalSessionWrite, since
// a silently unrecorded rotation would report a session the file lacks.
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
