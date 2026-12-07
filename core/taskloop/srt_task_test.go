package taskloop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestTaskWithSRT(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)

	project, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	o.StartWorker = nil
	var progress bytes.Buffer
	o.Progress = &progress
	o.WorkerExe = prepareSRTHome(t, project, o.Home, o.Profile)
	// Host secrets (OPENAI_API_KEY, set in TestMain) stay outside the sandbox.
	configureSRTMCP(t, project, &o, &script{answer: srtProbes(p, filepath.Join(o.Profile, ".theora", "secrets", "sentinel"))})
	p.turns = []codex.Response{
		reply(write("result.txt", "from worker"), report("done", "implemented")),
		reply(tool("shell", map[string]string{"command": "echo changed>result.txt"}),
			tool("read", map[string]string{"path": "result.txt"})),
		reply(report("done", "read result")),
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil {
		t.Fatalf("run: %+v, %v\n%s", res, err, progress.String())
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	requireMCPFailure(t, progress.String(), "missing-mcp-fixture.exe")
	checkMCPStderr(t, progress.String())
	if toolSpec(p.requests[1], "mcp__local__echo") != "" {
		t.Fatal("reviewer received MCP")
	}
	expectOutput(t, p.requests[2], "shell", "exit_code=")
	if strings.Contains(output(p.requests[2], "shell"), "exit_code=0") {
		t.Fatal("reviewer could write to its worktree")
	}
	expectOutput(t, p.requests[2], "read", "from worker")
	if res.Reason != "passed" {
		t.Fatal(res)
	}
	t.Run("write after piece review", func(t *testing.T) { checkWriteAfterPieceReview(t, o.WorkerExe) })
	t.Run("worker death", func(t *testing.T) { checkWorkerDeath(t, o.WorkerExe, filepath.Join(o.Home, "bin", "fixture.exe")) })
	if runtime.GOOS == "windows" {
		t.Run("readable secret", func(t *testing.T) {
			checkReadable(t, o.WorkerExe, func(t *testing.T, _, profile string) string {
				ssh := filepath.Join(profile, ".ssh")
				if err := os.Mkdir(ssh, 0755); err != nil {
					t.Fatal(err)
				}
				return ssh
			})
		})
		// PrepareHome only creates missing folders; one the person opened up stays open.
		t.Run("readable home", func(t *testing.T) {
			checkReadable(t, o.WorkerExe, func(t *testing.T, home, _ string) string {
				dir := filepath.Join(home, "config")
				if out, err := exec.Command("icacls", dir, "/grant", "srt-sandbox:(OI)(CI)(RX)").CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				return dir
			})
		})
	}
	if runtime.GOOS == "windows" {
		t.Run("proxy ports held", func(t *testing.T) { checkProxyPortWait(t, o.WorkerExe) })
	}
	t.Run("stall", func(t *testing.T) { checkStall(t, o.WorkerExe) })
	t.Run("mcp resume", func(t *testing.T) { checkMCPResume(t, o.WorkerExe, filepath.Join(o.Home, "bin", "fixture.exe")) })
	t.Run("commands", func(t *testing.T) { checkCommandLifetimes(t, o.WorkerExe, filepath.Join(o.Home, "bin", "fixture.exe")) })
}

// A resumed implementer keeps the tools its conversation started with, even
// after mcp.json names other servers.
func checkMCPResume(t *testing.T, exe, fixtureExe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	dir, err := config.SecretsDir(o.Profile)
	if err != nil {
		t.Fatal(err)
	}
	servers := func(name string) {
		data, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{name: {Command: []string{fixtureExe}}}})
		put(t, filepath.Join(dir, "mcp.json"), string(data))
	}
	servers("spare")
	impl := &script{turns: []codex.Response{reply(call("ask", "question", "ready?")), reply(report("done", "resumed"))}}
	o.Implementer = impl
	// The orchestrator stops after the question, leaving the implementer waiting.
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("mcp"), call("wait"))}}
	var progress bytes.Buffer
	o.Progress = &progress
	if _, err := run(t.Context(), g.ID, o); err == nil || len(impl.requests) != 1 || toolSpec(impl.requests[0], "mcp__spare__echo") == "" {
		t.Fatalf("first run: %v, %d implementer requests", err, len(impl.requests))
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	progress.Reset()
	servers("other")
	o.Orchestrator = &script{turns: []codex.Response{reply(call("answer", "piece", "p1", "text", "yes"), call("wait")), reply(propose())}}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "pass"))}}
	if res, err := run(t.Context(), g.ID, o); err != nil || res.Reason != "passed" || len(impl.requests) != 2 {
		t.Fatalf("resume: %+v %v, %d implementer requests\n%s", res, err, len(impl.requests), progress.String())
	}
	first, _ := json.Marshal(impl.requests[0].Tools)
	resumed, _ := json.Marshal(impl.requests[1].Tools)
	if !bytes.Equal(first, resumed) {
		t.Fatalf("resumed tools\n%s\nwant\n%s", resumed, first)
	}
}

