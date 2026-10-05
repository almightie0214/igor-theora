package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestAuthorRepairPolicyBindsCurrentIntentAndAuthority(t *testing.T) {
	draft := authoringDraft()
	command, problems := authorGoal(draft, "target", "host-authority")
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	for _, task := range command.Bundle.Tasks {
		p := task.Workflow.Development.ConflictRepair
		digest := flow.TaskIntentDigest(command.Bundle, task)
		if p == nil || p.ScopeReference != hex.EncodeToString(digest[:]) || p.AuthorityReference != "host-authority" || p.BudgetReference != "conflict-repairs:"+hex.EncodeToString(digest[:]) {
			t.Fatal("unbound repair policy", p)
		}
		if !reflect.DeepEqual(p.Allowed, []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictReprepare, flow.ConflictAbandon}) {
			t.Fatal("unexpected default repair authority", p.Allowed)
		}
		copy := *p
		copy.PolicyReference = ""
		raw, _ := json.Marshal(copy)
		expected := sha256.Sum256(raw)
		if p.PolicyReference != hex.EncodeToString(expected[:]) {
			t.Fatal("policy digest not canonical")
		}
	}
	changed, problems := authorGoal(draft, "target", "new-authority")
	if len(problems) != 0 || changed.Bundle.Tasks[0].Workflow.Development.ConflictRepair.PolicyReference == command.Bundle.Tasks[0].Workflow.Development.ConflictRepair.PolicyReference {
		t.Fatal("authority change kept policy identity")
	}
	draft.Tasks[0].Content = "changed intent"
	changed, _ = authorGoal(draft, "target", "host-authority")
	if changed.Bundle.Tasks[0].Workflow.Development.ConflictRepair.ScopeReference == command.Bundle.Tasks[0].Workflow.Development.ConflictRepair.ScopeReference {
		t.Fatal("intent change retained authority scope")
	}
}

func TestAuthorRepairPolicyRejectsMissingHostAuthority(t *testing.T) {
	if _, problems := authorGoal(authoringDraft(), "target", ""); len(problems) == 0 {
		t.Fatal("execution target minted policy without host authority")
	}
}
