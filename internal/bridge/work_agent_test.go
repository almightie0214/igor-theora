package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestAssignedCrewRejectsChangedEmployeeRole(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "work")
	c := crewRuntimeFixture(t)
	r, err := rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	request := crew.ResolveRequest{Project: c.Project, Revision: r.Revision, ConfigDigest: r.Digest, Agent: "implementer"}
	if _, err = rt.agents.assignedCrew(ctx, q, request); err != nil {
		t.Fatal(err)
	}
	c.Command, c.ExpectedRevision = "role-change", r.Revision
	c.Registry.Agents[0].Role = crew.RoleReviewer
	c.Registry.Agents = append(c.Registry.Agents, crew.Agent{ID: "replacement-choice", Role: crew.RoleImplementer})
	r, err = rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	request.Revision, request.ConfigDigest, request.Agent = r.Revision, r.Digest, "replacement-choice"
	if _, err = rt.agents.assignedCrew(ctx, q, request); err == nil {
		t.Fatal("recorded Role contradicted Crew admission")
	}
}

func TestGenericContinuationUsesCurrentCrewAndRetainsWorkspace(t *testing.T) {
	tests := []struct {
		name, reason string
		prepare      func(*testing.T, *bridgeRuntime, studio.RunManifest)
		reserve      func(*testing.T, *bridgeRuntime, flow.ExecutionRequest, AgentBinding, string)
	}{
		{"without_loop", "", func(*testing.T, *bridgeRuntime, studio.RunManifest) {}, assertGenericContinuationReservation},
		{"settled_wait", "waiting", insertSettledWaitingLoop, func(*testing.T, *bridgeRuntime, flow.ExecutionRequest, AgentBinding, string) {}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testGenericContinuationRestoresExactSessionAfterConfigChange(t, test.reason, test.prepare, test.reserve)
		})
	}
}

func testGenericContinuationRestoresExactSessionAfterConfigChange(t *testing.T, reason string, prepare func(*testing.T, *bridgeRuntime, studio.RunManifest), reserve func(*testing.T, *bridgeRuntime, flow.ExecutionRequest, AgentBinding, string)) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	harnessPublish(t, rt.root.flow)
	workspace := t.TempDir()
	claim := flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "work", ReplayClass: flow.ReplaySideEffectFree, Resources: map[flow.WorkID]flow.ExecutionResources{harnessWorkID(t, rt.root.flow, "A", "produce"): {WritePaths: []string{workspace}}}}
	first, err := rt.root.flow.Claim(ctx, claim)
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	q := *first.Request
	c := crewRuntimeFixture(t)
	r, err := rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: c.Project, Revision: r.Revision, ConfigDigest: r.Digest, Agent: "implementer"}, Execution: studio.ExecutionScope{Workspace: workspace, ScopeDigest: [32]byte{1}}, ContextView: "original", Budget: studio.BudgetSnapshot{Source: "project"}}
	old, err := rt.agents.admit(ctx, q, b)
	if err != nil {
		t.Fatal(err)
	}
	prepare(t, rt, old)
	result := agentResultCommand(q)
	result.Class, result.EffectState, result.Checkpoint = "parked", "settled", []byte("checkpoint")
	result.Reason = reason
	result.AgentRun, result.AssignedAgent = string(old.ID), old.Admission.Lane.Agent
	result.CrewRevision, result.CrewDigest, result.ManifestDigest = r.Revision, r.Digest, old.Digest
	if _, err = rt.root.flow.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	if err = rt.root.flow.ReleaseExecutionResources(ctx, flow.ExecutionClaim{Project: q.Project, RunID: q.RunID}); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.flow.ResumeParked(ctx, flow.ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID}); err != nil {
		t.Fatal(err)
	}
	c.Command, c.ExpectedRevision = "new-model", r.Revision
	c.Routes[0].Model = "new-model"
	b.Crew.Agent = "implementer"
	r, err = rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	b.Crew.Revision, b.Crew.ConfigDigest = r.Revision, r.Digest
	b.Execution.Workspace, b.Execution.Scratch = t.TempDir(), t.TempDir()
	claim.CommandID = "continued"
	next, err := rt.root.flow.Claim(ctx, claim)
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	reserve(t, rt, *next.Request, b, workspace)
	m, err := rt.agents.admit(ctx, *next.Request, b)
	if err != nil {
		t.Fatal(err)
	}
	assertGenericContinuationState(t, old, m)
}

