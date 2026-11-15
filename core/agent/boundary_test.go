package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func contractDeadline(t *testing.T) (time.Time, bool) {
	t.Helper()
	deadline, ok := t.Deadline()
	if ok {
		deadline = deadline.Add(-time.Until(deadline) / 10)
	}
	return deadline, ok
}

func awaitSignal[T any](t *testing.T, ch <-chan T, waitingFor string) T {
	t.Helper()
	var timeout <-chan time.Time
	if deadline, ok := contractDeadline(t); ok {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case value := <-ch:
		return value
	case <-timeout:
		t.Fatalf("timeout waiting for %s", waitingFor)
		var zero T
		return zero
	}
}

func TestPathBoundary(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, outside, filepath.Join(spec.Worktree, "outside"))
	if err := os.Mkdir(filepath.Join(spec.Worktree, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, filepath.Join(spec.Worktree, ".git"), filepath.Join(spec.Worktree, "alias"))
	checkOutsidePathBoundary(t, spec, outside)
	for _, path := range []string{"../secret", "C:absolute", "outside/secret", ".git/config", ".theora/x", ".GIT/config", ".THEORA/x", "alias/config", "nested/../file"} {
		for _, name := range []string{"read_file", "write_file", "delete_file", "edit_file", "list_dir", "search"} {
			args := map[string]any{"path": path}
			if name == "search" {
				args["pattern"] = "private"
			}
			if name == "write_file" {
				args["content"] = "bad"
			}
			if name == "edit_file" {
				args["old"] = "private"
				args["new"] = "bad"
			}
			out, denied := invokeTool(t, spec, name, args)
			if !denied {
				t.Fatalf("%s %q accepted: %s", name, path, out)
			}
		}
	}
	checkAssetAccessLinks(t, outside)
	actual, err := os.ReadFile(filepath.Join(outside, "secret"))
	if err != nil || string(actual) != "private" {
		t.Fatalf("outside changed: %s %v", actual, err)
	}
}

func checkOutsidePathBoundary(t *testing.T, spec Spec, outside string) {
	linked := t.TempDir()
	toolDirectoryLink(t, outside, filepath.Join(linked, "reference"))
	for _, base := range []string{outside, filepath.Join(linked, "reference")} {
		path := filepath.Join(base, "secret")
		for _, role := range []string{"implementer", "checker", "reviewer", "cause", "advisor", "retro", "librarian"} {
			current := spec
			current.Role = role
			out, denied := invokeTool(t, current, "read_file", map[string]any{"path": path})
			if denied || out != path+": 1 lines, showing 1-1\n1: private\n" {
				t.Fatalf("%s outside read %q: %q denied=%v", role, path, out, denied)
			}
			out, denied = invokeTool(t, current, "list_dir", map[string]any{"path": base})
			if denied || !strings.Contains(out, base) || !strings.Contains(out, "secret") || strings.HasPrefix(out, "tool_error:") {
				t.Fatalf("%s outside list %q: %q denied=%v", role, base, out, denied)
			}
		}
		for _, name := range []string{"write_file", "edit_file", "delete_file"} {
			out, denied := invokeTool(t, spec, name, ruleWriteArgs(name, path, "private", "bad"))
			if !denied {
				t.Fatalf("outside %s accepted %q: %s", name, path, out)
			}
		}
	}
}

func checkAssetAccessLinks(t *testing.T, outside string) {
	s := Spec{Role: "implementer", Worktree: t.TempDir(), AssetRoot: t.TempDir(), AssetHome: t.TempDir()}
	toolDirectoryLink(t, outside, filepath.Join(s.AssetRoot, "linked"))
	if err := os.MkdirAll(filepath.Join(s.AssetHome, "tools"), 0700); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, outside, filepath.Join(s.AssetHome, "tools", "linked"))
	for _, path := range []string{"{assets}/linked/secret", "{tools}/linked/secret"} {
		out, denied := invokeTool(t, s, "read_file", map[string]any{"path": path})
		if !denied {
			t.Fatalf("linked read %q: %q", path, out)
		}
	}
	out, denied := invokeTool(t, s, "run", map[string]any{"argv": []string{"node", "{tools}/linked/secret"}})
	if !denied {
		t.Fatalf("linked command: %q", out)
	}
}

