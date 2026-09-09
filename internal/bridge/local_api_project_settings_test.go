package bridge

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIProjectSettingsReceiptsAfterReconnect(t *testing.T) {
	api, token, rt := localAPICapacityFixture(t, true, 2)
	c := localResult[localSettingsContext](t, api, token, "/api/settings/query", localQuery{Project: "project"})
	policy := localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: c.Project, CommandID: "settings", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "new admissions"})
	profiles := localResult[[]studio.ProcessProfile](t, api, token, "/api/studio/profiles/query", localQuery{Project: c.Project})
	p := profiles[0]
	command := studio.ApprovalCommand{Project: string(c.Project), Command: "explicit-profile", Approver: c.Principal, PolicyRevision: c.AuthorityRevision, Profile: p.ID, ProfileRevision: p.Revision, Platform: p.Platform, ScopeDigest: [32]byte{1}, RiskRevision: p.RiskRevision, RiskDigest: p.RiskDigest, ApprovedAt: time.Now().UTC().Add(-time.Second), ExpiresAt: time.Now().UTC().Add(time.Hour)}
	approval := localResult[studio.ProcessApproval](t, api, token, "/api/studio/profile/approve", command)
	api.Close()
	reconnected, renewed, err := rt.newLocalAPI(api.config, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	gotPolicy := localResult[flow.ExecutionPolicyReceipt](t, reconnected, renewed, "/api/flow/policy/query", localQuery{Project: c.Project, Revision: policy.Revision})
	status := localResult[studio.ProcessApprovalStatus](t, reconnected, renewed, "/api/studio/profile/query", localQuery{Project: c.Project, Command: command.Command})
	if !reflect.DeepEqual(policy, gotPolicy) || !reflect.DeepEqual(approval, status.Approval) || status.Expired || status.PolicyStale || status.ProfileStale {
		t.Fatal("reconnect changed owner evidence", gotPolicy, status)
	}
	replay := localResult[studio.ProcessApproval](t, reconnected, renewed, "/api/studio/profile/approve", command)
	if !reflect.DeepEqual(approval, replay) {
		t.Fatal("duplicate approval changed receipt")
	}
}

func TestLocalAPIProjectSettingsContext(t *testing.T) {
	api, token, _ := localAPICapacityFixture(t, true, 2)
	response := localRequest(t, api, token, "/api/settings/query", localQuery{Project: "project"})
	if response.Code != http.StatusOK {
		t.Fatalf("settings context: %d %s", response.Code, response.Body)
	}
	var got LocalAPIConfig
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Project != api.config.Project || got.Principal != api.config.Principal || got.AuthorityRevision != api.config.AuthorityRevision || got.Mutations != api.config.Mutations || got.CrewCeiling.Concurrency != 2 || got.ProjectCeiling.Concurrency != 2 {
		t.Fatal("context must reflect trusted session authority", got)
	}
	if strings.Contains(response.Body.String(), token) || strings.Contains(response.Body.String(), "MaestroQuery") {
		t.Fatal("context leaked private session material")
	}
	for _, project := range []string{"other", ""} {
		if got := localRequest(t, api, token, "/api/settings/query", localQuery{Project: flow.ProjectKey(project)}); got.Code != http.StatusForbidden {
			t.Fatal("cross-Project query allowed", got.Code)
		}
	}
}
