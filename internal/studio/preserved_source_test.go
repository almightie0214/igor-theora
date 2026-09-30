package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func nativePreservedStudioFixture(t *testing.T) PreservedSourceCommand {
	t.Helper()
	path := os.Getenv("THEORA_PRESERVED_SOURCE_FIXTURE")
	if path == "" {
		path, _ = filepath.Abs("../../.theora/scratch/issue-394/u5-native-original-attempt4/bridge.sqlite3")
	}
	if _, err := os.Stat(path); err != nil {
		t.Skip("original native capture fixture unavailable")
	}
	_, digest, err := PreservedSourceFingerprint(path)
	if err != nil {
		t.Fatal(err)
	}
	return PreservedSourceCommand{Source: "native-source", Command: "seal", Path: path, Digest: digest}
}

func sealedNativeStudioFixture(t *testing.T) (*Store, PreservedSourceCommand, PreservedSourceSeal) {
	t.Helper()
	c := nativePreservedStudioFixture(t)
	_, s := openJournal(t, filepath.Join(t.TempDir(), "current.sqlite3"))
	seal, err := s.SealPreservedSource(t.Context(), c, func(context.Context, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return s, c, seal
}
func TestPreservedSourceSealNativeBytesWorkspaceAndAccounting(t *testing.T) {
	s, c, seal := sealedNativeStudioFixture(t)
	if !seal.WriterEnded || !seal.WorkspacePreserved || len(seal.Workspaces) != 1 || len(seal.Accounts) != 1 || seal.ProgressContinuation {
		t.Fatal("source proof", seal.WriterEnded, seal.WorkspacePreserved, seal.Limitations)
	}
	if seal.Workspaces[0].Digest == ([32]byte{}) || seal.Workspaces[0].IndexDigest == ([32]byte{}) || seal.Workspaces[0].Preservation.Commit == "" || len(seal.Evidence) < 3 {
		t.Fatal("native preservation/account evidence absent")
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_runs`).Scan(&count); err != nil || count != 0 {
		t.Fatal("original lifecycle copied", count, err)
	}
	_, after, err := PreservedSourceFingerprint(c.Path)
	if err != nil || after != c.Digest {
		t.Fatal("read modified original bytes or WAL", err)
	}
}
func TestPreservedSourceSealReplayAndHistoricalReadDoNotRequireOriginal(t *testing.T) {
	s, c, seal := sealedNativeStudioFixture(t)
	called := 0
	replay, err := s.SealPreservedSource(t.Context(), c, func(context.Context, string) error { called++; return os.ErrNotExist })
	if err != nil || called != 0 || !reflect.DeepEqual(seal, replay) {
		t.Fatal("seal replay reread source", called, err)
	}
	query, err := s.QueryPreservedSource(t.Context(), c.Source)
	if err != nil || !reflect.DeepEqual(seal, query) {
		t.Fatal("history changed evidence", err)
	}
}
func TestPreservedSourceAccountingNativeAccountOnce(t *testing.T) {
	s, c, seal := sealedNativeStudioFixture(t)
	account := seal.Accounts[0]
	link := PreservedSourceAccountingCommand{Source: c.Source, Command: "link", Project: account.Project, Workflow: "current-fresh-workflow", SourceWorkflow: account.Workflow, SealDigest: c.Digest}
	first, err := s.LinkPreservedSourceAccounting(t.Context(), link, func(context.Context, string, string) error { return nil })
	if err != nil || len(first.Accounts) != 1 || first.Accounts[0] != account.Identity {
		t.Fatal(first, err)
	}
	called := 0
	replay, err := s.LinkPreservedSourceAccounting(t.Context(), link, func(context.Context, string, string) error { called++; return errors.New("current owner unavailable") })
	if err != nil || called != 0 || !reflect.DeepEqual(first, replay) {
		t.Fatal("account replay granted new effects", called, err)
	}
	link.Command = "second-command-same-account"
	if _, err = s.LinkPreservedSourceAccounting(t.Context(), link, func(context.Context, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var accounts int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_preserved_source_accounts`).Scan(&accounts); err != nil || accounts != 1 {
		t.Fatal("source double-counted", accounts, err)
	}
}
func TestPreservedSourceAccountingUnknownIsNotZero(t *testing.T) {
	s, c, seal := sealedNativeStudioFixture(t)
	account := seal.Accounts[0]
	for _, native := range []string{account.Workflow, "original-account-unavailable"} {
		link := PreservedSourceAccountingCommand{Source: c.Source, Command: "link-" + native, Project: account.Project, Workflow: "current-" + native, SourceWorkflow: native, SealDigest: c.Digest}
		if _, err := s.LinkPreservedSourceAccounting(t.Context(), link, func(context.Context, string, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		budgets, err := s.QueryWorkflowBudgets(t.Context(), account.Project, []string{link.Workflow})
		if err != nil {
			t.Fatal(err)
		}
		budget := budgets[link.Workflow]
		if budget == nil || !budget.Cost.Unknown || !budget.Reasoning.Unknown {
			t.Fatal("native unknown dimensions became zero")
		}
		if native != account.Workflow && (!budget.Input.Unknown || budget.UnknownUsage == 0) {
			t.Fatal("unavailable usage became zero")
		}
	}
	var runs int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_runs`).Scan(&runs); err != nil || runs != 0 {
		t.Fatal("fake AgentRun created", runs, err)
	}
}
