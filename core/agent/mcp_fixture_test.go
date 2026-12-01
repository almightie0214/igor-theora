package agent

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"testing"
)

func openMCPTest(t *testing.T, entry MCPServer, server *mcp.Server) (*MCPSession, []MCPServerStatus) {
	session, statuses := openMCP(context.Background(), []MCPServer{entry}, MCPScope{}, func(MCPServer) mcp.Transport {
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
