package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// One worker owns the rounds; a signal during a round only raises a mark, so it is not lost.
type childSignals struct {
	logger        *slog.Logger
	mu            sync.Mutex
	project, wake string
	ctx           context.Context
	parent        context.Context
	cancel        context.CancelFunc
	store         *store.Store
	query         func(context.Context, string) (codex.Quota, error)
	refreshCLI    func(context.Context)
	done          chan struct{}
	stopSeen      bool
	interrupted   bool
	replaceSeen   bool
	now           func() time.Time
	// A quota signal asks for one full round over the accounts.
	request bool
	wakeup  chan struct{}
	// A test seam: production leaves it nil.
	rounds chan struct{}
}

func (s *childSignals) cause() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.stopSeen:
		return "stop"
	case s.interrupted:
		return "interrupt"
	default:
		return ""
	}
}

func (s *childSignals) check() {
	if s.control() {
		return
	}
	s.consumeReplace()
	if err := os.Remove(runtimePath(s.project, "quota")); err != nil {
		return
	}
	s.logSignal("quota", "consumed", runtimePath(s.project, "quota"))
	s.mark()
}

func (s *childSignals) consumeReplace() {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := runtimePath(s.project, "replace")
	if err := os.Remove(path); err == nil {
		s.logSignal("replace", "consumed", path)
		s.replaceSeen = true
	}
}

func (s *childSignals) takeReplace() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := s.replaceSeen
	s.replaceSeen = false
	return seen
}

// Caller holds no mutex.
func (s *childSignals) control() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(runtimePath(s.project, "stop")); err == nil {
		if !s.stopSeen {
			s.logSignal("stop", "seen", runtimePath(s.project, "stop"))
		}
		s.stopSeen = true
		s.cancel()
		return true
	}
	if s.parent != nil && s.parent.Err() != nil {
		if !s.interrupted {
			s.logSignal("interrupt", "seen", "")
		}
		s.interrupted = true
		return true
	}
	if s.ctx.Err() != nil {
		return true
	}
	return false
}

func (s *childSignals) mark() {
	s.mu.Lock()
	s.request = true
	s.mu.Unlock()
	select {
	case s.wakeup <- struct{}{}:
	default:
	}
}

func (s *childSignals) start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		return
	}
	done := make(chan struct{})
	s.done = done
	go func() { defer close(done); s.poll() }()
}

func (s *childSignals) poll() {
	for s.ctx.Err() == nil {
		s.mu.Lock()
		requested := s.request
		s.request = false
		s.mu.Unlock()
		if requested {
			s.refresh()
			// The test joins a round through this notice; production has none.
			if s.rounds != nil {
				s.rounds <- struct{}{}
			}
			continue
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.wakeup:
		}
	}
}

func (s *childSignals) close() {
	s.cancel()
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (s *childSignals) refresh() {
	defer connectProjectWake(s.project, s.wake)
	dir := secretsDir()
	for _, name := range accountProviders {
		for _, key := range accountFiles(dir, name) {
			if s.ctx.Err() != nil {
				return
			}
			s.queryAccount(dir, name, key)
		}
	}
	if s.ctx.Err() == nil && s.refreshCLI != nil {
		s.refreshCLI(s.ctx)
	}
}

func (s *childSignals) queryAccount(dir, name, key string) {
	if !accountFileExists(dir, name, key) {
		return
	}
	_, number, _ := accountNumberFromKey(name, key)
	if auth, err := codex.LoadAuth(filepath.Join(dir, accountFileName(name, number, ".json"))); err == nil && providerOptions(name, auth).QuotaURL == "" {
		// A portal account without a session file has no balance to read.
		if _, err := readPortalSession(dir, name, key); err != nil {
			return
		}
	}
	s.pollAccount(key)
}

func (s *childSignals) pollAccount(key string) {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	q, err := s.query(ctx, key)
	cancel()
	saveQueried(s.ctx, s.store, key, q, err, s.now())
}

// A logged-out account keeps its quota row only.
func accountFileExists(dir, name, key string) bool {
	_, number, ok := accountNumberFromKey(name, key)
	if !ok {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, accountFileName(name, number, ".json")))
	return !errors.Is(err, os.ErrNotExist)
}

func storedQuota(q codex.Quota) store.Quota {
	value := store.Quota{Plan: q.Plan, Credits: q.Credits, CreditState: q.CreditState}
	for _, w := range q.Windows {
		value.Windows = append(value.Windows, store.QuotaWindow{Label: w.Label, UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt, Severity: w.Severity})
	}
	return value
}

