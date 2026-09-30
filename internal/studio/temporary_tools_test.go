package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func temporaryStudioFixture(t *testing.T) (*Store, RunManifest, ToolCall) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "studio.sqlite"))
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Role"].(map[string]any)["ID"] = "implementer"
	material["Tools"] = []string{"workspace.read"}
	raw, _ := json.Marshal(material)
	c.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	m, err := admitSessionFixture(s, context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return s, m, ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "request", Tool: "tool.request", RequestedTool: "workspace.patch", Reason: "edit existing file", Impact: "assigned workspace"}
}

func TestTemporaryToolAdmissionReplayAndEffectFence(t *testing.T) {
	ctx := context.Background()
	s, m, c := temporaryStudioFixture(t)
	active, calls := true, 0
	port := TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			calls++
			return TemporaryToolDecision{Grant: "grant", Tool: "workspace.patch", Status: "granted", Evidence: json.RawMessage(`{"decision":"granted"}`)}, nil
		},
		Use: func(_ context.Context, got RunManifest, grant string, apply func() error) error {
			if !active || got.Digest != m.Digest || grant != "grant" {
				return ErrConflict
			}
			return apply()
		},
	}
	s.BindTemporaryTools(port)
	r, err := s.DispatchTool(ctx, c)
	if err != nil || r.Status != ToolSucceeded {
		t.Fatal(r, err)
	}
	if bytes.Contains(r.Output, []byte(`"Grant"`)) || bytes.Contains(r.Output, []byte(`"grant"`)) {
		t.Fatal("temporary Tool response exposed its trusted grant", string(r.Output))
	}
	patch := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: "patch-inv", ID: "patch", Tool: "workspace.patch", Files: []PatchFile{{Path: "source.txt", Operation: "create", Content: "once"}}}
	result, err := s.DispatchTool(ctx, patch)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal(result, err)
	}
	active = false
	replay, err := s.DispatchTool(ctx, c)
	if err != nil || !reflect.DeepEqual(r, replay) || calls != 1 {
		t.Fatal("decision replay reactivated grant", replay, err, calls)
	}
	patchReplay, err := s.DispatchTool(ctx, patch)
	if err != nil || !reflect.DeepEqual(result, patchReplay) {
		t.Fatal("effect receipt lost after revoke", err)
	}
	patch.ID = "new-patch"
	if _, err := s.DispatchTool(ctx, patch); err == nil {
		t.Fatal("new revoked Tool use")
	}
	assertTemporaryStudioReopen(t, s, m, c, port, r, &calls)
}

func assertTemporaryStudioReopen(t *testing.T, s *Store, m RunManifest, c ToolCall, port TemporaryToolPort, r ToolResult, calls *int) {
	t.Helper()
	ctx := context.Background()
	s.Shutdown()
	var err error
	s, err = OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	s.BindTemporaryTools(port)
	replay, err := s.DispatchTool(ctx, c)
	if err != nil || !reflect.DeepEqual(r, replay) || *calls != 1 {
		t.Fatal("response loss/reopen changed original result", err)
	}
	c.Impact = "different payload"
	if _, err := s.DispatchTool(ctx, c); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(m.Admission.Execution.Workspace, "source.txt"))
	if err != nil || string(raw) != "once" {
		t.Fatal(string(raw), err)
	}
	after, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(m, after) {
		t.Fatal("admission changed", err)
	}
	other := c.Lane
	other.Agent = "other"
	c.Lane = other
	if _, err := s.DispatchTool(ctx, c); err == nil {
		t.Fatal("foreign Agent receipt leak")
	}
}

func TestTemporaryToolRevokedBetweenDecisionAndApplication(t *testing.T) {
	s, m, c := temporaryStudioFixture(t)
	active := false
	s.BindTemporaryTools(TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: "grant", Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error {
			if !active {
				return ErrConflict
			}
			return apply()
		},
	})
	r, err := s.DispatchTool(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Applied bool
		Error   string
	}
	if json.Unmarshal(r.Output, &response) != nil || response.Applied || response.Error == "" {
		t.Fatal(string(r.Output))
	}
	active = true
	replay, err := s.DispatchTool(context.Background(), c)
	if err != nil || !reflect.DeepEqual(r, replay) {
		t.Fatal(err)
	}
	admissions, err := s.TemporaryToolAdmissions(context.Background(), m)
	if err != nil || len(admissions) != 0 {
		t.Fatal("old receipt caused delayed activation", admissions, err)
	}
}

func TestTemporaryToolApplicationSurvivesLostResponse(t *testing.T) {
	s, m, c := temporaryStudioFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	decision := TemporaryToolDecision{Grant: "one-grant", Tool: "workspace.patch", Status: "granted"}
	port := TemporaryToolPort{
		// Crew's durable same-command replay is separately exercised through
		// RequestTool/reopen. Here the owner returns that exact original receipt.
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return decision, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error {
			err := apply()
			cancel()
			return errors.Join(err, context.Canceled)
		},
	}
	s.BindTemporaryTools(port)
	if _, err := s.DispatchTool(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	admissions, err := s.TemporaryToolAdmissions(context.Background(), m)
	if err != nil || len(admissions) != 1 {
		t.Fatal("application not committed before response loss", admissions, err)
	}
	s.Shutdown()
	s, err = OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	port.Use = func(_ context.Context, _ RunManifest, _ string, apply func() error) error { return apply() }
	s.BindTemporaryTools(port)
	result, err := s.DispatchTool(context.Background(), c)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal(result, err)
	}
	admissions, err = s.TemporaryToolAdmissions(context.Background(), m)
	if err != nil || len(admissions) != 1 {
		t.Fatal("duplicate application", admissions, err)
	}
	patch := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: "after-reopen", ID: "patch", Tool: "workspace.patch", Files: []PatchFile{{Path: "after.txt", Operation: "create", Content: "resumed"}}}
	result, err = s.DispatchTool(context.Background(), patch)
	if err != nil || result.Status != ToolSucceeded {
		t.Fatal("valid grant not usable after reopen", result, err)
	}
}
