//go:build windows

package flow

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestResourceWindowsMissingAliasRejected(t *testing.T) {
	for _, suffix := range []string{".", " "} {
		t.Run("suffix-"+suffix, func(t *testing.T) {
			root := t.TempDir()
			canonical := filepath.Join(root, "shared")
			alias := canonical + suffix
			// Both spellings are missing during admission, but Win32 creation
			// resolves them to the same directory without requiring a symlink.
			if _, err := physicalWritePath(alias); err == nil {
				t.Errorf("ambiguous missing resource accepted: %q", alias)
			}
			if err := os.Mkdir(alias, 0700); err != nil {
				t.Fatal(err)
			}
			a, err := os.Stat(alias)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.Stat(canonical)
			if err != nil || !os.SameFile(a, b) {
				t.Fatalf("fixture must alias the same physical directory: %v", err)
			}
		})
	}
}

func TestResourceWindowsAliasAdmissionAndAuthority(t *testing.T) {
	ctx := context.Background()
	r, b := resourceRuntime(t)
	root := t.TempDir()
	canonical := filepath.Join(root, "shared", "file")
	alias := filepath.Join(root, "shared.", "file")
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "canonical", Resources: map[WorkID]ExecutionResources{
		"n-a": {WritePaths: []string{canonical}}, "n-b": {WritePaths: []string{canonical}},
	}}
	first, err := r.Claim(ctx, c)
	if err != nil || first.Request == nil {
		t.Fatalf("canonical claim: %+v %v", first, err)
	}
	c.CommandID = "alias"
	c.Resources["n-b"] = ExecutionResources{WritePaths: []string{alias}}
	if receipt, err := r.Claim(ctx, c); err == nil {
		t.Fatalf("ambiguous sibling admission accepted: %+v", receipt)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_execution_records").Scan(&count); err != nil || count != 1 {
		t.Fatalf("alias admission changed held runs: %d %v", count, err)
	}
	c.CommandID = "parent"
	c.Resources["n-b"] = ExecutionResources{WritePaths: []string{t.TempDir()}}
	second, err := r.Claim(ctx, c)
	if err != nil || second.Request == nil {
		t.Fatalf("independent parent claim: %+v %v", second, err)
	}
	// Coverage by an authorized parent must not bypass input validation.
	for _, suffix := range []string{".", " "} {
		wanted := filepath.Join(second.Request.Resources.WritePaths[0], "missing"+suffix, "file")
		if err := r.ValidateExecutionResources(ctx, *second.Request, ExecutionResources{WritePaths: []string{wanted}}); err == nil {
			t.Fatal("ambiguous use-time authority accepted")
		}
	}
}
