package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestJevCalls(t *testing.T) {
	t.Run("PC sum and returning writer", checkJevPC)
	t.Run("posting orders", checkJevPosting)
	t.Run("central failure", checkJevWriteFailure)
	t.Run("in flight", checkJevFlight)
	t.Run("price and UTC posting snapshot", checkJevSnapshot)
	t.Run("errors", checkJevErrors)
	for _, row := range []struct {
		name                  string
		cancel, expire, image bool
	}{
		{"cancel then write", true, false, false},
		{"cancel then record deadline", true, true, false},
		{"image record deadline", false, true, true},
	} {
		t.Run(row.name, func(t *testing.T) { checkJevRecordWait(t, row.cancel, row.expire, row.image) })
	}
}

type jevFixture struct {
	judge    liveJudge
	at       time.Time
	home     string
	projects []*store.Store
	paths    []string
	calls    atomic.Int32
	wire     func(*http.Request) (*http.Response, error)
}

func newJevFixture(t *testing.T) *jevFixture {
	testHome(t)
	home, err := config.HomeDir()
	designOK(t, err)
	f := &jevFixture{home: home, at: time.Date(2026, 6, 30, 23, 59, 0, 123, time.UTC)}
	price := 1.0
	f.judge = liveJudge{dir: settingsDir(), home: home, now: func() time.Time { return f.at },
		settings: &config.Judge{Provider: "typesafe", Model: "jev-preview", USDPerMillionInput: &price, MonthlyUSDCap: 5}}
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"test"}`)
	f.judge.http = &http.Client{Transport: judgeTestTransport(func(r *http.Request) (*http.Response, error) {
		f.calls.Add(1)
		if f.wire != nil {
			return f.wire(r)
		}
		return jevResponse(1000000), nil
	})}
	entries := []projectEntry{}
	for _, name := range []string{"alpha", "beta"} {
		root := t.TempDir()
		s, err := store.Open(filepath.Join(root, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		t.Cleanup(func() { designOK(t, s.Close()) })
		f.projects = append(f.projects, s)
		f.paths = append(f.paths, root)
		entries = append(entries, projectEntry{Name: name, Path: root})
	}
	// Repeated home/project spellings must not multiply the imported rows.
	entries = append(entries, projectEntry{Name: "alpha again", Path: f.paths[0]}, projectEntry{Name: "home", Path: filepath.Dir(home)})
	writeTestFile(t, filepath.Join(home, "projects.json"), string(mustJSON(t, entries)))
	return f
}

func jevResponse(tokens int) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"answers":{"q":{"noul":0.8}},"usage":{"input_tokens":%d,"output_tokens":3}}`, tokens)))}
}

// A judge call writes both rows: the project audit the PC ledger imports and the usage row.
func (f *jevFixture) audit(t *testing.T, s *store.Store, tokens int64, spend *store.JudgeSpend) {
	designOK(t, s.AddJudgeUsage(contractContext(t), store.JudgeUsage{At: f.at, Purpose: "memory", Model: "typesafe:jev-preview", Requests: 1, InputTokens: tokens, Spend: spend}))
	designOK(t, s.AddJudgeCall(contractContext(t), store.JudgeCall{At: f.at, Purpose: "memory", Provider: "typesafe", Model: "jev-preview", Input: tokens}))
}

func (f *jevFixture) observe(t *testing.T) store.JevSpendMonth {
	month, err := (&jevCall{home: f.home}).observe(contractContext(t), f.judge.settings, f.at, nil)
	designOK(t, err)
	return month
}

func (f *jevFixture) call(ctx context.Context) (judgeSnapshot, error) {
	j, _ := f.judge.Snapshot()
	snapshot := j.(judgeSnapshot)
	_, _, err := snapshot.Nouls(ctx, "state", []codex.JudgeQuestion{{ID: "q"}})
	return snapshot, err
}

