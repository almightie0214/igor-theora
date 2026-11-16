package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestJevCalls(t *testing.T) {
	t.Run("PC sum and cap", checkJevPC)
	t.Run("in flight", checkJevFlight)
	t.Run("errors", checkJevErrors)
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
	for _, name := range []string{"alpha", "beta", "home"} {
		root := t.TempDir()
		if name == "home" {
			root = filepath.Dir(home)
		}
		s, err := store.Open(filepath.Join(root, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		t.Cleanup(func() { designOK(t, s.Close()) })
		f.projects = append(f.projects, s)
		f.paths = append(f.paths, root)
		entries = append(entries, projectEntry{Name: name, Path: root})
	}
	entries = append(entries, projectEntry{Name: "alpha again", Path: f.paths[0]})
	writeTestFile(t, filepath.Join(home, "projects.json"), string(mustJSON(t, entries)))
	return f
}

func jevResponse(tokens int) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"answers":{"q":{"noul":0.8}},"usage":{"input_tokens":%d,"output_tokens":3}}`, tokens)))}
}

func (f *jevFixture) usage(t *testing.T, s *store.Store, tokens int64) {
	usd := f.judge.settings.Cost(tokens)
	designOK(t, s.AddJudgeCall(contractContext(t), store.JudgeCall{At: f.at, Purpose: "memory", Provider: "typesafe", Model: "jev-preview", Input: new(int64(tokens)), EstimatedUSD: &usd}))
}

func (f *jevFixture) month(t *testing.T) float64 {
	total, err := jevMonth(contractContext(t), f.home, f.at)
	designOK(t, err)
	return total
}

func (f *jevFixture) call(ctx context.Context) ([]codex.RequestUsage, error) {
	j, _ := f.judge.Snapshot()
	_, usage, err := j.Nouls(ctx, "state", []codex.JudgeQuestion{{ID: "q"}})
	return usage, err
}

func checkJevPC(t *testing.T) {
	f := newJevFixture(t)
	f.usage(t, f.projects[0], 1000000)
	f.usage(t, f.projects[1], 1000000)
	f.usage(t, f.projects[2], 500000)
	if !f.judge.Ready() || !f.judge.Supports("uicheck") {
		t.Fatal("prepared Jev is not ready")
	}
	usage, err := f.call(contractContext(t))
	designOK(t, err)
	f.usage(t, f.projects[0], int64(codex.ReportedInput(usage)))
	if got := f.month(t); got != 3.5 {
		t.Fatal("registered projects and call", got)
	}
	for _, tokens := range []int64{500000, 1000000} {
		f.at = f.at.Add(time.Second)
		f.usage(t, f.projects[0], tokens)
	}
	if got := f.month(t); got != 5 {
		t.Fatal("project usage", got)
	}
	if _, err := f.call(contractContext(t)); !errors.Is(err, engine.ErrJudgeOff) || f.calls.Load() != 1 {
		t.Fatal("PC cap sent a request", err, f.calls.Load())
	}
	row := consoleRow{}
	spend, err := judgeSpend(contractContext(t), f.projects[0], f.judge.settings, f.at)
	designOK(t, err)
	judgePCMonth(f.judge.settings, spend, row)
	if row["pc_month_cost"] != "$5.0000" || row["percent"] != float64(100) || row["status"] != "한도 도달" {
		t.Fatal("PC month display", row)
	}
	price := 9.0
	f.judge.settings.USDPerMillionInput = &price
	if got := f.month(t); got != 5 {
		t.Fatal("stored usage repriced", got)
	}
	writeTestFile(t, filepath.Join(f.home, "projects.json"), `[]`)
	if got := f.month(t); got != 0 {
		t.Fatal("removed project still counted", got)
	}
	f.at = f.at.AddDate(0, 1, 0)
	f.judge.settings.MonthlyUSDCap = 0
	_, err = f.call(contractContext(t))
	designOK(t, err)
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
	done := make(chan error, 2)
	var joined sync.WaitGroup
	defer awaitGroup(t, &joined)
	defer cancel()
	releaseCalls := sync.OnceFunc(func() { close(release) })
	defer releaseCalls()
	for range 2 {
		joined.Add(1)
		go func() { defer joined.Done(); _, err := f.call(ctx); done <- err }()
	}
	for range 2 {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("network held a transaction", ctx.Err())
		}
	}
	releaseCalls()
	for range 2 {
		designOK(t, awaitSignal(t, done))
		f.usage(t, f.projects[0], 1000000)
	}
	if got := f.month(t); got != 2 {
		t.Fatal("in-flight usage lost", got)
	}
	if _, err := f.call(ctx); !errors.Is(err, engine.ErrJudgeOff) || f.calls.Load() != 2 {
		t.Fatal("post-flight cap", err, f.calls.Load())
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
	for _, kind := range []string{"registry", "database", "401", "cancel", "retry"} {
		t.Run(kind, func(t *testing.T) {
			f := newJevFixture(t)
			switch kind {
			case "registry":
				writeTestFile(t, filepath.Join(f.home, "projects.json"), `broken`)
			case "database":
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
			usage, err := f.call(ctx)
			if kind == "retry" {
				designOK(t, err)
				if f.calls.Load() != 2 || codex.ReportedInput(usage) != 2000000 {
					t.Fatal("retry usage lost", f.calls.Load(), usage)
				}
				return
			}
			if err == nil {
				t.Fatal("error hidden", kind)
			}
			want := map[string]int32{"401": 1}[kind]
			if f.calls.Load() != want {
				t.Fatal("unexpected transmission", kind, f.calls.Load())
			}
			if kind == "registry" || kind == "database" {
				if !errors.Is(err, engine.ErrJudgeOff) {
					t.Fatal("read failure did not disable judging", err)
				}
			}
			if kind == "401" {
				checkJevUnauthorized(t, f.judge.Revision(), err)
			}
		})
	}
}