func toolDirectoryLink(t *testing.T, target, link string) {
	if err := directoryLink(target, link); err != nil {
		t.Fatal(err)
	}
}

func directoryLink(target, link string) error {
	if err := os.Symlink(target, link); err == nil {
		return nil
	}
	// Windows without symlink privilege still supports directory junctions.
	output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		return fmt.Errorf("create directory link: %s %w", output, err)
	}
	return nil
}

func checkCandidateLinks(t *testing.T) {
	if assetModeAllowed(os.ModeDir|os.ModeIrregular) || assetModeAllowed(os.ModeSymlink) || !assetModeAllowed(os.ModeDir) {
		t.Fatal("candidate mode classification permits a linked directory")
	}
	for _, place := range []string{"owner", "home", "contract"} {
		t.Run(place, func(t *testing.T) { checkCandidateLinkedPath(t, place) })
	}
	t.Run("existing candidate", checkCandidateLinkedVersion)
	t.Run("failed recording", checkCandidateLinkedCleanup)
}

func checkCandidateLinkedPath(t *testing.T, place string) {
	name, args := "save_skill", `{"role":"reviewer","name":"draft","description":"x","body":"content"}`
	if place == "owner" {
		name, args = "save_tool", `{"name":"test-tool","description":"x","files":[{"path":"a","content":"content"}]}`
	}
	s, p := skillRunSpec(t, "implementer", response(call(name, args)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	outside := t.TempDir()
	putSkillText(t, filepath.Join(outside, "marker"), "unchanged")
	var link string
	switch place {
	case "owner":
		link = filepath.Join(s.AssetRoot, "tools")
	case "home":
		link = filepath.Join(s.AssetHome, "skills")
	case "contract":
		link = filepath.Join(s.RoleContracts, "reviewer", "skills")
	}
	if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, outside, link)
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s directory link mode: %v", place, info.Mode())
	notes := 0
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note && strings.Contains(string(data), "asset_candidate") {
			notes++
		}
		return nil
	}
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	out := skillOutput(t, p.requests[1].Items, name)
	if !strings.HasPrefix(out, "tool_error:") || notes != 0 {
		t.Fatalf("%s: output=%s notes=%d", place, out, notes)
	}
	checkLinkTarget(t, outside)
}

func checkLinkTarget(t *testing.T, outside string) {
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 1 || entries[0].Name() != "marker" {
		t.Fatalf("link target changed: %v %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(outside, "marker"))
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("link target content: %q %v", data, err)
	}
}

func checkCandidateLinkedVersion(t *testing.T) {
	raw := `{"name":"test-tool","description":"x","files":[{"path":"a","content":"content"}]}`
	first, second := call("save_tool", raw), call("save_tool", raw)
	first.CallID, second.CallID = "first", "second"
	s, p := skillRunSpec(t, "implementer", response(first), response(second), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	outside := t.TempDir()
	putSkillText(t, filepath.Join(outside, "marker"), "unchanged")
	var digest string
	notes := 0
	s.Sink = func(kind string, data json.RawMessage) error {
		var note struct {
			Candidate struct {
				Digest string `json:"digest"`
			} `json:"asset_candidate"`
		}
		if kind == Note && json.Unmarshal(data, &note) == nil && note.Candidate.Digest != "" {
			digest = note.Candidate.Digest
			notes++
		}
		return nil
	}
	p.before = func() {
		if len(p.requests) == 2 {
			if err := directoryLink(outside, filepath.Join(s.AssetRoot, "tools", "test-tool", digest, "linked")); err != nil {
				t.Error(err)
				p.err = err
			}
		}
	}
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if notes != 1 || !strings.HasPrefix(skillOutput(t, p.requests[2].Items, "second"), "tool_error:") {
		t.Fatalf("linked candidate accepted: notes=%d", notes)
	}
	checkLinkTarget(t, outside)
}

func checkCandidateLinkedCleanup(t *testing.T) {
	s, _ := skillRunSpec(t, "implementer", response(call("save_tool", `{"name":"test-tool","description":"x","files":[{"path":"a","content":"content"}]}`)))
	s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "owner"), t.TempDir()
	outside := t.TempDir()
	putSkillText(t, filepath.Join(outside, "marker"), "unchanged")
	s.Sink = func(kind string, data json.RawMessage) error {
		var note struct {
			Candidate struct {
				Digest string `json:"digest"`
			} `json:"asset_candidate"`
		}
		if kind != Note || json.Unmarshal(data, &note) != nil || note.Candidate.Digest == "" {
			return nil
		}
		dir := filepath.Join(s.AssetRoot, "tools", "test-tool", note.Candidate.Digest)
		if err := os.Rename(dir, dir+"-original"); err != nil {
			t.Fatal(err)
		}
		toolDirectoryLink(t, outside, dir)
		return errors.New("record failed")
	}
	_, err := Run(t.Context(), s)
	if err == nil || !strings.Contains(err.Error(), "record failed") || !strings.Contains(err.Error(), "asset path contains a link or special file") {
		t.Fatalf("linked cleanup was not rejected: %v", err)
	}
	checkLinkTarget(t, outside)
}

func checkMCPCommandProcess(t *testing.T) {
	if mode := os.Getenv("THEORA_TEST_MCP_MODE"); mode != "" {
		err := mcpCommandChild(mode)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(99)
		}
		os.Exit(0)
	}
	t.Setenv("THEORA_TEST_MCP_COLLISION", "parent")
	for _, failure := range []string{"", "initialize", "tools/list"} {
		name := failure
		if name == "" {
			name = "close"
		}
		t.Run(name, func(t *testing.T) { checkMCPCommandProcessCase(t, failure) })
	}
}

