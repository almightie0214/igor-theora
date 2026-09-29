//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestProjectPublicationExpectedHeadRetriesOriginalIntentOnStart(t *testing.T) {
	f := productPipelineFixture(t)
	const failure = "publication stopped after intent before Git"
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER publication_dispatch_fault
BEFORE INSERT ON flow_execution_operations WHEN NEW.operation_id='publish'
BEGIN SELECT RAISE(ABORT,'publication stopped after intent before Git'); END`); err != nil {
		t.Fatal(err)
	}
	registerGateRecoveryTask(t, f)
	i := waitProductPublicationFault(t, f, failure)
	var before []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_intents WHERE identity=?`, i.Identity).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER publication_dispatch_fault`); err != nil {
		t.Fatal(err)
	}
	if head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef); head != i.Candidate.Binding.Head {
		t.Fatal("startup dispatched publication", head)
	}
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project"}, "retry-original-publication"))
	waitOriginalPublicationRecovery(t, f, i)
	waitProductCompletion(t, f, f.bundle)
	if head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef); head != i.Candidate.Binding.Commit {
		t.Fatal("retry changed reviewed candidate", head)
	}
	var after []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_intents WHERE identity=?`, i.Identity).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("retry rewrote original intent", err)
	}
	var intents, settled int
	if err := f.server.runtime.database.QueryRow(`SELECT (SELECT count(*) FROM flow_integration_intents),(SELECT count(*) FROM flow_integration_settlements WHERE intent=? AND outcome='ref_confirmed')`, i.Identity).Scan(&intents, &settled); err != nil || intents != 1 || settled != 1 {
		t.Fatal(intents, settled, err)
	}
}

func TestProjectPublicationUnavailableRefPreservesObligationAndStatus(t *testing.T) {
	f := productPipelineFixture(t)
	const failure = "publication stopped after intent before Git"
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER publication_dispatch_fault
BEFORE INSERT ON flow_execution_operations WHEN NEW.operation_id='publish'
BEGIN SELECT RAISE(ABORT,'publication stopped after intent before Git'); END`); err != nil {
		t.Fatal(err)
	}
	registerGateRecoveryTask(t, f)
	i := waitProductPublicationFault(t, f, failure)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, f.target.GitRepository, "update-ref", "-d", f.target.BranchRef)
	reopenProductGateFixture(t, f)
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER publication_dispatch_fault`); err != nil {
		t.Fatal(err)
	}
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("92", 32), Title: "Other Task status", Template: "development", Tasks: []GoalDraftTask{{Title: "independent status", Content: "keep this task visible while publication is unavailable"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project", Goal: i.Request.Goal, Task: i.Request.Task}, "observe-unavailable-publication"))
	// Ref unavailability protects a shared resource; status queries for all Tasks
	// remain available. Starting work on that missing shared target is not safe.
	for range 2 {
		var projection ExecutionControlProjection
		f.api(t, "/api/execution/control/query", localQuery{Project: "project"}, &projection)
		assertPendingPublicationTargets(t, projection, i)
		pending, err := f.server.runtime.root.flow.QueryIntegrationIntent(t.Context(), i.Request.Project, i.Identity)
		if err != nil || pending.State != "unknown" || pending.Request.RunID != i.Request.RunID {
			t.Fatal("unavailable ref lost original obligation", pending, err)
		}
		assertPublicationAcceptedOnce(t, f, i, 0)
		time.Sleep(100 * time.Millisecond)
	}
	if head := developmentGit(t, f.target.GitRepository, "for-each-ref", "--format=%(objectname)", f.target.BranchRef); head != "" {
		t.Fatal("unavailable ref caused resend", head)
	}
}

func assertPendingPublicationTargets(t *testing.T, projection ExecutionControlProjection, intent flow.IntegrationIntent) {
	t.Helper()
	tasks := 0
	for _, target := range projection.Targets {
		if target.Target.Kind == flow.TargetTask {
			tasks++
		}
		if target.Target.Task == intent.Request.Task && (target.Current == nil || target.Current.Run != intent.Request.RunID || target.Effects.State != "unconfirmed") {
			t.Fatal("current status lost retained publication obligation", target)
		}
	}
	if tasks != 2 {
		t.Fatal("unavailable publication hid Task status", projection)
	}
}

func waitOriginalPublicationRecovery(t *testing.T, f *sessionFixture, original flow.IntegrationIntent) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		current, err := f.server.runtime.root.flow.QueryIntegrationIntent(t.Context(), original.Request.Project, original.Identity)
		if err != nil {
			t.Fatal(err)
		}
		if current.State == "ref_confirmed" {
			return
		}
		if current.State != "unknown" {
			t.Fatal("original publication was not confirmed", current.State)
		}
		time.Sleep(50 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("explicit Start did not reconcile the original publication intent")
}
