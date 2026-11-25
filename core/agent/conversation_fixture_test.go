//theora:reads roles/*/** roles/tools.md

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"io"

	"os"
	"path/filepath"

	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

type scriptedExecutor struct {
	git      func([]string) (string, error)
	run      func(context.Context, string, []string, gate.Options) (gate.CommandResult, error)
	gitCalls [][]string
	gitDirs  []string
}

func (e *scriptedExecutor) ReadGit(ctx context.Context, dir string, out io.Writer, argv ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.gitCalls = append(e.gitCalls, append([]string(nil), argv...))
	e.gitDirs = append(e.gitDirs, dir)
	if e.git == nil {
		return fmt.Errorf("unexpected git: %v", argv)
	}
	text, err := e.git(argv)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, text)
	return err
}

func (e *scriptedExecutor) RunCommand(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
	if e.run == nil {
		return gate.CommandResult{}, fmt.Errorf("unexpected command: %v", argv)
	}
	return e.run(ctx, dir, argv, opts)
}

func snapshotExecutor() *scriptedExecutor {
	return &scriptedExecutor{git: func(argv []string) (string, error) {
		switch argv[0] {
		case "status":
			return " M file.txt\n?? new.txt\n", nil
		case "diff":
			return " file.txt | 2 +-\n", nil
		default:
			return "", fmt.Errorf("unexpected git: %s", strings.Join(argv, " "))
		}
	}}
}

func assertAnsweredCalls(t *testing.T, items []codex.Item) {
	counts := make(map[string]int)
	for _, item := range items {
		if item.Kind == "function_call" {
			counts[item.CallID]++
		}
		if item.Kind == "function_call_output" {
			counts[item.CallID]--
		}
	}
	for id, count := range counts {
		if count != 0 {
			t.Fatalf("call %s has %d unanswered invocations", id, count)
		}
	}
}

func readAllOutputPages(t *testing.T, s Spec, id, want string) {
	var all strings.Builder
	offset := 1
	for page := 0; page < 30; page++ {
		out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": id, "offset": offset, "limit": 2000})
		if denied || len(out) > toolOutputLimit || !utf8.ValidString(out) || strings.Contains(out, "[truncated") {
			t.Fatalf("invalid page: bytes=%d denied=%v", len(out), denied)
		}
		_, body, found := strings.Cut(out, "\n")
		if !found || body == "" {
			if all.String() != want {
				t.Fatalf("paged bytes=%d want=%d", all.Len(), len(want))
			}
			return
		}
		for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
			number, content, ok := strings.Cut(line, ": ")
			n, err := strconv.Atoi(number)
			if !ok || err != nil || n != offset {
				t.Fatalf("page has incorrect numbering: %q", number)
			}
			all.WriteString(content)
			offset++
		}
	}
	t.Fatal("paging did not terminate")
}

func assertFailure(t *testing.T, err error, want string) {
	var failure *RunError
	if !errors.As(err, &failure) || failure.Failure != want {
		t.Fatalf("error=%v want=%s", err, want)
	}
}

func (p *queuedProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	// Refused attempts also have model_request events to match.
	req.Items = append([]codex.Item(nil), req.Items...)
	p.requests = append(p.requests, req)
	if p.window > 0 && !CheckpointRequest(req) && req.NeedsWindow > p.window {
		return codex.Response{}, &codex.ErrWindowTooSmall{Provider: req.Provider, Model: req.Model, ContextTokens: p.window}
	}
	if p.before != nil {
		p.before()
	}
	if p.err != nil {
		return codex.Response{}, p.err
	}
	if len(p.responses) == 0 {
		return codex.Response{}, errors.New("response queue exhausted")
	}
	r := p.responses[0]
	p.responses = p.responses[1:]
	return r, nil
}

type queuedProvider struct {
	responses []codex.Response
	requests  []codex.Request
	before    func()
	err       error
	// Summary requests stand in for a wider target in the same chain.
	window int
}

type cacheCase struct {
	primeTTL, secondTTL         string
	primeModel, secondModel     string
	primeAccount, secondAccount string
	primeInput, cached          int
}

func cacheProvider(t *testing.T, p *queuedProvider, tc cacheCase) Provider {
	calls := 0
	return windowProvider(func(req codex.Request) (codex.Response, error) {
		calls++
		r, err := p.Complete(t.Context(), req)
		if err != nil {
			t.Error(err)
			return codex.Response{}, err
		}
		if calls == 1 {
			r.Provider, r.Model, r.Account, r.CacheTTL = "claude", tc.primeModel, tc.primeAccount, tc.primeTTL
			r.Usage = codex.Usage{Input: tc.primeInput, CachedInput: tc.primeInput - 5, CacheWrite5m: 2, CacheWrite1h: 3}
			return r, nil
		}
		r.Provider, r.Model, r.Account, r.CacheTTL = "claude", tc.secondModel, tc.secondAccount, tc.secondTTL
		r.Usage = codex.Usage{Input: tc.primeInput, CachedInput: tc.cached}
		return r, nil
	})
}

func call(name, args string) codex.Item {
	return codex.Item{Kind: "function_call", CallID: name, Name: name, Arguments: args}
}

