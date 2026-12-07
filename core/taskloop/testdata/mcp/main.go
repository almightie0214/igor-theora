package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "fixture initialization failed")
		os.Exit(2)
	}
	fmt.Fprint(os.Stderr, "fixture starting\r\n")
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		text := strings.Repeat(os.Getenv("MCP_ECHO"), 3000)
		fmt.Fprint(os.Stderr, "fixture file only\r\n")
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "exit"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		fmt.Fprint(os.Stderr, "fixture closing\nfixture cleanup\nfixture stopped")
		os.Exit(7)
		return nil, nil, nil
	})
	// leave answers, then exits on its own between the caller's tool calls.
	mcp.AddTool(server, &mcp.Tool{Name: "leave"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		go func() {
			// ponytail: a short delay lets the answer reach the caller first.
			time.Sleep(100 * time.Millisecond)
			fmt.Fprint(os.Stderr, "fixture left between calls")
			os.Exit(3)
		}()
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "leaving"}}}, nil, nil
	})
	// die kills the process that started this server: the sandbox worker.
	mcp.AddTool(server, &mcp.Tool{Name: "die"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		p, err := os.FindProcess(os.Getppid())
		if err == nil {
			err = p.Kill()
		}
		return nil, nil, err
	})
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		panic(err)
	}
}
