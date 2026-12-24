package taskloop_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 52: a Task receives configured MCP tool results and records why a server that exits is excluded while the others continue.
func TestSandboxMCPResult(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	server := filepath.Join(f.root, "catalog.cjs")
	testdir.Write(t, server, `const lines = require("node:readline").createInterface({input:process.stdin});
lines.on("line", line => {
  const {id, method, params} = JSON.parse(line);
  if (id === undefined) return;
  let result;
  switch (method) {
    case "initialize":
      result = {protocolVersion:params.protocolVersion, capabilities:{tools:{}}, serverInfo:{name:"catalog",version:"1"}};
      break;
    case "tools/list":
      result = {tools:[{name:"lookup",inputSchema:{type:"object",properties:{}}}]};
      break;
    case "tools/call":
      if (process.argv[2] === "closed") {
        require("node:fs").writeSync(2, "Catalog offline\n");
        process.exit(1);
      }
      result = {content:[{type:"text",text:"Blue edition"}]};
      break;
    default: throw Error(method);
  }
  console.log(JSON.stringify({jsonrpc:"2.0",id,result}));
});`)
	servers := map[string]config.MCPServer{}
	for _, name := range []string{"closed", "open"} {
		servers[name] = config.MCPServer{Command: []string{"node", server, name}}
	}
	testdir.WriteMCPServers(t, f.opts.Home, f.opts.Profile, servers)
	closed := call("mcp__closed__lookup")
	open := call("mcp__open__lookup")
	f.impl = testdir.Steps(
		testdir.Fixed(respond(closed)),
		testdir.Check(respond(open), func(q codex.Request) {
			if testdir.ToolOutput(q, closed.CallID) == "" {
				t.Error("missing closed MCP result")
			}
		}),
		testdir.Check(respond(write("document.txt", "Blue edition"), done()), func(q codex.Request) {
			if out := testdir.ToolOutput(q, open.CallID); !strings.Contains(out, "Blue edition") {
				t.Errorf("MCP result: %q", out)
			}
		}),
	)
	f.finish()
	if got := f.file("document.txt"); !strings.Contains(got, "Blue edition") {
		t.Errorf("MCP document: %q", got)
	}
	log := f.log.String()
	if !strings.Contains(log, "MCP closed 제외") || !strings.Contains(log, "Catalog offline") {
		t.Errorf("missing reason for dropping catalog: %s", log)
	}
}
