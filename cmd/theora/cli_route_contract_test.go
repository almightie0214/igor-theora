package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCLIRoute(t *testing.T) {
	t.Run("selection", checkCLISelection)
	t.Run("failures", checkCLIRouteFailures)
	t.Run("settingsAndInstall", checkCLISettingsInstall)
	t.Run("HTTPFailures", checkCLIHTTPFailures)
	t.Run("stderrTail", checkCLIRouteStderr)
	t.Run("targetCooldown", checkCLITargetCooldown)
	t.Run("partialFailedUsage", checkCLIRoutePartialUsage)
	t.Run("HTTPFailedUsage", checkCLIRouteHTTPUsage)
}

func cliRoutePATH(t *testing.T, connected bool) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".EXE")
	if connected {
		cliRouteInstall(t, dir)
	}
	return dir
}

func cliRouteInstall(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"claude", "claude.exe", "agy", "agy.exe"} {
		designOK(t, os.WriteFile(filepath.Join(dir, name), nil, 0700))
	}
}

// Each launch consumes a real stream-json user line before replying over the pipes.
type routePeer struct {
	t            *testing.T
	mode         string
	rejectTarget string
	starts       int
	reset        time.Time
}

func (p *routePeer) start(_ context.Context, _ string, argv, _ []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	p.starts++
	model, effort := slices.Index(argv, "--model"), slices.Index(argv, "--effort")
	mode := p.mode
	if argv[0] != "claude" || !slices.Contains(argv, "--safe-mode") || model < 0 || model+1 >= len(argv) || effort < 0 || effort+1 >= len(argv) {
		p.t.Errorf("wrong CLI argv %v", argv)
	} else if argv[model+1]+"/"+argv[effort+1] == p.rejectTarget {
		mode = "model"
	}
	in, input := io.Pipe()
	output, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		defer out.Close()
		var user map[string]any
		err := json.NewDecoder(in).Decode(&user)
		if err == nil && user["type"] != "user" {
			err = errors.New("not a user stream-json line")
		}
		if err == nil {
			err = p.reply(out, mode)
		}
		done <- err
	}()
	var once sync.Once
	stop := func() error {
		once.Do(func() {
			input.Close()
			output.Close()
			in.Close()
			out.Close()
			if err := <-done; err != nil && !errors.Is(err, io.ErrClosedPipe) {
				p.t.Errorf("fake CLI: %v", err)
			}
		})
		return nil
	}
	return input, output, stop, nil
}

func (p *routePeer) reply(out io.Writer, mode string) error {
	fmt.Fprintln(out, `{"type":"system","subtype":"init","session_id":"route-session","model":"claude-sonnet-actual"}`)
	switch mode {
	case "model":
		fmt.Fprintln(out, `{"type":"assistant","error":"model_not_found","message":{"content":[]}}`)
	case "unavailable":
		fmt.Fprintln(out, `{"type":"assistant","error":"authentication_failed","message":{"content":[]}}`)
	case "quota":
		fmt.Fprintf(out, "{\"type\":\"rate_limit_event\",\"rate_limit_info\":{\"status\":\"rejected\",\"unifiedWindows\":{\"five_hour\":{\"utilization\":1,\"resetsAt\":%d}}}}\n", p.reset.Unix())
	case "partial":
		return routePartialReply(out)
	}
	answer := "route answer"
	if mode == "model" {
		answer = "fixture rejected this model and effort"
	}
	_, err := fmt.Fprintf(out, "{\"type\":\"result\",\"is_error\":%t,\"result\":%q,\"usage\":{\"input_tokens\":3,\"cache_read_input_tokens\":4,\"cache_creation_input_tokens\":5,\"output_tokens\":6}}\n", mode != "", answer)
	return err
}

