package gitops

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestGitMergeHeadReportsConflicts(t *testing.T) {
	t.Run("conflict_and_empty_capture", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		r, dir, base := repository(t)
		path := taskTree(t, r, dir, base)
		put(t, path, "file", "candidate\n")
		candidate := capture(t, r, path, 1)
		put(t, dir, "file", "upstream\n")
		gitTest(t, dir, "add", "file")
		gitTest(t, dir, "commit", "-qm", "Upstream file")
		head := gitTest(t, dir, "rev-parse", "HEAD")
		files, err := r.MergeHead(ctx, path, head)
		if err != nil || !reflect.DeepEqual(files, []string{"file"}) || !r.PendingMerge(ctx, path) {
			t.Fatalf("%v %v", files, err)
		}
		if err := r.AbortMerge(ctx, path); err != nil {
			t.Fatal(err)
		}
		if r.PendingMerge(ctx, path) || gitTest(t, path, "rev-parse", "HEAD") != candidate || gitTest(t, path, "status", "--porcelain") != "" {
			t.Fatal("abort did not restore candidate")
		}
		if _, err := r.MergeHead(ctx, path, head); err != nil {
			t.Fatal(err)
		}
		put(t, path, "file", "candidate\n")
		gitTest(t, path, "add", "-A")
		if got := gitTest(t, path, "status", "--porcelain"); got != "" {
			t.Fatal(got)
		}
		merged := capture(t, r, path, 2)
		if parents := gitTest(t, path, "show", "-s", "--format=%P", merged); parents != candidate+" "+head {
			t.Fatal(parents)
		}
		if r.PendingMerge(ctx, path) {
			t.Fatal("merge still pending")
		}
		log, err := r.UpstreamLog(ctx, base, head)
		if err != nil || len(log) != 1 || !strings.HasPrefix(log[0], head[:12]+" Upstream file") {
			t.Fatalf("%v %v", log, err)
		}
	})
	t.Run("clean_refused_and_errors", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		r, dir, base := repository(t)
		path := taskTree(t, r, dir, base)
		put(t, dir, "file", "upstream\n")
		gitTest(t, dir, "add", "file")
		gitTest(t, dir, "commit", "-qm", "Advance")
		head := gitTest(t, dir, "rev-parse", "HEAD")
		put(t, path, "file", "dirty\n")
		if _, err := r.MergeHead(ctx, path, head); !errors.Is(err, ErrMergeRefused) {
			t.Fatalf("refusal: %v", err)
		}
		if r.PendingMerge(ctx, path) {
			t.Fatal("refusal created merge")
		}
		put(t, path, "file", "base\n")
		files, err := r.MergeHead(ctx, path, head)
		if err != nil || files != nil || r.PendingMerge(ctx, path) {
			t.Fatalf("clean: %v %v", files, err)
		}
		for _, input := range []struct{ path, commit string }{{path, "invalid"}, {dir, head}} {
			if _, err := r.MergeHead(ctx, input.path, input.commit); err == nil {
				t.Fatal("accepted invalid input")
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := r.MergeHead(canceled, path, head); err == nil {
			t.Fatal("accepted canceled context")
		}
	})
	t.Run("log_limit", func(t *testing.T) {
		t.Parallel()
		r, dir, base := repository(t)
		for i := 0; i < 52; i++ {
			gitTest(t, dir, "commit", "--allow-empty", "-qm", "Upstream")
		}
		lines, err := r.UpstreamLog(context.Background(), base, gitTest(t, dir, "rev-parse", "HEAD"))
		if err != nil || len(lines) != 50 {
			t.Fatalf("%d %v", len(lines), err)
		}
	})
}