func checkJevPC(t *testing.T) {
	f := newJevFixture(t)
	f.audit(t, f.projects[0], 1000000, nil)
	f.audit(t, f.projects[1], 1000000, nil)
	home, err := store.Open(filepath.Join(f.home, "data", "core.sqlite3"))
	designOK(t, err)
	f.audit(t, home, 500000, nil)
	designOK(t, home.Close())
	if !f.judge.Ready() || !f.judge.Supports("uicheck") {
		t.Fatal("prepared Jev is not ready")
	}
	before, err := store.OpenReadOnly(filepath.Join(f.home, "data", "core.sqlite3"))
	designOK(t, err)
	month, err := before.JevMonth(contractContext(t), f.at)
	designOK(t, err)
	designOK(t, before.Close())
	if month.EstimatedUSD != 0 {
		t.Fatal("readiness posted spending", month)
	}
	_, err = f.call(contractContext(t))
	designOK(t, err)
	if got := f.observe(t).EstimatedUSD; got != 3.5 {
		t.Fatal("two projects, home and direct call", got)
	}
	// An old engine completes after the new direct CLI call, then a returning old writer adds another row.
	for _, tokens := range []int64{500000, 1000000} {
		f.at = f.at.Add(time.Second)
		f.audit(t, f.projects[0], tokens, nil)
		f.observe(t)
	}
	if month := f.observe(t); month.EstimatedUSD != 5 || month.Warning == nil {
		t.Fatal("late/returning writer not imported", month)
	}
	if _, err := f.call(contractContext(t)); !errors.Is(err, engine.ErrJudgeOff) || f.calls.Load() != 1 {
		t.Fatal("PC cap sent a request", err, f.calls.Load())
	}
	price := 9.0
	f.judge.settings.USDPerMillionInput = &price
	if got := f.observe(t).EstimatedUSD; got != 5 {
		t.Fatal("import repriced", got)
	}
	writeTestFile(t, filepath.Join(f.home, "projects.json"), `[]`)
	if got := f.observe(t).EstimatedUSD; got != 5 {
		t.Fatal("unregistration erased spending", got)
	}
	f.at = f.at.AddDate(0, 1, 0)
	f.judge.settings.MonthlyUSDCap = 0
	_, err = f.call(contractContext(t))
	designOK(t, err)
	if month := f.observe(t); month.EstimatedUSD != 9 || month.Warning != nil {
		t.Fatal("new UTC month / explicit unlimited cap", month)
	}
}

func checkJevPosting(t *testing.T) {
	for _, order := range []string{"central first", "audit first", "concurrent"} {
		t.Run(order, func(t *testing.T) {
			f := newJevFixture(t)
			ctx := contractContext(t)
			j, _ := f.judge.Snapshot()
			snapshot := j.(judgeSnapshot)
			done := make(chan error, 1)
			if order != "central first" {
				f.wire = func(r *http.Request) (*http.Response, error) {
					spend := snapshot.JudgeSpend()
					if spend == nil {
						return nil, errors.New("missing logical call identity")
					}
					spend.EstimatedUSD = 1
					err := f.projects[0].AddJudgeUsage(r.Context(), store.JudgeUsage{At: f.at, Purpose: "memory", Model: "typesafe:jev-preview", Requests: 1, InputTokens: 1000000, Spend: spend})
					if err != nil {
						return nil, err
					}
					observe := func() error {
						_, err := (&jevCall{home: f.home}).observe(ctx, snapshot.settings, f.at, nil)
						return err
					}
					if order == "concurrent" {
						go func() { done <- observe() }()
					} else if err := observe(); err != nil {
						return nil, err
					}
					return jevResponse(1000000), nil
				}
			}
			_, _, err := snapshot.Nouls(ctx, "state", []codex.JudgeQuestion{{ID: "q"}})
			designOK(t, err)
			if order == "concurrent" {
				designOK(t, <-done)
			}
			if order == "central first" {
				f.audit(t, f.projects[1], 1000000, snapshot.JudgeSpend())
			}
			if got := f.observe(t).EstimatedUSD; got != 1 {
				t.Fatal("logical call counted twice", got)
			}
		})
	}
}

func checkJevWriteFailure(t *testing.T) {
	f := newJevFixture(t)
	f.wire = func(r *http.Request) (*http.Response, error) {
		db, err := sql.Open("sqlite", filepath.Join(f.home, "data", "core.sqlite3"))
		if err != nil {
			return nil, err
		}
		_, err = db.ExecContext(r.Context(), `CREATE TRIGGER deny_spending BEFORE INSERT ON jev_spend BEGIN SELECT RAISE(ABORT,'disk full'); END`)
		err = errors.Join(err, db.Close())
		return jevResponse(1000000), err
	}
	snapshot, err := f.call(contractContext(t))
	if err == nil || errors.Is(err, engine.ErrJudgeOff) || f.calls.Load() != 1 || snapshot.JudgeSpend() == nil {
		t.Fatal("central failure retried or lost metadata", err, f.calls.Load(), snapshot.JudgeSpend())
	}
	f.audit(t, f.projects[0], 1000000, snapshot.JudgeSpend())
	db, err := sql.Open("sqlite", filepath.Join(f.home, "data", "core.sqlite3"))
	designOK(t, err)
	_, err = db.ExecContext(contractContext(t), `DROP TRIGGER deny_spending`)
	designOK(t, err)
	designOK(t, db.Close())
	if got := f.observe(t).EstimatedUSD; got != 1 {
		t.Fatal("audit did not fill central failure", got)
	}
}