func assertGenericContinuationState(t *testing.T, old, next studio.RunManifest) {
	t.Helper()
	if next.Admission.Lane.Agent != "implementer" || next.Admission.Session != old.Admission.Session || next.Admission.CrewDigest == old.Admission.CrewDigest || next.Admission.Execution != old.Admission.Execution {
		t.Fatal("generic continuation lost current authority or retained Session")
	}
}

func insertSettledWaitingLoop(t *testing.T, rt *bridgeRuntime, manifest studio.RunManifest) {
	t.Helper()
	origin := manifest.Admission.Origin.WorkExecution
	identityInput, err := json.Marshal([]string{origin.Project, origin.Goal, origin.Task, origin.WorkUnit})
	if err != nil {
		t.Fatal(err)
	}
	identity := fmt.Sprintf("budget-%x", sha256.Sum256(identityInput))
	budget, err := json.Marshal(studio.BudgetSummary{Identity: identity, Limits: manifest.Admission.Budget, RemainingWork: "execute admitted WorkExecution"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.database.Exec(`INSERT INTO studio_budget_accounts VALUES(?,?,?)`, identity, manifest.ID, budget); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.database.Exec(`INSERT INTO studio_loops(run_id,request,state,phase,reason) VALUES(?, '{}','waiting','waiting','["quota_unavailable"]')`, manifest.ID); err != nil {
		t.Fatal(err)
	}
}

func assertGenericContinuationReservation(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding, workspace string) {
	t.Helper()
	ctx := context.Background()
	work, err := rt.root.flow.QueryWorkRequirement(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	session := developmentSession{rt: rt}
	resources, retained, err := session.plannedSessionResources(ctx, work, b)
	if err != nil || !retained || !reflect.DeepEqual(resources.WritePaths, []string{workspace}) {
		t.Fatal("continuation reserved current configuration instead of the original workspace", resources, err)
	}
	if _, err = session.bindClaim(ctx, q, sessionNode{binding: b}); err != nil {
		t.Fatal("current binding paths blocked continuation", err)
	}
	stale := q
	stale.RunID = "stale"
	if _, err = session.bindClaim(ctx, stale, sessionNode{binding: b}); !errors.Is(err, flow.ErrStaleRun) {
		t.Fatal("retained workspace bypassed current claim", err)
	}
}

func workAdmissionFixture(t *testing.T) (*bridgeRuntime, flow.ExecutionRequest, AgentBinding, crew.PublishCommand) {
	t.Helper()
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "work")
	c := crewRuntimeFixture(t)
	r, err := rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: c.Project, Revision: r.Revision, ConfigDigest: r.Digest, Agent: "implementer"}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "original", Budget: studio.BudgetSnapshot{Source: "project"}}
	return rt, q, b, c
}

func TestAdmissionReceiptReplayDoesNotRestoreExecutor(t *testing.T) {
	for _, change := range []string{"deleted", "role-changed"} {
		t.Run(change, func(t *testing.T) {
			rt, q, b, c := workAdmissionFixture(t)
			ctx := context.Background()
			old, err := rt.agents.admit(ctx, q, b)
			if err != nil {
				t.Fatal(err)
			}
			c.Command, c.ExpectedRevision = "changed", b.Crew.Revision
			if change == "deleted" {
				c.Registry.Agents = c.Registry.Agents[1:]
			} else {
				c.Registry.Agents[0].Role = crew.RoleReviewer
			}
			if _, err = rt.root.crew.Publish(ctx, c); err != nil {
				t.Fatal(err)
			}
			broken := AgentBinding{ExecutorKey: "bad", Crew: crew.ResolveRequest{Project: "bad", Agent: "absent"}, AdmissionError: errors.New("bad new binding")}
			got, err := rt.agents.admit(ctx, q, broken)
			if err != nil || !reflect.DeepEqual(old, got) {
				t.Fatal("same Run reselected or rewrote admission", err)
			}
			q.RunID = "stale"
			if _, err = rt.agents.admit(ctx, q, broken); !errors.Is(err, flow.ErrStaleRun) {
				t.Fatal("retained manifest bypassed current claim", err)
			}
		})
	}
}

