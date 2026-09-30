package studio

import (
	"context"
	"errors"
	"strings"
)

// IntegrationRefIntent is normalized from Flow's durable intent by trusted
// composition. It carries the original Run, not a replacement Run's authority.
// It deliberately has no mutation flag and needs no surviving publish response.
type IntegrationRefIntent struct {
	Identity, Reservation                                             string
	Origin                                                            WorktreeOrigin
	IntegrationGitTargetKey, IntegrationBranchRef, Head, Commit, Tree string
}

type ReconcileIntegrationCommand struct {
	IntegrationGitTarget IntegrationGitTarget
	Intent               IntegrationRefIntent
}

// ReconcileIntegration classifies the exact pinned ref without mutation. An old
// head or conflict is observation, never NotStarted or fresh write authority.
func ReconcileIntegration(ctx context.Context, c ReconcileIntegrationCommand) (IntegrationPublishEvidence, error) {
	i := c.Intent
	out := IntegrationPublishEvidence{Intent: i.Identity, Reservation: i.Reservation, Origin: i.Origin, IntegrationGitTarget: c.IntegrationGitTarget, ExpectedHead: i.Head, Commit: i.Commit, Tree: i.Tree, Outcome: "parked", EffectState: "unknown"}
	if err := validateIntegrationRefIntent(c); err != nil {
		out.Diagnostic = err.Error()
		return out, err
	}
	head, err := observeIntegrationRef(ctx, c.IntegrationGitTarget)
	out.ObservedHead = head
	if err == nil && head == i.Commit {
		err = confirmIntegrationTree(ctx, c)
	}
	if err != nil {
		out.Diagnostic = err.Error()
		return out, err
	}
	switch head {
	case i.Commit:
		out.Outcome, out.EffectState, out.RefConfirmed = "ref_confirmed", "confirmed", true
	case i.Head:
		out.Outcome = "expected_head"
	default:
		out.Outcome = "ref_conflict"
	}
	return out, nil
}

func validateIntegrationRefIntent(c ReconcileIntegrationCommand) error {
	i, o := c.Intent, c.Intent.Origin
	if i.Identity == "" || i.Reservation == "" || i.IntegrationGitTargetKey == "" || i.IntegrationGitTargetKey != c.IntegrationGitTarget.RepositoryRefKey || i.IntegrationBranchRef != c.IntegrationGitTarget.BranchRef {
		return errors.New("durable integration intent and pinned target binding required")
	}
	for _, value := range []string{o.Project, o.Goal, o.Task, o.WorkUnit, o.RunID, o.ClaimToken} {
		if value == "" {
			return errors.New("original Publish Run identity required")
		}
	}
	if o.Epoch <= 0 {
		return errors.New("original Publish Run epoch required")
	}
	if !exactGitOID(i.Head) || !exactGitOID(i.Commit) || !exactGitOID(i.Tree) {
		return errors.New("exact integration H/M/tree required")
	}
	if c.IntegrationGitTarget.Kind != "local" {
		return errors.New("remote or unsupported target cannot be confirmed; quarantine pending trusted transport observation")
	}
	return nil
}

func observeIntegrationRef(ctx context.Context, target IntegrationGitTarget) (string, error) {
	// Read-only recovery must work with an abandoned checkout fence. Publication
	// still requires that fence's absence and its exclusive acquisition.
	if err := validateIntegrationBareRepository(ctx, target); err != nil {
		return "", err
	}
	if !strings.HasPrefix(target.BranchRef, "refs/heads/") {
		return "", errors.New("full integration branch required")
	}
	if _, err := worktreeCommand(ctx, target.GitRepository, "check-ref-format", target.BranchRef); err != nil {
		return "", err
	}
	// OID and symbolic status come from one ref enumeration, not separate reads
	// that could confirm an alias introduced between symbolic-ref and rev-parse.
	// Tabs are forbidden in refs; Unicode whitespace is not. Keep the OID last
	// so the runner's outer whitespace trimming preserves even trailing ref NBSP.
	raw, err := worktreeCommand(ctx, target.GitRepository, "for-each-ref", "--format=%(refname)%09%(symref)%09%(objectname)", target.BranchRef)
	if err != nil {
		return "", err
	}
	fields := strings.Split(raw, "\t")
	if len(fields) != 3 || fields[0] != target.BranchRef || fields[1] != "" || !exactGitOID(fields[2]) {
		return "", errors.New("integration target missing, symbolic or ambiguous")
	}
	return fields[2], nil
}

func confirmIntegrationTree(ctx context.Context, c ReconcileIntegrationCommand) error {
	i := c.Intent
	kind, err := worktreeCommand(ctx, c.IntegrationGitTarget.GitRepository, "cat-file", "-t", i.Commit)
	if err != nil || kind != "commit" {
		return errors.New("integration M is not an available commit")
	}
	tree, err := worktreeCommand(ctx, c.IntegrationGitTarget.GitRepository, "rev-parse", "--verify", i.Commit+"^{tree}")
	if err != nil || tree != i.Tree {
		return errors.New("integration exact tree unavailable or mismatched")
	}
	return nil
}
