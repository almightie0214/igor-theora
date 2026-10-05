package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewerAdmitsUnrelatedMissingWorktree(t *testing.T) {
	for _, locked := range []bool{false, true} {
		t.Run(map[bool]string{false: "unlocked", true: "locked"}[locked], func(t *testing.T) {
			s, c := reviewerFixture(t)
			historical := filepath.Join(candidateTempDir(t), "historical")
			worktreeGit(t, c.Repository, "worktree", "add", "--detach", historical, "HEAD")
			if locked {
				worktreeGit(t, c.Repository, "worktree", "lock", "--reason", "preserved historical owner", historical)
			}
			if err := os.RemoveAll(historical); err != nil {
				t.Fatal(err)
			}
			before := worktreeGit(t, c.Repository, "worktree", "list", "--porcelain")
			m, err := s.AdmitReviewer(t.Context(), c)
			if err != nil {
				t.Fatal(err)
			}
			assertReviewerPacket(t, c, m.Admission.Review)
			if after := worktreeGit(t, c.Repository, "worktree", "list", "--porcelain"); before != after {
				t.Fatal("admission changed historical registration")
			}
		})
	}
}

func TestReviewerRejectsCurrentCandidateMissing(t *testing.T) {
	s, c := reviewerFixture(t)
	gate, err := ReadStructuralGate(c.Gate)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gate.Command.Workspace.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdmitReviewer(t.Context(), c); err == nil {
		t.Fatal("missing current candidate accepted")
	}
}

func TestReviewerRejectsLiveSiblingScratch(t *testing.T) {
	s, c := reviewerFixture(t)
	sibling := filepath.Join(candidateTempDir(t), "live-sibling")
	worktreeGit(t, c.Repository, "worktree", "add", "--detach", sibling, "HEAD")
	worktreeGit(t, c.Repository, "worktree", "lock", "--reason", "live writer", sibling)
	c.Scratch = filepath.Join(sibling, "scratch")
	if err := os.Mkdir(c.Scratch, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdmitReviewer(t.Context(), c); err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Fatal("live sibling overlap accepted", err)
	}
}