func response(items ...codex.Item) codex.Response {
	return codex.Response{Status: "completed", Items: items}
}

func testSpec(t *testing.T, replies ...codex.Response) (Spec, *queuedProvider) {
	p := &queuedProvider{responses: replies}
	text := strings.Repeat("contract ", 500)
	harness := filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, harness, "Test harness marker")
	return Spec{executor: &scriptedExecutor{}, Role: "implementer", HarnessContract: harness, RoleContracts: newRoleFiles(t, text), Worktree: t.TempDir(), Instructions: text, Packet: "task", Clock: &fixedClock{}, Provider: p}, p
}

type fixedClock struct {
	at, deadline time.Time
	cancel       context.CancelFunc
}

func (c *fixedClock) Now() time.Time { return c.at }

func (c *fixedClock) WithTimeout(parent context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	c.deadline = c.at.Add(duration)
	c.cancel = cancel
	return ctx, cancel
}

func (c *fixedClock) advance(duration time.Duration) {
	c.at = c.at.Add(duration)
	if c.cancel != nil && !c.at.Before(c.deadline) {
		c.cancel()
	}
}

func ruleDirections(req codex.Request) []string {
	var texts []string
	for _, item := range req.Items {
		if item.Role == "user" && strings.HasPrefix(item.Text, "# Direction check\n\n") {
			texts = append(texts, item.Text)
		}
	}
	return texts
}

func runRule(t *testing.T, s Spec) Result {
	r, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func newRuleSpec(t *testing.T, replies ...codex.Response) (Spec, *queuedProvider, *ruleEvents) {
	s, p := testSpec(t, replies...)
	events := &ruleEvents{}
	s.Sink = func(kind string, raw json.RawMessage) error {
		switch kind {
		case Note:
			var value struct{ Watch ruleNotice }
			if err := json.Unmarshal(raw, &value); err != nil {
				return err
			}
			if value.Watch.Rule != "" {
				events.notes = append(events.notes, value.Watch)
			}
		case ToolCall:
			var value codex.Item
			if err := json.Unmarshal(raw, &value); err != nil {
				return err
			}
			events.calls = append(events.calls, value)
		}
		return nil
	}
	return s, p, events
}

type ruleEvents struct {
	notes []ruleNotice
	calls []codex.Item
}

func ruleWriteArgs(tool, path, old, next string) map[string]any {
	args := map[string]any{"path": path}
	switch tool {
	case "edit_file":
		args["old"], args["new"] = old, next
	case "write_file":
		args["content"] = next
	}
	return args
}

func newRoleFiles(t *testing.T, text string) string {
	dir := t.TempDir()
	for _, role := range []string{"implementer", "reviewer", "designer", "retro"} {
		putSkillText(t, filepath.Join(dir, role, "agent.md"), text)
	}
	putSkillText(t, filepath.Join(dir, "retro", "digest.md"), text)
	putToolFiles(t, dir)
	return dir
}

func putToolFiles(t *testing.T, dir string) {
	putSkillText(t, filepath.Join(dir, "tools.md"), sharedToolText)
	for _, role := range []string{"implementer", "reviewer", "designer"} {
		putSkillText(t, filepath.Join(dir, role, "tools.md"), role+" tool marker.\n")
	}
}

const sharedToolText = "Shared tool marker.\n"

func sharedToolBlock(role string) string {
	if role == "designer" {
		return "# Tools\n\n" + role + " tool marker.\n"
	}
	return "# Tools\n\n" + sharedToolText + "\n\n" + role + " tool marker.\n"
}

func toolAsset(t *testing.T, relative string) string {
	data, err := os.ReadFile(filepath.Join(repoRoot(), "roles", relative))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func putSkillText(t *testing.T, file, text string) {
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func skillOutput(t *testing.T, items []codex.Item, id string) string {
	for _, item := range items {
		if item.Kind == "function_call_output" && item.CallID == id {
			return item.Output
		}
	}
	t.Fatalf("no function_call_output for %s in %+v", id, items)
	return ""
}

func skillFileText(description, body string) string {
	return "---\ndescription: " + description + "\n---\n" + body
}

func skillRunSpec(t *testing.T, role string, replies ...codex.Response) (Spec, *queuedProvider) {
	s, p := testSpec(t, replies...)
	s.Role = role
	if role == "retro" {
		s.CheckCards = func(cards []Card) error { return ValidateCards(cards, nil) }
	}
	putSkillText(t, filepath.Join(s.RoleContracts, role, "agent.md"), s.Instructions)
	return s, p
}

func roleToolText(role string) string {
	switch role {
	case "implementer", "reviewer", "designer":
		return sharedToolBlock(role)
	default:
		return ""
	}
}

func roleEnd(role string) codex.Item {
	switch role {
	case "designer":
		return call("reply", `{"text":"done"}`)
	case "reviewer":
		return call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)
	case "retro":
		return call("submit_cards", `{"cards":[]}`)
	default:
		return call("submit", `{"summary":"done","tests_run":[]}`)
	}
}

func invokeTool(t *testing.T, spec Spec, name string, args any) (string, bool) {
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	out, denied, _ := executeToolObserved(context.Background(), spec, codex.Item{Name: name, Arguments: string(raw)}, nil)
	return out, denied
}
