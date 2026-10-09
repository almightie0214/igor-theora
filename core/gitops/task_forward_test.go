package gitops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func forwardTree(t *testing.T) (r, taskRepo *Repo, dir, path, candidate, head, merged string) {
	r, dir, base := repository(t)
	path = taskTree(t, r, dir, base)
	put(t, path, "candidate", "candidate\n")
	candidate = capture(t, r, path, 1)
	put(t, dir, "external", "external\n")
	gitTest(t, dir, "add", "external")
	gitTest(t, dir, "commit", "-qm", "External change")
	head = gitTest(t, dir, "rev-parse", "HEAD")
	tree, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	merged, err = r.Merge(context.Background(), tree, head, candidate)
	if err != nil {
		t.Fatal(err)
	}
	taskRepo, err = Open(context.Background(), dir, "theora/g/t/a1")
	if err != nil {
		t.Fatal(err)
	}
	return r, taskRepo, dir, path, candidate, head, merged
}

func checkForwardEdits(t *testing.T, path, mode string) {
	if mode != "descendant" && mode != "dirty" {
		return
	}
	file, want := "candidate", "uncommitted work\n"
	if mode == "dirty" {
		file, want = "external", "must not overwrite\n"
	}
	data, err := os.ReadFile(filepath.Join(path, file))
	if err != nil || string(data) != want {
		t.Fatal("fast-forward lost edits")
	}
}

func TestFastForwardTask(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"candidate", "already moved", "descendant", "wrong HEAD", "dirty", "wrong owner", "not task", "bad commit", "outside"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, taskRepo, dir, path, candidate, head, merged := forwardTree(t)
			expected := merged
			rejected := false
			switch mode {
			case "already moved", "descendant":
				gitTest(t, path, "merge", "--ff-only", merged)
				if mode == "descendant" {
					put(t, path, "more", "implementer commit\n")
					expected = capture(t, r, path, 2)
					put(t, path, "candidate", "uncommitted work\n")
				}
			case "wrong HEAD":
				put(t, path, "more", "unexpected commit\n")
				expected = capture(t, r, path, 2)
				rejected = true
			case "dirty":
				put(t, path, "external", "must not overwrite\n")
				expected, rejected = candidate, true
			case "wrong owner":
				if err := os.WriteFile(path+".owner", []byte("theora/other/task/a1"), 0600); err != nil {
					t.Fatal(err)
				}
				expected, rejected = candidate, true
			case "not task":
				taskRepo = r
				expected, rejected = candidate, true
			case "bad commit":
				merged = "bad"
				expected, rejected = candidate, true
			case "outside":
				path = dir
				expected, rejected = head, true
			}
			err := taskRepo.FastForwardTask(context.Background(), path, merged, candidate)
			if (err != nil) != rejected {
				t.Fatalf("fast-forward: %v rejected=%v", err, rejected)
			}
			if gitTest(t, path, "rev-parse", "HEAD") != expected || gitTest(t, dir, "rev-parse", "main") != head {
				t.Fatal("fast-forward changed wrong HEAD")
			}
			checkForwardEdits(t, path, mode)
		})
	}
}