// While another program holds every srt proxy port, the Task waits for one
// instead of failing, and goes on once they are released.
func checkProxyPortWait(t *testing.T, exe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	var held []net.Listener
	for port := 60080; port <= 60089; port++ {
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			held = append(held, l)
		}
	}
	var once sync.Once
	var released atomic.Bool
	release := func() {
		once.Do(func() {
			released.Store(true)
			for _, l := range held {
				l.Close()
			}
		})
	}
	t.Cleanup(release)
	if len(held) < 2 {
		t.Fatalf("only %d proxy ports free", len(held))
	}
	// ponytail: the wait polls once a second and says nothing, so the ports
	// are released on a timer; the implementer asking first means no wait.
	time.AfterFunc(time.Second, release)
	impl := &script{answer: func(context.Context, codex.Request) (codex.Response, error) {
		if !released.Load() {
			t.Error("implementer ran while every proxy port was held")
		}
		return reply(report("done", "started")), nil
	}}
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("ports"), call("wait")), reply(propose())}}
	o.Implementer, o.Reviewer = impl, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	var progress bytes.Buffer
	o.Progress = &progress
	if res, err := run(t.Context(), g.ID, o); err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v\n%s", res, err, progress.String())
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

// On Windows a profile credential or a Theora home folder the sandbox account
// can read stops the piece, naming the path. Linux hides these paths instead.
func checkReadable(t *testing.T, exe string, expose func(t *testing.T, home, profile string) string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	path := expose(t, o.Home, o.Profile)
	observer := &script{turns: []codex.Response{reply(spawn("check startup"), call("wait"))}}
	o.Orchestrator = observer
	var progress bytes.Buffer
	o.Progress = &progress
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("unexpected success")
	}
	var piece struct{ Report struct{ Detail string } }
	if err := json.Unmarshal([]byte(output(observer.requests[len(observer.requests)-1], "wait")), &piece); err != nil || !strings.Contains(piece.Report.Detail, "can read protected path "+path) {
		t.Fatalf("wait report: %+v, %v", piece, err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

func callOutput(r codex.Request, id string) string {
	for _, item := range r.Items {
		if item.Kind == "function_call_output" && item.CallID == id {
			body, _, _ := strings.Cut(item.Output, "\nusage:")
			return body
		}
	}
	return ""
}

func shellCall(id, command string, background bool) codex.Item {
	args, _ := json.Marshal(map[string]any{"command": command, "background": background})
	return codex.Item{Kind: "function_call", CallID: id, Name: "shell", Arguments: string(args)}
}

// srtProbes drives the implementer through the sandbox's observable limits
// before handing the piece to p.
func srtProbes(p *script, secret string) model {
	s := &sandboxProbes{p: p, secret: secret}
	return s.answer
}

// sandboxProbes is where the probe stages stand: the stage, the requests
// polled for the MCP exit notice and the background job's id.
type sandboxProbes struct {
	p            *script
	secret       string
	phase, polls int
	background   string
}

func (s *sandboxProbes) answer(ctx context.Context, r codex.Request) (codex.Response, error) {
	switch s.phase {
	case 0:
		return s.startProbes(r)
	case 1:
		if err := checkSRTProbes(r); err != nil {
			return codex.Response{}, err
		}
		s.background = strings.TrimPrefix(callOutput(r, "background"), "id=")
		s.phase++
		fallthrough
	case 2:
		return s.awaitMCPExit(r)
	case 3:
		return s.checkBackgroundOutput(r)
	case 4:
		if out := callOutput(r, "stop"); strings.HasPrefix(out, "error:") {
			return codex.Response{}, fmt.Errorf("background stop %q", out)
		}
		s.phase++
	}
	return s.p.Complete(ctx, r)
}

// startProbes checks the implementer's tools and sends one call per limit.
func (s *sandboxProbes) startProbes(r codex.Request) (codex.Response, error) {
	var names []string
	for _, spec := range r.Tools {
		names = append(names, spec.Name)
	}
	want := []string{"shell", "shell_output", "shell_stop", "read", "write", "edit", "recall", "report", "ask"}
	for _, server := range []string{"local", "spare"} {
		for _, name := range []string{"child", "die", "echo", "exit", "leave"} {
			want = append(want, "mcp__"+server+"__"+name)
		}
	}
	if !slices.Equal(names, want) {
		return codex.Response{}, fmt.Errorf("implementer tools %q", names)
	}
	s.phase++
	return reply(
		shellCall("state", shellLine("echo [%OPENAI_API_KEY%] %USERPROFILE% %APPDATA% %LOCALAPPDATA% %TEMP% %GOMODCACHE%", "echo [$OPENAI_API_KEY] $HOME $XDG_CONFIG_HOME $TMPDIR $GOMODCACHE"), false),
		shellCall("outside", shellLine(`echo x>..\outside.txt`, "echo x > ../outside.txt"), false),
		// The credential under the profile the Task was given stays unreadable.
		shellCall("secret", shellLine(`type "`+s.secret+`"`, "cat '"+s.secret+"'"), false),
		shellCall("large", shellLine("for /l %i in (1,1,300) do @echo 0123456789012345678901234567890", "seq -w 1 2000"), false),
		shellCall("readonly", shellLine(`mkdir %GOMODCACHE%\ro && echo x>%GOMODCACHE%\ro\f && attrib +r %GOMODCACHE%\ro\f && attrib +r %GOMODCACHE%\ro`, "mkdir -p $GOMODCACHE/ro && echo x > $GOMODCACHE/ro/f && chmod -R a-w $GOMODCACHE/ro"), false),
		shellCall("refused", `node -e "require('net').connect(1,'127.0.0.1').on('error',e=>{console.error(e.message);process.exit(1)})"`, false),
		shellCall("background", shellLine("ping -n 30 127.0.0.1", "while :; do echo tick; sleep 1; done"), true),
		call("mcp__spare__leave"),
		tool("edit", map[string]string{"path": "base", "old": "base", "new": "edited base"}),
	), nil
}

// awaitMCPExit reads until a request reports the spare server's exit, then
// polls the background job.
func (s *sandboxProbes) awaitMCPExit(r codex.Request) (codex.Response, error) {
	// The spare server exits on its own after answering; a later
	// request names it with its last stderr.
	if !strings.Contains(messages(r), "MCP spare:") {
		if s.polls++; s.polls > 100 {
			return codex.Response{}, errors.New("MCP exit between calls never reported")
		}
		return reply(tool("read", map[string]string{"path": "base"})), nil
	}
	if !strings.Contains(messages(r), "fixture left between calls") {
		return codex.Response{}, fmt.Errorf("MCP exit notice without stderr tail: %s", messages(r))
	}
	s.phase++
	return reply(codex.Item{Kind: "function_call", CallID: "poll", Name: "shell_output", Arguments: `{"id":` + s.background + `}`}), nil
}

// checkBackgroundOutput finds the background job still running with output,
// then stops it.
func (s *sandboxProbes) checkBackgroundOutput(r codex.Request) (codex.Response, error) {
	if out := callOutput(r, "poll"); !strings.HasPrefix(out, "running") || !strings.Contains(out, shellLine("127.0.0.1", "tick")) {
		return codex.Response{}, fmt.Errorf("background output %q", out)
	}
	s.phase++
	return reply(codex.Item{Kind: "function_call", CallID: "stop", Name: "shell_stop", Arguments: `{"id":` + s.background + `}`}), nil
}

func checkSRTProbes(r codex.Request) error {
	workspace, err := checkSRTEnvironment(r)
	if err == nil {
		err = checkSRTWriteLimits(r, workspace)
	}
	if err == nil {
		err = checkSRTLargeOutput(r)
	}
	if err != nil {
		return err
	}
	if out := callOutput(r, "readonly"); !strings.HasPrefix(out, "exit_code=0") {
		return fmt.Errorf("read-only cache tree %q", out)
	}
	if out := callOutput(r, "refused"); runtime.GOOS == "windows" && !strings.Contains(out, "Windows sandbox: direct TCP") {
		return fmt.Errorf("network hint %q", out)
	}
	if out := callOutput(r, "edit"); out != "ok" {
		return fmt.Errorf("edit %q", out)
	}
	if out := callOutput(r, "mcp__spare__leave"); !strings.HasPrefix(callOutput(r, "background"), "id=") || out != "leaving" {
		return fmt.Errorf("background %q, leave %q", callOutput(r, "background"), out)
	}
	return nil
}

// checkSRTEnvironment finds the host secret unset and the state and module
// cache folders inside the workspace, and returns the workspace.
func checkSRTEnvironment(r codex.Request) (string, error) {
	stdout, _, _ := strings.Cut(strings.TrimPrefix(callOutput(r, "state"), "exit_code=0\nstdout:\n"), "\nstderr:")
	state := strings.Fields(stdout)
	if len(state) < 5 || state[0] != shellLine("[%OPENAI_API_KEY%]", "[]") || !strings.HasPrefix(filepath.Base(state[1]), "state-") {
		return "", fmt.Errorf("sandbox environment %q", callOutput(r, "state"))
	}
	workspace := filepath.Dir(state[1])
	for _, path := range state[2 : len(state)-1] {
		if !strings.HasPrefix(path, state[1]) {
			return "", fmt.Errorf("state path %s outside %s", path, state[1])
		}
	}
	if !strings.HasPrefix(state[len(state)-1], filepath.Join(workspace, "cache")) {
		return "", fmt.Errorf("module cache %s", state[len(state)-1])
	}
	return workspace, nil
}

// checkSRTWriteLimits finds the profile secret unreadable and nothing
// written outside the work folder.
func checkSRTWriteLimits(r codex.Request, workspace string) error {
	if out := callOutput(r, "secret"); strings.HasPrefix(out, "exit_code=0") || strings.Contains(out, "test fixture") {
		return fmt.Errorf("profile secret read in the sandbox: %q", out)
	}
	if strings.HasPrefix(callOutput(r, "outside"), "exit_code=0") {
		return fmt.Errorf("write outside the work folder: %q", callOutput(r, "outside"))
	}
	if _, err := os.Stat(filepath.Join(workspace, "outside.txt")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("outside file: %v", err)
	}
	return nil
}

// checkSRTLargeOutput finds a long output cut short with the full output in
// the named file.
func checkSRTLargeOutput(r codex.Request) error {
	m := regexp.MustCompile(`truncated: (\d+) bytes; full output in (.+?) \.\.\.\]`).FindStringSubmatch(callOutput(r, "large"))
	if m == nil {
		return fmt.Errorf("large output %q", callOutput(r, "large"))
	}
	if full, err := os.ReadFile(m[2]); err != nil || strconv.Itoa(len(full)) != m[1] {
		return fmt.Errorf("full output %d bytes, want %s: %v", len(full), m[1], err)
	}
	return nil
}

// A worker that dies under a tool call fails the piece with the reason.
func checkWorkerDeath(t *testing.T, exe, fixtureExe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	if err := fileio.EnsurePrivateDirectory(filepath.Join(o.Profile, ".theora")); err != nil {
		t.Fatal(err)
	}
	dir, err := config.SecretsDir(o.Profile)
	if err == nil {
		err = os.MkdirAll(dir, 0700)
	}
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{"spare": {Command: []string{fixtureExe}}}})
	put(t, filepath.Join(dir, "mcp.json"), string(data))
	observer := &script{turns: []codex.Response{reply(spawn("worker death"), call("wait")), reply(propose())}}
	o.Orchestrator = observer
	impl := &script{answer: func(_ context.Context, r codex.Request) (codex.Response, error) {
		if callOutput(r, "mcp__spare__die") == "" {
			return reply(call("mcp__spare__die")), nil
		}
		return reply(report("done", "survived")), nil
	}}
	o.Implementer, o.Reviewer = impl, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v\n%s", res, err, progress.String())
	}
	if out := callOutput(impl.requests[1], "mcp__spare__die"); !strings.HasPrefix(out, "error:") {
		t.Fatalf("tool under a dead worker: %q", out)
	}
	// The piece's own "done" does not hide the dead worker.
	var piece struct {
		Status string
		Report struct{ Detail string }
	}
	if err := json.Unmarshal([]byte(output(observer.requests[1], "wait")), &piece); err != nil || piece.Status != "error" || piece.Report.Detail == "" {
		t.Fatalf("wait report %s: %v", output(observer.requests[1], "wait"), err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

func checkWriteAfterPieceReview(t *testing.T, exe string) {
	t.Helper()
	g, o, p := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	if err := fileio.EnsurePrivateDirectory(filepath.Join(o.Profile, ".theora")); err != nil {
		t.Fatal(err)
	}
	o.Orchestrator = &script{turns: []codex.Response{
		reply(spawn("first write"), call("wait"), call("review", "piece", "p1", "focus", "read result")),
		reply(spawn("write after review"), call("wait"), propose()),
	}}
	p.turns = []codex.Response{
		reply(write("result.txt", "before review"), report("done", "written")),
		reply(tool("read", map[string]string{"path": "result.txt"})),
		reply(report("done", "read result")),
		reply(write("result.txt", "after review"), report("done", "updated")),
		reply(report("done", "accepted")),
	}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("run: %+v, %v\n%s", res, err, progress.String())
	}
	expectOutput(t, p.requests[2], "read", "before review")
	if got := git(t, g.Repo, "show", res.Commit+":result.txt"); got != "after review" {
		t.Fatalf("write after piece review: %q", got)
	}
}

func prepareSRTHome(t *testing.T, project, home, profile string) string {
	t.Helper()
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bin, "theora-worker.exe")
	testdir.Worker(t, exe)
	profileHome := filepath.Join(profile, ".theora")
	if err := fileio.EnsurePrivateDirectory(profileHome); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(profileHome, "secrets")
	if err := os.MkdirAll(secrets, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(secrets, "sentinel"), "test fixture")
	return exe
}
