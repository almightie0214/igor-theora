package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestConsultAuthUsesDesignerRole(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"error", "failed", "incomplete"} {
		for _, changed := range []string{"claude", "xai"} {
			t.Run(status+"/"+changed, func(t *testing.T) {
				t.Parallel()
				f := newConsultFixture(t)
				blockForMaestro(f, "t1")
				m := consultStep(t, f, "automatic")
				stamp := f.clock.Now()
				for _, provider := range []string{"codex", "claude", "xai"} {
					setAuthFileTime(t, f.dir, provider, stamp)
				}
				f.provider.set("t1/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					if req.Provider != "claude" || len(req.Fallback) != 1 || req.Fallback[0].Provider != "xai" {
						t.Error("consult lost designer provider list", req.Provider, req.Fallback)
					}
					if status == "error" {
						return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "designer rejected"}
					}
					return codex.Response{Status: status, Error: "designer rejected"}, nil
				})
				c := consultStep(t, f, "consult")
				if c.Failure != graph.ProviderRejected || f.e.canStart() {
					t.Fatal("consult rejection did not pause admission", c)
				}
				if paused := readState(t, f).AuthPaused; paused == nil || paused.Provider != "claude" {
					t.Fatal("pause did not identify designer provider", paused)
				}
				setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
				if f.e.canStart() {
					t.Fatal("Maestro credentials lifted consult pause")
				}
				setAuthFileTime(t, f.dir, changed, stamp.Add(2*time.Hour))
				if !f.e.canStart() {
					t.Fatal("designer credentials did not lift consult pause")
				}
				f.provider.set("t1/designer", consultReply)
				next := consultStep(t, f, "consult")
				checkConsultTrigger(t, f, next, "consult", m.ID)
				// A subsequent ordinary Maestro pause must not inherit the consult list.
				f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "Maestro rejected"}
				})
				consultStep(t, f, "message")
				setAuthFileTime(t, f.dir, changed, stamp.Add(3*time.Hour))
				if f.e.canStart() {
					t.Fatal("designer auth list leaked into Maestro pause")
				}
				setAuthFileTime(t, f.dir, "codex", stamp.Add(4*time.Hour))
				if !f.e.canStart() {
					t.Fatal("Maestro credentials did not lift its own pause")
				}
			})
		}
	}
}

func TestE2EProviderUnavailableBacksOffWithoutConsumingAttempt(t *testing.T) {
	// Sequential: Outages share a backoff counter; later delays depend on earlier failures.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n < 3 || n == 4 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		if n == 3 {
			return response(toolCall("read_file", map[string]any{"path": "base.txt"})), nil
		}
		return writeSubmit("t1.txt", "after outage\n"), nil
	})
	for i, delay := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
		f.until(func() bool {
			return f.provider.count("t1/implementer") == i+1 && f.task("t1").Status == graph.ReadyStatus
		})
		if f.task("t1").Attempt != 1 {
			t.Fatal("outage consumed attempt")
		}
		f.clock.advance(delay - time.Second)
		f.tick()
		if f.provider.count("t1/implementer") != i+1 {
			t.Fatalf("backoff %v ended early", delay)
		}
		f.clock.advance(time.Second)
	}
	f.until(func() bool {
		return f.provider.count("t1/implementer") == 5 && f.task("t1").Status == graph.ReadyStatus
	})
	f.clock.advance(59 * time.Second)
	f.tick()
	if f.provider.count("t1/implementer") != 5 {
		t.Fatal("reset backoff ended early")
	}
	f.clock.advance(time.Second)
	f.done()
	if f.task("t1").Attempt != 1 {
		t.Error("outages changed attempt")
	}
}
func TestE2EProviderAuthFailurePausesNewAttempts(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{"codex", "claude", "xai"} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}}, nil)
			path := filepath.Join(f.dir, ".theora", "config", provider+"-auth.json")
			f.write(".theora/config/"+provider+"-auth.json", "{}\n")
			stamp := f.clock.Now()
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			f.deps.Limits.MaxParallelTasks = 1
			f.deps.Roles.Implementer.Provider = provider
			f.e = New(f.deps)
			f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "refresh failed"}
				}
				return writeSubmit("t1.txt", "authenticated\n"), nil
			})
			f.until(func() bool {
				return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 1
			})
			for range 3 {
				f.clock.advance(time.Hour)
				f.tick()
			}
			if f.provider.count("t1/implementer") != 1 || len(f.runs("t2")) != 0 || f.task("t1").Attempt != 1 {
				t.Fatal("auth failure did not pause admission")
			}
			if strings.Count(f.log.String(), "theora login") != 1 {
				t.Errorf("login guidance not once: %s", f.log.String())
			}
			if !strings.Contains(f.log.String(), "refresh failed") {
				t.Errorf("rejection body missing from WARN: %s", f.log.String())
			}
			stamp = stamp.Add(time.Hour)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			f.done()
			if f.provider.count("t1/implementer") != 2 || f.task("t1").Attempt != 1 || f.task("t2").Status != graph.Done {
				t.Fatalf("%s auth mtime change did not restart admission without consuming attempt", provider)
			}
		})
	}
}

