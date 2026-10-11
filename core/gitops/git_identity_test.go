package gitops

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestGitIdentityOptionsCommit(t *testing.T) {
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "captured with command-local author identity\n")
	head, err := r.Capture(context.Background(), path, Message{Summary: "capture", Task: "g/t", Attempt: 1, Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Local(context.Background(), path, "show", "-s", "--format=%an <%ae>|%P", head)
	if err != nil || strings.TrimSpace(out) != "Theora Implementer <theora@local>|"+base {
		t.Fatal("Capture did not commit with its author and parent", out, err)
	}
	put(t, path, "file", "local commit with inline identity\n")
	args := []string{"-c", "user.name=Inline Author", "--literal-pathspecs", "-c", "user.email=inline@local", "commit", "-am", "inline"}
	started, release := holdGit(t, r, path, false)
	defer release()
	waitStarted(t, started)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.Local(ctx, path, args...); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("identity-prefixed commit did not wait for the reader", err)
	}
	release()
	if _, err := r.Local(context.Background(), path, args...); err != nil {
		t.Fatal(err)
	}
	out, err = r.Local(context.Background(), path, "show", "-s", "--format=%an <%ae>|%P", "HEAD")
	if err != nil || strings.TrimSpace(out) != "Inline Author <inline@local>|"+head {
		t.Fatal("Local did not commit with its author and parent", out, err)
	}
}

func TestGitIdentityOptionsClass(t *testing.T) {
	prefix := []string{"-c", "user.name=Theora Implementer", "-c", "user.email=theora@local"}
	for _, command := range [][]string{{"commit"}, {"merge"}, {"show", "HEAD"}, {"diff", "--cached"}, {"push"}, {"fetch"}, {"ls-remote"}} {
		args := append(append([]string(nil), prefix...), command...)
		if got, want := classifyGit(args), classifyGit(command); got != want {
			t.Fatal(args, got, want)
		}
	}
	r, dir, _ := repository(t)
	for _, name := range []string{"fetch", "push", "ls-remote"} {
		args := append(append([]string(nil), prefix...), name)
		if _, err := r.Local(context.Background(), dir, args...); err == nil || !strings.Contains(err.Error(), "refuses network") {
			t.Fatal("identity prefix bypassed network rejection", args, err)
		}
	}
	for _, args := range [][]string{{"-c"}, {"-c", "user.name=x"}, {"-c", "user.name", "show"}, {"-c", "gc.auto=1", "show"}, {"-c", "user.name=x", "-c", "alias.send=push", "send"}} {
		if _, err := r.Local(context.Background(), dir, args...); err == nil {
			t.Fatal("accepted incomplete or unsafe global options", args)
		}
	}
}
