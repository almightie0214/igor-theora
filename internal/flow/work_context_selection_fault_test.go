package flow

import (
 "crypto/sha256"
 "testing"
)

func TestSelectionReceiptFaultRollsBackChoiceAndAdmissionBinding(t *testing.T) {
 r,source,q,a,digest := sessionChoiceSuccessorFixture(t)
 c := SelectWorkContextCommand{Project:q.Project,CommandID:"select-B-fault",Request:q,Expected:a,Session:"B",Preparation:"prepared-B",HandoffDigest:sha256.Sum256([]byte("handoff-B")),SourceResultDigest:digest,WriterEnded:true,WorkspaceSourceRun:source.RunID,AccountingSourceRun:source.RunID,WorkspaceEvidence:sha256.Sum256([]byte("native-preservation")),Fresh:true,Reason:"accepted source correction"}
 if _,err := r.store.db.Exec(`CREATE TRIGGER fail_selection_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='select-B-fault' BEGIN SELECT RAISE(ABORT,'lost selection receipt'); END`); err != nil { t.Fatal(err) }
 if _,err := r.SelectWorkContext(t.Context(),c); err == nil { t.Fatal("faulted selection succeeded") }
 current,err := r.QueryWorkContextSelection(t.Context(),q.Project,q.WorkflowRun,q.SessionPurpose,q.ContextKey)
 if err != nil || current != a { t.Fatal("choice escaped rollback",current,err) }
 var count int
 if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_work_context_admissions WHERE project=? AND execution_id=?`,q.Project,q.RunID).Scan(&count); err != nil || count != 0 { t.Fatal("partial current admission escaped rollback",count,err) }
 if _,err = r.store.db.Exec(`DROP TRIGGER fail_selection_receipt`); err != nil { t.Fatal(err) }
 b,err := r.SelectWorkContext(t.Context(),c)
 if err != nil || b.Session != "B" || b.Revision != 2 { t.Fatal("retry did not apply exact B",b,err) }
 replay,err := r.SelectWorkContext(t.Context(),c)
 if err != nil || replay != b { t.Fatal("committed choice replay changed B",replay,err) }
}