func routePartialReply(out io.Writer) error {
	_, err := io.WriteString(out, `{"type":"assistant","message":{"id":"msg_route","content":[{"type":"thinking","thinking":"working"}],"usage":{"input_tokens":3,"cache_read_input_tokens":4,"cache_creation_input_tokens":5,"output_tokens":1}}}
{"type":"assistant","message":{"id":"msg_route","content":[{"type":"tool_use","id":"toolu_route","name":"Read","input":{"file_path":"demo.txt"}}],"usage":{"input_tokens":3,"cache_read_input_tokens":4,"cache_creation_input_tokens":5,"output_tokens":1}}}
`)
	return err
}

func cliRouteProvider(t *testing.T, status int) (*fileProvider, *routePeer, *int) {
	t.Helper()
	calls := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `{"models":[]}`)
			return
		}
		*calls++
		if status != 200 {
			w.WriteHeader(status)
			fmt.Fprint(w, "fixture rejection")
			return
		}
		sendCompleted(w)
	}))
	t.Cleanup(srv.Close)
	p := newFailureCauseProvider(t, srv.URL, true)
	designOK(t, os.Remove(p.files["codex-2"].path))
	file := p.files["codex"]
	opts := codex.CodexOptions(file.auth)
	opts.URL, opts.CatalogURL, opts.NoRefresh = srv.URL+"/model", srv.URL+"/models", true
	file.current = codex.NewClient(file.auth, opts)
	peer := &routePeer{t: t, reset: p.now().Add(time.Hour)}
	p.cli["claudecode"].StartAgent = peer.start
	return p, peer, calls
}

func cliRouteRequest() codex.Request {
	return codex.Request{Provider: "claudecode", Model: "sonnet", Effort: "high", CacheKey: "route-cache", RunID: "route-run",
		Items:    []codex.Item{{Kind: "message", Role: "user", Text: "route question"}},
		Fallback: []codex.Target{{Provider: "codex", Model: "http-model", Effort: "high"}}}
}

func checkCLISelection(t *testing.T) {
	for _, connected := range []bool{true, false} {
		t.Run(fmt.Sprint(connected), func(t *testing.T) {
			p, peer, calls := cliRouteProvider(t, 200)
			path := cliRoutePATH(t, connected)
			var logs bytes.Buffer
			p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			// A successful wake listener makes spurious switches observable without polling.
			port, err := openWakePort("127.0.0.1:0")
			designOK(t, err)
			p.wake = port.listener.Addr().String()
			var wakes atomic.Int32
			go port.serve(func() { wakes.Add(1) })
			defer port.close()
			req := cliRouteRequest()
			want := "codex"
			if connected {
				want = "claudecode"
			}
			for range 2 {
				resp, err := p.Complete(t.Context(), req)
				assertRouteDestination(t, resp, err, want)
			}
			if strings.Contains(logs.String(), "provider model switch") || strings.Contains(logs.String(), "provider account switch") {
				t.Fatal("same target switched", logs.String())
			}
			assertRouteWakes(t, p.wake, &wakes, 1)
			if connected {
				checkCLIRouteSwitch(t, p, path, &logs)
				assertRouteWakes(t, p.wake, &wakes, 3)
				if peer.starts != 2 || *calls != 1 {
					t.Fatal("wrong route", peer.starts, *calls)
				}
			} else if peer.starts != 0 || *calls != 2 {
				t.Fatal("wrong route", peer.starts, *calls)
			}
		})
	}
}

func checkCLIRouteFailures(t *testing.T) {
	for _, mode := range []string{"model", "quota", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			p, peer, calls := cliRouteProvider(t, 200)
			cliRoutePATH(t, true)
			peer.mode = mode
			req := cliRouteRequest()
			resp, err := p.Complete(t.Context(), req)
			if mode == "unavailable" {
				if !errors.Is(err, codex.ErrProviderUnavailable) || *calls != 0 {
					t.Fatal(resp, err, *calls)
				}
			} else if err != nil || resp.Account != "codex" {
				t.Fatal(resp, err)
			}
			assertCLIRouteTried(t, resp)
			output := int64(6)
			checkCLITriedStored(t, resp.Tried, p.now(), &output)
			if mode == "unavailable" {
				return
			}
			checkCLICooldown(t, p, peer, calls)
		})
	}
}