func (p *fileProvider) refreshAgyQuota(ctx context.Context) {
	if p.agy == nil {
		return
	}
	_, queried, err := p.queryAgyQuota(ctx, "")
	if err == nil && !queried {
		return // A skipped refresh cannot resolve an earlier failure.
	}
	message := ""
	if err != nil {
		message, _ = codex.Redact(err.Error()).(string)
	}
	p.publishAgyRefreshError(message)
}

func (p *fileProvider) publishAgyRefreshError(message string) {
	p.mu.Lock()
	previous := p.state.AgyRefreshError
	changed := previous != message
	if changed {
		p.state.AgyRefreshError = message
		if p.saveAccountState() != nil {
			// Only a published result may suppress the next identical refresh.
			p.state.AgyRefreshError = previous
			changed = false
		}
	}
	p.mu.Unlock()
	if changed {
		accountChanged(p.dir)
	}
}

// The idle acquisition never switches accounts. Settlement may already have
// queried the slot, in which case its observation is the whole refresh.
func (p *fileProvider) queryAgyQuota(ctx context.Context, expected string) (q codex.Quota, queried bool, err error) {
	snapshot, err := p.agy.snapshot()
	if err != nil || len(snapshot.Holders) != 0 {
		return q, false, err
	}
	release, observed, snapshot, err := p.agy.acquireQuota(ctx, expected)
	key := snapshot.Active
	if release != nil {
		defer func() { err = errors.Join(err, release()) }()
	}
	if errors.Is(err, errSlotBusy) || (errors.Is(err, errAccountGone) && observed == nil) {
		return q, false, nil
	}
	if errors.Is(err, errAccountGone) {
		err = nil // Settlement found another account; keep only its observation.
	}
	if err != nil || key == "" {
		return q, false, err // Failed acquisition does not establish a query identity.
	}
	started := p.now()
	if observed == nil {
		observed, err = p.agy.queryStatus(ctx, snapshot)
	}
	if observed == nil {
		return q, false, err // The next settlement owns this unverified login.
	}
	p.recordAgyQuery(ctx, observed, snapshot.Digest, started, err)
	return observed.Quota, true, err
}

func (p *fileProvider) recordAgyQuery(ctx context.Context, observed *agyObservation, digest string, started time.Time, err error) {
	key, q := observed.Key, observed.Quota
	p.mu.Lock()
	p.queried[key] = started
	p.mu.Unlock()
	if errors.Is(err, errAgyRejected) {
		p.recordAccountOutcome("agy", key, accountState{State: "rejected", Reason: "agy 저장 자격이 거절되었습니다. 추가로 다시 로그인하세요", AuthRevision: digest, At: started.UTC()})
	}
	if err == nil {
		p.keepQueried(key, q, started)
		p.publishAgyRefreshError("")
	}
	if p.store != nil {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		saveQueried(saveCtx, p.store, key, q, err, p.now())
		cancel()
	}
}

// Success and failure both count as the account's last query (§8.5).
func (p *fileProvider) quota(ctx context.Context, key string) (codex.Quota, error) {
	if _, _, agy := accountNumberFromKey("agy", key); agy && p.agy != nil {
		q, _, err := p.queryAgyQuota(ctx, key)
		return q, err
	}
	name, _, _ := strings.Cut(key, "-")
	_, number, ok := accountNumberFromKey(name, key)
	if !ok || !loginProviderName(name) {
		return codex.Quota{}, fmt.Errorf("invalid quota account key %q", key)
	}
	if err := ctx.Err(); err != nil {
		return codex.Quota{}, err
	}
	started := p.now()
	p.mu.Lock()
	p.queried[key] = started
	file := p.files[key]
	if file == nil {
		file = &providerFile{path: filepath.Join(p.dir, accountFileName(name, number, ".json"))}
		p.files[key] = file
	}
	p.mu.Unlock()
	if q, used, err := portalRound(ctx, p.dir, key, p.portalBase, p.now()); used {
		if err == nil {
			p.keepQueried(key, q, started)
		}
		return q, err
	}
	client, err := p.loadClient(name, file)
	if err != nil {
		return codex.Quota{}, err
	}
	p.updateUserAgent(ctx, name, file)
	q, err := client.Quota(ctx)
	if err == nil {
		p.keepQueried(key, q, started)
	}
	return q, err
}
