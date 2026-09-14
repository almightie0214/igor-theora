package studio

import (
	"context"
	"testing"
)

func TestImplementationRejectsSymbolicRetentionPin(t *testing.T) {
	for _, state := range []string{"dangling", "same-object"} {
		t.Run(state, func(t *testing.T) {
			c, port := implementationFixture(t)
			ctx := context.Background()
			ref, err := CaptureImplementation(ctx, c, port)
			if err != nil {
				t.Fatal(err)
			}
			repo, pin := c.Worktree.GitRepository, implementationRef(ref)
			target := "refs/studio/foreign-pin-target"
			if state == "same-object" {
				worktreeGit(t, repo, "update-ref", target, ref.Object)
			}
			worktreeGit(t, repo, "update-ref", "--no-deref", "-d", pin, ref.Object)
			worktreeGit(t, repo, "symbolic-ref", pin, target)
			if _, err := ReadImplementation(ctx, repo, ref); err == nil {
				t.Error("symbolic retention pin accepted by reader")
			}
			if _, err := CaptureImplementation(ctx, c, port); err == nil {
				t.Error("symbolic retention pin adopted by capture")
			}
			if got := worktreeGit(t, repo, "symbolic-ref", pin); got != target+"\n" {
				t.Fatal("foreign symbolic pin replaced", got)
			}
			got, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", target)
			if state == "dangling" {
				if err == nil {
					t.Fatal("dangling symbolic target was created", got)
				}
			} else if err != nil || got != ref.Object {
				t.Fatal("existing symbolic target changed", got, err)
			}
		})
	}
}
