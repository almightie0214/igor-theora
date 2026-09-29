package bridge

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestInvestigationAnalysisRoleRejectedBeforeExecution(t *testing.T) {
	node, _ := json.Marshal(flow.WorkUnit{ID: "analysis", Investigation: &flow.InvestigationMaterial{}})
	m := studio.RunManifest{Admission: studio.AdmissionSnapshot{Origin: studio.ExecutionOrigin{Kind: studio.OriginWorkExecution, WorkExecution: &studio.WorkExecutionRequest{Material: &studio.TaskMaterial{WorkUnit: node}}}}}
	for _, role := range []string{"implementer", "maestro-conductor"} {
		m.Admission.Crew = []byte(`{"Role":{"ID":"` + role + `","Output":"repair_proposal"}}`)
		err := validateAnalysisRole(m)
		if (err == nil) != (role == string(crew.RoleConductor)) {
			t.Fatal("investigation Role guard", role, err)
		}
	}
}
