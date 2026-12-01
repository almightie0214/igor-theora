package codex

import (
	"context"
	"testing"
)

func checkCLIRunCall(t *testing.T) {
	fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{cliSuccess(`{"calls":[{"name":"run","arguments":{"argv":["go","version"]}}]}`)}}
	client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	req := cliRequest(t)
	resp, err := client.Complete(context.Background(), req)
	if err != nil || len(resp.Items) != 2 {
		t.Fatalf("response=%+v err=%v", resp, err)
	}
	item := resp.Items[1]
	if item.Name != "run" || item.CallID == "" || !CLIToolAllowed(item.Name, false) || !cliEqualJSONOrText(item.Arguments, `{"argv":["go","version"]}`) {
		t.Fatalf("run call=%+v", item)
	}
	cliAssertStopped(t, fixture)
}
