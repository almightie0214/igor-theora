package bridge

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIOwnerIdentities(t *testing.T) {
	_, _, rt := localAPIFixture(t, true)
	for _, project := range []flow.ProjectKey{"프로젝트", "my_project"} {
		t.Run(string(project), func(t *testing.T) {
			cfg := LocalAPIConfig{Project: project, Principal: "operator@example.com", AuthorityRevision: "policy/v1.2", Mutations: true}
			api, token, err := rt.newLocalAPI(cfg, "http://127.0.0.1:1456")
			if err != nil {
				t.Fatal(err)
			}
			defer api.Close()
			pause := localResult[flow.ExecutionControlReceipt](t, api, token, "/api/flow/control", flow.SetExecutionPausedCommand{Project: project, CommandID: "pause", Paused: true, Reason: "operator drain"})
			if pause.Project != project || pause.Principal != cfg.Principal || pause.AuthorityRevision != cfg.AuthorityRevision {
				t.Fatal(pause)
			}
			localResult[flow.ExecutionControlQuery](t, api, token, "/api/flow/control/query", localQuery{Project: project})
			p := studio.ProcessProfiles()[0]
			approval, err := rt.agents.store.ApproveProcess(context.Background(), studio.ProcessCaller{Project: string(project), Principal: cfg.Principal, PolicyRevision: cfg.AuthorityRevision, Operator: true}, studio.ApprovalCommand{
				Project: string(project), Command: "approval", Approver: cfg.Principal, PolicyRevision: cfg.AuthorityRevision,
				Profile: p.ID, ProfileRevision: p.Revision, Platform: p.Platform, ScopeDigest: [32]byte{1}, RiskRevision: p.RiskRevision, RiskDigest: p.RiskDigest,
				ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			query := localResult[studio.ProcessApprovalStatus](t, api, token, "/api/studio/profile/query", localQuery{Project: project, Command: "approval"})
			if query.Approval.ID != approval.ID {
				t.Fatal("Studio identity changed")
			}
		})
	}
}

func TestLocalAPIRejectsInvalidOwnerIdentities(t *testing.T) {
	_, _, rt := localAPIFixture(t, true)
	for _, value := range []string{"", " project", "project ", "a\x00b", "a\rb", "a\nb", "\xff", strings.Repeat("a", 257)} {
		for _, field := range []string{"Project", "Principal", "AuthorityRevision"} {
			c := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy"}
			switch field {
			case "Project":
				c.Project = flow.ProjectKey(value)
			case "Principal":
				c.Principal = value
			case "AuthorityRevision":
				c.AuthorityRevision = value
			}
			api, _, err := rt.newLocalAPI(c, "http://127.0.0.1:1456")
			if err == nil {
				api.Close()
				t.Fatalf("accepted %s %q", field, value)
			}
		}
	}
}

func TestLocalAPIApprovalQueryRejectsInvalidCommand(t *testing.T) {
	api, token, _ := localAPIFixture(t, false)
	for _, command := range []string{"", " approval", "approval\n", strings.Repeat("a", 257)} {
		payload := map[string]string{"Project": "project"}
		if command != "" {
			payload["Command"] = command
		}
		w := localRequest(t, api, token, "/api/studio/profile/query", payload)
		var result struct {
			Error     string
			Retryable bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if w.Code != 409 || result.Retryable || result.Error != "studio_conflict" {
			t.Fatalf("command %q: status %d result %+v", command, w.Code, result)
		}
	}
}
