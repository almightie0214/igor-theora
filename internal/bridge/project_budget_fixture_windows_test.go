//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func projectBudgetModel(t *testing.T, worker http.HandlerFunc, assess []func(budgetplan.Request) budgetplan.Assessment) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var wire struct {
			Tools []any
			Input []struct{ Content []struct{ Text string } }
		}
		if err = json.Unmarshal(raw, &wire); err != nil {
			t.Error(err)
			return
		}
		for _, item := range wire.Input {
			for _, content := range item.Content {
				var request budgetplan.Request
				if json.Unmarshal([]byte(content.Text), &request) != nil || request.ID == "" || request.Observation.Account == "" {
					continue
				}
				if len(wire.Tools) != 0 {
					t.Error("supervisor received worker Tools")
				}
				a := projectAssessment(request, 1000)
				if len(assess) != 0 {
					a = assess[0](request)
				}
				body, _ := json.Marshal(a)
				fmt.Fprint(w, developmentStream(string(body), "", ""))
				return
			}
		}
		worker(w, r)
	}
}

func projectAssessment(r budgetplan.Request, tokens uint64) budgetplan.Assessment {
	return budgetplan.Assessment{Request: r.ID, State: "advancing", Evidence: []string{"admitted task and settled source evidence"}, Plan: "finish the remaining stage and validate its result",
		Remaining:   []budgetplan.WorkEstimate{{Work: "remaining-stage", Basis: "local deterministic provider fixture", Calls: 1, InputPerCall: tokens, OutputPerCall: tokens}},
		MarginBasis: "deterministic fixture requires no additional margin", Assumptions: "fixture usage is reported per invocation", Confidence: "high"}
}
