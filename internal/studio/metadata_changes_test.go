package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestMetadataChangesSettingsReadsReplayAndRollback(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	changed, cancel, err := s.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	command := OperatorAccountCommand{Command: "create", Name: "primary"}
	account, err := s.CreateOAuthAccount(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	if _, err := s.OperatorAccounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOAuthAccount(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
	account, err = s.RenameAccount(t.Context(), OperatorAccountCommand{Command: "rename", ID: account.ID, ExpectedRevision: account.Revision, Name: "renamed"})
	if err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	if _, err := s.AccountLifecycle(t.Context(), AccountLifecycleCommand{Command: "disable", ID: account.ID, ExpectedRevision: account.Revision, Action: "disable"}); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	if _, err := s.PublishRotation(t.Context(), PolicyCaller{Principal: "admin", Administrator: true}, RotationCommand{Command: "rotate", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	sentinel := errors.New("rollback")
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO studio_rooms VALUES('rollback','p','rollback')"); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
}

func TestMetadataChangesExcludeLogFragmentsIncludeLifecycleAndBudget(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "metadata-log.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	changed, cancel, err := s.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	// Stress the actual streaming sink, including receipt replays and text bytes.
	for i := range 100 {
		observation := []RunLogPublicObservation{{Constituent: fmt.Sprintf("fragment-%d", i), Invocation: "invocation", Sequence: 1, Target: "item", TargetID: "item", Kind: "text_append", Text: "text"}}
		for range 2 {
			if _, err := s.appendRunLogBatch(t.Context(), command.Lane, manifest.ID, "dispatch", observation); err != nil {
				t.Fatal(err)
			}
		}
	}
	metadataSignal(t, changed, false)
	evidence := EvidenceCommand{Lane: command.Lane, Run: manifest.ID, Command: "public-only", Kind: "public_observation", Reference: "item", Digest: sha256.Sum256([]byte("text"))}
	if _, err := s.appendEvidence(t.Context(), evidence); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
	evidence.Command, evidence.Kind = "progress", "progress"
	if _, err := s.appendEvidence(t.Context(), evidence); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	if _, err := s.appendEvidence(t.Context(), evidence); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
	// Both are eventless projection writes at the real owner commit boundary.
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO studio_loops(run_id,request) VALUES(?,?)", manifest.ID, []byte(`{}`))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE studio_execution_summaries SET budget=? WHERE run_id=?", []byte(`{"Input":{"Used":3}}`), manifest.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
}

func metadataSignal(t *testing.T, changed <-chan MetadataChange, want bool) MetadataChange {
	t.Helper()
	select {
	case change := <-changed:
		if !want {
			t.Fatal("unexpected metadata notification")
		}
		return change
	default:
		if want {
			t.Fatal("missing committed metadata notification")
		}
	}
	return 0
}

func metadataToolsFixture(t *testing.T) (*Store, AdmissionCommand, RunManifest, <-chan MetadataChange) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "metadata-tools.sqlite"))
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.read", "source.read"}
	raw, _ := json.Marshal(material)
	c.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.Execution.Workspace, "AGENTS.md"), []byte("read me"), 0600); err != nil {
		t.Fatal(err)
	}
	changed, cancel, err := s.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	return s, c, m, changed
}

func TestMetadataChangesMergeCategoriesAndReadTools(t *testing.T) {
	s, c, m, changed := metadataToolsFixture(t)
	for i := range 30 {
		call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: fmt.Sprintf("read-%d", i), Tool: "workspace.read", Path: "AGENTS.md"}
		result, err := s.DispatchTool(t.Context(), call)
		if err != nil || result.Status != ToolSucceeded {
			t.Fatal(result, err)
		}
		if _, err := s.DispatchTool(t.Context(), call); err != nil {
			t.Fatal(err)
		}
		metadataSignal(t, changed, false)
	}
	// A failed read is still visible, and cannot inherit the previous silent flag.
	result, err := s.DispatchTool(t.Context(), ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "missing", Tool: "workspace.read", Path: "missing"})
	if err != nil || result.Status != ToolFailed {
		t.Fatal(result, err)
	}
	if got := metadataSignal(t, changed, true); got != MetadataExecution {
		t.Fatal(got)
	}
	if _, err := s.CreateOAuthAccount(t.Context(), OperatorAccountCommand{Command: "create", Name: "account"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishRotation(t.Context(), PolicyCaller{Principal: "admin", Administrator: true}, RotationCommand{Command: "rotate", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	if got := metadataSignal(t, changed, true); got != MetadataAccounts|MetadataRotation {
		t.Fatal("lost pending category", got)
	}
	metadataSignal(t, changed, false)
}

func TestMetadataChangesSourceRetrieval(t *testing.T) {
	s, c, m, changed := metadataToolsFixture(t)
	// Project source reads append canonical retrieval evidence, unlike workspace reads.
	source, err := s.ProjectSource(t.Context(), ProjectSourceCommand{Project: c.Lane.Room.Project, Command: "source", Kind: "knowledge", Lineage: "source", Revision: sha256.Sum256([]byte("source")), Projection: []byte("source"), ProjectReadable: true, Available: true})
	if err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, true)
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "source-read", Tool: "source.read", Source: source.Source, Limit: 6}
	read, err := s.DispatchTool(t.Context(), call)
	if err != nil || read.Status != ToolSucceeded {
		t.Fatal(read, err)
	}
	if got := metadataSignal(t, changed, true); got != MetadataExecution {
		t.Fatal(got)
	}
	evidence, err := s.QueryEvidence(t.Context(), c.Lane, m.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range evidence {
		found = found || item.Kind == EvidenceLearningOpened
	}
	if !found {
		t.Fatal("missing source retrieval evidence")
	}
	if _, err := s.DispatchTool(t.Context(), call); err != nil {
		t.Fatal(err)
	}
	metadataSignal(t, changed, false)
}
