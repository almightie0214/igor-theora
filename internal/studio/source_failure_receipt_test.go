package studio

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestProjectSourceFailureReceipts(t *testing.T) {
	for _, tc := range []struct {
		name          string
		body          []byte
		offset, limit int
		status        ToolStatus
	}{
		{"1124-1600", bytes.Repeat([]byte("x"), 1124), 0, 1600, ToolFailed},
		{"1131-4096", bytes.Repeat([]byte("x"), 1131), 0, 4096, ToolFailed},
		{"exact-end", []byte("abc"), 2, 1, ToolSucceeded},
		{"past-end", []byte("abc"), 3, 1, ToolFailed},
		{"split-start", []byte("한글"), 1, 2, ToolFailed},
		{"split-end", []byte("한글"), 0, 2, ToolFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s := openJournal(t, filepath.Join(t.TempDir(), "source.sqlite"))
			source := indexProjectSource(t, s, ProjectSourceCommand{Project: "p", Command: "source", Kind: "document", Lineage: "source", Revision: sha256.Sum256(tc.body), Projection: tc.body, ProjectReadable: true, Available: true})
			m := admitSourceTools(t, s, "p", []string{"source.read"})
			c := ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "read", ID: "read", Tool: "source.read", Source: source.Source, Offset: tc.offset, Limit: tc.limit}
			r, err := s.DispatchTool(t.Context(), c)
			if err != nil || r.Status != tc.status {
				t.Fatalf("dispatch: %+v %v", r, err)
			}
			if r.Status == ToolFailed && (r.Error != ProjectSourceNotAvailable || string(r.Output) != ProjectSourceNotAvailable) {
				t.Fatalf("private diagnostic disclosed: %+v", r)
			}
			stored, err := s.exactFileToolReceipt(t.Context(), c)
			if err != nil || !reflect.DeepEqual(r, stored) {
				t.Fatalf("durable receipt missing/different: %+v %v", stored, err)
			}
			replay, err := s.DispatchTool(t.Context(), c)
			if err != nil || !reflect.DeepEqual(r, replay) {
				t.Fatalf("replay: %+v %v", replay, err)
			}
			c.Limit++
			if _, err = s.DispatchTool(t.Context(), c); !errors.Is(err, ErrConflict) {
				t.Fatalf("payload collision not rejected: %v", err)
			}
		})
	}
}

func TestProjectSourcePublicReopenPreservesOriginalReceipt(t *testing.T) {
	for _, change := range []string{"stale", "revoked"} {
		t.Run(change, func(t *testing.T) {
			s, c := sourceReadObservationFixture(t)
			original, err := s.DispatchTool(t.Context(), c)
			if err != nil || original.Status != ToolSucceeded {
				t.Fatal(original, err)
			}
			failed := c
			failed.ID = "bad-range"
			failed.Limit = 1600
			failure, err := s.DispatchTool(t.Context(), failed)
			if err != nil || failure.Status != ToolFailed {
				t.Fatal(failure, err)
			}
			replacement := ProjectSourceCommand{Project: "p", Command: "withdraw", Kind: "knowledge", Lineage: "opened", Revision: sha256.Sum256([]byte("opened-r1"))}
			if change == "stale" {
				replacement.Command = "replace"
				replacement.Revision = sha256.Sum256([]byte("opened-r2"))
				replacement.Projection = []byte("replacement")
				replacement.Available = true
				replacement.ProjectReadable = true
			}
			indexProjectSource(t, s, replacement)
			assertRetiredSourceHistory(t, s, c, failed, original, failure)
			fresh := c
			fresh.ID = "fresh-retired"
			denied, err := s.DispatchTool(t.Context(), fresh)
			if err != nil || denied.Status != ToolFailed {
				t.Fatal(denied, err)
			}
			stored, err := s.exactFileToolReceipt(t.Context(), fresh)
			if err != nil || !reflect.DeepEqual(denied, stored) {
				t.Fatalf("new unavailable call missing receipt: %+v %v", stored, err)
			}
		})
	}
}

func assertRetiredSourceHistory(t *testing.T, s *Store, c, failed ToolCall, original, failure ToolResult) {
	t.Helper()
	reopened, err := s.DispatchTool(t.Context(), c)
	if err != nil || reopened.Status != ToolFailed || reopened.Error != ProjectSourceNotAvailable || string(reopened.Output) != ProjectSourceNotAvailable {
		t.Fatalf("public reopen disclosed retired source: %+v %v", reopened, err)
	}
	// Native history reads this immutable receipt; public denial must not replace it.
	historical, err := s.lookupToolReceipt(t.Context(), c.Run, c)
	if err != nil || !reflect.DeepEqual(original, historical) {
		t.Fatalf("original history overwritten: %+v %v", historical, err)
	}
	replay, err := s.DispatchTool(t.Context(), failed)
	if err != nil || !reflect.DeepEqual(failure, replay) {
		t.Fatalf("failed receipt changed after source retirement: %+v %v", replay, err)
	}
}
