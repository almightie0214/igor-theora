package agent

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type hooksCapture struct {
	data      strings.Builder
	path      string
	fail      bool
	inspected bool
}

func (out *hooksCapture) Write(data []byte) (int, error) {
	out.data.Write(data)
	if !strings.HasSuffix(out.data.String(), "\n") {
		return len(data), nil
	}
	out.path = strings.TrimSpace(out.data.String())
	entries, err := os.ReadDir(out.path)
	if err != nil {
		return 0, fmt.Errorf("inspect hooks directory during git output: %w", err)
	}
	if len(entries) != 0 {
		return 0, fmt.Errorf("hooks directory contains %d entries", len(entries))
	}
	out.inspected = true
	if out.fail {
		return 0, io.ErrClosedPipe
	}
	return len(data), nil
}

func TestReadGitUsesEmptyTemporaryHooksDirectory(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("output_failure_%t", fail), func(t *testing.T) {
			repo, temp := t.TempDir(), t.TempDir()
			toolGit(t, repo, "init", "-q")
			toolGit(t, repo, "config", "core.hooksPath", filepath.Join(repo, "project-hooks"))
			for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
				t.Setenv(name, temp)
			}
			out := hooksCapture{fail: fail}
			err := readGit(context.Background(), repo, &out, "config", "--get", "core.hooksPath")
			if (err != nil) != fail || !out.inspected {
				t.Fatalf("readGit error=%v, inspected=%v", err, out.inspected)
			}
			if _, err := os.Stat(out.path); !os.IsNotExist(err) {
				t.Fatalf("hooks directory still exists: %q, %v", out.path, err)
			}
			if filepath.Dir(out.path) != temp {
				t.Fatalf("hooks directory %q is not inside temp directory %q", out.path, temp)
			}
		})
	}
}

func TestReadGitRemovesHooksDirectoryAfterGitFailure(t *testing.T) {
	repo, temp := t.TempDir(), t.TempDir()
	toolGit(t, repo, "init", "-q")
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(name, temp)
	}
	if err := readGit(context.Background(), repo, io.Discard, "not-a-git-command"); err == nil {
		t.Fatal("invalid git command succeeded")
	}
	entries, err := os.ReadDir(temp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary hooks directory leaked: entries=%v, error=%v", entries, err)
	}
}