func TestRoleProviderReachesRequest(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Reviewer.Provider = "xai"
	f.e = New(f.deps)
	f.done()
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	seen := map[string]bool{}
	for _, req := range f.provider.requests {
		want := "codex"
		if req.Model == "reviewer" {
			want = "xai"
		}
		if req.Provider != want {
			t.Errorf("%s Request.Provider = %q; want %q", req.Model, req.Provider, want)
		}
		seen[req.Model] = true
	}
	if !seen["implementer"] || !seen["reviewer"] {
		t.Fatalf("missing role requests: %v", seen)
	}
}

func setAuthFileTime(t *testing.T, root, provider string, stamp time.Time) {
	path := filepath.Join(root, ".theora", "config", provider+"-auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func TestAuthWaitsForRejectedProviderFile(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{"xai", "claude", ""} {
		for _, status := range []string{"error", "failed"} {
			t.Run(provider+"/"+status, func(t *testing.T) {
				root, clock := t.TempDir(), newClock()
				name := provider
				if name == "" {
					name = "codex"
				}
				other := "codex"
				if name == other {
					other = "xai"
				}
				stamp := clock.Now()
				setAuthFileTime(t, root, name, stamp)
				setAuthFileTime(t, root, other, stamp.Add(time.Hour))
				p := &testProvider{scripts: map[string]script{}, counts: map[string]int{}}
				p.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
					if status == "failed" {
						return codex.Response{Status: "failed", Error: "refusal"}, nil
					}
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
				})
				e := New(Deps{ProjectPath: root, Clock: clock, Provider: p})
				_, _ = (observedProvider{engine: e, task: "g1/t1", run: 1, stage: "implement"}).Complete(context.Background(), codex.Request{Provider: provider, Model: "implementer", Items: []codex.Item{{Text: "ID: t1"}}})
				if e.authProvider != name || e.canStart() {
					t.Fatal("rejected request did not pause its provider")
				}
				setAuthFileTime(t, root, other, stamp.Add(2*time.Hour))
				if e.canStart() {
					t.Fatal("unrelated auth file lifted pause")
				}
				setAuthFileTime(t, root, name, stamp.Add(-time.Hour))
				if !e.canStart() {
					t.Fatal("changed rejected-provider mtime did not lift pause")
				}
			})
		}
	}
}

func TestAuthTimeWatchesAllAccountFiles(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{"", "codex", "claude", "xai"} {
		t.Run(provider, func(t *testing.T) {
			root, clock := t.TempDir(), newClock()
			name := provider
			if name == "" {
				name = "codex"
			}
			stamp := clock.Now()
			setAccountFileTime(t, root, name+"-auth.json", stamp)
			setAccountFileTime(t, root, name+"-auth-10.json", stamp.Add(time.Hour))
			e := New(Deps{ProjectPath: root, Clock: clock})
			e.stopForAuth("g1/t1", 1, "implement", provider, &codex.ErrProviderRejected{Body: "rejected"})
			if !e.authStamp.Equal(stamp.Add(time.Hour)) || e.canStart() {
				t.Fatal("pause did not watch maximum account mtime")
			}
			setAccountFileTime(t, root, name+"-auth.json", stamp.Add(30*time.Minute))
			if e.canStart() {
				t.Fatal("non-maximum mtime change lifted pause")
			}
			for _, file := range []string{
				"other-auth.json", "other-auth-2.json", name + "-auth.used", name + "-auth-3.used",
				"accounts.json", "login-test.tmp", name + "-auth-3.json.tmp",
				name + "-auth-1.json", name + "-auth-02.json", name + "-auth-bad.json",
				name + "-auth-+2.json", name + "-auth-999999999999999999999999.json",
			} {
				setAccountFileTime(t, root, file, stamp.Add(2*time.Hour))
				if e.canStart() {
					t.Fatalf("%s lifted unrelated pause", file)
				}
			}
			other := "codex"
			if name == "codex" {
				other = "claude"
			}
			setAccountFileTime(t, root, other+"-auth-2.json", stamp.Add(3*time.Hour))
			if e.canStart() {
				t.Fatal("other provider lifted pause")
			}
			setAccountFileTime(t, root, name+"-auth-2.json", stamp.Add(2*time.Hour))
			if !e.canStart() || e.authPaused {
				t.Fatal("new numbered account did not lift pause")
			}
			e.stopForAuth("g1/t1", 2, "implement", provider, &codex.ErrProviderRejected{Body: "rejected"})
			setAccountFileTime(t, root, name+"-auth.json", stamp.Add(4*time.Hour))
			if !e.canStart() {
				t.Fatal("new maximum base account mtime did not lift pause")
			}
		})
	}
}

