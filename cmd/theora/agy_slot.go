package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

const agySlotTarget = "gemini:antigravity"

var errSlotBusy = errors.New("agy 로그인 칸 사용 중")
var errAccountGone = errors.New("agy 계정 없음")
var errSlotChanged = errors.New("agy 로그인 칸이 바뀌는 중")
var errSlotIO = errors.New("agy 로그인 칸 자료를 읽거나 저장할 수 없습니다")
var errAgyAcquire = errors.New("agy 로그인 칸을 사용할 수 없습니다")

type agyAccount struct {
	Email      string                   `json:"email"`
	Credential *codex.CLISlotCredential `json:"credential"`
}
type agyHolder struct {
	PID int    `json:"pid"`
	ID  string `json:"id"`
	Key string `json:"key"`
}
type agySlotState struct {
	Active  string      `json:"active"`
	Digest  string      `json:"digest"`
	Adding  bool        `json:"adding"`
	Holders []agyHolder `json:"holders"`
}
type agyObservation struct {
	Key, Email string
	Quota      codex.Quota
}

// The cross-process file lock owns settlement, identity and every destructive write.
type agySlot struct {
	dir       string
	lock      func(context.Context, string) (func() error, error)
	read      func() (*codex.CLISlotCredential, error)
	write     func(*codex.CLISlotCredential) error
	clear     func() error
	running   func() (bool, error)
	alive     func(int) bool
	identify  func(context.Context) (string, codex.Quota, error)
	saveQuota func(context.Context, string, codex.Quota) error
	wake      func()
}

func newAgySlot(dir string) *agySlot {
	return &agySlot{dir: dir, lock: codex.LockFile, read: func() (*codex.CLISlotCredential, error) { return codex.ReadCLISlot(agySlotTarget) }, write: codex.WriteCLISlot,
		clear: func() error { return codex.DeleteCLISlot(agySlotTarget) }, running: codex.AgyProcessRunning, alive: processAlive,
		identify: func(ctx context.Context) (string, codex.Quota, error) { return agyStatus(ctx, startAgyStatus) },
		saveQuota: func(ctx context.Context, key string, q codex.Quota) (err error) {
			s, err := store.Open(filepath.Join(filepath.Dir(dir), "data", "core.sqlite3"))
			if err != nil {
				return errSlotIO
			}
			defer func() { err = errors.Join(err, s.Close()) }()
			err = s.SaveQuota(ctx, key, storedQuota(q), time.Now())
			return err
		}, wake: func() { accountChanged(dir); connectProjectWake("", "") }}
}

func agyDigest(cred *codex.CLISlotCredential) string {
	if cred == nil {
		return ""
	}
	sum := sha256.Sum256(cred.Blob)
	return hex.EncodeToString(sum[:])
}

