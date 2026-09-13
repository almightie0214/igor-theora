package crew

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func temporaryFixture(t *testing.T, role RoleID) (Root, DelegateToolCommand, TemporaryCaller, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "crew.sqlite")
	_, store := openTestStore(t, path)
	config := snapshotFixture(t)
	config.Registry.Agents[0].Role = role
	config.Contracts[0].Role, config.Routes[0].Role = role, role
	config.Contracts[0].Path = "roles/" + string(role) + "/agent.md"
	tools := []ToolID{"workspace.read", "workspace.patch", "process.run"}
	p := &config.Registry.Agents[0].Tools
	p.ToolCatalog = tools
	p.Scopes = ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}
	stored, err := store.Publish(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	b := TemporaryBinding{Project: "p", Goal: "goal", Task: "task", Work: "implement", AgentRun: "run", Agent: "a", Role: role, ConfigRevision: stored.Revision, ConfigDigest: stored.Digest, ScopeDigest: Digest{1}, GoalObjective: "original goal", TaskObjective: "current task"}
	c := DelegateToolCommand{Command: "delegate", Binding: b, Tool: "workspace.patch", Reason: "edit existing task file", ExpiresAt: time.Now().Add(time.Hour)}
	return Root{store: store}, c, TemporaryCaller{Project: "p", Principal: "operator", Authority: "host", Tools: tools}, path
}

func currentTemporary(context.Context) error { return nil }
func temporaryRequest(c DelegateToolCommand) RequestToolCommand {
	return RequestToolCommand{Command: "request", Binding: c.Binding, Tool: c.Tool, Reason: "modify existing source", Impact: "only assigned workspace"}
}

func TestTemporaryToolDurableDecisionAndRevoke(t *testing.T) {
	ctx := context.Background()
	r, c, caller, path := temporaryFixture(t, RoleImplementer)
	d, err := r.DelegateTool(ctx, caller, c, currentTemporary)
	if err != nil {
		t.Fatal(err)
	}
	q := temporaryRequest(c)
	g, err := r.RequestTool(ctx, q, currentTemporary)
	if err != nil || g.Status != "granted" {
		t.Fatal(g, err)
	}
	used := 0
	if err := r.WithTemporaryTool(ctx, c.Binding, g.Grant, currentTemporary, func(TemporaryResult) error { used++; return nil }); err != nil {
		t.Fatal(err)
	}
	if used != 1 {
		t.Fatal(used)
	}
	if _, err := r.Resolve(ctx, ResolveRequest{Project: "p", Revision: c.Binding.ConfigRevision, ConfigDigest: c.Binding.ConfigDigest, Agent: "a", Tools: []ToolID{"workspace.patch"}}); err == nil {
		t.Fatal("permanent Agent authority changed")
	}
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, store := openTestStore(t, path)
	r = Root{store: store}
	never := func(context.Context) error { t.Fatal("replay re-evaluated decision"); return nil }
	again, err := r.RequestTool(ctx, q, never)
	if err != nil || !reflect.DeepEqual(g, again) {
		t.Fatal(again, err)
	}
	dagain, err := r.DelegateTool(ctx, caller, c, never)
	if err != nil || !reflect.DeepEqual(d, dagain) {
		t.Fatal(dagain, err)
	}
	q.Impact = "changed payload"
	if _, err := r.RequestTool(ctx, q, currentTemporary); !errors.Is(err, ErrCommandConflict) {
		t.Fatal(err)
	}
	assertTemporaryRevoke(t, r, c, g)
}

func assertTemporaryRevoke(t *testing.T, r Root, c DelegateToolCommand, g TemporaryResult) {
	t.Helper()
	ctx := context.Background()
	q := temporaryRequest(c)
	never := func(context.Context) error { t.Fatal("receipt re-evaluated authority"); return nil }
	revoke := RevokeToolCommand{Project: "p", Command: "revoke", Delegation: c.Command, Reason: "withdrawn"}
	receipt, err := r.RevokeTool(ctx, revoke)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.WithTemporaryTool(ctx, c.Binding, g.Grant, currentTemporary, func(TemporaryResult) error { t.Fatal("revoked effect"); return nil }); !errors.Is(err, ErrTemporaryDenied) {
		t.Fatal(err)
	}
	again, err := r.RequestTool(ctx, q, never)
	if err != nil || !reflect.DeepEqual(g, again) {
		t.Fatal("historical receipt changed", again, err)
	}
	replayed, err := r.RevokeTool(ctx, revoke)
	if err != nil || !reflect.DeepEqual(receipt, replayed) {
		t.Fatal(replayed, err)
	}
	states, err := r.QueryTemporaryTools(ctx, "p", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		if s.State != "revoked" {
			t.Fatal(s)
		}
	}
}

