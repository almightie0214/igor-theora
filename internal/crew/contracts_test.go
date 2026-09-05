package crew

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeContract(t *testing.T, root, role, body string) {
	t.Helper()
	path := filepath.Join(root, "roles", role, "agent.md")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRoleContractSnapshot(t *testing.T) {
	root := t.TempDir()
	body := "# 검토\r\nexact content\n"
	writeContract(t, root, "reviewer", body)
	contracts, err := LoadRoleContracts(root, []RoleID{RoleReviewer})
	if err != nil {
		t.Fatal(err)
	}
	assertContractBytes(t, contracts, root, body)
	path := filepath.Join(t.TempDir(), "crew.sqlite")
	db, store := openTestStore(t, path)
	command := PublishCommand{Project: "p", Command: "one", SchemaVersion: 1, Registry: Registry{Roles: DefaultRoles()}, Contracts: contracts}
	first, err := store.Publish(context.Background(), command)
	if err != nil {
		t.Fatal(err)
	}
	writeContract(t, root, "reviewer", "changed")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, store = openTestStore(t, path)
	old, err := store.Query(context.Background(), "p", 1)
	if err != nil || !reflect.DeepEqual(first, old) {
		t.Fatalf("history: %+v %v", old, err)
	}
	replay, err := store.Publish(context.Background(), command)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	updated, err := LoadRoleContracts(root, []RoleID{RoleReviewer})
	if err != nil {
		t.Fatal(err)
	}
	changed := command
	changed.Contracts = updated
	if _, err := store.Publish(context.Background(), changed); !errors.Is(err, ErrCommandConflict) {
		t.Fatalf("changed replay: %v", err)
	}
	changed.Command, changed.ExpectedRevision = "two", 1
	second, err := store.Publish(context.Background(), changed)
	if err != nil || second.Digest == first.Digest {
		t.Fatalf("new revision: %+v %v", second, err)
	}
	command.Contracts[0].Content = "forged"
	if _, err := store.Publish(context.Background(), command); err == nil {
		t.Fatal("accepted wrong digest")
	}
}

func assertContractBytes(t *testing.T, contracts []RoleContract, root, body string) {
	t.Helper()
	expected := []RoleContract{{Role: RoleReviewer, Repository: root, Path: "roles/reviewer/agent.md", Content: body, Digest: sha256.Sum256([]byte(body))}}
	if !reflect.DeepEqual(contracts, expected) {
		t.Fatalf("snapshot: %+v", contracts)
	}
}

func TestRoleContractLoadingRejects(t *testing.T) {
	for _, tc := range []struct{ name, role, body string }{
		{"missing", "reviewer", ""},
		{"escape", "../../outside", ""},
		{"oversize", "reviewer", strings.Repeat("x", MaxRoleContractBytes+1)},
		{"utf8", "reviewer", string([]byte{0xff})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.body != "" {
				writeContract(t, root, tc.role, tc.body)
			}
			if got, err := LoadRoleContracts(root, []RoleID{RoleID(tc.role)}); err == nil || got != nil {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
	root := t.TempDir()
	writeContract(t, root, "reviewer", strings.Repeat("x", MaxRoleContractBytes))
	if _, err := LoadRoleContracts(root, []RoleID{RoleReviewer}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRoleContracts(root, []RoleID{RoleReviewer, RoleReviewer}); err == nil {
		t.Fatal("accepted duplicate")
	}
}

func TestRoleContractPublishValidation(t *testing.T) {
	root := t.TempDir()
	writeContract(t, root, "reviewer", "review")
	contracts, err := LoadRoleContracts(root, []RoleID{RoleReviewer})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*PublishCommand)
	}{
		{"unknown role", func(c *PublishCommand) { c.Registry = Registry{} }},
		{"duplicate", func(c *PublishCommand) { c.Contracts = append(c.Contracts, c.Contracts[0]) }},
		{"path", func(c *PublishCommand) { c.Contracts[0].Path = "../agent.md" }},
		{"root", func(c *PublishCommand) { c.Contracts[0].Repository = "relative" }},
		{"utf8", func(c *PublishCommand) {
			c.Contracts[0].Content = string([]byte{255})
			c.Contracts[0].Digest = sha256.Sum256([]byte(c.Contracts[0].Content))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := PublishCommand{Project: "p", Command: "c", SchemaVersion: 1, Registry: Registry{Roles: DefaultRoles()}, Contracts: append([]RoleContract(nil), contracts...)}
			tc.mutate(&c)
			if _, _, _, err := preparePublish(c); err == nil {
				t.Fatal("accepted invalid snapshot")
			}
		})
	}
}

func TestRoleContractSymlinkEscape(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	writeContract(t, outside, "reviewer", "outside")
	if err := os.Symlink(filepath.Join(outside, "roles"), filepath.Join(root, "roles")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := LoadRoleContracts(root, []RoleID{RoleReviewer}); err == nil {
		t.Fatal("accepted escape")
	}
}