func checkMCPCommandProcessCase(t *testing.T, failure string) {
	ctx := loopContext(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	temp := t.TempDir()
	entry := MCPServer{
		Name:    "srv",
		Command: []string{os.Args[0], "-test.run=^TestMCPSession$/^command_process$"},
		Env: map[string]string{
			"THEORA_TEST_MCP_MODE": "launcher", "THEORA_TEST_MCP_FAILURE": failure,
			"THEORA_TEST_MCP_ADDRESS": listener.Addr().String(), "THEORA_TEST_MCP_COLLISION": "child",
			"TEMP": temp, "TMP": temp, "TMPDIR": temp,
		},
	}
	type signals struct {
		launcher, server net.Conn
		err              error
	}
	ready := make(chan signals, 1)
	deadline, _ := ctx.Deadline()
	go func() {
		launcher, server, err := mcpCommandSignals(listener, deadline)
		ready <- signals{launcher, server, err}
	}()
	session, statuses := OpenMCP(ctx, []MCPServer{entry}, MCPScope{})
	defer func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	}()
	if len(statuses) != 1 || (failure == "" && statuses[0].State != "connected") ||
		(failure != "" && (statuses[0].State != "error" || !strings.Contains(statuses[0].Error, "intentional failure"))) {
		t.Fatal(statuses)
	}
	var signal signals
	select {
	case signal = <-ready:
	case <-ctx.Done():
		t.Fatal("process signals did not arrive", ctx.Err())
	}
	if signal.err != nil {
		t.Fatal(signal.err)
	}
	defer signal.launcher.Close()
	defer signal.server.Close()
	checkMCPCommandDisconnected(t, signal.launcher)
	if failure == "" {
		checkMCPCommandClose(t, ctx, session)
	}
	checkMCPCommandDisconnected(t, signal.server)
}

func mcpCommandSignals(listener net.Listener, deadline time.Time) (launcher, server net.Conn, err error) {
	var opened []net.Conn
	defer func() {
		if err != nil {
			for _, conn := range opened {
				conn.Close()
			}
		}
	}()
	for range 2 {
		var conn net.Conn
		conn, err = listener.Accept()
		if err != nil {
			return
		}
		opened = append(opened, conn)
		if err = conn.SetReadDeadline(deadline); err != nil {
			return
		}
		var kind [1]byte
		if _, err = io.ReadFull(conn, kind[:]); err != nil {
			return
		}
		switch kind[0] {
		case 'L':
			launcher = conn
			if _, err = conn.Write([]byte{'A'}); err != nil {
				return
			}
		case 'S':
			server = conn
			if err = mcpReceiveReady(conn); err != nil {
				return
			}
		default:
			err = fmt.Errorf("unknown process signal %q", kind)
			return
		}
	}
	if launcher == nil || server == nil {
		err = errors.New("launcher or server signal missing")
	}
	return
}

