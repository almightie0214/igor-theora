//go:build theora_fixture && windows

package bridge

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProductionNodeRunNativeNamePolicy(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	f.nativeNames = true
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oc := fixtureOperatorAccount(t, rt, "one", 1)
	two, tc := fixtureOperatorAccount(t, rt, "two", 1)
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	c := productionExample(t, one, two, oc, tc)
	c.Crew.Routes[0].ToolNamePolicy = studio.CodexToolNamePolicy
	if err = os.WriteFile(filepath.Join(c.Binding.Execution.Workspace, "x"), []byte("native alias read"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := rt.runNodeRun(ctx, c)
	if err != nil || r.Artifacts["result"].ProducerRun == "" || len(f.bodies) != 2 {
		t.Fatal("native alias loop failed", r, err)
	}
	var count int
	if err = rt.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE json_extract(evidence,'$.OAuth.Mappings[0].native_name')='workspace_read' AND json_extract(evidence,'$.OAuth.Result.content[0].call.name')='workspace.read'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("canonical/native durable identity", count, err)
	}
}