func TestTemporaryToolScopeAndDenial(t *testing.T) {
	ctx := context.Background()
	for _, role := range []RoleID{RoleReviewer, RoleConductor, RoleBudgetConductor} {
		t.Run(string(role), func(t *testing.T) {
			r, c, caller, _ := temporaryFixture(t, role)
			if _, err := r.DelegateTool(ctx, caller, c, currentTemporary); !errors.Is(err, ErrTemporaryDenied) {
				t.Fatal(err)
			}
			g, err := r.RequestTool(ctx, temporaryRequest(c), currentTemporary)
			if err != nil || g.Status != "denied" {
				t.Fatal(g, err)
			}
		})
	}
	r, c, caller, _ := temporaryFixture(t, RoleImplementer)
	badCaller := caller
	badCaller.Tools = []ToolID{"workspace.read"}
	if _, err := r.DelegateTool(ctx, badCaller, c, currentTemporary); !errors.Is(err, ErrTemporaryDenied) {
		t.Fatal(err)
	}
	if _, err := r.DelegateTool(ctx, caller, c, currentTemporary); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*TemporaryBinding){
		func(b *TemporaryBinding) { b.Agent = "another" }, func(b *TemporaryBinding) { b.Task = "another" },
		func(b *TemporaryBinding) { b.ScopeDigest = Digest{2} }, func(b *TemporaryBinding) { b.AgentRun = "another" },
	} {
		q := temporaryRequest(c)
		change(&q.Binding)
		q.Command = "request-" + q.Binding.AgentRun + "-" + q.Binding.Task + "-" + string(q.Binding.Agent) + "-" + string(rune(q.Binding.ScopeDigest[0]+65))
		g, err := r.RequestTool(ctx, q, currentTemporary)
		if err != nil || g.Status != "denied" {
			t.Fatal(g, err)
		}
	}
	config, err := r.QueryCurrent(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	config.Registry.Agents[0].Tools.Authority.Deny = []ToolID{c.Tool}
	_, err = r.Publish(ctx, PublishCommand{Project: "p", Command: "deny", ExpectedRevision: config.Revision, SchemaVersion: ConfigSchemaVersion, Registry: config.Registry, Contracts: config.Contracts, Routes: config.Routes})
	if err != nil {
		t.Fatal(err)
	}
	g, err := r.RequestTool(ctx, temporaryRequest(c), currentTemporary)
	if err != nil || g.Status != "denied" {
		t.Fatal(g, err)
	}
}

func TestTemporaryToolExpiryAndWorkEnd(t *testing.T) {
	ctx := context.Background()
	for _, ended := range []bool{false, true} {
		r, c, caller, _ := temporaryFixture(t, RoleImplementer)
		if !ended {
			c.ExpiresAt = time.Now().Add(100 * time.Millisecond)
		}
		if _, err := r.DelegateTool(ctx, caller, c, currentTemporary); err != nil {
			t.Fatal(err)
		}
		g, err := r.RequestTool(ctx, temporaryRequest(c), currentTemporary)
		if err != nil || g.Status != "granted" {
			t.Fatal(g, err)
		}
		current := currentTemporary
		if ended {
			current = func(context.Context) error { return ErrTemporaryWorkEnded }
		} else {
			time.Sleep(time.Until(c.ExpiresAt) + time.Millisecond)
		}
		if err := r.WithTemporaryTool(ctx, c.Binding, g.Grant, current, func(TemporaryResult) error { t.Fatal("ended Tool ran"); return nil }); err == nil {
			t.Fatal("missing fence")
		}
		states, err := r.QueryTemporaryTools(ctx, "p", nil)
		if err != nil {
			t.Fatal(err)
		}
		want := "expired"
		if ended {
			want = "ended"
		}
		for _, s := range states {
			if s.State != want {
				t.Fatal(s)
			}
		}
	}
}

func TestTemporaryToolRevokeWaitsForEffectSettlement(t *testing.T) {
	ctx := context.Background()
	r, c, caller, _ := temporaryFixture(t, RoleImplementer)
	if _, err := r.DelegateTool(ctx, caller, c, currentTemporary); err != nil {
		t.Fatal(err)
	}
	g, err := r.RequestTool(ctx, temporaryRequest(c), currentTemporary)
	if err != nil {
		t.Fatal(err)
	}
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- r.WithTemporaryTool(ctx, c.Binding, g.Grant, currentTemporary, func(TemporaryResult) error { close(entered); <-release; return nil })
	}()
	<-entered
	revoked := make(chan error, 1)
	go func() {
		_, err := r.RevokeTool(ctx, RevokeToolCommand{Project: "p", Command: "stop", Delegation: c.Command, Reason: "stop"})
		revoked <- err
	}()
	select {
	case err := <-revoked:
		t.Fatal("revocation bypassed active effect", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-revoked; err != nil {
		t.Fatal(err)
	}
}

func TestTemporaryToolCurrentPolicyFencesExistingGrant(t *testing.T) {
	for _, deny := range []bool{false, true} {
		r, c, caller, _ := temporaryFixture(t, RoleImplementer)
		ctx := context.Background()
		if _, err := r.DelegateTool(ctx, caller, c, currentTemporary); err != nil {
			t.Fatal(err)
		}
		g, err := r.RequestTool(ctx, temporaryRequest(c), currentTemporary)
		if err != nil {
			t.Fatal(err)
		}
		config, err := r.QueryCurrent(ctx, "p")
		if err != nil {
			t.Fatal(err)
		}
		if deny {
			config.Registry.Agents[0].Tools.Authority.Deny = []ToolID{c.Tool}
		} else {
			config.Registry.Agents[0].Tools.Scopes.Origin = []ToolID{"workspace.read"}
		}
		_, err = r.Publish(ctx, PublishCommand{Project: "p", Command: "narrow", ExpectedRevision: config.Revision, SchemaVersion: config.SchemaVersion, Registry: config.Registry, Contracts: config.Contracts, Routes: config.Routes})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.WithTemporaryTool(ctx, c.Binding, g.Grant, currentTemporary, func(TemporaryResult) error { t.Fatal("current deny bypassed"); return nil }); !errors.Is(err, ErrTemporaryDenied) {
			t.Fatal(err)
		}
	}
}
