package crew

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

var ErrTemporaryDenied = errors.New("temporary Tool authority denied")
var ErrTemporaryWorkEnded = errors.New("temporary Tool work ended or scope changed")

func temporaryDenied(reason string) error { return fmt.Errorf("%w: %s", ErrTemporaryDenied, reason) }

// TemporaryBinding is supplied by authenticated owner projections, never model
// arguments. Scope includes the exact execution paths, Task intent and work Node.
type TemporaryBinding struct {
	Project                      ProjectKey
	Goal, Task, Work, AgentRun   string
	Agent                        AgentID
	Role                         RoleID
	ConfigRevision               uint64
	ConfigDigest, ScopeDigest    Digest
	GoalObjective, TaskObjective string
}

// TemporaryCaller is a trusted host ceiling, not a permission supplied over HTTP.
type TemporaryCaller struct {
	Project              ProjectKey
	Principal, Authority string
	Tools                []ToolID
}

type DelegateToolCommand struct {
	Command   string
	Binding   TemporaryBinding
	Tool      ToolID
	Reason    string
	ExpiresAt time.Time
}

type RequestToolCommand struct {
	Command        string
	Binding        TemporaryBinding
	Tool           ToolID
	Reason, Impact string
}

// TemporaryResult is immutable command evidence. Status here is the result at
// decision time; QueryTemporaryTools also returns the current grant state.
type TemporaryResult struct {
	Command, Kind                             string
	Binding                                   TemporaryBinding
	Tool                                      ToolID
	Delegation, Grant, Status, Reason, Impact string
	Principal, Authority                      string
	ExpiresAt                                 time.Time
}

type TemporaryToolState struct {
	Result TemporaryResult
	State  string
}

func validateTemporaryBinding(b TemporaryBinding) error {
	for _, id := range []string{string(b.Project), b.Goal, b.Task, b.Work, b.AgentRun, string(b.Agent), string(b.Role)} {
		if err := addIdentity(map[string]bool{}, id, true, "temporary binding"); err != nil {
			return err
		}
	}
	if b.ConfigRevision == 0 || b.ConfigDigest == (Digest{}) || b.ScopeDigest == (Digest{}) || b.GoalObjective == "" || b.TaskObjective == "" {
		return ErrTemporaryDenied
	}
	return nil
}

func temporaryPayload(v any) (Digest, error) {
	raw, err := json.Marshal(v)
	return sha256.Sum256(raw), err
}

// temporaryPolicy checks both the immutable admission configuration and today's
// configuration. Only the missing grant is added locally; all denies and scopes
// remain effective. No Agent or Role configuration is changed.
func (r Root) temporaryPolicy(ctx context.Context, b TemporaryBinding, tool ToolID) error {
	if err := validateTemporaryBinding(b); err != nil {
		return err
	}
	if !slices.Contains([]ToolID{"workspace.read", "workspace.write", "workspace.patch", "source.read", "process.run"}, tool) {
		return temporaryDenied("Tool is not a registered execution capability")
	}
	original, err := r.Query(ctx, b.Project, b.ConfigRevision)
	if err != nil {
		return err
	}
	if original.Digest != b.ConfigDigest {
		return ErrTemporaryDenied
	}
	current, err := r.QueryCurrent(ctx, b.Project)
	if err != nil {
		return err
	}
	for _, config := range []ConfigRevision{original, current} {
		m, err := selectSnapshotMaterial(config, b.Agent)
		if err != nil {
			return err
		}
		if m.Role.ID != b.Role {
			return temporaryDenied("current Role differs from the assigned Role")
		}
		p := m.Agent.Tools
		if slices.Contains(p.Authority.Deny, tool) || slices.Contains(p.Scopes.Deny, tool) {
			return temporaryDenied("explicit deny overrides temporary grants")
		}
		p.Authority.Agent = append(slices.Clone(p.Authority.Agent), tool)
		allowed, err := ResolveEffectiveTools(m.Role.ID, p.ToolCatalog, p.Authority, p.Scopes)
		if err != nil {
			return err
		}
		if !allowed.Allows(tool) {
			return temporaryDenied("Role or Project/Room/origin/capability ceiling excludes the Tool")
		}
	}
	return nil
}

