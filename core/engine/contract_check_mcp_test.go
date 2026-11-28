package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkLandingMCP(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Run("MCP screenshot", checkLookMCP)
}

func checkLookMCP(t *testing.T) {
	t.Run("URL dial", checkMCPURLDial)
	dir, err := config.SecretsDir()
	designOK(t, err)
	path := filepath.Join(dir, "mcp.json")
	designOK(t, os.MkdirAll(filepath.Dir(path), 0700))
	designOK(t, os.WriteFile(path, []byte(`{"servers":{"screen":{"command":["fixture-mcp","--origin","{serve}"],"env":{"CHECK_ORIGIN":"{serve}/env","HEADLESS":"1"}},"task":{"command":["unexpected","{worktree}"]},"mixed":{"command":["unexpected","{serve}","{worktree}"]},"plain":{"command":["unexpected"]},"remote":{"url":"https://example.invalid"}}}`), 0600))
	t.Cleanup(func() { designOK(t, os.Remove(path)) })
	for _, mode := range []string{"success", "reopen", "initialize", "tools/list", "no serve"} {
		t.Run(mode, func(t *testing.T) { checkMCPRun(t, mode) })
	}
}

func checkMCPURLDial(t *testing.T) {
	for _, tc := range []struct {
		name string
		dir  func() (string, error)
	}{
		{"secrets", config.SecretsDir},
		{"settings only", config.SettingsDir},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) {
			f := newDesignFixture(t, nil)
			dir, err := tc.dir()
			designOK(t, err)
			path := filepath.Join(dir, "mcp.json")
			designOK(t, os.MkdirAll(filepath.Dir(path), 0700))
			designOK(t, os.WriteFile(path, []byte(`{"servers":{"remote":{"url":"https://127.0.0.1:65536"}}}`), 0600))
			t.Cleanup(func() { designOK(t, os.Remove(path)) })
			session, err := f.e.openDesignMCP(f.ctx)
			designOK(t, err)
			defer func() { designOK(t, session.Close()) }()
			data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "mcp-status.json"))
			designOK(t, err)
			var status struct {
				Servers map[string]agent.MCPServerStatus `json:"servers"`
			}
			designOK(t, json.Unmarshal(data, &status))
			if tc.name == "settings only" {
				if len(status.Servers) != 0 {
					t.Fatal("MCP read settings-only servers", status.Servers)
				}
				return
			}
			remote := status.Servers["remote"]
			if remote.State != "error" || !strings.Contains(remote.Error, "unknown memory address: tcp 127.0.0.1:65536") {
				t.Fatalf("URL MCP bypassed fixture dial: %+v", remote)
			}
		}))
	}
}

func checkMCPRun(t *testing.T, mode string) {
	synctest.Test(t, func(t *testing.T) { bubbleCheckMCPRun(t, mode) })
}

