package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora"
)

func TestBundledContracts(t *testing.T) {
	if _, err := theora.Contracts.ReadFile("roles/AGENTS.md"); err != nil {
		t.Fatal("bundled harness missing", err)
	}
	if _, err := theora.Contracts.ReadFile("AGENTS.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("root development instructions bundled: %v", err)
	}
	for _, mode := range []string{"missing", "empty", "agent", "designer-tools", "relative", "complete", "spaces"} {
		t.Run(mode, func(t *testing.T) { checkBundledSource(t, mode) })
	}
	t.Run("development", checkBundledDevelopment)
	for _, mode := range []string{"published", "partial"} {
		t.Run(mode, func(t *testing.T) { checkBundledPublished(t, mode) })
	}
	t.Run("concurrent", checkBundledConcurrent)
	t.Run("load error", checkBundledLoadError)
	t.Run("unwritable", func(t *testing.T) {
		configHome(t)
		home, err := HomeDir()
		if err != nil {
			t.Fatal(err)
		}
		// A file instead of the home directory fails on Windows and privileged Unix too.
		writeSettingsFile(t, home, "not a directory")
		if root, err := contractsRoot(""); err == nil || root != "" {
			t.Fatalf("unwritable home = %q, %v", root, err)
		}
		if got := defaultContract("", filepath.Join("roles", "AGENTS.md")); got != "" {
			t.Fatalf("unavailable harness = %q", got)
		}
	})
}

func checkBundledLoadError(t *testing.T) {
	previous := BuildSourceRoot
	t.Cleanup(func() { BuildSourceRoot = previous })
	BuildSourceRoot = "relative-source"
	roles, harness := filepath.Join(t.TempDir(), "roles"), filepath.Join(t.TempDir(), "AGENTS.md")
	for _, tc := range []struct {
		name, failure string
		project       map[string]string
	}{
		{"omitted", "publication", map[string]string{}},
		{"harness only", "publication", map[string]string{"harness_contract": harness}},
		{"roles only", "publication", map[string]string{"role_contracts": roles}},
		{"explicit", "", map[string]string{"role_contracts": roles, "harness_contract": harness}},
		{"blank", "invalid", map[string]string{"role_contracts": "", "harness_contract": harness}},
		{"relative", "invalid", map[string]string{"role_contracts": "roles", "harness_contract": harness}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configHome(t)
			home, err := HomeDir()
			if err != nil {
				t.Fatal(err)
			}
			// Sources must remain readable; only publication of the missing bundled contracts is blocked.
			blocked := filepath.Join(home, "contracts")
			writeSettingsFile(t, blocked, "not a directory")
			data, err := json.Marshal(map[string]any{"project": tc.project})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
			writeSettingsFile(t, path, string(data))
			cfg, err := Load(path)
			switch tc.failure {
			case "publication":
				var cause *os.PathError
				if !errors.As(err, &cause) || !strings.Contains(err.Error(), "create contracts directory") || cause.Path != blocked {
					t.Fatalf("bundled publication error was replaced: %v", err)
				}
			case "invalid":
				if err == nil || err.Error() != "project.role_contracts must be an absolute path" {
					t.Fatalf("explicit invalid path lost validation: %v", err)
				}
			default:
				if err != nil || cfg.Project.RoleContracts != roles || cfg.Project.HarnessContract != tc.project["harness_contract"] {
					t.Fatalf("explicit contract paths changed: %+v %v", cfg.Project, err)
				}
			}
		})
	}
}

