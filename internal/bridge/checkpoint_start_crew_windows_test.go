//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestCheckpointStartBindsCurrentCrewAfterPolicyChange(t *testing.T) {
	f, _ := ownerPermissionFixture(t)
	installBlockingProcessModel(t, f, func(w http.ResponseWriter, r *http.Request) {
		args, _ := json.Marshal(map[string]any{"executable": filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "args": []string{"/d", "/c", "echo started>new-crew-process.txt & %SystemRoot%\\System32\\ping.exe -n 120 127.0.0.1 >nul"}})
		fmt.Fprint(w, developmentStream("", "process_run", string(args)))
	})
	target := flow.ExecutionTarget{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID}
	first := sessionStartCommand(t, f.server, target, "crew-start-A")
	checkpointStartAPI(t, f, first)
	original := waitBlockingProcessStart(t, f)
	var before crew.SnapshotMaterial
	if err := json.Unmarshal(original.Admission.Crew, &before); err != nil || !slices.Contains(before.Tools, "workspace.patch") {
		t.Fatal("initial admission must authorize patch", before.Tools, err)
	}
	workspace, err := studio.ReadWorktreeReceipt(t.Context(), original.Admission.Execution.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	stopped := stopCheckpointExecution(t, f, original, workspace, first, 0)
	owner := f.server.runtime.root.crew
	current, err := owner.QueryCurrent(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	for i := range current.Registry.Agents {
		if current.Registry.Agents[i].ID == before.Agent.ID {
			current.Registry.Agents[i].Tools.Authority.Deny = append(current.Registry.Agents[i].Tools.Authority.Deny, "workspace.patch")
		}
	}
	published, err := owner.Publish(t.Context(), crew.PublishCommand{Project: current.Project, Command: "checkpoint-crew-policy", ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes})
	if err != nil {
		t.Fatal(err)
	}
	second := sessionStartCommand(t, f.server, target, "crew-start-B")
	second.Checkpoints = []flow.ExecutionStartCheckpoint{{Goal: target.Goal, Task: target.Task, Reference: stopped.checkpoint.Reference}}
	receipt := checkpointStartAPI(t, f, second)
	if len(receipt.Workflows) != 1 {
		t.Fatal(receipt)
	}
	next := waitCheckpointProcess(t, f, receipt.Workflows[0].WorkflowRun, "new-crew-process.txt")
	assertCheckpointCrewBinding(t, f, original, next, before, published)
}

func assertCheckpointCrewBinding(t *testing.T, f *sessionFixture, original, next studio.RunManifest, before crew.SnapshotMaterial, published crew.ConfigRevision) {
	t.Helper()
	var after crew.SnapshotMaterial
	if err := json.Unmarshal(next.Admission.Crew, &after); err != nil {
		t.Fatal(err)
	}
	if after.ConfigRevision != published.Revision || after.ConfigDigest != published.Digest || after.ConfigRevision <= before.ConfigRevision || after.AuthorityDigest == before.AuthorityDigest {
		t.Fatal("new Start did not bind current Crew policy", before.ConfigRevision, after.ConfigRevision, published.Revision)
	}
	if slices.Contains(after.Tools, "workspace.patch") || !slices.Contains(after.Tools, "process.run") || next.Admission.CrewDigest == original.Admission.CrewDigest {
		t.Fatal("new admission retained old tool ceiling", after.Tools)
	}
	if next.Admission.Session == original.Admission.Session || next.Admission.Origin.WorkExecution.WorkflowRun == original.Admission.Origin.WorkExecution.WorkflowRun {
		t.Fatal("new Start reused original admission")
	}
	retained, err := f.server.runtime.agents.store.Manifest(t.Context(), original.Admission.Lane, original.ID)
	if err != nil || retained.Digest != original.Digest || retained.Admission.CrewDigest != original.Admission.CrewDigest {
		t.Fatal("Crew publication rewrote original admission", err)
	}
}
