package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGoBuildPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GOCACHE", filepath.Join(home, "go-cache"))
	t.Setenv("GOENV", "off")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Clean(filepath.Join(cwd, "..", ".."))
	roots := []string{filepath.Join(t.TempDir(), "first"), filepath.Join(t.TempDir(), "second with spaces")}
	var exports []string
	for _, root := range roots {
		goBuildSource(t, source, root)
		goBuildProcess(t, source, []string{"go", "build", "-C", root, "-o", "app.exe", "./cmd/probe"})
		goBuildStandard(t, root)
		exports = append(exports, strings.TrimSpace(goBuildProcess(t, root, []string{"go", "list", "-export", "-f", "{{.Export}}", "./core/config"})))
	}
	if exports[0] == "" || exports[0] != exports[1] {
		t.Fatalf("same source used different package artifacts: %q", exports)
	}
	goBuildChangedArchive(t, roots[1], exports[1])
	for i, root := range roots {
		marker := fmt.Sprintf("checkout %d", i)
		putSkillText(t, filepath.Join(root, "roles", "implementer", "agent.md"), marker)
		putSkillText(t, filepath.Join(root, "AGENTS.md"), marker)
		got := goBuildContracts(t, root)
		if got["roles"] != filepath.Join(root, "roles") || got["harness"] != filepath.Join(root, "AGENTS.md") || got["role_text"] != marker || got["harness_text"] != marker {
			t.Fatalf("binary lost its source contracts: %v", got)
		}
	}
	goBuildBundled(t, source, roots[1], home)
}

func goBuildBundled(t *testing.T, source, root, home string) {
	if err := os.Remove(filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	got := goBuildContracts(t, root)
	for key, file := range map[string]string{"harness_text": "AGENTS.md", "role_text": "roles/implementer/agent.md"} {
		original, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(file)))
		if err != nil || got[key] != string(original) {
			t.Fatalf("bundled %s: %v", key, err)
		}
	}
	if !strings.HasPrefix(got["roles"], filepath.Join(home, ".theora", "contracts")+string(filepath.Separator)) || filepath.Dir(got["harness"]) != filepath.Dir(got["roles"]) {
		t.Fatalf("missing contracts did not use one bundled root: %v", got)
	}
}

func goBuildChangedArchive(t *testing.T, root, previous string) {
	path := filepath.Join(root, "core", "config", "contracts.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	putSkillText(t, path, string(data)+"\nfunc BuildMarker() string { return \"changed\" }\n")
	changed := strings.TrimSpace(goBuildProcess(t, root, []string{"go", "list", "-export", "-f", "{{.Export}}", "./core/config"}))
	if changed == "" || changed == previous {
		t.Fatalf("changed source reused old artifact: %q", changed)
	}
}

func goBuildSource(t *testing.T, source, root string) {
	for _, name := range []string{"contracts.go", "core/config/contracts.go", "AGENTS.md", "roles"} {
		err := filepath.WalkDir(filepath.Join(source, filepath.FromSlash(name)), func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			rel, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			target := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			return os.WriteFile(target, data, 0600)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(source, "core", "config", "config.go"))
	if err != nil {
		t.Fatal(err)
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "config.go", data, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "HomeDir" {
			text := string(data[set.Position(fn.Pos()).Offset:set.Position(fn.End()).Offset])
			putSkillText(t, filepath.Join(root, "core", "config", "home.go"), "package config\nimport (\"os\";\"fmt\";\"path/filepath\")\n"+text)
			found = true
		}
	}
	if !found {
		t.Fatal("candidate HomeDir source is missing")
	}
	putSkillText(t, filepath.Join(root, "go.mod"), "module github.com/almightie0214/igor-theora\n\ngo 1.25\n")
	putSkillText(t, filepath.Join(root, "cmd", "probe", "main.go"), `package main
import ("encoding/json"; "os"; "path/filepath"; "go/ast"; "go/build"; "go/importer"; "go/parser"; "go/token"; "go/types"; "github.com/almightie0214/igor-theora/core/config")
func main() {
 if len(os.Args) > 1 { standard(); return }
 roles, harness := config.DefaultRoles(""), config.DefaultHarness()
 role, err := os.ReadFile(filepath.Join(roles, "implementer", "agent.md")); if err != nil { panic(err) }
 text, err := os.ReadFile(harness); if err != nil { panic(err) }
 if err := json.NewEncoder(os.Stdout).Encode(map[string]string{"roles":roles,"harness":harness,"role_text":string(role),"harness_text":string(text)}); err != nil { panic(err) }
}
func standard() {
 result := map[string]string{}
 if _, err := build.Default.Import("fmt", "", build.FindOnly); err != nil { result["build_error"] = err.Error() }
 set := token.NewFileSet()
 file, err := parser.ParseFile(set, "limit.go", `+"`package probe; import \"time\"; const limit = 2*time.Second`"+`, 0)
 if err != nil { panic(err) }
 conf := types.Config{Importer: importer.Default()}
 pkg, err := conf.Check("probe", set, []*ast.File{file}, nil)
 if err != nil { result["types_error"] = err.Error() } else { result["constant"] = pkg.Scope().Lookup("limit").(*types.Const).Val().ExactString() }
 if err := json.NewEncoder(os.Stdout).Encode(result); err != nil { panic(err) }
}
`)
}

func goBuildProcess(t *testing.T, dir string, argv []string) string {
	s := Spec{Role: "checker", Worktree: dir, RunAllow: [][]string{argv}}
	out, denied := runTool(t.Context(), s, argv, "go-build")
	text, ok := strings.CutSuffix(out, "\n[exit 0]")
	if denied || !ok {
		t.Fatalf("%q: denied=%t\n%s", argv, denied, out)
	}
	return text
}

func goBuildStandard(t *testing.T, root string) {
	cmd := exec.CommandContext(t.Context(), filepath.Join(root, "app.exe"), "standard")
	cmd.Dir = root
	cmd.Env = append(gate.Environment(nil), "GOROOT=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("standard package probe: %v\n%s", err, out)
	}
	var absent map[string]string
	if err := json.Unmarshal(out, &absent); err != nil || absent["build_error"] == "" || absent["types_error"] == "" {
		t.Fatalf("trimpath child unexpectedly found standard packages without GOROOT: %s; %v", out, err)
	}
	out = []byte(goBuildProcess(t, root, []string{"go", "run", "./cmd/probe", "standard"}))
	var present map[string]string
	if err := json.Unmarshal(out, &present); err != nil || present["build_error"] != "" || present["types_error"] != "" || present["constant"] != "2000000000" {
		t.Fatalf("Go run child lost standard packages: %s; %v", out, err)
	}
}

func goBuildContracts(t *testing.T, root string) map[string]string {
	out := goBuildProcess(t, root, []string{filepath.Join(root, "app.exe")})
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("binary output %q: %v", out, err)
	}
	return got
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
	for _, path := range []string{"../secret", filepath.Join(outside, "secret"), "/absolute", "C:\\absolute", "outside/secret", ".git/config", ".theora/x", ".GIT/config", ".THEORA/x", "alias/config", "nested/../file"} {
		for _, name := range []string{"read_file", "write_file", "delete_file", "edit_file", "list_dir"} {
			args := map[string]any{"path": path}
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
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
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
	deadline, _ := t.Deadline()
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