func TestAssignmentWithoutAdmissionResolvesExactCurrentEmployee(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		t.Run(map[bool]string{false: "bad-new-choice", true: "deleted-original"}[deleted], func(t *testing.T) {
			rt, q, b, c := workAdmissionFixture(t)
			ctx := context.Background()
			if _, err := rt.root.flow.AssignWorkAgent(ctx, q, flow.WorkAgent{Agent: "implementer", Role: "implementer"}); err != nil {
				t.Fatal(err)
			}
			c.Command, c.ExpectedRevision = "changed", b.Crew.Revision
			if deleted {
				c.Registry.Agents = c.Registry.Agents[1:]
			}
			c.Registry.Agents = append(c.Registry.Agents, crew.Agent{ID: "replacement", Role: crew.RoleImplementer})
			r, err := rt.root.crew.Publish(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			b.Crew.Agent, b.Crew.Revision, b.Crew.ConfigDigest = "invalid-new-choice", r.Revision, r.Digest
			m, err := rt.agents.admit(ctx, q, b)
			if deleted {
				if err == nil {
					t.Fatal("missing original employee replaced", m)
				}
				if _, err = rt.agents.store.WorkExecutionManifest(ctx, string(q.Project), q.RunID); !errors.Is(err, sql.ErrNoRows) {
					t.Fatal("rejected selection created admission", err)
				}
				return
			}
			if err != nil || m.Admission.Lane.Agent != "implementer" {
				t.Fatal("existing assignment was not resolved first", err)
			}
			request, err := rt.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest)
			if err != nil || request.Revision != r.Revision {
				t.Fatal("new admission did not pin observed revision", err)
			}
		})
	}
}

func TestFlowAssignmentKeepsPinnedCrewAfterPublish(t *testing.T) {
	ctx := context.Background()
	rt, q, binding, command := workAdmissionFixture(t)
	pinnedRevision, pinnedDigest := binding.Crew.Revision, binding.Crew.ConfigDigest
	if _, err := rt.root.flow.AssignWorkAgent(ctx, q, flow.WorkAgent{Agent: "implementer", Role: "implementer"}); err != nil {
		t.Fatal(err)
	}
	profile := sha256.Sum256([]byte("pinned implementer profile"))
	if _, err := rt.database.Exec(`INSERT INTO flow_run_agents VALUES(?,?,?,?,?,?,?,?,?,?,?)`, q.Project, q.RunID, q.Goal, q.Task, q.WorkflowRun, q.WorkUnit, "implementer", "implementer", pinnedRevision, pinnedDigest[:], profile[:]); err != nil {
		t.Fatal(err)
	}

	command.Command, command.ExpectedRevision = "new-tools", pinnedRevision
	tools := []crew.ToolID{"workspace.write"}
	command.Registry.Agents[0].Tools = crew.ToolPolicy{ToolCatalog: tools, Authority: crew.ToolAuthority{Agent: tools}, Scopes: crew.ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}}
	latest, err := rt.root.crew.Publish(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := rt.agents.assignedCrew(ctx, q, crew.ResolveRequest{Project: command.Project, Revision: latest.Revision, ConfigDigest: latest.Digest, Agent: "implementer", Tools: []crew.ToolID{"workspace.read"}})
	if err != nil {
		t.Fatal(err)
	}
	material := snapshot.Material()
	if material.ConfigRevision != pinnedRevision || material.ConfigDigest != pinnedDigest || len(material.Tools) != 1 || material.Tools[0] != "workspace.read" {
		t.Fatal("admission did not use Flow's pinned Crew material", material)
	}

	binding.AutoCrew = false
	binding.Crew = crew.ResolveRequest{Project: command.Project, Tools: []crew.ToolID{"workspace.read"}}
	prepared, err := rt.agents.prepareWorkCrew(ctx, q, binding)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Crew.Revision != pinnedRevision || prepared.Crew.ConfigDigest != pinnedDigest || len(prepared.Crew.Tools) != 1 || prepared.Crew.Tools[0] != "workspace.read" {
		t.Fatal("fresh admission replaced Flow's pinned Crew profile", prepared.Crew)
	}
}

