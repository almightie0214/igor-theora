package config

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora"
)

func TestBundledContracts(t *testing.T) {
	for _, mode := range []string{"missing", "empty", "agent", "designer-tools", "relative", "complete", "spaces"} {
		t.Run(mode, func(t *testing.T) { checkBundledSource(t, mode) })
	}
	t.Run("development", checkBundledDevelopment)
	t.Run("published", checkBundledPublished)
	t.Run("concurrent", checkBundledConcurrent)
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
		if got := defaultContract("", "AGENTS.md"); got != "" {
			t.Fatalf("unavailable harness = %q", got)
		}
	})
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
	if DefaultRoles(t.TempDir()) != filepath.Join(want, "roles") || DefaultHarness() != filepath.Join(want, "AGENTS.md") {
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
	if DefaultRoles("") != filepath.Join(want, "roles") || DefaultHarness() != filepath.Join(want, "AGENTS.md") {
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
	path := filepath.Join(root, "AGENTS.md")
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

func checkBundledPublished(t *testing.T) {
	configHome(t)
	root := bundledPath(t)
	writeBundledTree(t, root)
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
		timed, stop := context.WithDeadline(ctx, deadline)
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
	entries, err := os.ReadDir(filepath.Dir(root))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(root) {
		t.Fatalf("temporary directories remain: %v, %v", entries, err)
	}
}
