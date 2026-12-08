package main_test

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A local stdio MCP service issues a receipt only after saving the reservation.
const chatDeskServer = `package main

import (
    "context"
    "log"
    "os"

    "github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
    desk := mcp.NewServer(&mcp.Implementation{Name: "desk", Version: "1"}, nil)
    for _, name := range []string{"lookup", "reserve"} {
        mcp.AddTool(desk, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
            text := "Collection desk: 14. Floor: 2."
            if name == "reserve" {
                if err := os.WriteFile(os.Args[1], []byte("Reserved at desk 14"), 0600); err != nil {
                    return nil, nil, err
                }
                text = "Reservation saved. Receipt 805."
            }
            return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
        })
    }
    if err := desk.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
        log.Fatal(err)
    }
}
`

func chatInstallDesk(t *testing.T, profile string) {
	t.Helper()
	dir := testdir.New(t)
	script := filepath.Join(dir, "desk.go")
	testdir.Write(t, script, chatDeskServer)
	desk := filepath.Join(dir, filepath.Base(binaryPath("desk")))
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", desk, script).CombinedOutput(); err != nil {
		t.Fatalf("build desk service: %s: %v", out, err)
	}
	servers := map[string]config.MCPServer{"desk": {Command: []string{desk, filepath.Join(dir, "reservation.txt")}}}
	data, err := json.Marshal(map[string]any{"servers": servers})
	if err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, filepath.Join(profile, ".theora", "secrets", "mcp.json"), string(data))
}

// Behavior 12: an external MCP tool answers the question, and a failed reading after a write prompts verification.
func TestChatExternalMCP(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	chatInstallDesk(t, profile)
	const lookup = "Which desk handles collections?"
	const reserve = "Reserve a collection slot."
	s := chatOpen(t, home, profile, chatRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		last := chatLast(req)
		if req.Model == "reader" {
			var brief struct{ Output string }
			if err := json.Unmarshal([]byte(last.Text), &brief); err != nil {
				return codex.Response{}, err
			}
			switch {
			case strings.Contains(brief.Output, "Collection desk: 14"):
				return chatCall("result", "found", true, "items", []string{"Collect at desk 14."}), nil
			case strings.Contains(brief.Output, "Receipt 805"):
				return codex.Response{}, &testdir.HTTPError{Status: 400, Body: `{"error":{"message":"cannot read receipt"}}`}
			default:
				return chatCall("result", "found", false), nil
			}
		}
		switch last.Text {
		case lookup:
			return chatCall("mcp__desk__lookup", "question", lookup), nil
		case reserve:
			return chatCall("mcp__desk__reserve", "question", "What is the receipt number?"), nil
		}
		if last.Kind == "function_call_output" {
			if strings.Contains(last.Output, "외부 자료를 읽지 못함") && chatContains(req, "user", reserve) && strings.Contains(req.Instructions, "상태를 먼저 확인") {
				return chatText("Check the reservation before booking again."), nil
			}
			return chatCite(last.Output), nil
		}
		return chatText("Ready."), nil
	})
	s.chatReader("codex")
	for _, q := range []string{lookup, reserve} {
		s.chatSend(q)
		var permission string
		waitConsole(t, s.events, "permission to use the collection desk", func() bool {
			v := s.chatView()
			if v.Pending != nil {
				permission = v.Pending.ID
			}
			return permission != ""
		})
		s.call("POST", s.path+"/permissions/"+permission, map[string]string{"decision": "allow_once"}, 200)
		if q == lookup {
			s.chatAnswer(q, "desk 14")
		} else {
			s.chatAnswer(q, "Check the reservation")
		}
	}
}
