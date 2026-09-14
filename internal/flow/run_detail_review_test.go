package flow

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRunDetailReviewRoundAndFindings(t *testing.T) {
	b := developmentSettlementBundle()
	r, result := startDevelopmentSettlement(t, b)
	ctx := context.Background()
	if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
		t.Fatal(err)
	}
	got, err := r.QueryRunDetail(ctx, b.Project, b.ID, result.RunID)
	if err != nil || got.Stage != DevelopmentReview || got.Round != 1 || got.Run.Ordinal != 1 {
		t.Fatal(got, err)
	}
	found := false
	for _, a := range got.Artifacts {
		if v, ok := a.Evidence.(ReviewVerdict); ok {
			found = len(v.Findings) > 0 && v.Binding.Commit == reviewFixtureBinding().Commit && v.Binding.Gate.Path == ""
		}
	}
	if !found {
		t.Fatal("exact findings/candidate missing", got)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	reopened, err := r.QueryRunDetail(ctx, b.Project, b.ID, result.RunID)
	if err != nil || !reflect.DeepEqual(got, reopened) {
		t.Fatal("historical review changed", reopened, err)
	}
}

func TestRunDetailPublicationAuthorityExcluded(t *testing.T) {
	source := IntegrationConfirmationEvidence{RunID: "published-run", ClaimToken: "private-token", IntegrationGitTargetKey: "private-host-path", IntegrationBranchRef: "refs/heads/main", ObservedHead: "exact-M", Binding: reviewFixtureBinding()}
	raw, _ := json.Marshal(source)
	got, err := publicArtifactEvidence("flow.development.publication_result", raw)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(got)
	for _, secret := range []string{"private-token", "private-host-path", source.Binding.Gate.Path} {
		if secret != "" && strings.Contains(string(encoded), secret) {
			t.Fatal("authority/host path leaked")
		}
	}
	if !strings.Contains(string(encoded), "exact-M") || !strings.Contains(string(encoded), "published-run") {
		t.Fatal("exact ref lost")
	}
	unknown, err := publicArtifactEvidence("private.unknown", []byte("private-context"))
	if err != nil || unknown != nil {
		t.Fatal("unknown payload exposed")
	}
}
