package studio

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func publishFixture(t *testing.T, kind string) PublishIntegrationCommand {
	t.Helper()
	c, port, implementation := candidateFixture(t, kind)
	ref, err := PrepareCandidate(context.Background(), c, port)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadCandidate(context.Background(), c.Workspace.Repository, ref)
	if err != nil {
		t.Fatal(err)
	}
	target := candidateTempDir(t)
	worktreeGit(t, target, "clone", "--bare", "--no-hardlinks", c.Workspace.Repository, ".")
	return PublishIntegrationCommand{
		Repository: c.Workspace.Repository,
		Target:     IntegrationGitTarget{Key: "local-target", Kind: "local", Repository: target, Ref: a.TargetRef},
		Admission:  PublishIntegrationAdmission{MutationAllowed: true, Intent: strings.Repeat("a", 64), Reservation: "reservation", Origin: WorktreeOrigin{Project: a.Preparation.Project, Goal: a.Preparation.Goal, Task: a.Preparation.Task, RunID: "publish-run", Node: "publish", Epoch: 1, ClaimToken: "publish-token"}, Target: "local-target", Candidate: ref, Head: a.Head, Commit: a.Commit, Tree: a.Tree, ImplementationCommit: implementation.Commit, PrepareRun: a.Preparation.RunID},
	}
}

func TestPublishIntegrationExactCandidate(t *testing.T) {
	for _, kind := range []string{"fast-forward", "diverged", "no-op"} {
		t.Run(kind, func(t *testing.T) {
			c := publishFixture(t, kind)
			result, err := PublishIntegration(context.Background(), c)
			if err != nil || result.Outcome != "update_acknowledged" || result.Intent != c.Admission.Intent {
				t.Fatalf("%+v %v", result, err)
			}
			if got := strings.TrimSpace(worktreeGit(t, c.Target.Repository, "rev-parse", c.Target.Ref)); got != c.Admission.Commit {
				t.Fatal("wrong published commit", got)
			}
			if result.RefConfirmed {
				t.Fatal("update acknowledgement is not ref confirmation")
			}
		})
	}
}

func TestPublishIntegrationCASBoundary(t *testing.T) {
	for _, kind := range []string{"head", "symbolic", "no-op-symbolic"} {
		t.Run(kind, func(t *testing.T) {
			fixtureKind := "diverged"
			if kind == "no-op-symbolic" {
				fixtureKind = "no-op"
			}
			c := publishFixture(t, fixtureKind)
			if err := validatePublishIntegration(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			if kind == "head" {
				worktreeGit(t, c.Target.Repository, "update-ref", c.Target.Ref, c.Admission.Commit)
			} else {
				worktreeGit(t, c.Target.Repository, "update-ref", "refs/heads/alias", c.Admission.Head)
				worktreeGit(t, c.Target.Repository, "symbolic-ref", c.Target.Ref, "refs/heads/alias")
			}
			if raw, err := updateIntegrationRef(context.Background(), c); err == nil {
				t.Fatalf("CAS accepted raced %s target: %s", kind, raw)
			}
			if err := validateIntegrationCheckoutFence(c.Target); err != nil {
				t.Fatal("aborted transaction left checkout fence", err)
			}
			if kind != "head" {
				if got := strings.TrimSpace(worktreeGit(t, c.Target.Repository, "symbolic-ref", c.Target.Ref)); got != "refs/heads/alias" {
					t.Fatal("symbolic target changed", got)
				}
			}
		})
	}
}

func TestPublishIntegrationRejectsInvalidAdmission(t *testing.T) {
	base := publishFixture(t, "diverged")
	cases := map[string]func(*PublishIntegrationCommand){
		"replay":         func(c *PublishIntegrationCommand) { c.Admission.MutationAllowed = false },
		"tree":           func(c *PublishIntegrationCommand) { c.Admission.Tree = c.Admission.Head },
		"commit":         func(c *PublishIntegrationCommand) { c.Admission.Commit = c.Admission.Head },
		"implementation": func(c *PublishIntegrationCommand) { c.Admission.ImplementationCommit = c.Admission.Head },
		"target":         func(c *PublishIntegrationCommand) { c.Target.Key = "other" },
		"ref":            func(c *PublishIntegrationCommand) { c.Target.Ref = "refs/heads/other" },
		"provenance":     func(c *PublishIntegrationCommand) { c.Admission.PrepareRun = "foreign" },
		"remote":         func(c *PublishIntegrationCommand) { c.Target.Kind = "remote" },
		"checkout":       func(c *PublishIntegrationCommand) { c.Target.Repository = c.Repository },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			c := base
			change(&c)
			out, err := PublishIntegration(context.Background(), c)
			if err == nil || out.EffectState != "not_started" {
				t.Fatalf("%+v %v", out, err)
			}
		})
	}
	if got := strings.TrimSpace(worktreeGit(t, base.Target.Repository, "rev-parse", base.Target.Ref)); got != base.Admission.Head {
		t.Fatal("rejection moved target", got)
	}
}

