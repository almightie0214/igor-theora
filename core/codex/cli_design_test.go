package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestCLIReadOnlyDesign(t *testing.T) {
	fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{cliDesignPeer}}
	client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	req := cliRequest(t)
	req.CLI.NoNativeTools = true
	for _, name := range []string{"read_file", "list_dir", "search", "run", "write_file", "reply"} {
		req.Tools = append(req.Tools, ToolSpec{Name: name, Parameters: json.RawMessage(`{"type":"object"}`)})
	}
	result, err := client.Complete(t.Context(), req)
	if err != nil || len(result.Items) < 2 || result.Items[1].Name != "read_file" {
		t.Fatal(result, err)
	}
	cliAssertStopped(t, fixture)
	launch := fixture.launches[0]
	tools := slices.Index(launch.argv, "--tools")
	if tools < 0 || tools+1 >= len(launch.argv) || launch.argv[tools+1] != "" || !slices.Contains(launch.argv, "--strict-mcp-config") {
		t.Fatal(launch.argv)
	}
	for _, name := range []string{"read_file", "list_dir", "search", "reply"} {
		if !strings.Contains(launch.prompt, `"Name":"`+name+`"`) {
			t.Fatal("missing Theora tool", name)
		}
	}
	for _, name := range []string{"run", "write_file"} {
		if strings.Contains(launch.prompt, `"Name":"`+name+`"`) {
			t.Fatal("write tool offered", name)
		}
	}
}

func cliDesignPeer(p *cliPeer) error {
	if err := p.send(cliInit, `{"type":"control_request","request_id":"native","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"touch file"}}}`); err != nil {
		return err
	}
	var reply struct {
		Response struct {
			Response struct {
				Behavior string `json:"behavior"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := p.input.Decode(&reply); err != nil {
		return err
	}
	if reply.Response.Response.Behavior != "deny" {
		return fmt.Errorf("native permission was not denied: %+v", reply)
	}
	return p.send(cliResult(`{"calls":[{"name":"read_file","arguments":{"path":"README.md"}}]}`, false))
}

func TestCLIReadOnlyUnsupportedProvider(t *testing.T) {
	fixture := &cliFixture{t: t}
	client := &CLIClient{Provider: "agy", StartAgent: fixture.start}
	req := cliRequest(t)
	req.CLI.NoNativeTools = true
	_, err := client.Complete(context.Background(), req)
	if !errors.Is(err, ErrProviderUnavailable) || !strings.Contains(err.Error(), "cannot disable native tools") || len(fixture.launches) != 0 {
		t.Fatal(err, fixture.launches)
	}
}
