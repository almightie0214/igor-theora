package bridge

import (
	"context"
	"os"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestUIExecutionDefaultsAcceptance(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("opt-in native browser acceptance")
	}
	config := resolvedTestConfig(t, t.TempDir())
	limits := flow.ExecutionLimits{}
	cfg := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "test", CrewCeiling: limits, ProjectCeiling: limits}
	s, token, err := StartLocalAPI(context.Background(), config, cfg)
	if err != nil {
		t.Fatal(err)
	}
	records := acceptanceBrowser(t, s, token, map[string]any{"phase": "execution-defaults"})
	api, bearer := acceptanceAPI(t, s)
	saved := assertAcceptanceReplay[flow.UpdateExecutionPolicyCommand, flow.ExecutionPolicyReceipt](t, api, bearer, "/api/flow/policy", records["policy"])
	if saved.Revision != 1 {
		t.Fatal("browser defaults differ from owner policy", saved)
	}
	api.Close()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, token, err = StartLocalAPI(context.Background(), config, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	records = acceptanceBrowser(t, s, token, map[string]any{"phase": "execution-defaults-reconnect"})
	if got := decodeAcceptance[flow.ExecutionPolicyReceipt](t, records["policy"]); !reflect.DeepEqual(saved, got) {
		t.Fatal("reconnect changed saved limits or approval", got)
	}
}
