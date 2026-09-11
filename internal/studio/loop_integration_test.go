package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"path/filepath"

	"testing"
)

func loopFixture(t *testing.T) (*Store, LoopCommand, ReservationPort) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "loop.sqlite"))
	c, port := selectionFixture(t, s, true)
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err = json.Unmarshal(m.Admission.Crew, &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.write", "workspace.read"}
	raw, _ := json.Marshal(material)
	crew, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	a.Origin.NodeRun.RunID = "loop-node"
	a.Execution.Workspace = t.TempDir()
	admitted, err := s.Admit(context.Background(), AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal(err)
	}
	// Stateless fixture port is safe for parallel Run reservations.
	port.Reserve = func(_ context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		return ReservationResult{ReservationID: "reservation-" + b.CommandID, Binding: b}, nil
	}
	return s, LoopCommand{Lane: c.Lane, Run: admitted.ID, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 4}}, port
}
