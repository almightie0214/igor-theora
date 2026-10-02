package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReviewerGateEvidenceFailures(t *testing.T) {
	s, c := reviewerFixture(t)
	gate, err := ReadStructuralGate(c.Gate)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(*StructuralGateArtifact)
	}{
		{"stale tree", func(g *StructuralGateArtifact) { g.Tree = strings.Repeat("1", 40) }},
		{"operational", func(g *StructuralGateArtifact) { g.Outcome = StructuralGateOperationalFailure }},
		{"incomplete output", func(g *StructuralGateArtifact) { g.Check.Truncated = true }},
		{"changed report", func(g *StructuralGateArtifact) { g.Check.Stdout = []byte(`{}`) }},
		{"build failure", func(g *StructuralGateArtifact) { g.Build.ExitCode = 1 }},
		{"ambiguous report", func(g *StructuralGateArtifact) {
			g.Check.Stdout = []byte(strings.Replace(string(g.Check.Stdout), `"complete":true`, `"complete":false,"complete":true`, 1))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := gate
			tc.change(&changed)
			bad := c
			bad.Gate, err = retainStructuralGate(candidateTempDir(t), changed)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.AdmitReviewer(context.Background(), bad); err == nil {
				t.Fatal("invalid gate accepted")
			}
		})
	}
	changed := gate
	changed.Check.ExitCode = 1
	changed.Check.Stdout = []byte(`{"policy_digest":"1111111111111111111111111111111111111111111111111111111111111111","root":".","summary":{"complete":true,"blocking_findings":1,"soft_warnings":0},"findings":[{"severity":"hard"}],"errors":[]}`)
	if err = classifyStructuralGate(&changed); err != nil {
		t.Fatal(err)
	}
	c.Gate, err = retainStructuralGate(candidateTempDir(t), changed)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.AdmitReviewer(context.Background(), c)
	if err != nil || m.Admission.Review.Report.Outcome != StructuralGateViolation {
		t.Fatal("hard finding not preserved for review", err)
	}
}

func TestReviewerReplayRejectsDifferentGateReference(t *testing.T) {
	s, c := reviewerFixture(t)
	ctx := context.Background()
	m, err := s.AdmitReviewer(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	gate, err := ReadStructuralGate(c.Gate)
	if err != nil {
		t.Fatal(err)
	}
	other, err := retainStructuralGate(candidateTempDir(t), gate)
	if err != nil || other.Digest != c.Gate.Digest || other.Path == c.Gate.Path {
		t.Fatal("fixture must change only reference path", other, err)
	}
	s.Shutdown()
	s, err = OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	c.Gate = other
	if _, err = s.AdmitReviewer(ctx, c); err == nil {
		t.Fatal("sealed Review rebound to another gate reference")
	}
	unchanged, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(m, unchanged) {
		t.Fatal("rejected replay changed manifest", err)
	}
}

func TestReviewerCrewRejectsWriteGrant(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "crew.db"))
	c := manifestFixture(t, s)
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.read", "workspace.write", "process.run"}
	data, _ := json.Marshal(material)
	captured, err := CaptureCrewMaterial(data, sha256.Sum256(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = reviewerCrew(captured); err == nil {
		t.Fatal("overbroad reviewer grant accepted")
	}
}

func TestReviewerSourcesAreLiteralAndBounded(t *testing.T) {
	c, lease, _ := candidateFixture(t, "fast-forward")
	ref, err := PrepareCandidate(context.Background(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadCandidate(context.Background(), c.Workspace.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"*", ":(glob)*", "../secret", ".git/config", "missing"} {
		if _, err = reviewerSource(context.Background(), c.Workspace.GitRepository, a.Tree, name); err == nil {
			t.Fatal("nonliteral/missing source accepted", name)
		}
	}
	data, err := reviewerToolSource(context.Background(), c.Workspace.GitRepository, &ReviewerPacket{Tree: a.Tree}, ToolCall{Path: "source.txt", Offset: 2, Limit: 3})
	if err != nil || string(data) != "ple" {
		t.Fatal("exact bounded source", string(data), err)
	}
}
