package bridge

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRotationSettingsQueryAndCAS(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	q := localQuery{Project: "project", Provider: "openai"}
	initial := localRequest(t, api, token, "/api/studio/rotation/query", q)
	if initial.Code != 200 {
		t.Fatalf("initial policy: %d %s", initial.Code, initial.Body.String())
	}
	var p studio.RotationSnapshot
	if err := json.Unmarshal(initial.Body.Bytes(), &p); err != nil || p.Revision != 0 || p.Mode != studio.RotationContinuity {
		t.Fatalf("default: %+v %v", p, err)
	}
	c := localRotationCommand{Project: "project", Command: "rotation-ui", Provider: "openai", Mode: studio.RotationSequential}
	first := localRequest(t, api, token, "/api/studio/rotation", c)
	replay := localRequest(t, api, token, "/api/studio/rotation", c)
	if first.Code != 200 || replay.Body.String() != first.Body.String() {
		t.Fatalf("replay: %s / %s", first.Body, replay.Body)
	}
	c.Command = "stale"
	if w := localRequest(t, api, token, "/api/studio/rotation", c); w.Code < 400 {
		t.Fatal("stale accepted")
	}
	if _, err := rt.agents.store.Rotation(context.Background(), studio.PolicyCaller{Principal: "operator", Administrator: true}, "openai", 1); err != nil {
		t.Fatal(err)
	}
}

func TestResourceSettingsQueryAuthority(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	resources := localRequest(t, api, token, "/api/resources/query", map[string]any{"Project": "project", "After": 0, "Limit": 50})
	if resources.Code != 200 {
		t.Fatalf("resources without Goal: %d %s", resources.Code, resources.Body)
	}
	var data struct {
		Project string
		Studio  struct{ Status string }
		Flow    json.RawMessage
	}
	if err := json.Unmarshal(resources.Body.Bytes(), &data); err != nil || data.Project != "project" || data.Studio.Status != "ok" {
		t.Fatalf("resources: %+v %v", data, err)
	}
	if data.Flow != nil {
		t.Fatalf("resources exposed removed Flow projection: %s", data.Flow)
	}
	cfg := api.config
	cfg.Administrator = false
	reader, bearer, err := rt.newLocalAPI(cfg, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if w := localRequest(t, reader, bearer, "/api/resources/query", map[string]any{"Project": "project", "Limit": 50}); w.Code != 403 {
		t.Fatal("global resources exposed to non-admin", w.Code)
	}
}