func checkBundledSource(t *testing.T, mode string) {
	configHome(t)
	source := filepath.Join(t.TempDir(), "checkout")
	if mode == "spaces" {
		source = filepath.Join(t.TempDir(), "checkout with spaces")
	}
	switch mode {
	case "empty":
		if err := os.Mkdir(source, 0700); err != nil {
			t.Fatal(err)
		}
	case "agent", "designer-tools", "complete", "spaces", "missing":
		writeBundledTree(t, source)
		missing := map[string]string{"agent": "roles/implementer/agent.md", "designer-tools": "roles/designer/tools.md"}[mode]
		if missing != "" {
			if err := os.Remove(filepath.Join(source, filepath.FromSlash(missing))); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "missing" {
			if err := os.RemoveAll(source); err != nil {
				t.Fatal(err)
			}
		}
	case "relative":
		writeBundledTree(t, source)
		t.Chdir(filepath.Dir(source))
		source = filepath.Base(source)
	}
	previous := BuildSourceRoot
	t.Cleanup(func() { BuildSourceRoot = previous })
	BuildSourceRoot = source + string(filepath.Separator) + "."
	want := bundledPath(t)
	if mode == "complete" || mode == "spaces" {
		want = source
	}
	if DefaultRoles(t.TempDir()) != filepath.Join(want, "roles") || DefaultHarness() != filepath.Join(want, "roles", "AGENTS.md") {
		t.Fatalf("defaults did not use %q: roles=%q harness=%q", want, DefaultRoles(""), DefaultHarness())
	}
	assertBundledTree(t, want)
	checkBundledUnchanged(t, sourceCheckout(), want)
}

func checkBundledDevelopment(t *testing.T) {
	configHome(t)
	previous := BuildSourceRoot
	t.Cleanup(func() { BuildSourceRoot = previous })
	BuildSourceRoot = ""
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("compile-time filename unavailable")
	}
	want := checkoutOf(source)
	if want == "" {
		want = bundledPath(t)
	}
	if DefaultRoles("") != filepath.Join(want, "roles") || DefaultHarness() != filepath.Join(want, "roles", "AGENTS.md") {
		t.Fatalf("development defaults did not use %q", want)
	}
}

func bundledPath(t *testing.T) string {
	_, digest, err := bundledFiles()
	if err != nil {
		t.Fatal(err)
	}
	home, err := HomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if len(digest) != 12 {
		t.Fatal("digest length", digest)
	}
	return filepath.Join(home, "contracts", digest)
}

func writeBundledTree(t *testing.T, root string) {
	err := fs.WalkDir(theora.Contracts, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := theora.Contracts.ReadFile(name)
		if err != nil {
			return err
		}
		writeSettingsFile(t, filepath.Join(root, filepath.FromSlash(name)), string(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertBundledTree(t *testing.T, root string) {
	err := fs.WalkDir(theora.Contracts, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		want, err := theora.Contracts.ReadFile(name)
		if err != nil {
			return err
		}
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(got, want) {
			return fmt.Errorf("contract %s differs: %w", name, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkBundledUnchanged(t *testing.T, source, root string) {
	path := filepath.Join(root, "roles", "AGENTS.md")
	stamp := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	next, err := contractsRoot(source)
	if err != nil || next != root {
		t.Fatalf("second root = %q, %v", next, err)
	}
	after, err := os.Stat(path)
	if err != nil || !before.ModTime().Equal(after.ModTime()) || !os.SameFile(before, after) {
		t.Fatalf("existing contract was rewritten: %v", err)
	}
}

func checkBundledPublished(t *testing.T, mode string) {
	configHome(t)
	root := bundledPath(t)
	if mode == "partial" {
		data, err := theora.Contracts.ReadFile("roles/AGENTS.md")
		if err != nil {
			t.Fatal(err)
		}
		writeSettingsFile(t, filepath.Join(root, "roles", "AGENTS.md"), string(data))
		files, _, err := bundledFiles()
		if err != nil {
			t.Fatal(err)
		}
		if completeContracts(root, files) {
			t.Fatal("partial publication was treated as complete")
		}
	} else {
		writeBundledTree(t, root)
	}
	checkBundledUnchanged(t, "", root)
	assertBundledTree(t, root)
}

func checkBundledConcurrent(t *testing.T) {
	configHome(t)
	root := bundledPath(t)
	files, _, err := bundledFiles()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if deadline, ok := t.Deadline(); ok {
		timed, stop := context.WithDeadline(ctx, deadline.Add(-time.Until(deadline)/10))
		defer stop()
		ctx = timed
	}
	arrived, start, results := make(chan bool, 2), make(chan struct{}), make(chan error, 2)
	for range 2 {
		go func() {
			arrived <- !completeContracts(root, files)
			select {
			case <-start:
				got, err := publishContracts(root, files)
				if err == nil && (got != root || !completeContracts(got, files)) {
					err = fmt.Errorf("publication is incomplete or at %q, want %q", got, root)
				}
				results <- err
			case <-ctx.Done():
				results <- ctx.Err()
			}
		}()
	}
	for range 2 {
		select {
		case absent := <-arrived:
			if !absent {
				t.Fatal("publisher did not observe absence")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(start)
	for range 2 {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	assertBundledTree(t, root)
}