func bubbleCheckMCPRun(t *testing.T, mode string) {
	f := newCheckFixture(t, `{"run_allow":[]}`)
	var pixels bytes.Buffer
	designOK(t, png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	ready := make(chan struct{})
	var readyOnce sync.Once
	srv := f.network.server(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { readyOnce.Do(func() { close(ready) }) }))
	if mode != "no serve" {
		f.write("theora.check.json", `{"run_allow":[],"serve":{"argv":["fixture"],"url":"`+srv.URL+`/app?mode=ready"}}`)
	}
	process := &checkServer{done: make(chan struct{})}
	f.e.deps.startCheckProcess = func(context.Context, string, []string, map[string]string, io.Writer) (checkProcess, error) {
		return process, nil
	}
	p := &checkMCPPipe{t: t, peer: &assistantMCPPeer{t: t}, mode: mode, origin: srv.URL, ready: ready, image: pixels.Bytes(), done: make(chan struct{})}
	f.e.deps.startMCPCommand = p.start
	a := &attemptState{task: graph.Task{GoalID: store.CheckGoal, ID: store.CheckTask}, stage: "check", worktree: f.dir}
	spec := f.e.agentSpec(f.ctx, a, "checker")
	var notes []string
	spec.Provider = f.provider
	spec.Sink = func(kind string, data json.RawMessage) error {
		if kind == agent.Note {
			notes = append(notes, string(data))
		}
		return nil
	}
	f.provider.set("check/checker", checkMCPProvider(t, mode, pixels.Bytes()))
	dir := t.TempDir()
	result, _, err := f.e.executeCheck(f.ctx, a, spec, "G-1", dir)
	designOK(t, err)
	if mode == "no serve" {
		if p.starts != 0 {
			t.Fatal("MCP started without serve")
		}
		return
	}
	if p.starts != 1 || p.stops != 1 || !p.closed || !p.readClosed {
		t.Fatalf("MCP lifetime: starts=%d stops=%d inputClosed=%v outputClosed=%v", p.starts, p.stops, p.closed, p.readClosed)
	}
	awaitSignal(t, f.waitCtx, p.done)
	select {
	case <-process.done:
	default:
		t.Fatal("serve was not stopped")
	}
	if mode != "success" && mode != "reopen" {
		if len(notes) == 0 || !strings.Contains(strings.Join(notes, "\n"), `"mcp_error"`) {
			t.Fatal("missing MCP failure note", notes)
		}
		return
	}
	checkMCPEvidence(t, dir, pixels.Bytes(), result, p.peer.called())
}

func checkMCPEvidence(t *testing.T, dir string, pixels []byte, result checkResult, calls []string) {
	data, err := os.ReadFile(filepath.Join(dir, "look-1.png"))
	if err != nil || !bytes.Equal(data, pixels) || len(result.Items) != 1 || !slices.Equal(result.Items[0].Evidence, []string{"look-1.png"}) {
		t.Fatal("screenshot was not accepted as evidence", result, err)
	}
	if !slices.Equal(calls, []string{"mail_send", "web_read"}) {
		t.Fatal("MCP calls", calls)
	}
}

func checkMCPProvider(t *testing.T, mode string, pixels []byte) script {
	return func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			var tools []string
			for _, tool := range req.Tools {
				if strings.HasPrefix(tool.Name, "mcp__") {
					tools = append(tools, tool.Name)
					if strings.Contains(string(tool.Parameters), `"reason"`) {
						t.Error("checker received approval reason", tool)
					}
				}
			}
			if mode == "success" || mode == "reopen" {
				if !slices.Equal(tools, []string{"mcp__screen__mail_send", "mcp__screen__screenshot"}) {
					t.Fatal("wrong checker tools", tools)
				}
				return response(toolCall("mcp__screen__mail_send", map[string]any{"text": "click"}), toolCall("mcp__screen__screenshot", map[string]any{"text": "screen-image"})), nil
			}
			if len(tools) != 0 {
				t.Fatal("MCP tools exposed", tools)
			}
			return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{}})), nil
		}
		checkMCPDelivery(t, req, pixels, n > 1)
		if mode == "reopen" && n == 1 {
			return response(toolCall("look", agent.LookRequest{Evidence: "look-1.png"})), nil
		}
		return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{{Item: "screen", Result: "pass", Reason: "seen", Evidence: []string{"look-1.png"}}}})), nil
	}
}

func checkMCPDelivery(t *testing.T, req codex.Request, pixels []byte, reopened bool) {
	outputs := map[string]string{}
	var images []codex.Item
	delivered := false
	for _, item := range req.Items {
		if item.Kind == "function_call_output" {
			outputs[item.CallID] = item.Output
		}
		if item.Kind == "message" && item.Role == "user" {
			if len(item.Images) > 0 {
				images = append(images, item)
			} else if strings.Contains(item.Text, "look-1.png") && strings.Contains(item.Text, "look{evidence}") {
				delivered = true
			}
		}
	}
	if outputs["mcp__screen__mail_send"] != "sent [redacted]" {
		t.Errorf("MCP text secret was not redacted: %q", outputs["mcp__screen__mail_send"])
	}
	if outputs["mcp__screen__screenshot"] != "look-1.png" {
		t.Errorf("MCP image output = %q, want look-1.png", outputs["mcp__screen__screenshot"])
	}
	if reopened && (!delivered || outputs["look"] != "look-1.png") {
		t.Errorf("evidence was not re-opened after delivery: delivered=%v output=%q", delivered, outputs["look"])
	}
	checkMCPImages(t, images, pixels)
}