func TestRetainedManifestDamageCannotBecomeFreshAdmission(t *testing.T) {
	for _, damage := range []string{"json", "identity", "crew", "lane", "graph"} {
		t.Run(damage, func(t *testing.T) {
			rt, q, b, _ := workAdmissionFixture(t)
			ctx := context.Background()
			m, err := rt.agents.admit(ctx, q, b)
			if err != nil {
				t.Fatal(err)
			}
			switch damage {
			case "identity":
				m.Admission.Origin.WorkExecution.RunID = "different"
			case "crew":
				m.Admission.CrewDigest[0] ^= 1
			case "lane":
				m.Admission.Lane.ID = "missing"
			case "graph":
				m.Admission.Origin.WorkExecution.WorkflowRun = "different"
			}
			raw, err := json.Marshal(m.Admission)
			if err != nil {
				t.Fatal(err)
			}
			if damage == "json" {
				raw = []byte("{")
			}
			if _, err = rt.database.Exec(`DROP TRIGGER studio_runs_no_update`); err != nil {
				t.Fatal(err)
			}
			if _, err = rt.database.Exec(`UPDATE studio_runs SET admission=? WHERE run_id=?`, raw, m.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = rt.agents.admit(ctx, q, b); err == nil || errors.Is(err, sql.ErrNoRows) {
				t.Fatal("retained damage treated as absent admission", err)
			}
			var stored []byte
			if err = rt.database.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, m.ID).Scan(&stored); err != nil || string(stored) != string(raw) {
				t.Fatal("retained state rewritten", err)
			}
		})
	}
}

func TestRestoredAuthorRequiresCurrentAuthorityForNewRepair(t *testing.T) {
	rt, q, b, c := workAdmissionFixture(t)
	ctx := context.Background()
	m, err := rt.agents.admit(ctx, q, b)
	if err != nil {
		t.Fatal(err)
	}
	tools := []crew.ToolID{"workspace.read", "workspace.write"}
	c.Registry.Agents[0].Tools = crew.ToolPolicy{ToolCatalog: tools, Authority: crew.ToolAuthority{Agent: tools}, Scopes: crew.ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}}
	c.Command, c.ExpectedRevision = "current-writer", b.Crew.Revision
	r, err := rt.root.crew.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	s := LocalAPIServer{runtime: rt}
	actions, err := s.currentRepairActions(ctx, m, []flow.ConflictRepairAction{flow.ConflictOriginalImplementer})
	if err != nil || len(actions) != 1 {
		t.Fatal("current original writer rejected", actions, err)
	}
	c.Command, c.ExpectedRevision = "remove-author", r.Revision
	c.Registry.Agents = c.Registry.Agents[1:]
	if _, err = rt.root.crew.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest); err != nil {
		t.Fatal("removing current author blocked historical restoration", err)
	}
	actions, err = s.currentRepairActions(ctx, m, []flow.ConflictRepairAction{flow.ConflictOriginalImplementer})
	if err != nil || len(actions) != 0 {
		t.Fatal("snapshot restore granted new repair authority", actions, err)
	}
}

func TestFlowWorkAgentRegistryAdapterPreservesOwnerFacts(t *testing.T) {
	want := crew.WorkRegistry{Project: "project", Revision: 3, Digest: crew.Digest{1}, Candidates: []crew.WorkCandidate{{Agent: "agent", Role: crew.RoleReviewer, Output: crew.OutputReview, Skills: "skills", Tools: "tools"}}}
	got := flowWorkAgentRegistry(want)
	if got.Project != "project" || got.Revision != 3 || got.Digest != [32]byte{1} || len(got.Candidates) != 1 ||
		got.Candidates[0] != (flow.WorkAgentCandidate{WorkAgent: flow.WorkAgent{Agent: "agent", Role: "reviewer"}, Output: "findings_and_verdict", Skills: "skills", Tools: "tools"}) {
		t.Fatal(got)
	}
}