func checkCLICooldown(t *testing.T, p *fileProvider, peer *routePeer, calls *int) {
	req := cliRouteRequest()
	if peer.mode == "quota" && len(p.quotas["claudecode"].Windows) != 1 {
		t.Fatal("quota not saved")
	}
	resp, err := p.Complete(t.Context(), req)
	if err != nil || resp.Account != "codex" || peer.starts != 1 || *calls != 2 || len(resp.Tried) != 0 {
		t.Fatal("cooldown lost", resp, err, peer.starts, *calls)
	}
	now := p.now().Add(time.Hour)
	p.now = func() time.Time { return now }
	peer.mode = ""
	resp, err = p.Complete(t.Context(), req)
	if err != nil || resp.Account != "claudecode" || peer.starts != 2 {
		t.Fatal("cooldown not released", resp, err)
	}
}

func checkCLITargetCooldown(t *testing.T) {
	for _, alternate := range []codex.Target{
		{Provider: "claudecode", Model: "haiku", Effort: "high"},
		{Provider: "claudecode", Model: "sonnet", Effort: "low"},
	} {
		t.Run(alternate.Model+"/"+alternate.Effort, func(t *testing.T) {
			p, peer, calls := cliRouteProvider(t, 200)
			cliRoutePATH(t, true)
			peer.rejectTarget = "sonnet/high"
			req := cliRouteRequest()
			req.Fallback = []codex.Target{alternate}
			for _, n := range []struct{ starts, tried int }{{2, 1}, {3, 0}} {
				resp, err := p.Complete(t.Context(), req)
				if err != nil || resp.Account != "claudecode" || resp.Model != alternate.Model || resp.Effort != alternate.Effort || peer.starts != n.starts || len(resp.Tried) != n.tried {
					t.Fatal("alternate target did not remain eligible", resp, err, peer.starts)
				}
			}
			p.resetAccountState()
			req.Fallback = nil
			until := p.now().Add(time.Hour)
			p.now = func() time.Time { return until.Add(-time.Nanosecond) }
			resp, err := p.Complete(t.Context(), req)
			assertRouteExhaustion(t, err, until)
			if len(resp.Tried) != 0 || peer.starts != 3 {
				t.Fatal("unexpired cooldown did not survive restart", resp, peer.starts)
			}
			p.now = func() time.Time { return until }
			peer.rejectTarget = ""
			resp, err = p.Complete(t.Context(), req)
			if err != nil || resp.Model != req.Model || resp.Effort != req.Effort || peer.starts != 4 || *calls != 0 {
				t.Fatal("target not eligible at expiry", resp, err, peer.starts, *calls)
			}
		})
	}
	t.Run("errorPriority", checkCLICooldownErrors)
}

func checkCLICooldownErrors(t *testing.T) {
	p, peer, calls := cliRouteProvider(t, 200)
	path := cliRoutePATH(t, true)
	for _, name := range []string{"agy", "agy.exe"} {
		designOK(t, os.Remove(filepath.Join(path, name)))
	}
	peer.rejectTarget = "sonnet/high"
	req := cliRouteRequest()
	req.Fallback = []codex.Target{{Provider: "agy", Model: "uninstalled", Effort: "high"}}
	resp, err := p.Complete(t.Context(), req)
	assertRouteExhaustion(t, err, p.now().Add(time.Hour))
	assertCLIRouteTried(t, resp)
	p.saveQuota(t.Context(), "claudecode", codex.Quota{Windows: []codex.QuotaWindow{{Label: "5h", UsedPercent: 100, ResetsAt: p.now().Add(2 * time.Hour)}}})
	resp, err = p.Complete(t.Context(), req)
	var quota *codex.ErrQuotaReached
	if !errors.As(err, &quota) || len(quota.Quota.Windows) != 1 || len(resp.Tried) != 0 || peer.starts != 1 || *calls != 0 {
		t.Fatal("quota did not take precedence over cooldown and missing CLI", resp, err, peer.starts, *calls)
	}
}