func checkJevFlight(t *testing.T) {
	f := newJevFixture(t)
	f.judge.settings.MonthlyUSDCap = 1
	arrived, release := make(chan struct{}, 2), make(chan struct{})
	f.wire = func(r *http.Request) (*http.Response, error) {
		arrived <- struct{}{}
		select {
		case <-release:
			return jevResponse(1000000), nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	done := make(chan error, 2)
	for range 2 {
		go func() { _, err := f.call(ctx); done <- err }()
	}
	for range 2 {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("network held a spending transaction", ctx.Err())
		}
	}
	close(release)
	for range 2 {
		designOK(t, <-done)
	}
	if got := f.observe(t).EstimatedUSD; got != 2 {
		t.Fatal("in-flight usage lost", got)
	}
	if _, err := f.call(ctx); !errors.Is(err, engine.ErrJudgeOff) || f.calls.Load() != 2 {
		t.Fatal("post-flight cap", err, f.calls.Load())
	}
}

func checkJevSnapshot(t *testing.T) {
	f := newJevFixture(t)
	before := f.at
	arrived, release := make(chan struct{}), make(chan struct{})
	f.wire = func(r *http.Request) (*http.Response, error) {
		close(arrived)
		select {
		case <-release:
			return jevResponse(1000000), nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	result := make(chan judgeSnapshot, 1)
	done := make(chan error, 1)
	go func() { snapshot, err := f.call(ctx); result <- snapshot; done <- err }()
	select {
	case <-arrived:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	f.at = f.at.Add(2 * time.Minute)
	*f.judge.settings.USDPerMillionInput = 9
	close(release)
	designOK(t, <-done)
	snapshot := <-result
	f.audit(t, f.projects[0], 1000000, snapshot.JudgeSpend())
	if got := f.observe(t).EstimatedUSD; got != 0 {
		t.Fatal("late audit used completion month", got)
	}
	s, err := store.OpenReadOnly(filepath.Join(f.home, "data", "core.sqlite3"))
	designOK(t, err)
	month, err := s.JevMonth(ctx, before)
	designOK(t, err)
	designOK(t, s.Close())
	if month.EstimatedUSD != 1 || !snapshot.JudgeSpend().At.Equal(before) {
		t.Fatal("in-flight price or posting time changed", month, snapshot.JudgeSpend())
	}
}

type jevWriteContext struct {
	context.Context
	waiting chan struct{}
	until   time.Time
}

func (c jevWriteContext) Deadline() (time.Time, bool) { return c.until, true }
func (c jevWriteContext) Done() <-chan struct{} {
	select {
	case c.waiting <- struct{}{}:
	default:
	}
	return c.Context.Done()
}
func (c jevWriteContext) Err() error {
	if c.Context.Err() != nil {
		return context.DeadlineExceeded
	}
	return nil
}

type jevRecordWait struct {
	f        *jevFixture
	snapshot judgeSnapshot
	cancel   context.CancelFunc
	waiting  chan struct{}
	expiry   chan context.CancelFunc
	result   chan error
	release  func() error
}

func newJevRecordWait(t *testing.T, image bool) *jevRecordWait {
	f := newJevFixture(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	w := &jevRecordWait{f: f, cancel: cancel, waiting: make(chan struct{}, 1), expiry: make(chan context.CancelFunc, 1), result: make(chan error, 1)}
	f.judge.withTimeout = func(parent context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
		if limit <= 0 || parent.Err() != nil || parent.Done() != nil {
			t.Error("record must have a finite, caller-independent lifetime", limit, parent.Err())
		}
		writing, end := context.WithCancel(parent)
		w.expiry <- end
		return jevWriteContext{Context: writing, waiting: w.waiting, until: f.at.Add(limit)}, end
	}
	locked := make(chan func() error, 1)
	f.wire = func(r *http.Request) (*http.Response, error) {
		release, err := codex.LockFile(r.Context(), filepath.Join(f.home, "data", "core.sqlite3.jev.lock"))
		locked <- release
		if err != nil {
			return nil, err
		}
		return jevResponse(1000000), nil
	}
	finished := make(chan struct{})
	j, _ := f.judge.Snapshot()
	w.snapshot = j.(judgeSnapshot)
	go func() {
		defer close(finished)
		images := map[string]codex.JudgeImage(nil)
		if image {
			images = map[string]codex.JudgeImage{"shot": {Format: "png", Data: []byte("png")}}
		}
		_, _, err := w.snapshot.NoulsImages(ctx, "state", images, []codex.JudgeQuestion{{ID: "q"}})
		w.result <- err
	}()
	select {
	case w.release = <-locked:
	case err := <-w.result:
		t.Fatal("call ended before lock acquisition", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	t.Cleanup(func() {
		cancel()
		if w.release != nil {
			if err := w.release(); err != nil {
				t.Error(err)
			}
		}
		<-finished
	})
	return w
}

func checkJevRecordWait(t *testing.T, cancelCaller, expire, image bool) {
	w := newJevRecordWait(t, image)
	ctx := contractContext(t)
	select {
	case <-w.waiting:
	case err := <-w.result:
		t.Fatal("record did not wait on the real lock", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if cancelCaller {
		w.cancel()
	}
	var wantErr error
	if expire {
		wantErr = context.DeadlineExceeded
		(<-w.expiry)()
	} else {
		designOK(t, w.release())
		w.release = nil
	}
	var err error
	select {
	case err = <-w.result:
	case <-ctx.Done():
		t.Fatal("record kept the call waiting", ctx.Err())
	}
	checkJevRecordResult(t, w, err, wantErr)
}

func checkJevRecordResult(t *testing.T, w *jevRecordWait, err, wantErr error) {
	if !errors.Is(err, wantErr) || errors.Is(err, engine.ErrJudgeOff) || w.f.calls.Load() != 1 {
		t.Fatal("record failure retried, hidden or misclassified", err, w.f.calls.Load())
	}
	spend := w.snapshot.JudgeSpend()
	if spend == nil || spend.Key == "" || !spend.At.Equal(w.f.at) || spend.EstimatedUSD != 1 {
		t.Fatal("record wait lost cost metadata", spend)
	}
	if w.release != nil {
		designOK(t, w.release())
		w.release = nil
	}
	w.f.audit(t, w.f.projects[0], 1000000, spend)
	if got := w.f.observe(t).EstimatedUSD; got != 1 {
		t.Fatal("audit did not fill timed-out recording", got)
	}
}

func checkJevUnauthorized(t *testing.T, revision string, err error) {
	var keyed interface{ KeyRevision() string }
	var status *codex.JudgeStatusError
	if !errors.As(err, &status) || status.Status != 401 || !errors.As(err, &keyed) || keyed.KeyRevision() != revision {
		t.Fatal("401 identity lost", err)
	}
}

func checkJevErrors(t *testing.T) {
	for _, kind := range []string{"registry", "audit", "401", "cancel", "retry"} {
		t.Run(kind, func(t *testing.T) {
			f := newJevFixture(t)
			switch kind {
			case "registry":
				writeTestFile(t, filepath.Join(f.home, "projects.json"), `broken`)
			case "audit":
				broken := t.TempDir()
				writeTestFile(t, filepath.Join(broken, ".theora", "data", "core.sqlite3"), "not a database")
				writeTestFile(t, filepath.Join(f.home, "projects.json"), string(mustJSON(t, []projectEntry{{Name: "broken", Path: broken}})))
			case "401":
				f.wire = func(r *http.Request) (*http.Response, error) {
					response := jevResponse(0)
					response.StatusCode = 401
					return response, nil
				}
			case "retry":
				f.wire = func(r *http.Request) (*http.Response, error) {
					if f.calls.Load() == 1 {
						return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"answers":{},"usage":{"input_tokens":1000000}}`))}, nil
					}
					return jevResponse(1000000), nil
				}
			}
			ctx, cancel := context.WithCancel(contractContext(t))
			if kind == "cancel" {
				cancel()
			}
			defer cancel()
			_, err := f.call(ctx)
			if kind == "retry" {
				designOK(t, err)
				if f.calls.Load() != 2 || f.observe(t).EstimatedUSD != 2 {
					t.Fatal("retry usage lost", f.calls.Load())
				}
				return
			}
			if err == nil {
				t.Fatal("error hidden", kind)
			}
			want := int32(0)
			if kind == "401" {
				want = 1
			}
			if f.calls.Load() != want {
				t.Fatal("unexpected transmission", kind, f.calls.Load())
			}
			if kind == "401" {
				checkJevUnauthorized(t, f.judge.Revision(), err)
			}
		})
	}
}