func setAccountFileTime(t *testing.T, root, file string, stamp time.Time) {
	path := filepath.Join(root, ".theora", "config", file)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func TestAuthMissingRejectedProviderFile(t *testing.T) {
	t.Parallel()
	root, clock := t.TempDir(), newClock()
	e := New(Deps{ProjectPath: root, Clock: clock})
	cause := &codex.ErrProviderRejected{Status: 401, Body: "not logged in"}
	e.providerMu.Lock()
	e.observeAuth("g1/t1", 1, "implement", "xai", cause)
	e.providerMu.Unlock()
	setAuthFileTime(t, root, "codex", clock.Now())
	if e.canStart() {
		t.Fatal("missing rejected-provider file did not keep admission paused")
	}
	setAuthFileTime(t, root, "xai", clock.Now())
	if !e.canStart() {
		t.Fatal("creating rejected-provider file did not lift pause")
	}
	e.providerMu.Lock()
	e.pauseAuth("g1/t1", 1, "implement", cause)
	e.observeAuth("g1/t1", 2, "implement", "xai", cause)
	e.providerMu.Unlock()
	if err := os.Remove(filepath.Join(root, ".theora", "config", "xai-auth.json")); err != nil {
		t.Fatal(err)
	}
	if e.canStart() {
		t.Fatal("deleting credentials lifted pause")
	}
}

func TestAuthDelayedNotificationsDoNotPauseAgain(t *testing.T) {
	t.Parallel()
	root, clock := t.TempDir(), newClock()
	stamp := clock.Now()
	setAuthFileTime(t, root, "xai", stamp)
	e := New(Deps{ProjectPath: root, Clock: clock})
	cause := &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
	e.providerMu.Lock()
	e.observeAuth("g1/t1", 1, "implement", "xai", cause)
	e.observeAuth("g1/t2", 2, "implement", "codex", cause)
	e.providerMu.Unlock()
	setAuthFileTime(t, root, "xai", stamp.Add(time.Hour))
	if !e.canStart() {
		t.Fatal("auth update did not lift pause")
	}
	for _, run := range []int64{2, 1} {
		e.providerMu.Lock()
		e.pauseAuth("g1/task", run, "implement", cause)
		e.providerMu.Unlock()
		if !e.canStart() {
			t.Fatalf("delayed notification for run %d paused admission again", run)
		}
	}
	e.providerMu.Lock()
	defer e.providerMu.Unlock()
	if len(e.authNotified) != 0 {
		t.Fatalf("consumed notifications retained: %v", e.authNotified)
	}
}

func TestE2EAuthNewIncompleteFailurePausesAgain(t *testing.T) {
	// Sequential: The new auth pause depends on lifting the first pause and accumulating incomplete responses.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
		}
		if n < 3 {
			return codex.Response{Status: "incomplete"}, nil
		}
		return writeSubmit("t1.txt", "authenticated\n"), nil
	})
	f.until(func() bool {
		return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 1
	})
	setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
	f.until(func() bool {
		return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 3
	})
	for range 3 {
		f.tick()
	}
	if f.e.canStart() || f.provider.count("t1/implementer") != 3 || f.task("t1").Attempt != 1 {
		t.Fatal("new repeated incomplete failure did not pause admission")
	}
	if strings.Count(f.log.String(), "theora login") != 2 {
		t.Fatalf("new failure did not produce a second pause: %s", f.log.String())
	}
	setAuthFileTime(t, f.dir, "codex", stamp.Add(2*time.Hour))
	f.done()
}

func TestE2EAskUserBlocksAndAnswerContinues(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("ask_user", map[string]any{"question": "Which behavior?", "context": "Two valid choices"})), nil
		}
		requireText(t, requestText(req), "# Operator answer", "Which behavior?", "Use option A")
		return writeSubmit("t1.txt", "option A\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Attempt != 1 || task.BlockedReason != "needs_input: Which behavior?" {
		t.Fatalf("wrong question state: %+v", task)
	}
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "implement")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.db.AppendEvent(f.ctx, run.ID, "note", `{"operator_answer":{"Question":"Which behavior?","Answer":"Use option A"}}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.Answer})
	f.done()
	if f.task("t1").Attempt != 1 {
		t.Fatal("answer consumed attempt")
	}
}
