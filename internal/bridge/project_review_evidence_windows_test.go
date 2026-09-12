//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Intercept the existing fixture provider at Review submission, after Studio has
// admitted the independent Reviewer and read its candidate/gate packet.
func beforeProjectReviewSubmission(t *testing.T, f *sessionFixture, before func(context.Context) error) *atomic.Int32 {
	t.Helper()
	reviews := &atomic.Int32{}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		raw, err := io.ReadAll(request.Body)
		var body struct{ Tools []struct{ Name string } }
		if err != nil || json.Unmarshal(raw, &body) != nil {
			t.Error("invalid fixture model request", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		request.Body = io.NopCloser(bytes.NewReader(raw))
		write := false
		for _, tool := range body.Tools {
			write = write || tool.Name == "workspace_write"
		}
		if !write {
			reviews.Add(1)
			if err := before(request.Context()); err != nil {
				t.Error("review interception failed", err)
				http.Error(w, "interception failed", http.StatusInternalServerError)
				return
			}
		}
		f.model(w, request)
	}))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root, f.server.runtime.agents.store)
	return reviews
}

func TestProjectReviewEvidenceReadFailureDoesNotAcceptReview(t *testing.T) {
	f := productPipelineFixture(t)
	hidden := make(chan string, 1)
	beforeProjectReviewSubmission(t, f, func(ctx context.Context) error {
		var raw []byte
		if err := f.server.runtime.database.QueryRowContext(ctx, "SELECT payload FROM flow_artifacts WHERE output_port='gate'").Scan(&raw); err != nil {
			return err
		}
		var gate flow.ReviewGateEvidence
		if err := json.Unmarshal(raw, &gate); err != nil {
			return err
		}
		if err := os.Rename(gate.Binding.Gate.Path, gate.Binding.Gate.Path+".unavailable"); err != nil {
			return err
		}
		hidden <- gate.Binding.Gate.Path
		return nil
	})
	bundle := registerReviewPublicationTask(t, f)
	f.approve(t, f.waitGate(t))
	select {
	case path := <-hidden:
		defer func() {
			if err := os.Rename(path+".unavailable", path); err != nil {
				t.Error("restore fixture evidence", err)
			}
		}()
	case <-time.After(time.Minute):
		t.Fatal("Review did not reach evidence read failure")
	}
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			assertReviewEvidenceFailure(t, f, bundle)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("external evidence failure was not reported")
}

func assertReviewEvidenceFailure(t *testing.T, f *sessionFixture, b flow.GoalBundle) {
	t.Helper()
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: b.ID}, &state)
	for _, node := range b.Tasks[0].Graph.Development.Nodes {
		if node.Stage == flow.DevelopmentReview && state.Nodes[node.ID].RunState == "succeeded" {
			t.Fatal("external read failure occurred after accepted Review")
		}
		if node.Stage == flow.DevelopmentPublish && state.Snapshot.Nodes[node.ID].HasHistory {
			t.Fatal("Publish ran without authenticated evidence")
		}
	}
	var count int
	if err := f.server.runtime.database.QueryRow("SELECT count(*) FROM flow_receipts WHERE command_id LIKE 'development-ready-%'").Scan(&count); err != nil || count != 0 {
		t.Fatal("unauthenticated readiness", count, err)
	}
}