func assertRouteExhaustion(t *testing.T, err error, until time.Time) {
	t.Helper()
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &exhausted) || !errors.Is(err, codex.ErrProviderUnavailable) || !exhausted.Until.Equal(until) {
		t.Fatal("wrong exhaustion classification or expiry", err)
	}
	for _, fragment := range []string{"claudecode/sonnet", `effort "high"`, "fixture rejected this model and effort", "correct model/effort"} {
		if !strings.Contains(exhausted.Error(), fragment) {
			t.Fatalf("exhaustion diagnostic missing %q: %v", fragment, exhausted)
		}
	}
}

func checkCLIRoutePartialUsage(t *testing.T) {
	p, peer, calls := cliRouteProvider(t, 200)
	cliRoutePATH(t, true)
	peer.mode = "partial"
	resp, err := p.Complete(t.Context(), cliRouteRequest())
	if !errors.Is(err, codex.ErrProviderUnavailable) || len(resp.Tried) != 1 || peer.starts != 1 || *calls != 0 {
		t.Fatal("incomplete turn was replayed or not counted once", resp, err, peer.starts, *calls)
	}
	tried := resp.Tried[0]
	if tried.Provider != "claudecode" || tried.Model != "sonnet" || tried.Account != "claudecode" || tried.Usage.Input != 12 || !tried.Usage.Known.Input || tried.Usage.CachedInput != 4 || !tried.Usage.Known.CachedInput || tried.Usage.Output != 0 || tried.Usage.Known.Output {
		t.Fatal("wrong partial usage", tried)
	}
	checkCLITriedStored(t, resp.Tried, p.now(), nil)
}

func assertCLIRouteTried(t *testing.T, resp codex.Response) {
	t.Helper()
	if len(resp.Tried) != 1 {
		t.Fatal("failed response not counted once", resp)
	}
	got := resp.Tried[0]
	if got.Provider != "claudecode" || got.Account != "claudecode" || got.Model != "sonnet" || got.Usage.Input != 12 || got.Usage.CachedInput != 4 || got.Usage.Output != 6 {
		t.Fatal(got)
	}
}

func checkCLITriedStored(t *testing.T, tried []codex.Tried, at time.Time, wantOutput *int64) {
	t.Helper()
	s := homeQuotaStore(t)
	run, err := s.StartRun(t.Context(), store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Attempt: 1, Round: 1, StartedAt: at})
	designOK(t, err)
	designOK(t, s.AppendEvent(t.Context(), run, "note", string(mustJSON(t, map[string]any{"provider_tried": tried})), at))
	var rows []store.UsageSample
	designOK(t, s.UsageSamples(t.Context(), nil, nil, func(row store.UsageSample) error { rows = append(rows, row); return nil }))
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	row := rows[0]
	if row.RequestKind != "tried" || row.Provider == nil || *row.Provider != "claudecode" || row.Account == nil || *row.Account != "claudecode" || row.Model == nil || *row.Model != "sonnet" {
		t.Fatal(row)
	}
	if row.Usage.Input == nil || *row.Usage.Input != 12 || row.Usage.CachedInput == nil || *row.Usage.CachedInput != 4 {
		t.Fatalf("wrong stored input: %+v", row.Usage)
	}
	if !reflect.DeepEqual(row.Usage.Output, wantOutput) {
		t.Fatalf("wrong stored output: %+v", row.Usage)
	}
}

