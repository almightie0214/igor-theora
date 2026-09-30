//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestFreshPerspectiveProviderKeepsTaskInputsBounded(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	grantInvestigationRead(t, f)
	worker := &perspectiveWireFixture{t: t, f: f, calls: map[string]int{}}
	var freshInputs atomic.Int32
	model := httptest.NewServer(projectBudgetModel(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if assertBoundedFreshTaskInputs(t, raw) {
			freshInputs.Add(1)
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		worker.serveHTTP(w, r)
	}, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	waitPerspectiveCompletion(t, f)
	if freshInputs.Load() == 0 {
		t.Fatal("fresh provider request never carried protected specification inputs")
	}
	assertNativePerspectiveSelection(t, f, worker)
}

func assertBoundedFreshTaskInputs(t *testing.T, raw []byte) bool {
	t.Helper()
	var request struct {
		Input []struct{ Content []struct{ Text string } }
	}
	if json.Unmarshal(raw, &request) != nil {
		t.Error("invalid provider envelope")
		return false
	}
	found := false
	for _, item := range request.Input {
		for _, content := range item.Content {
			var base struct {
				Handoff *studio.WorkSessionHandoff
				Inputs  map[string]struct{ Text, ExactOpen string }
			}
			if json.Unmarshal([]byte(content.Text), &base) != nil || base.Handoff == nil || !base.Handoff.WriterEnded {
				continue
			}
			var facts map[string]json.RawMessage
			if json.Unmarshal(base.Handoff.Facts, &facts) != nil || facts["Task"] != nil {
				t.Error("fresh handoff duplicated TaskMaterial into the provider envelope")
			}
			input, ok := base.Inputs["specification"]
			if ok && (len(input.Text) > 2048 || !strings.Contains(input.ExactOpen, "source.read Source=input:specification")) {
				t.Error("fresh perspective lost the bounded specification and exact-open handle")
			}
			found = found || ok
		}
	}
	return found
}
