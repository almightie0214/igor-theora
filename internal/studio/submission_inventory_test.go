package studio

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestExcludedInventoryKindRejectsObservationFailure(t *testing.T) {
	for _, cause := range []error{os.ErrPermission, syscall.EIO, os.ErrInvalid} {
		t.Run(cause.Error(), func(t *testing.T) {
			failure := &os.PathError{Op: "lstat", Path: "private-cache/secret.log", Err: cause}
			kind, err := excludedInventoryKind(nil, failure)
			if kind != "" || err == nil || err.Error() != "private excluded inventory inspection failed" {
				t.Fatalf("observation failure became inventory material or escaped sanitization: kind=%q error=%v", kind, err)
			}
			if errors.Unwrap(err) != nil {
				t.Fatal("private filesystem error remained reachable")
			}
		})
	}
}

func TestExcludedInventoryKindAllowsAbsentEntry(t *testing.T) {
	kind, err := excludedInventoryKind(nil, &os.PathError{Op: "lstat", Path: "private-cache/gone.log", Err: os.ErrNotExist})
	if err != nil || kind != "absent" {
		t.Fatal(kind, err)
	}
}

func TestExcludedInventoryKindUsesEntryType(t *testing.T) {
	root := candidateTempDir(t)
	candidateWrite(t, root, "entry", "private bytes")
	file, err := excludedInventoryKind(os.Lstat(filepath.Join(root, "entry")))
	if err != nil || file != "----------" {
		t.Fatal(file, err)
	}
	directory, err := excludedInventoryKind(os.Lstat(root))
	if err != nil || directory != "d---------" {
		t.Fatal(directory, err)
	}
}

func TestSubmissionInventoryRejectsSameCountPathChange(t *testing.T) {
	w, _, output := submissionScopeFixture(t)
	ack, err := observeExcludedInventory(t.Context(), w.Path)
	if err != nil {
		t.Fatal(err)
	}
	output.ExcludedInventory = &ack
	if err := os.Rename(filepath.Join(w.Path, "private-cache/secret.log"), filepath.Join(w.Path, "private-cache/renamed.log")); err != nil {
		t.Fatal(err)
	}
	current, err := observeExcludedInventory(t.Context(), w.Path)
	if err != nil || current.Count != ack.Count || current.Digest == ack.Digest {
		t.Fatal("same-count path replacement did not change inventory", current, ack, err)
	}
	_, err = validateSubmissionScope(t.Context(), w, output)
	if !strings.Contains(scopeIssueText(t, err), "excluded_inventory") {
		t.Fatal(err)
	}
}

func TestSubmissionInventoryIgnoresExcludedContentChanges(t *testing.T) {
	w, _, output := submissionScopeFixture(t)
	ack, err := observeExcludedInventory(t.Context(), w.Path)
	if err != nil {
		t.Fatal(err)
	}
	output.ExcludedInventory = &ack
	before, err := validateSubmissionScope(t.Context(), w, output)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, w.Path, "private-cache/secret.log", "changed excluded bytes")
	after, err := validateSubmissionScope(t.Context(), w, output)
	if err != nil || after.Excluded != before.Excluded || after.Digest != before.Digest {
		t.Fatal("excluded content changed inventory or selected-path binding", after, before, err)
	}
}

func TestSubmissionInventoryRejectsSameCountKindChange(t *testing.T) {
	w, _, output := submissionScopeFixture(t)
	ack, err := observeExcludedInventory(t.Context(), w.Path)
	if err != nil {
		t.Fatal(err)
	}
	output.ExcludedInventory = &ack
	path := filepath.Join(w.Path, "private-cache/secret.log")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(w.Path, "required.go"), path); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}
	current, err := observeExcludedInventory(t.Context(), w.Path)
	if err != nil || current.Count != ack.Count || current.Digest == ack.Digest {
		t.Fatal("same-count kind replacement did not change inventory", current, ack, err)
	}
	_, err = validateSubmissionScope(t.Context(), w, output)
	if !strings.Contains(scopeIssueText(t, err), "excluded_inventory") {
		t.Fatal(err)
	}
}
