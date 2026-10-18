package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// The test executable doubles as a stdio MCP server, without an SDK import here.
func TestDesignMCPProcess(t *testing.T) {
	t.Parallel()
	if os.Getenv("THEORA_MCP_TEST") != "child" {
		return
	}
	marker := os.Getenv("THEORA_MCP_MARKER")
	decoder, encoder := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		err := decoder.Decode(&request)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			os.Exit(2)
		}
		if len(request.ID) == 0 {
			continue
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "test", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "look", "description": "Read facts", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": true}}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "external fact https://example.com/source"}}}
		default:
			if encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32601, "message": "unknown method"}}) != nil {
				os.Exit(3)
			}
			continue
		}
		if encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}) != nil {
			os.Exit(4)
		}
	}
	if os.WriteFile(marker, []byte("closed"), 0600) != nil {
		os.Exit(5)
	}
	os.Exit(0)
}

func writeDesignMCP(t *testing.T, f *fixture) string {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(f.e.deps.ProjectPath, "mcp-closed")
	entry := config.MCPServer{Command: []string{exe, "-test.run=^TestDesignMCPProcess$"}, Env: map[string]string{"THEORA_MCP_TEST": "child", "THEORA_MCP_MARKER": marker}, Token: "secret-token"}
	data, err := json.Marshal(map[string]any{"servers": map[string]any{"srv": entry, "invalid": config.MCPServer{URL: "http://secret-token.example.com", Token: "secret-token"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.write(".theora/config/mcp.json", string(data))
	return marker
}

func readMCPStatus(t *testing.T, f *fixture) map[string]agent.MCPServerStatus {
	data, err := os.ReadFile(filepath.Join(f.e.deps.ProjectPath, ".theora", "data", "mcp-status.json"))
	if err != nil {
		t.Fatal(err)
	}
	var status struct {
		At      time.Time                        `json:"at"`
		Servers map[string]agent.MCPServerStatus `json:"servers"`
	}
	if err := json.Unmarshal(data, &status); err != nil || !status.At.Equal(f.clock.Now()) {
		t.Fatal(string(data), err)
	}
	if strings.Contains(string(data), "secret-token") || strings.Contains(string(data), "THEORA_MCP_MARKER") {
		t.Fatal("credentials in status", string(data))
	}
	return status.Servers
}

func TestDesignTurnMCP(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"success", "failure", "cancel"} {
		t.Run(outcome, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			marker := writeDesignMCP(t, f)
			turn := queueDesign(t, f, 0, "Look outside the repository")
			entered := make(chan struct{}, 1)
			f.provider.set("/designer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if !hasMCPTool(req) {
					return codex.Response{}, errors.New("MCP tools absent from design spec")
				}
				if n == 0 {
					return response(toolCall("mcp__srv__look", map[string]any{})), nil
				}
				found := false
				for _, item := range req.Items {
					found = found || strings.Contains(item.Output, "external fact https://example.com/source")
				}
				if !found {
					return codex.Response{}, errors.New("MCP output missing")
				}
				entered <- struct{}{}
				switch outcome {
				case "failure":
					return codex.Response{}, errors.New("provider failed")
				case "cancel":
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
				return response(toolCall("reply", map[string]any{"text": "Found the source"})), nil
			})
			f.tick()
			awaitSignal(t, entered)
			if outcome == "cancel" {
				f.e.designers[turn.ChatID].cancel()
			}
			finishDesigner(t, f)
			if data, err := os.ReadFile(marker); err != nil || string(data) != "closed" {
				t.Fatal("MCP command was not closed", string(data), err)
			}
			states := readMCPStatus(t, f)
			if len(states) != 2 || states["srv"].State != "connected" || states["srv"].Tools != 1 || states["invalid"].State != "error" {
				t.Fatal(states)
			}
			checkDesignMCPOutcome(t, f, turn, outcome)
			// Replacing the credential file is observed by the next turn, not a cached session.
			f.write(".theora/config/mcp.json", `{"servers":{}}`)
			session, err := f.e.openDesignMCP(f.ctx, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := session.Close(); err != nil {
				t.Fatal(err)
			}
			if len(readMCPStatus(t, f)) != 0 {
				t.Fatal("old MCP status retained")
			}
		})
	}
	for _, file := range []string{"missing", "broken"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			if file == "broken" {
				f.write(".theora/config/mcp.json", `{"servers":`)
			}
			queueDesign(t, f, 0, "No MCP available")
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if hasMCPTool(req) {
					return codex.Response{}, errors.New("unexpected MCP tools")
				}
				return response(toolCall("reply", map[string]any{"text": "still answering"})), nil
			})
			f.tick()
			finishDesigner(t, f)
			states := readMCPStatus(t, f)
			if file == "missing" && len(states) != 0 {
				t.Fatal(states)
			}
			if file == "broken" && (len(states) != 1 || states["file"].State != "error" || states["file"].Error == "") {
				t.Fatal(states)
			}
		})
	}
}

func checkDesignMCPOutcome(t *testing.T, f *fixture, turn store.DesignTurn, outcome string) {
	row := readDesignTurn(t, f, turn)
	if outcome == "success" && row.Answer != "Found the source" {
		t.Fatal(row)
	}
	if outcome == "failure" && row.Error == "" {
		t.Fatal(row)
	}
	if outcome == "cancel" {
		run, err := f.db.LastRun(f.ctx, designRef(), "design")
		if err != nil || run.Status != "interrupted" {
			t.Fatal(run, err)
		}
	}
}

func hasMCPTool(req codex.Request) bool {
	for _, tool := range req.Tools {
		if strings.HasPrefix(tool.Name, "mcp__") {
			return true
		}
	}
	return false
}

func TestDesignMCPOnlyChat(t *testing.T) {
	t.Parallel()
	t.Run("review", func(t *testing.T) {
		t.Parallel()
		f := newDesignFixture(t, nil)
		marker := writeDesignMCP(t, f)
		queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
		f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if hasMCPTool(req) {
				return codex.Response{}, errors.New("MCP leaked into review")
			}
			return designReviewResponse(), nil
		})
		if err := f.e.startDesigner(f.ctx); err != nil {
			t.Fatal(err)
		}
		finishDesigner(t, f)
		assertNoMCPFiles(t, f, marker)
	})
	t.Run("consult", func(t *testing.T) {
		t.Parallel()
		f := newConsultFixture(t)
		marker := writeDesignMCP(t, f)
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Round: 1, StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		a := &attemptState{task: f.task("t1"), role: "designer", worktree: f.e.deps.ProjectPath, runID: id}
		spec := f.e.maestroSpec(f.ctx, a, false)
		if spec.MCP != nil || !spec.Consult {
			t.Fatal("consult spec has MCP")
		}
		f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if hasMCPTool(req) {
				return codex.Response{}, errors.New("MCP leaked into consult")
			}
			return response(toolCall("reply", map[string]any{"text": "consult answer"})), nil
		})
		if _, err := agent.Run(f.ctx, spec); err != nil {
			t.Fatal(err)
		}
		assertNoMCPFiles(t, f, marker)
	})
}

func assertNoMCPFiles(t *testing.T, f *fixture, marker string) {
	for _, path := range []string{marker, filepath.Join(f.e.deps.ProjectPath, ".theora", "data", "mcp-status.json")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(fmt.Sprintf("unexpected MCP activity at %s: %v", path, err))
		}
	}
}