func TestPublishIntegrationNoOpStaleHead(t *testing.T) {
	c := publishFixture(t, "no-op")
	old := strings.TrimSpace(worktreeGit(t, c.Target.Repository, "rev-parse", c.Admission.Head+"^"))
	worktreeGit(t, c.Target.Repository, "update-ref", c.Target.Ref, old)
	out, err := PublishIntegration(context.Background(), c)
	if err == nil || out.Outcome != "head_changed" || out.ObservedHead != old || out.EffectState != "not_started" {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestPublishIntegrationLostAcknowledgement(t *testing.T) {
	c := publishFixture(t, "diverged")
	var input bytes.Buffer
	// Successful prepare followed by EOF models loss of the commit response.
	output := bufio.NewReader(strings.NewReader("start: ok\nprepare: ok\n"))
	if err := runIntegrationTransaction(context.Background(), c, &input, output); err != io.EOF {
		t.Fatal(err)
	}
	if !strings.HasSuffix(input.String(), "commit\n") {
		t.Fatal("fixture never dispatched commit")
	}
}

func TestPublishIntegrationPreparedLockFencesWriter(t *testing.T) {
	for _, kind := range []string{"diverged", "no-op"} {
		t.Run(kind, func(t *testing.T) {
			c := publishFixture(t, kind)
			cmd := newWorktreeGitCommand(context.Background(), c.Target.Repository, "update-ref", "--stdin")
			input, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			output, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				input.Close()
				if err := cmd.Wait(); err != nil {
					t.Error(err)
				}
			}()
			reader := bufio.NewReader(output)
			if err = integrationTransactionStep(input, reader, "start\n", "start: ok\n"); err != nil {
				t.Fatal(err)
			}
			prepare := "option no-deref\nupdate " + c.Target.Ref + " " + c.Admission.Commit + " " + c.Admission.Head + "\nprepare\n"
			if err = integrationTransactionStep(input, reader, prepare, "prepare: ok\n"); err != nil {
				t.Fatal(err)
			}
			writer := newWorktreeGitCommand(context.Background(), c.Target.Repository, "-c", "core.filesRefLockTimeout=0", "symbolic-ref", c.Target.Ref, "refs/heads/alias")
			if raw, err := writer.CombinedOutput(); err == nil {
				t.Fatalf("writer crossed prepared lock: %s", raw)
			}
			if err = integrationDirectRef(context.Background(), c.Target); err != nil {
				t.Fatal(err)
			}
			if err = integrationTransactionStep(input, reader, "commit\n", "commit: ok\n"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPublishIntegrationExpectedOldRace(t *testing.T) {
	c := publishFixture(t, "diverged")
	// The writer moves to M itself: even a fast-forward/no-op from this new head
	// must not be accepted as authority to publish a candidate reviewed against H.
	worktreeGit(t, c.Target.Repository, "update-ref", c.Target.Ref, c.Admission.Commit)
	result, err := PublishIntegration(context.Background(), c)
	if err == nil || result.Outcome != "head_changed" {
		t.Fatalf("%+v %v", result, err)
	}
}