func mcpReceiveReady(conn net.Conn) error {
	var ready [1]byte
	if _, err := io.ReadFull(conn, ready[:]); err != nil {
		return err
	}
	if ready[0] != 'R' {
		return fmt.Errorf("unexpected server signal %q", ready)
	}
	_, err := conn.Write([]byte{'A'})
	return err
}

func mcpSendReady(conn net.Conn) error {
	if _, err := conn.Write([]byte{'R'}); err != nil {
		return err
	}
	var ack [1]byte
	if _, err := io.ReadFull(conn, ack[:]); err != nil {
		return err
	}
	if ack[0] != 'A' {
		return fmt.Errorf("unexpected server ack %q", ack)
	}
	return nil
}

func checkMCPCommandDisconnected(t *testing.T, conn net.Conn) {
	t.Helper()
	data, err := io.ReadAll(conn)
	if err != nil {
		var network net.Error
		if !errors.As(err, &network) || network.Timeout() {
			t.Fatalf("server did not disconnect: %v", err)
		}
	}
	if len(data) != 0 {
		t.Fatalf("unexpected server data: %q", data)
	}
}

func checkMCPCommandClose(t *testing.T, ctx context.Context, session *MCPSession) {
	t.Helper()
	if got := session.Call(ctx, "mcp__srv__alive", `{}`); got != "alive" {
		t.Fatalf("grandchild did not answer after launcher exit: %q", got)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
}

func mcpCommandChild(mode string) error {
	if os.Getenv("THEORA_TEST_MCP_COLLISION") != "child" {
		return errors.New("server environment did not override parent")
	}
	if mode == "launcher" {
		launcher, err := net.Dial("tcp", os.Getenv("THEORA_TEST_MCP_ADDRESS"))
		if err != nil {
			return err
		}
		if _, err := launcher.Write([]byte{'L'}); err != nil {
			return err
		}
		var ack [1]byte
		if _, err := io.ReadFull(launcher, ack[:]); err != nil {
			return err
		}
		if ack[0] != 'A' {
			return fmt.Errorf("unexpected launcher ack %q", ack)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestMCPSession$/^command_process$")
		cmd.Env = append(os.Environ(), "THEORA_TEST_MCP_MODE=server")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			return err
		}
		// The socket is closed by process exit, not before it, so EOF proves launcher exit.
		runtime.KeepAlive(launcher)
		os.Exit(0)
	}
	if mode != "server" {
		return fmt.Errorf("unknown command mode %q", mode)
	}
	conn, err := net.Dial("tcp", os.Getenv("THEORA_TEST_MCP_ADDRESS"))
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.Write([]byte{'S'}); err != nil {
		return err
	}
	failure := os.Getenv("THEORA_TEST_MCP_FAILURE")
	if failure == "initialize" {
		return mcpCommandRejectInitialize(conn)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "alive", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "alive"}}}, nil
	})
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == failure {
				if err := mcpSendReady(conn); err != nil {
					return nil, err
				}
				return nil, errors.New("intentional failure")
			}
			return next(ctx, method, req)
		}
	})
	if failure == "" {
		if err := mcpSendReady(conn); err != nil {
			return err
		}
	}
	serverErr := server.Run(context.Background(), &mcp.StdioTransport{})
	// Keep the descendant alive after the MCP connection closes until its process group is stopped.
	_, readErr := io.Copy(io.Discard, conn)
	return errors.Join(serverErr, readErr)
}

func mcpCommandRejectInitialize(conn net.Conn) error {
	decoder := json.NewDecoder(os.Stdin)
	for {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := decoder.Decode(&request); err != nil {
			return err
		}
		if request.Method != "server/discover" && request.Method != "initialize" {
			return fmt.Errorf("unexpected MCP method %q", request.Method)
		}
		if request.Method == "initialize" {
			if err := mcpSendReady(conn); err != nil {
				return err
			}
		}
		response := map[string]any{
			"jsonrpc": "2.0", "id": request.ID,
			"error": map[string]any{"code": -32603, "message": "intentional failure"},
		}
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			return err
		}
		if request.Method == "initialize" {
			break
		}
	}
	_, err := io.Copy(io.Discard, conn)
	return err
}
