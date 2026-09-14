package studio

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestTemporaryRegrantAfterRevocation(t *testing.T) {
	s, _, request := temporaryStudioFixture(t)
	grant := "grant-a"
	active := map[string]bool{"grant-a": true, "grant-z": true}
	port := TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: grant, Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, g string, apply func() error) error {
			if !active[g] {
				return ErrConflict
			}
			return apply()
		},
	}
	s.BindTemporaryTools(port)
	if _, err := s.DispatchTool(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	active[grant] = false
	grant = "grant-z"
	request.ID = "second-request"
	if _, err := s.DispatchTool(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	var err error
	s, err = OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	s.BindTemporaryTools(port)
	tools, err := s.InvocationTools(context.Background(), request.Lane, request.Run)
	if err != nil || !slices.ContainsFunc(tools, func(d InvocationToolDefinition) bool { return d.Name == "workspace.patch" }) {
		t.Fatal("live replacement not exposed", err)
	}
	patch := ToolCall{Lane: request.Lane, Run: request.Run, Invocation: "next", ID: "patch", Tool: "workspace.patch", Files: []PatchFile{{Path: "new.txt", Operation: "create", Content: "one"}}}
	if _, err := s.DispatchTool(context.Background(), patch); err != nil {
		t.Fatal("a valid new grant was shadowed by the revoked grant", err)
	}
}

func TestTemporaryAppliedReceiptAfterLossAndRevoke(t *testing.T) {
	t.Run("revoked", func(t *testing.T) { testTemporaryLostApplication(t, false) })
	t.Run("expired", func(t *testing.T) { testTemporaryLostApplication(t, true) })
}

func testTemporaryLostApplication(t *testing.T, expired bool) {
	t.Helper()
	s, _, request := temporaryStudioFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	expires := time.Now().Add(time.Hour)
	if expired {
		expires = time.Now().Add(250 * time.Millisecond)
	}
	revoked, lost := false, true
	port := TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: "grant", Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error {
			if revoked || !expires.After(time.Now()) {
				return ErrConflict
			}
			err := apply()
			if lost {
				cancel()
				return errors.Join(err, context.Canceled)
			}
			return err
		},
	}
	s.BindTemporaryTools(port)
	if _, err := s.DispatchTool(ctx, request); err == nil {
		t.Fatal("expected lost response")
	}
	s.Shutdown()
	var err error
	s, err = OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	lost = false
	if expired {
		time.Sleep(time.Until(expires) + time.Millisecond)
	} else {
		revoked = true
	}
	s.BindTemporaryTools(port)
	assertLostApplicationReceipt(t, s, request)
}

func assertLostApplicationReceipt(t *testing.T, s *Store, request ToolCall) {
	t.Helper()
	result, err := s.DispatchTool(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	var response struct{ Applied bool }
	if err := json.Unmarshal(result.Output, &response); err != nil {
		t.Fatal(err)
	}
	if !response.Applied {
		t.Fatal("a committed application was reported as unapplied after response loss and revoke", string(result.Output))
	}
	changed := request
	changed.Impact = "different payload"
	if _, err := s.DispatchTool(context.Background(), changed); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	unrelated := request
	unrelated.ID = "another-request"
	r, err := s.DispatchTool(context.Background(), unrelated)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(r.Output, &response) != nil || response.Applied {
		t.Fatal("another command borrowed historical success")
	}
	patch := ToolCall{Lane: request.Lane, Run: request.Run, Invocation: "after-revoke", ID: "patch", Tool: "workspace.patch", Files: []PatchFile{{Path: "forbidden.txt", Operation: "create", Content: "no"}}}
	if _, err := s.DispatchTool(context.Background(), patch); err == nil {
		t.Fatal("historical success reactivated permission")
	}
}

func TestTemporaryGrantDoesNotRetryAnEnteredEffect(t *testing.T) {
	s, _, request := temporaryStudioFixture(t)
	grant := "grant-a"
	activeEffect := false
	attempts := 0
	s.BindTemporaryTools(TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: grant, Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error {
			err := apply()
			if activeEffect {
				attempts++
				return ErrConflict
			}
			return err
		},
	})
	if _, err := s.DispatchTool(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	grant = "grant-z"
	request.ID = "second-request"
	if _, err := s.DispatchTool(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	activeEffect = true
	patch := ToolCall{Lane: request.Lane, Run: request.Run, Invocation: "effect", ID: "patch", Tool: "workspace.patch", Files: []PatchFile{{Path: "once.txt", Operation: "create", Content: "once"}}}
	if _, err := s.DispatchTool(context.Background(), patch); err == nil {
		t.Fatal("lost effect result hidden")
	}
	if attempts != 1 {
		t.Fatal("tried another grant after entering the effect", attempts)
	}
}
