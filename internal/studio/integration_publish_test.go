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
	a, err := ReadCandidate(context.Background(), c.Workspace.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err = StageIntegrationCandidate(context.Background(), StageIntegrationCommand{SourceGitRepository: c.Workspace.GitRepository, IntegrationGitTarget: c.IntegrationGitTarget, Candidate: ref}); err != nil {
		t.Fatal(err)
	}
	return PublishIntegrationCommand{
		SourceGitRepository:  c.Workspace.GitRepository,
		IntegrationGitTarget: c.IntegrationGitTarget,
		Admission:            PublishIntegrationAdmission{MutationAllowed: true, Intent: strings.Repeat("a", 64), Reservation: "reservation", Origin: WorktreeOrigin{Project: a.Preparation.Project, Goal: a.Preparation.Goal, Task: a.Preparation.Task, RunID: "publish-run", WorkUnit: "publish", Epoch: 1, ClaimToken: "publish-token"}, IntegrationGitTargetKey: "local-target", Candidate: ref, Head: a.Head, Commit: a.Commit, Tree: a.Tree, ImplementationCommit: implementation.Commit, PrepareRun: a.Preparation.RunID},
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
			if got := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", c.IntegrationGitTarget.BranchRef)); got != c.Admission.Commit {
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
				worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", c.IntegrationGitTarget.BranchRef, c.Admission.Commit)
			} else {
				worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", "refs/heads/alias", c.Admission.Head)
				worktreeGit(t, c.IntegrationGitTarget.GitRepository, "symbolic-ref", c.IntegrationGitTarget.BranchRef, "refs/heads/alias")
			}
			if raw, err := updateIntegrationRef(context.Background(), c); err == nil {
				t.Fatalf("CAS accepted raced %s target: %s", kind, raw)
			}
			if err := validateIntegrationCheckoutFence(c.IntegrationGitTarget); err != nil {
				t.Fatal("aborted transaction left checkout fence", err)
			}
			if kind != "head" {
				if got := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "symbolic-ref", c.IntegrationGitTarget.BranchRef)); got != "refs/heads/alias" {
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
		"target":         func(c *PublishIntegrationCommand) { c.IntegrationGitTarget.RepositoryRefKey = "other" },
		"ref":            func(c *PublishIntegrationCommand) { c.IntegrationGitTarget.BranchRef = "refs/heads/other" },
		"provenance":     func(c *PublishIntegrationCommand) { c.Admission.PrepareRun = "foreign" },
		"remote":         func(c *PublishIntegrationCommand) { c.IntegrationGitTarget.Kind = "remote" },
		"checkout":       func(c *PublishIntegrationCommand) { c.IntegrationGitTarget.GitRepository = c.SourceGitRepository },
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
	if got := strings.TrimSpace(worktreeGit(t, base.IntegrationGitTarget.GitRepository, "rev-parse", base.IntegrationGitTarget.BranchRef)); got != base.Admission.Head {
		t.Fatal("rejection moved target", got)
	}
}

func TestPublishIntegrationNoOpStaleHead(t *testing.T) {
	c := publishFixture(t, "no-op")
	old := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", c.Admission.Head+"^"))
	worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", c.IntegrationGitTarget.BranchRef, old)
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
			cmd := newWorktreeGitCommand(context.Background(), c.IntegrationGitTarget.GitRepository, "update-ref", "--stdin")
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
			prepare := "option no-deref\nupdate " + c.IntegrationGitTarget.BranchRef + " " + c.Admission.Commit + " " + c.Admission.Head + "\nprepare\n"
			if err = integrationTransactionStep(input, reader, prepare, "prepare: ok\n"); err != nil {
				t.Fatal(err)
			}
			writer := newWorktreeGitCommand(context.Background(), c.IntegrationGitTarget.GitRepository, "-c", "core.filesRefLockTimeout=0", "symbolic-ref", c.IntegrationGitTarget.BranchRef, "refs/heads/alias")
			if raw, err := writer.CombinedOutput(); err == nil {
				t.Fatalf("writer crossed prepared lock: %s", raw)
			}
			if err = integrationDirectRef(context.Background(), c.IntegrationGitTarget); err != nil {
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
	worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", c.IntegrationGitTarget.BranchRef, c.Admission.Commit)
	result, err := PublishIntegration(context.Background(), c)
	if err == nil || result.Outcome != "head_changed" {
		t.Fatalf("%+v %v", result, err)
	}
}
