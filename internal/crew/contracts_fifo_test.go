//go:build unix

package crew

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A subprocess bounds a regressed blocking open without leaving a goroutine or
// FIFO peer behind. CommandContext kills and Wait reaps only this owned child.
func TestTextFIFO(t *testing.T) {
	for _, mode := range []string{"replacement", "role", "skill"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTextFIFOChild$", "-test.v")
			cmd.Env = append(os.Environ(), "CREW_FIFO_TEST="+mode, "CREW_FIFO_ROOT="+t.TempDir())
			output, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("FIFO open waited for a peer: %v\n%s", ctx.Err(), output)
			}
			if err != nil {
				t.Fatalf("FIFO child: %v\n%s", err, output)
			}
		})
	}
}

func TestTextFIFOChild(t *testing.T) {
	mode := os.Getenv("CREW_FIFO_TEST")
	if mode == "" {
		t.Skip("owned subprocess only")
	}
	repository := os.Getenv("CREW_FIFO_ROOT")
	writeContract(t, repository, "reviewer", "regular")
	path := "roles/reviewer/agent.md"
	root, err := os.OpenRoot(repository)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// This is the old pathname precheck schedule, entirely in test code.
	// Swap immediately after observing a regular file, before descriptor open.
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("regular precondition: %v", err)
	}
	absolute := filepath.Join(repository, filepath.FromSlash(path))
	if err := os.Remove(absolute); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(absolute, 0600); err != nil {
		t.Fatal(err)
	}
	assertFIFORejected(t, mode, repository, root, path)
}

func assertFIFORejected(t *testing.T, mode, repository string, root *os.Root, path string) {
	t.Helper()
	var err error
	switch mode {
	case "replacement":
		var f *os.File
		f, err = openTextFile(root, path)
		if f != nil {
			f.Close()
			t.Fatal("returned non-regular descriptor")
		}
	case "role":
		var contracts []RoleContract
		contracts, err = LoadRoleContracts(repository, []RoleID{RoleReviewer})
		if contracts != nil {
			t.Fatal("partial contracts")
		}
	case "skill":
		ref := SkillReference{ID: "review", Revision: "v1"}
		catalog := []SkillMetadata{{Reference: ref, Description: "Review", Path: path}}
		refs := SkillReferences{Common: []SkillReference{ref}}
		// An applicable but unselected FIFO must never be opened.
		if _, err := ResolveSkills(repository, catalog, refs, nil); err != nil {
			t.Fatal(err)
		}
		var result SkillResolution
		result, err = ResolveSkills(repository, catalog, refs, []SkillReference{ref})
		if len(result.Bodies) != 0 || len(result.Catalog) != 0 {
			t.Fatal("partial skills")
		}
	default:
		t.Fatal("unknown child mode")
	}
	if !errors.Is(err, ErrNotRegularFile) || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("expected regular-file rejection, got %v", err)
	}
}
