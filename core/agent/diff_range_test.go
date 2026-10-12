package agent

import (
	"strings"
	"testing"
)

func TestDiffToolRangeAuthorized(t *testing.T) {
	t.Parallel()
	s := diffSpec(t)
	s.DiffRanges = []DiffRange{{From: s.BaseCommit, To: s.DiffBases[0]}, {From: s.DiffBases[0], To: s.CandidateCommit}}
	out, denied := invokeTool(t, s, "diff", map[string]any{"from": s.BaseCommit, "to": s.DiffBases[0]})
	want := toolGit(t, s.Worktree, "diff", s.BaseCommit+".."+s.DiffBases[0], "--") + "\n"
	if denied || out != want || strings.Contains(out, "+candidate") {
		t.Fatalf("exact pair: %q %v", out, denied)
	}
	for _, pair := range []DiffRange{{s.BaseCommit, s.CandidateCommit}, {s.DiffBases[0], s.BaseCommit}, {s.BaseCommit, "HEAD"}, {"HEAD", s.DiffBases[0]}, {s.BaseCommit, s.DiffBases[0][:12]}} {
		out, denied := invokeTool(t, s, "diff", map[string]any{"from": pair.From, "to": pair.To})
		if denied || !strings.Contains(out, "authorized pair") {
			t.Fatalf("unlisted pair %v: %q %v", pair, out, denied)
		}
	}
	out, denied = invokeTool(t, s, "diff", map[string]any{"from": s.BaseCommit})
	want = toolGit(t, s.Worktree, "diff", s.BaseCommit+".."+s.CandidateCommit, "--") + "\n"
	if denied || out != want {
		t.Fatalf("without to: %q %v", out, denied)
	}
}
