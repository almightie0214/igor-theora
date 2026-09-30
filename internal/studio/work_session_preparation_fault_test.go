package studio

import (
 "encoding/json"
 "path/filepath"
 "testing"
)

func TestPreparationReceiptFaultLeavesNoPartialSessionAndReplaysAcrossReopen(t *testing.T) {
 _,s := openJournal(t,filepath.Join(t.TempDir(),"preparation-fault.sqlite"))
 c := PrepareWorkSessionCommand{Project:"p",CommandID:"prepare-B",WorkflowRun:"workflow",Purpose:"implementation",ContextKey:"branch",Handoff:WorkSessionHandoff{Goal:"g",Task:"t",Facts:json.RawMessage(`{"evidence":"exact current work"}`)}}
 if _,err := s.db.Exec(`CREATE TRIGGER fail_preparation BEFORE INSERT ON studio_session_preparations BEGIN SELECT RAISE(ABORT,'lost preparation receipt'); END`); err != nil { t.Fatal(err) }
 if _,err := s.PrepareWorkSession(t.Context(),c); err == nil { t.Fatal("faulted preparation succeeded") }
 var count int
 if err := s.db.QueryRow(`SELECT count(*) FROM studio_sessions`).Scan(&count); err != nil || count != 0 { t.Fatal("partial Session escaped rollback",count,err) }
 if _,err := s.db.Exec(`DROP TRIGGER fail_preparation`); err != nil { t.Fatal(err) }
 b,err := s.PrepareWorkSession(t.Context(),c)
 if err != nil { t.Fatal(err) }
 reopened,err := OpenStore(t.Context(),s.db)
 if err != nil { t.Fatal(err) }
 replay,err := reopened.PrepareWorkSession(t.Context(),c)
 if err != nil || replay.ID != b.ID || replay.Session != b.Session || replay.Digest != b.Digest { t.Fatal("reopen allocated a second B",replay,err) }
 if err = s.db.QueryRow(`SELECT count(*) FROM studio_sessions`).Scan(&count); err != nil || count != 1 { t.Fatal("replay duplicated Session",count,err) }
}
