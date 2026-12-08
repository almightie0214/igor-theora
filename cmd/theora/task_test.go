package main_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type taskCLI struct {
	t                   *testing.T
	db                  *sql.DB
	home, profile, path string
	client              *http.Client
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func newTaskCLI(t *testing.T) *taskCLI {
	t.Helper()
	home, profile := testdir.Home(t)
	root := testdir.New(t)
	repo := filepath.Join(root, "repo")
	writeFile(t, filepath.Join(repo, "theora.gate.json"), `{"checks":[{"run":"echo test"}]}`)
	for _, args := range [][]string{{"init", "--template=", "-b", "main"}, {"add", "."}, {"-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "-m", "base"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "data", "theora.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &taskCLI{t: t, home: home, profile: profile, path: filepath.Join(root, "task.json"), db: db}
	c.spec("original")
	return c
}
func (c *taskCLI) spec(outcome string, design ...string) {
	spec := map[string]any{"repo": "repo", "base": "main", "outcome": outcome, "criteria": []map[string]string{{"text": "verify", "verify": "review"}}}
	if len(design) != 0 {
		spec["design"] = design
	}
	data, err := json.Marshal(spec)
	if err != nil {
		c.t.Fatal(err)
	}
	writeFile(c.t, c.path, string(data))
}
func (c *taskCLI) command(args ...string) string {
	c.t.Helper()
	var out bytes.Buffer
	if err := cli.Command(c.t.Context(), args, c.home, c.profile, c.client, &out); err != nil {
		c.t.Fatalf("%v: %v", args, err)
	}
	return out.String()
}
func (c *taskCLI) add() string {
	c.t.Helper()
	out := c.command("task", "add", c.path)
	id, ok := strings.CutSuffix(out, " 등록\n")
	if !ok || id != "T-1" {
		c.t.Fatalf("unexpected registration %q", out)
	}
	return id
}
func (c *taskCLI) fails(want string, args ...string) {
	c.t.Helper()
	err := cli.Command(c.t.Context(), args, c.home, c.profile, c.client, io.Discard)
	if err == nil || !strings.Contains(err.Error(), want) {
		c.t.Fatalf("%v: %v, want %s", args, err, want)
	}
}
func (c *taskCLI) count(want int, query string) {
	c.t.Helper()
	var n int
	if err := c.db.QueryRow(query).Scan(&n); err != nil || n != want {
		c.t.Fatalf("%s = %d: %v", query, n, err)
	}
}

func TestTaskCommands(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	c.fails("없는 Task", "run", "absent")
	c.fails("없는 Task", "tell", "absent", "text")
	writeFile(t, c.path, `{"id":"demo"}`)
	c.fails(`unknown field "id"`, "task", "add", c.path)
	writeFile(t, c.path, `{"repo":"repo","base":"missing","outcome":"test","criteria":[{"text":"x","verify":"auto"}]}`)
	c.fails("missing", "task", "add", c.path)
	for spec, want := range map[string]string{
		`"criteria":[{"text":"x","verify":"manual"}]`:                            "verify (auto or review)",
		`"criteria":[{"text":"x","verify":"auto"}],"deny_read":["secrets"]`:      `deny_read path must be absolute: "secrets"`,
		`"criteria":[{"text":"x","verify":"auto"}],"design":["docs/missing.md"]`: `설계서 "docs/missing.md"`,
		`"criteria":[{"text":"x","verify":"auto"}],"design":["."]`:               `설계서 "."`,
		`"criteria":[]`: "at least one criterion",
	} {
		writeFile(t, c.path, `{"repo":"repo","base":"main","outcome":"test",`+spec+`}`)
		c.fails(want, "task", "add", c.path)
	}
	c.spec("original")
	id := c.add()
	if out := c.command("status", id); !strings.Contains(out, "waiting") {
		t.Fatal(out)
	}
	c.fails("없는 Task", "task", "add", c.path, "T-999")
	if out := c.command("task", "add", c.path, id); !strings.Contains(out, "변경 없음") {
		t.Fatal(out)
	}
	c.spec("waiting update")
	c.command("task", "add", c.path, id)
	c.count(0, "select count(*) from decisions")
	c.updatePinnedTask(id)
	if out := c.command("status", id); !strings.Contains(out, "결정 [새]") || !strings.Contains(out, "waiting update") || !strings.Contains(out, "changed") {
		t.Fatal(out)
	}
	if _, err := c.db.Exec("update tasks set status='landing'"); err != nil {
		t.Fatal(err)
	}
	if out := c.command("status"); !strings.Contains(out, "끊김") {
		t.Fatal(out)
	}
	if _, err := c.db.Exec("update tasks set status='stopped',end_reason='passed'"); err != nil {
		t.Fatal(err)
	}
	c.fails("이미 착륙한 Task", "tell", id, "late")
	c.fails("이미 착륙한 Task", "task", "add", c.path, id)
	c.count(0, "select count(*) from messages")
}

func (c *taskCLI) updatePinnedTask(id string) {
	t := c.t
	t.Helper()
	db, err := store.Open(c.home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.StartRound(id, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.StartPiece(id, 1, "checker", "check", true, "start"); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishPiece(id, "checker", "done", "end", nil, &store.Pin{Command: "check", Decision: store.Decision{Kind: "decision", Actor: "harness"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.StopTask(id, "canceled", ""); err != nil {
		t.Fatal(err)
	}
	c.spec("changed", "docs/design.md")
	c.fails(`설계서 "docs/design.md"`, "task", "add", c.path, id)
	if history, err := db.History(id); err != nil || history.Command != "check" {
		t.Fatal("failed registration changed the pin", history.Command, err)
	}
	writeFile(t, filepath.Join(filepath.Dir(c.path), "repo", "docs", "design.md"), "first clause\nsecond clause")
	c.command("task", "add", c.path, id)
	if history, err := db.History(id); err != nil || history.Command != "" {
		t.Fatal(history.Command, err)
	}
	c.spec("changed")
	if out := c.command("task", "add", c.path, id); !strings.Contains(out, "명세를 바꿈") {
		t.Fatal("removing the only design file was ignored", out)
	}
}

func TestRunAfterBaseBranchDeleted(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	id := c.add()
	for _, args := range [][]string{{"switch", "--detach"}, {"branch", "-d", "main"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = filepath.Join(filepath.Dir(c.path), "repo")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	c.fails(`로컬 base 브랜치 "main"`, "run", id)
}

func TestQueuedTellAndSessionStatus(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	id := c.add()
	c.fails("내용", "tell", id, "  ")
	const human = "follow this instruction"
	if out := c.command("tell", id, "follow", "this", "instruction"); !strings.Contains(out, "다음 run") {
		t.Fatal(out)
	}
	if out := c.command("status", id); !strings.Contains(out, "미전달 tell  "+human) {
		t.Fatal(out)
	}
	c.fakeProvider("planner")
	c.fails("blocked", "run", id)
	if err := cli.Command(t.Context(), []string{"status", id}, c.home, c.profile, nil, failedWrite{}); err == nil {
		t.Fatal("expected output failure")
	}
	out := c.command("status", id)
	for _, want := range []string{id + "  끝남: all_blocked", "all_blocked", "결정 [새]", "continue", "orchestrator  새 입력 60 · 출력 5 · 캐시 40%", "압축 0회"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "미전달 tell") || strings.Contains(c.command("status", id), "[새]") {
		t.Fatal(out)
	}
}

type failedWrite struct{}

func (failedWrite) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func (c *taskCLI) fakeProvider(wantModel string) {
	t := c.t
	target := `[{"provider":"codex","model":"planner","effort":"low"}]`
	writeFile(t, filepath.Join(c.home, "config", "theora.json"), fmt.Sprintf(`{"roles":{"orchestrator":%s,"implementer":%s,"reviewer":%s}}`, target, target, target))
	writeFile(t, filepath.Join(c.profile, ".theora", "secrets", "codex-auth.json"), `{"provider":"codex","api_key":"fixture"}`)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"planner","context_length":40000},{"id":"new-model","context_length":80000}]}`)
			return
		}
		if r.Method != "POST" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		requests++
		var body struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != wantModel {
			t.Errorf("provider 요청 model = %q, 기대 %q, 오류 %v", body.Model, wantModel, err)
		}
		if requests > 1 {
			http.Error(w, "blocked", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"1","name":"decide","arguments":"{\"situation\":\"task\",\"choice\":\"continue\",\"reason\":\"requested\"}"}}`+"\n\n")
		fmt.Fprint(w, `data: {"type":"response.completed","response":{"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":40},"output_tokens":5}}}`+"\n\n")
	}))
	t.Cleanup(server.Close)
	local, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	c.client = &http.Client{Transport: localTransport{local}}
}
