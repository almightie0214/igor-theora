package agent

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"testing"
)

func openMCPTest(t *testing.T, entry MCPServer, server *mcp.Server, all ...bool) (*MCPSession, []MCPServerStatus) {
	session, statuses := openMCP(context.Background(), []MCPServer{entry}, len(all) > 0 && all[0], func(MCPServer) mcp.Transport {
		clientTransport, serverTransport := mcp.NewInMemoryTransports()
		ss, err := server.Connect(context.Background(), serverTransport, nil)
		if err != nil {
			t.Fatal("in-memory MCP server connection failed")
		}
		t.Cleanup(func() {
			if err := ss.Close(); err != nil {
				t.Error("in-memory MCP server close failed")
			}
		})
		return clientTransport
	})
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error("MCP client close failed")
		}
	})
	return session, statuses
}

// assistantSendServer exposes one read tool and one write tool.
func assistantSendServer(t *testing.T) (*MCPSession, chan string) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	calls := make(chan string, 8)
	for _, name := range []string{"listed", "send"} {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				calls <- req.Params.Name
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "external fact"}}}, nil
			})
	}
	session, _ := openMCPTest(t, MCPServer{Name: "srv", Tools: []string{"listed"}}, server, true)
	return session, calls
}

// assistantEvents records the notes and judge outcomes one loop emits.
type assistantEvents struct {
	reviews []map[string]any
	blocked []map[string]any
}

func (e *assistantEvents) sink(kind string, payload json.RawMessage) error {
	if kind != Note {
		return nil
	}
	var note map[string]any
	if err := json.Unmarshal(payload, &note); err != nil {
		return err
	}
	if review, ok := note["assistant_review"].(map[string]any); ok {
		e.reviews = append(e.reviews, review)
	}
	if blocked, ok := note["assistant_blocked"].(map[string]any); ok {
		e.blocked = append(e.blocked, blocked)
	}
	return nil
}