func checkCLISettingsInstall(t *testing.T) {
	for _, order := range []string{"httpFirst", "cliFirst", "cliOnly"} {
		t.Run(order, func(t *testing.T) {
			p, peer, calls := cliRouteProvider(t, 401)
			path := cliRoutePATH(t, false)
			cfg := cliRouteConfig(order)
			available := roleProviders(t.Context(), p.client)
			if !available["claudecode"] {
				t.Fatal("CLI filtered by missing binary")
			}
			roles, err := runRoles(t.Context(), cfg.Roles, cfg.Models, available, liveRoleWindows(t.Context(), p.clientForRoute(t)), p.logger)
			designOK(t, err)
			data := mustJSON(t, map[string]any{"roles": cfg.Roles, "models": cfg.Models})
			writeTestFile(t, settingsPath(), string(data))
			reader := newSettingsReader(p.logger, p.client)
			settings, _, err := reader.reload(t.Context())
			designOK(t, err)
			if !reflect.DeepEqual(roles, settings.Roles) {
				t.Fatal("reload changed chain", roles, settings.Roles)
			}
			targets := append([]codex.Target{{Provider: roles.Implementer.Provider, Model: roles.Implementer.Model, Effort: roles.Implementer.Effort}}, roles.Implementer.Fallback...)
			found := false
			for _, target := range targets {
				found = found || target.Provider == "claudecode"
			}
			if !found {
				t.Fatal("CLI target removed", targets)
			}
			req := cliRouteRequest()
			req.Provider, req.Model, req.Effort = targets[0].Provider, targets[0].Model, targets[0].Effort
			req.Fallback = targets[1:]
			_, err = p.Complete(t.Context(), req)
			var rejected *codex.ErrProviderRejected
			if !errors.Is(err, codex.ErrProviderUnavailable) || errors.As(err, &rejected) || !strings.Contains(err.Error(), "binary missing") {
				t.Fatal(err)
			}
			if order == "cliOnly" && *calls != 0 {
				t.Fatal("CLI-only sent HTTP")
			}
			cliRouteInstall(t, path)
			resp, err := p.Complete(t.Context(), req)
			if err != nil || resp.Account != "claudecode" || peer.starts != 1 {
				t.Fatal("install did not recover without reload", resp, err)
			}
		})
	}
}

func cliRouteConfig(order string) config.Config {
	cfg := config.Default("", "")
	cli := config.Role{Provider: "claudecode", Model: "sonnet", Effort: "high"}
	httpRole := config.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
	role := cli
	switch order {
	case "httpFirst":
		role = httpRole
		role.Fallback = []config.Role{cli}
	case "cliFirst":
		role.Fallback = []config.Role{httpRole}
	}
	cfg.Roles = config.Roles{Implementer: role, Reviewer: cli}
	cfg.Models = config.Models{Shown: []string{"claudecode:sonnet"}, Capabilities: map[string]config.ModelCapability{"claudecode:sonnet": {ContextTokens: 200000}}}
	return cfg
}

// A query response fences earlier accepted connections; the query itself wakes once.
func assertRouteWakes(t *testing.T, address string, wakes *atomic.Int32, want int32) {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	designOK(t, err)
	defer conn.Close()
	if deadline, ok := contractDeadline(t); ok {
		designOK(t, conn.SetDeadline(deadline))
	}
	_, err = io.WriteString(conn, "?judge\n")
	designOK(t, err)
	var reply judgeReading
	designOK(t, json.NewDecoder(conn).Decode(&reply))
	if wakes.Load() != want {
		t.Fatal("unexpected wakes", wakes.Load(), want)
	}
}

func assertRouteDestination(t *testing.T, resp codex.Response, err error, want string) {
	t.Helper()
	if err != nil || resp.Provider != want || resp.Account != want {
		t.Fatal(resp, err)
	}
	if want == "claudecode" && (resp.Model != "sonnet" || !reflect.DeepEqual(resp.Served, []string{"claude-sonnet-actual"})) {
		t.Fatal("target/served identity", resp)
	}
}

