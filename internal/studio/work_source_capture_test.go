package studio

import (
 "testing"
 "path/filepath"
)

func TestCapturedPreservedSourceIsDetachedAndRequiresOwnerDigests(t *testing.T) {
 _,s := openJournal(t,filepath.Join(t.TempDir(),"source-capture.sqlite"))
 q := *manifestFixture(t,s).Origin.WorkExecution
 q.TaskGraph = []byte(`{}`)
 q.Policy = []byte(`{}`)
 q.PreservedSource = &PreservedSourceBinding{Source:"source",SourceWorkflow:"original-workflow",AccountingIdentity:"original-account",WorkspaceExecution:"original-code-execution",SealDigest:[32]byte{1},AccountingDigest:[32]byte{2},ConnectionDigest:[32]byte{3}}
 captured,err := CaptureWorkExecutionRequest(q)
 if err != nil { t.Fatal(err) }
 q.PreservedSource.AccountingIdentity = "changed"
 if captured.PreservedSource.AccountingIdentity != "original-account" { t.Fatal("captured source retained caller pointer") }
 captured.PreservedSource.ConnectionDigest = [32]byte{}
 if _,err = CaptureWorkExecutionRequest(captured); err == nil { t.Fatal("unsealed source binding entered current admission") }
}
