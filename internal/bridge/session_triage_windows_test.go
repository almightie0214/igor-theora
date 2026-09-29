//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"
)

func TestSessionTwoFindingRounds(t *testing.T) {
	f := productPipelineFixture(t)
	f.findings.Store(2)
	registerGateRecoveryTask(t, f)
	waitProductCompletion(t, f, f.bundle, 3)
	assertAutomaticCorrectionEvidence(t, f)
	assertWorkflowSessionRounds(t, f)
	t.Log("two automatic correction rounds with durable finding evidence and independent review")
}

func assertWorkflowSessionRounds(t *testing.T, f *sessionFixture) {
	t.Helper()
	var workflows, implementation, reviews, findings int
	err := f.server.runtime.database.QueryRow(`SELECT
 (SELECT count(*) FROM flow_workflows WHERE project='project' AND task_id=?),
 (SELECT count(*) FROM studio_sessions WHERE project='project' AND (purpose='implementation' OR purpose LIKE 'implementation:%')),
 (SELECT count(*) FROM studio_sessions WHERE project='project' AND purpose LIKE 'review:%'),
 (SELECT count(*) FROM flow_completion_checkpoints c JOIN flow_work_units u ON u.project=c.project AND u.workflow_id=c.workflow_id AND u.id=c.work_unit WHERE c.project='project' AND u.meaning='findings resolved')`, f.bundle.Tasks[0].ID).Scan(&workflows, &implementation, &reviews, &findings)
	if err != nil || workflows != 1 || implementation != 1 || reviews != 3 || findings != 2 {
		t.Fatal("workflow/session/completion boundaries changed across corrections", workflows, implementation, reviews, findings, err)
	}
}

func assertAutomaticCorrectionEvidence(t *testing.T, f *sessionFixture) {
	t.Helper()
	store := f.server.runtime.agents.store
	history, err := store.QueryExecution(context.Background(), "project", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, run := range history.Runs {
		m, err := store.Manifest(context.Background(), run.Lane, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if m.Admission.Review == nil || m.Admission.Review.Implementation.Corrections == nil {
			continue
		}
		evidence := m.Admission.Review.Implementation.Corrections
		if evidence.SourceReview == "" || len(evidence.Dispositions) != 1 || evidence.Dispositions[0].Finding != "finding" || evidence.Dispositions[0].Evidence == "" {
			t.Fatal("missing reviewer evidence", evidence)
		}
		seen++
	}
	if seen != 2 {
		t.Fatal("correction Reviewer count", seen)
	}
}