func (s *agySlot) snapshot() (agySlotState, error) {
	var state agySlotState
	data, err := fileio.ReadFile(filepath.Join(s.dir, "agy-slot.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil || json.Unmarshal(data, &state) != nil {
		return state, errSlotIO
	}
	state.Holders = slices.DeleteFunc(state.Holders, func(h agyHolder) bool { return !s.alive(h.PID) })
	return state, nil
}

func (s *agySlot) locked(ctx context.Context, action func(*agySlotState) error) (err error) {
	if os.MkdirAll(s.dir, 0700) != nil {
		return errSlotIO
	}
	unlock, err := s.lock(ctx, filepath.Join(s.dir, "agy-slot.lock"))
	if err != nil {
		return errSlotIO
	}
	defer func() { err = errors.Join(err, unlock()) }()
	state, err := s.snapshot()
	if err != nil {
		return err
	}
	return action(&state)
}

func (s *agySlot) save(state *agySlotState) error {
	if writeConfigJSON(s.dir, "agy-slot.json", state) != nil {
		return errSlotIO
	}
	return nil
}

func (s *agySlot) account(key string) (agyAccount, error) {
	var account agyAccount
	_, n, ok := accountNumberFromKey("agy", key)
	if !ok {
		return account, errAccountGone
	}
	data, err := fileio.ReadFile(filepath.Join(s.dir, accountFileName("agy", n, ".json")))
	if errors.Is(err, os.ErrNotExist) {
		return account, errAccountGone
	}
	if err != nil || json.Unmarshal(data, &account) != nil || account.Email == "" || account.Credential == nil || account.Credential.Target != agySlotTarget {
		return account, errSlotIO
	}
	return account, nil
}

func (s *agySlot) storeAccount(email string, cred *codex.CLISlotCredential) (string, error) {
	key := ""
	for _, candidate := range accountFiles(s.dir, "agy") {
		existing, err := s.account(candidate)
		if err != nil {
			return "", err
		}
		if existing.Email == email {
			key = candidate
			break
		}
	}
	if key == "" {
		n, err := claimAccountNumber(s.dir, "agy", createMarker)
		if err != nil {
			return "", errSlotIO
		}
		key = accountKey("agy", n)
	}
	_, n, _ := accountNumberFromKey("agy", key)
	if ensureMarker(s.dir, "agy", n) != nil || writeConfigJSON(s.dir, accountFileName("agy", n, ".json"), agyAccount{email, cred}) != nil {
		return "", errSlotIO
	}
	return key, nil
}

// No identity or quota is published until both reads describe the same credential.
func (s *agySlot) settle(ctx context.Context, state *agySlotState) (*agyObservation, error) {
	for range 3 {
		before, err := s.read()
		if err != nil {
			return nil, errSlotIO
		}
		digest := agyDigest(before)
		if before == nil {
			state.Active, state.Digest = "", ""
			return nil, s.save(state)
		}
		if digest == state.Digest {
			return nil, nil
		}
		email, q, err := s.identify(ctx)
		if err != nil {
			return nil, err
		}
		after, err := s.read()
		if err != nil {
			return nil, errSlotIO
		}
		if !reflect.DeepEqual(before, after) {
			continue
		}
		key, err := s.storeAccount(email, before)
		if err != nil {
			return nil, err
		}
		if s.saveQuota(ctx, key, q) != nil {
			return nil, errSlotIO
		}
		state.Active, state.Digest, state.Adding = key, digest, false
		if err := s.save(state); err != nil {
			return nil, err
		}
		return &agyObservation{key, email, q}, nil
	}
	return nil, errSlotChanged
}

// A holder excludes Theora switches, not terminal logins. Bind both successful
// observations and explicit rejections to the credential actually queried.
func (s *agySlot) queryStatus(ctx context.Context, state agySlotState) (*agyObservation, error) {
	before, err := s.read()
	if err != nil {
		return nil, errSlotIO
	}
	if before == nil || agyDigest(before) != state.Digest {
		return nil, errSlotChanged
	}
	account, err := s.account(state.Active)
	if err != nil {
		return nil, err
	}
	email, q, queryErr := s.identify(ctx)
	after, err := s.read()
	if err != nil {
		return nil, errSlotIO
	}
	if !reflect.DeepEqual(before, after) || (queryErr == nil && email != account.Email) {
		return nil, errSlotChanged
	}
	return &agyObservation{Key: state.Active, Email: account.Email, Quota: q}, queryErr
}

func (s *agySlot) writable(state *agySlotState) error {
	if len(state.Holders) != 0 {
		return errSlotBusy
	}
	running, err := s.running()
	if err != nil {
		return errSlotIO
	}
	if running {
		return fmt.Errorf("%w: agy 실행 중", errSlotBusy)
	}
	cred, err := s.read()
	if err != nil {
		return errSlotIO
	}
	if agyDigest(cred) != state.Digest {
		return errSlotChanged
	}
	return nil
}

func agyHolderConflict(state agySlotState, key string) bool {
	for _, holder := range state.Holders {
		if holder.Key != key || state.Active != key {
			return true
		}
	}
	return false
}

func (s *agySlot) acquire(ctx context.Context, key string) (func() error, *agyObservation, error) {
	release, observed, _, err := s.acquireSlot(ctx, key, false)
	return release, observed, err
}

func (s *agySlot) acquireQuota(ctx context.Context, key string) (func() error, *agyObservation, agySlotState, error) {
	return s.acquireSlot(ctx, key, true)
}

func (s *agySlot) acquireSlot(ctx context.Context, key string, idle bool) (func() error, *agyObservation, agySlotState, error) {
	var observed *agyObservation
	var acquired agySlotState
	id, err := loginTempPath(s.dir)
	if err != nil {
		return nil, nil, acquired, errSlotIO
	}
	err = s.locked(ctx, func(state *agySlotState) error {
		acquired = *state
		if idle && len(state.Holders) != 0 {
			return errSlotBusy
		}
		var err error
		observed, err = s.settle(ctx, state)
		acquired = *state
		if err != nil {
			return err
		}
		if state.Adding {
			return fmt.Errorf("%w: agy 계정 추가 중", errSlotBusy)
		}
		selectedKey := key
		if idle {
			if state.Active == "" || (key != "" && state.Active != key) {
				return errAccountGone
			}
			selectedKey = ""
		}
		selected, err := s.activate(state, selectedKey)
		if err != nil {
			return err
		}
		state.Holders = append(state.Holders, agyHolder{os.Getpid(), id, selected})
		acquired = *state
		return s.save(state)
	})
	if err != nil {
		return nil, observed, acquired, err
	}
	var mu sync.Mutex
	released := false
	return func() error {
		mu.Lock()
		defer mu.Unlock()
		if released {
			return nil
		}
		err := s.release(id)
		released = err == nil
		return err
	}, observed, acquired, nil
}

func (s *agySlot) activate(state *agySlotState, key string) (string, error) {
	selected := key
	if selected == "" {
		selected = state.Active
	}
	if selected == "" {
		selected = "agy"
	}
	if s.conflict(*state, selected) {
		return "", errSlotBusy
	}
	if key == "" {
		return selected, nil
	}
	account, err := s.account(selected)
	if errors.Is(err, errAccountGone) && selected == "agy" && s.unregistered() {
		return selected, nil
	}
	if err != nil {
		return "", err
	}
	if state.Active != selected {
		if err := s.writable(state); err != nil {
			return "", err
		}
		if s.write(account.Credential) != nil {
			return "", errSlotIO
		}
		state.Active, state.Digest = selected, agyDigest(account.Credential)
	}
	return selected, nil
}

func (s *agySlot) unregistered() bool {
	return len(accountFiles(s.dir, "agy")) == 0 && len(usedAccountNumbers(s.dir, "agy")) == 0
}

func (s *agySlot) conflict(state agySlotState, key string) bool {
	if state.Active == "" && s.unregistered() {
		state.Active = "agy"
	}
	return agyHolderConflict(state, key)
}

func (s *agySlot) release(id string) error {
	// Settlement owns this lock across identity I/O. Collection must wait for
	// that owner, independently of the ended request, before dropping its holder.
	last := false
	err := s.locked(context.Background(), func(state *agySlotState) error {
		state.Holders = slices.DeleteFunc(state.Holders, func(h agyHolder) bool { return h.ID == id })
		last = len(state.Holders) == 0
		return s.save(state)
	})
	if err == nil && last {
		s.wake()
	}
	return err
}

func (s *agySlot) add(ctx context.Context) error {
	return s.locked(ctx, func(state *agySlotState) error {
		if len(state.Holders) > 0 {
			return errSlotBusy
		}
		if _, err := s.settle(ctx, state); err != nil {
			return err
		}
		if err := s.writable(state); err != nil {
			return err
		}
		if s.clear() != nil {
			return errSlotIO
		}
		state.Active, state.Digest, state.Adding = "", "", true
		return s.save(state)
	})
}

func (s *agySlot) adopt(ctx context.Context) (observed *agyObservation, err error) {
	err = s.locked(ctx, func(state *agySlotState) error {
		var err error
		observed, err = s.settle(ctx, state)
		if err != nil {
			return err
		}
		if state.Active == "" {
			return errors.New("아직 로그인되지 않았다")
		}
		if observed == nil {
			account, err := s.account(state.Active)
			if err != nil {
				return err
			}
			observed = &agyObservation{Key: state.Active, Email: account.Email}
		}
		state.Adding = false
		return s.save(state)
	})
	if err == nil {
		s.wake()
	}
	return observed, err
}

func (s *agySlot) cancel(ctx context.Context) error {
	err := s.locked(ctx, func(state *agySlotState) error { state.Adding = false; return s.save(state) })
	if err == nil {
		s.wake()
	}
	return err
}

func (s *agySlot) disconnect(ctx context.Context, key string) error {
	err := s.locked(ctx, func(state *agySlotState) error {
		for _, h := range state.Holders {
			if h.Key == key {
				return errSlotBusy
			}
		}
		if _, err := s.settle(ctx, state); err != nil {
			return err
		}
		if _, err := s.account(key); err != nil {
			return err
		}
		if state.Active == key {
			if err := s.writable(state); err != nil {
				return err
			}
			if s.clear() != nil {
				return errSlotIO
			}
			state.Active, state.Digest = "", ""
			if err := s.save(state); err != nil {
				return err
			}
		}
		_, n, _ := accountNumberFromKey("agy", key)
		if ensureMarker(s.dir, "agy", n) != nil {
			return errSlotIO
		}
		if os.Remove(filepath.Join(s.dir, accountFileName("agy", n, ".json"))) != nil {
			return errSlotIO
		}
		return nil
	})
	if err == nil {
		s.wake()
	}
	return err
}

func (s *agySlot) start(key string, start codex.StartAgent) codex.StartAgent {
	return agyStart(start, func(ctx context.Context) (func() error, error) {
		release, _, err := s.acquire(ctx, key)
		return release, err
	})
}

func agyStart(start codex.StartAgent, acquire func(context.Context) (func() error, error)) codex.StartAgent {
	return func(ctx context.Context, dir string, argv, env []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		release, err := acquire(ctx)
		if err != nil {
			if !errors.Is(err, errAgyQuotaSkip) {
				err = errors.Join(errAgyAcquire, err)
			}
			return nil, nil, nil, err
		}
		input, output, stop, err := start(ctx, dir, argv, env)
		if err != nil {
			if stop != nil {
				err = errors.Join(err, stop())
			}
			return input, output, nil, errors.Join(err, release())
		}
		return input, output, func() error {
			stopped := stop()
			released := release()
			var diagnostic *codex.CLIStopError
			if errors.As(stopped, &diagnostic) {
				return &codex.CLIStopError{Stderr: diagnostic.Stderr, Cause: errors.Join(diagnostic.Cause, released)}
			}
			return errors.Join(stopped, released)
		}, nil
	}
}

func (p *fileProvider) agyBlocks(provider string) func(string) bool {
	if provider != "agy" || p.agy == nil {
		return func(string) bool { return false }
	}
	state, err := p.agy.snapshot()
	return func(key string) bool { return err != nil || p.agy.conflict(state, key) }
}

func (p *fileProvider) prepareAgyAttempts(ctx context.Context, req codex.Request, attempted map[string]bool) string {
	if err := p.prepareAgy(ctx, req); err != nil {
		for _, key := range accountFiles(p.dir, "agy") {
			attempted[key] = true
		}
		attempted["agy"] = true
		return err.Error()
	}
	return ""
}

// Called outside the provider mutex: settlement may run agy for identity.
func (p *fileProvider) prepareAgy(ctx context.Context, req codex.Request) error {
	if p.agy == nil {
		return nil
	}
	targets := append([]codex.Target{{Provider: req.Provider}}, req.Fallback...)
	if !slices.ContainsFunc(targets, func(t codex.Target) bool { return t.Provider == "agy" }) {
		return nil
	}
	state, err := p.agy.snapshot()
	if err != nil {
		return err
	}
	if state.Adding {
		var observed *agyObservation
		err = p.agy.locked(ctx, func(state *agySlotState) error {
			var err error
			observed, err = p.agy.settle(ctx, state)
			return err
		})
		if err != nil {
			return err
		}
		p.keepAgyObservation(observed)
	}
	info, err := os.Stat(filepath.Join(p.agy.dir, "agy-slot.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errSlotIO
	}
	p.agyQuotaMu.Lock()
	defer p.agyQuotaMu.Unlock()
	if info.ModTime().Equal(p.agyStamp) {
		return nil
	}
	if p.store != nil {
		rows, err := p.store.Quotas(ctx)
		if err != nil {
			return errSlotIO
		}
		rows = slices.DeleteFunc(rows, func(row store.Quota) bool { _, _, ok := accountNumberFromKey("agy", row.Provider); return !ok })
		p.setQuotas(rows)
	}
	p.agyStamp = info.ModTime()
	return nil
}
