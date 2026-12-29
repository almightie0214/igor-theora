package taskloop_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A failed grant cleanup is reported separately from applying changes. The run looks
// up srt in this process, so only this test needs a process-wide PATH.
func TestSRTProcessGrantCleanupFailure(t *testing.T) {
	testdir.SRT(t)
	f := newTask(t)
	f.opts.StartWorker = nil
	t.Cleanup(func() {
		if err := sandbox.ForgetUnder(context.Background(), sandbox.DefaultStall, f.opts.Home); err != nil {
			t.Error(err)
		}
	})
	// The private PATH entry becomes an incomplete srt installation only
	// after Git commits the local base update. All workers use the real srt.
	bin := testdir.New(t)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	hooks := testdir.New(t)
	shim := strings.ReplaceAll(filepath.ToSlash(filepath.Join(bin, "theora-srt.cmd")), "'", "'\\''")
	hook := "#!/bin/sh\nif test \"$1\" = committed && grep -q ' refs/heads/main$'; then : > '" + shim + "'; fi\n"
	if err := os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	f.git("config", "core.hooksPath", hooks)
	f.finish()
	processCheckWorkspace(t, f)
	result := f.result()
	if result.Reason != "passed" || f.git("rev-parse", "main") != result.Commit {
		t.Fatalf("applying changes: %s %s", result.Reason, result.Commit)
	}
	output := f.log.String()
	if !strings.Contains(output, "srt") || !strings.Contains(output, "정리 실패") {
		t.Errorf("missing grant cleanup diagnostic: %s", output)
	}
}