// DelegateTool records the initial user/host authorization ceiling. Runtime
// requests cannot call it with a caller manufactured from model arguments.
func (r Root) DelegateTool(ctx context.Context, caller TemporaryCaller, c DelegateToolCommand, current func(context.Context) error) (out TemporaryResult, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if caller.Project != c.Binding.Project || caller.Principal == "" || caller.Authority == "" {
		return out, ErrTemporaryDenied
	}
	c.ExpiresAt = c.ExpiresAt.UTC()
	payload, err := temporaryPayload(struct {
		Caller  TemporaryCaller
		Command DelegateToolCommand
	}{caller, c})
	if err != nil {
		return out, err
	}
	r.store.temporary.Lock()
	defer r.store.temporary.Unlock()
	if found, e := r.temporaryReplay(ctx, c.Binding.Project, c.Command, payload, &out); found || e != nil {
		return out, e
	}
	if !slices.Contains(caller.Tools, c.Tool) || !c.ExpiresAt.After(time.Now()) || c.Reason == "" || current == nil {
		return out, ErrTemporaryDenied
	}
	if err = current(ctx); err != nil {
		return out, err
	}
	if err = r.temporaryPolicy(ctx, c.Binding, c.Tool); err != nil {
		return out, err
	}
	out = TemporaryResult{Command: c.Command, Kind: "delegation", Binding: c.Binding, Tool: c.Tool, Delegation: c.Command, Status: "delegated", Reason: c.Reason, Principal: caller.Principal, Authority: caller.Authority, ExpiresAt: c.ExpiresAt}
	err = r.saveTemporaryResult(ctx, payload, out)
	return
}

// RequestTool returns the original decision for an exact retransmission before
// reconsidering current authority. A saved approval never reactivates a grant.
func (r Root) RequestTool(ctx context.Context, c RequestToolCommand, current func(context.Context) error) (out TemporaryResult, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	payload, err := temporaryPayload(c)
	if err != nil {
		return out, err
	}
	r.store.temporary.Lock()
	defer r.store.temporary.Unlock()
	if found, e := r.temporaryReplay(ctx, c.Binding.Project, c.Command, payload, &out); found || e != nil {
		return out, e
	}
	out = TemporaryResult{Command: c.Command, Kind: "request", Binding: c.Binding, Tool: c.Tool, Status: "denied", Reason: c.Reason, Impact: c.Impact}
	denial := r.decideTemporaryRequest(ctx, c, current, &out)
	if denial != nil {
		out.Reason = denial.Error() + ": " + c.Reason
	}
	err = r.saveTemporaryResult(ctx, payload, out)
	return
}

func (r Root) decideTemporaryRequest(ctx context.Context, c RequestToolCommand, current func(context.Context) error, out *TemporaryResult) error {
	if c.Reason == "" || c.Impact == "" || len(c.Reason)+len(c.Impact) > 8192 || current == nil {
		return ErrTemporaryDenied
	}
	if err := current(ctx); err != nil {
		return err
	}
	if err := r.temporaryPolicy(ctx, c.Binding, c.Tool); err != nil {
		return err
	}
	states, err := r.temporaryStates(ctx, c.Binding.Project)
	if err != nil {
		return err
	}
	for _, state := range states {
		d := state.Result
		if d.Kind != "delegation" || d.Binding != c.Binding || d.Tool != c.Tool || state.State != "delegated" {
			continue
		}
		out.Delegation, out.ExpiresAt, out.Principal, out.Authority = d.Delegation, d.ExpiresAt, d.Principal, d.Authority
		out.Grant, out.Status = "grant:"+d.Command, "granted"
		return nil
	}
	return temporaryDenied("no live initial delegation matches this Agent, Task, Run and Tool")
}

// WithTemporaryTool serializes revocation with the start and settlement of an
// admitted effect. The mutex is not a database transaction: owner callbacks may
// safely use their own stores. Expiry prevents new starts, not effect settlement.
func (r Root) WithTemporaryTool(ctx context.Context, b TemporaryBinding, grant string, current func(context.Context) error, apply func(TemporaryResult) error) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.temporary.Lock()
	defer r.store.temporary.Unlock()
	states, err := r.temporaryStates(ctx, b.Project)
	if err != nil {
		return err
	}
	for _, state := range states {
		g := state.Result
		if g.Grant != grant || g.Binding != b || state.State != "granted" {
			continue
		}
		if current == nil || apply == nil {
			return ErrTemporaryDenied
		}
		if err := current(ctx); err != nil {
			if errors.Is(err, ErrTemporaryWorkEnded) {
				return errors.Join(err, r.endTemporaryBinding(ctx, b, "ended"))
			}
			return err
		}
		if err := r.temporaryPolicy(ctx, b, g.Tool); err != nil {
			return err
		}
		if !g.ExpiresAt.After(time.Now()) {
			return ErrTemporaryDenied
		}
		return apply(g)
	}
	return ErrTemporaryDenied
}