func checkMCPImages(t *testing.T, images []codex.Item, pixels []byte) {
	if len(images) != 1 || images[0].Text != "# Look\n\nlook-1.png" || len(images[0].Images) != 1 || images[0].Images[0].Mime != "image/png" || !bytes.Equal(images[0].Images[0].Data, pixels) {
		t.Errorf("image message did not carry the exact evidence name and bytes: %+v", images)
	}
}

type checkMCPPipe struct {
	t                  *testing.T
	peer               *assistantMCPPeer
	mode, origin       string
	image              []byte
	ready              <-chan struct{}
	done               chan struct{}
	starts, stops      int
	closed, readClosed bool
}

type checkMCPInput struct {
	io.WriteCloser
	closed chan struct{}
	once   sync.Once
}

func (w *checkMCPInput) Close() error {
	w.once.Do(func() { close(w.closed) })
	return w.WriteCloser.Close()
}

type checkMCPOutput struct {
	io.ReadCloser
	closed chan struct{}
	once   sync.Once
}

func (r *checkMCPOutput) Close() error {
	r.once.Do(func() { close(r.closed) })
	return r.ReadCloser.Close()
}

func (p *checkMCPPipe) start(_ context.Context, argv, env []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	p.starts++
	select {
	case <-p.ready:
	default:
		p.t.Error("MCP started before serve responded")
	}
	if p.starts != 1 || !slices.Equal(argv, []string{"fixture-mcp", "--origin", p.origin}) || !slices.Contains(env, "CHECK_ORIGIN="+p.origin+"/env") || !slices.Contains(env, "HEADLESS=1") {
		return nil, nil, nil, errors.New("unexpected MCP command or environment")
	}
	input, writer := io.Pipe()
	reader, output := io.Pipe()
	tracked := &checkMCPInput{WriteCloser: writer, closed: make(chan struct{})}
	trackedOut := &checkMCPOutput{ReadCloser: reader, closed: make(chan struct{})}
	go p.serve(input, output)
	return tracked, trackedOut, func() error {
		p.stops++
		select {
		case <-tracked.closed:
			p.closed = true
		default:
		}
		select {
		case <-trackedOut.closed:
			p.readClosed = true
		default:
		}
		return errors.Join(input.Close(), output.Close())
	}, nil
}

func (p *checkMCPPipe) serve(input io.ReadCloser, output io.WriteCloser) {
	defer close(p.done)
	defer input.Close()
	defer output.Close()
	dec := json.NewDecoder(input)
	for {
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(raw, &msg) != nil {
			return
		}
		if msg.Method == p.mode {
			if _, err := fmt.Fprintf(output, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"fixture failed"}}`+"\n", msg.ID); err != nil {
				return
			}
			continue
		}
		body := strings.Replace(string(raw), `"screenshot"`, `"web_read"`, 1)
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		out := httptest.NewRecorder()
		p.peer.serve(out, req)
		body = strings.Replace(out.Body.String(), `"name":"web_read"`, `"name":"screenshot"`, 1)
		body = strings.Replace(body, `{"text":"sent","type":"text"}`, `{"text":"sent 1","type":"text"}`, 1)
		image := `{"data":"` + base64.StdEncoding.EncodeToString(p.image) + `","mimeType":"image/png","type":"image"}`
		body = strings.Replace(body, `{"text":"screen-image","type":"text"}`, image, 1)
		if _, err := io.WriteString(output, body); err != nil {
			return
		}
	}
}