func checkCLIRouteSwitch(t *testing.T, p *fileProvider, path string, logs *bytes.Buffer) {
	for _, name := range []string{"claude", "claude.exe"} {
		designOK(t, os.Remove(filepath.Join(path, name)))
	}
	resp, err := p.Complete(t.Context(), cliRouteRequest())
	assertRouteDestination(t, resp, err, "codex")
	if strings.Count(logs.String(), `"msg":"provider model switch"`) != 1 || !strings.Contains(logs.String(), "claudecode/sonnet@claudecode") {
		t.Fatal(logs.String())
	}
}

func (p *fileProvider) clientForRoute(t *testing.T) func(string) (*codex.Client, error) {
	return func(name string) (*codex.Client, error) {
		if slices.Contains(config.CLIProviders, name) {
			t.Error("CLI live catalog requested")
		}
		return nil, errors.New("offline catalog")
	}
}

func checkCLIHTTPFailures(t *testing.T) {
	p, _, _ := cliRouteProvider(t, 401)
	cliRoutePATH(t, false)
	req := cliRouteRequest()
	req.Provider, req.Model, req.Fallback = "codex", "http-model", nil
	resp, err := p.Complete(t.Context(), req)
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) || len(resp.Tried) != 0 {
		t.Fatal("HTTP rejection changed", resp, err)
	}
	role := config.Role{Provider: "claudecode", Model: "sonnet", Effort: "high", Fallback: []config.Role{{Provider: "xai", Model: "missing", Effort: "high"}}}
	filtered := availableRoles(config.Roles{Implementer: role}, roleProviders(t.Context(), p.client))
	if filtered.Implementer.Provider != "claudecode" || len(filtered.Implementer.Fallback) != 0 {
		t.Fatal("availability changed", filtered)
	}
	// A transport error without a failed response must not invent a tried usage row.
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	file := p.files["codex"]
	opts := codex.CodexOptions(file.auth)
	opts.URL, opts.NoRefresh = closed.URL, true
	opts.Wait = func(context.Context, time.Duration) error { return nil }
	file.current = codex.NewClient(file.auth, opts)
	delete(p.state.Accounts, "codex")
	resp, err = p.Complete(t.Context(), req)
	if err == nil || len(resp.Tried) != 0 {
		t.Fatal("transport invented usage", resp, err)
	}
}

func checkCLIRouteHTTPUsage(t *testing.T) {
	p, _, _ := cliRouteProvider(t, 200)
	cliRoutePATH(t, false)
	file := p.files["codex"]
	// Inject an HTTP decoder failure with usage at a local endpoint.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { sendCompleted(w) }))
	defer srv.Close()
	opts := codex.CodexOptions(file.auth)
	opts.URL, opts.NoRefresh = srv.URL, true
	opts.Decode = func(io.Reader, codex.StreamObserver) (codex.Response, error) {
		return codex.Response{Status: "failed", Usage: codex.Usage{Input: 17, Known: codex.UsageKnown{Input: true}}}, codex.ErrProviderUnavailable
	}
	file.current = codex.NewClient(file.auth, opts)
	req := cliRouteRequest()
	req.Provider, req.Model, req.Fallback = "codex", "http-model", nil
	resp, err := p.Complete(t.Context(), req)
	if !errors.Is(err, codex.ErrProviderUnavailable) || len(resp.Tried) != 1 {
		t.Fatal(resp, err)
	}
	got := resp.Tried[0]
	if got.Provider != "codex" || got.Account != "codex" || got.Model != "http-model" || got.Usage.Input != 17 || !got.Usage.Known.Input {
		t.Fatal(got)
	}
}

func checkCLIRouteStderr(t *testing.T) {
	var tail cliStderr
	for _, text := range []string{"obsolete", strings.Repeat("a", 64<<10), "tail-marker"} {
		n, err := tail.Write([]byte(text))
		if err != nil || n != len(text) {
			t.Fatal(n, err)
		}
	}
	if len(tail.data) != 64<<10 || strings.Contains(string(tail.data), "obsolete") || !strings.HasSuffix(string(tail.data), "tail-marker") {
		t.Fatal("stderr tail not bounded")
	}
}
