package bridge

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func prepareAuthoringCaseFixture(t *testing.T, api *LocalAPI, token string) (localAuthoringEdit, localAuthoringQuery, studio.AuthoringPreparation) {
	t.Helper()
	edit := localAuthoringEdit{Project: "project", Case: "case", Command: "save", Input: "A before B; C independent",
		Source: studio.AuthoringSource{Kind: "issue_draft", ID: "issue-10", Revision: "original"},
		Draft: studio.AuthoringDraft{Goal: studio.AuthoringGoal{Title: "Authored Goal"}, GoalRevision: 1, Tasks: []studio.AuthoringTask{
			{Key: "a", Title: "A", Content: "Implement A", SourceGoalRevision: 1},
			{Key: "b", Title: "B", Content: "Implement B", SourceGoalRevision: 1, Predecessors: []string{"a"}},
			{Key: "c", Title: "C", Content: "Implement C", SourceGoalRevision: 1},
		}}}
	saved := localRequest(t, api, token, "/api/authoring/case/save", edit)
	if saved.Code != 200 {
		t.Fatal(saved.Body.String())
	}
	var revision studio.AuthoringRevision
	if err := json.Unmarshal(saved.Body.Bytes(), &revision); err != nil {
		t.Fatal(err)
	}
	query := localAuthoringQuery{Project: edit.Project, Case: edit.Case, Revision: revision.Revision, Digest: revision.Digest}
	prepare := localRequest(t, api, token, "/api/authoring/case/prepare", query)
	if prepare.Code != 200 {
		t.Fatal(prepare.Body.String())
	}
	var prepared authoringPreparationResult
	if err := json.Unmarshal(prepare.Body.Bytes(), &prepared); err != nil || prepared.Preparation == nil {
		t.Fatalf("prepare: %s %v", prepare.Body.String(), err)
	}
	otherTab := localRequest(t, api, token, "/api/authoring/case/prepare", query)
	if otherTab.Body.String() != prepare.Body.String() {
		t.Fatal("second tab reserved another candidate")
	}
	query.Decision, query.CommandDigest = prepared.Preparation.Decision, prepared.Preparation.CommandDigest
	return edit, query, *prepared.Preparation
}

func TestAuthoringCaseExactApprovalPublishRecovery(t *testing.T) {
	api, token, rt := localAPIProjectFixture(t, &ProjectDevelopmentConfig{IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "repo/main"}})
	_, query, prepared := prepareAuthoringCaseFixture(t, api, token)
	if w := localRequest(t, api, token, "/api/authoring/case/publish", query); w.Code == 200 {
		t.Fatal("unapproved publish succeeded")
	}
	var command flow.PublishCommand
	if err := json.Unmarshal(prepared.Command, &command); err != nil {
		t.Fatal(err)
	}
	if w := localRequest(t, api, token, "/api/flow/publish", command); w.Code == 200 {
		t.Fatal("raw publish forged approved provenance")
	}
	approve := localRequest(t, api, token, "/api/authoring/case/approve", query)
	if approve.Code != 200 {
		t.Fatal(approve.Body.String())
	}
	if w := localRequest(t, api, token, "/api/authoring/case/approve", query); w.Body.String() != approve.Body.String() {
		t.Fatal("approval retry changed Decision")
	}
	published := localRequest(t, api, token, "/api/authoring/case/publish", query)
	if published.Code != 200 {
		t.Fatal(published.Body.String())
	}
	var result authoringPreparationResult
	if err := json.Unmarshal(published.Body.Bytes(), &result); err != nil || result.Receipt == nil {
		t.Fatalf("publish: %s %v", published.Body.String(), err)
	}
	assertAuthoringRegistration(t, rt.root.flow, query, *result.Receipt)
	assertAuthoringReceiptRecovery(t, api, token, query, *result.Receipt)
}

func assertAuthoringRegistration(t *testing.T, owner flow.Root, query localAuthoringQuery, receipt flow.PublishReceipt) {
	t.Helper()
	bundle, err := owner.QueryBundle(context.Background(), query.Project, receipt.GoalID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.AuthoringOrigin == nil || bundle.AuthoringOrigin.Decision != query.Decision || len(bundle.Edges) != 1 || bundle.Tasks[0].Description != "Implement A" {
		t.Fatalf("stored candidate: %+v", bundle)
	}
	scope, err := owner.QueryExecutionScope(context.Background(), query.Project)
	if err != nil || scope.Revision != 0 {
		t.Fatalf("publish approved execution: %+v %v", scope, err)
	}
	if bundle.Objective != "Authored Goal" {
		t.Fatal("registered another draft's content")
	}
}

func assertAuthoringReceiptRecovery(t *testing.T, api *LocalAPI, token string, query localAuthoringQuery, published flow.PublishReceipt) {
	t.Helper()
	// A lost response remains discoverable after current mutation authority changes.
	api.config.AuthorityRevision = "revoked"
	recovered := localRequest(t, api, token, "/api/authoring/case/receipt", query)
	if recovered.Code != 200 {
		t.Fatal(recovered.Body.String())
	}
	var receipt authoringPreparationResult
	if err := json.Unmarshal(recovered.Body.Bytes(), &receipt); err != nil || receipt.Receipt == nil || *receipt.Receipt != published {
		t.Fatal("lost response not recovered", err)
	}
}

func TestAuthoringConfirmedBundleSurvivesLaterDraftEdits(t *testing.T) {
	api, token, rt := localAPIProjectFixture(t, &ProjectDevelopmentConfig{IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "repo/main"}})
	edit, query, _ := prepareAuthoringCaseFixture(t, api, token)
	edit.ExpectedRevision, edit.Command = 1, "edit-after-prepare"
	edit.Draft.Goal.Title, edit.Draft.GoalRevision = "A different draft", 2
	if w := localRequest(t, api, token, "/api/authoring/case/save", edit); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := localRequest(t, api, token, "/api/authoring/case/approve", query); w.Code != 200 {
		t.Fatal("later draft blocked exact candidate approval", w.Body.String())
	}
	published := localRequest(t, api, token, "/api/authoring/case/publish", query)
	var result authoringPreparationResult
	if published.Code != 200 || json.Unmarshal(published.Body.Bytes(), &result) != nil || result.Receipt == nil {
		t.Fatal(published.Body.String())
	}
	assertAuthoringRegistration(t, rt.root.flow, query, *result.Receipt)
}

func authoringResultFixture(t *testing.T, api *LocalAPI, token, action string, query localAuthoringQuery) authoringPreparationResult {
	t.Helper()
	w := localRequest(t, api, token, "/api/authoring/case/"+action, query)
	var result authoringPreparationResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal(w.Body.String())
	}
	return result
}

func TestAuthoringUnknownRegistrationCannotBeBypassed(t *testing.T) {
	api, token, rt := localAPIProjectFixture(t, &ProjectDevelopmentConfig{IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "repo/main"}})
	edit, first, prepared := prepareAuthoringCaseFixture(t, api, token)
	authoringResultFixture(t, api, token, "approve", first)
	// Simulate a process exit after recording registration intent, before the
	// caller can know whether Flow received it.
	_, err := rt.agents.store.BeginAuthoringRegistration(context.Background(), studio.AuthoringApproval{Project: string(first.Project), Case: first.Case,
		Principal: api.config.Principal, Decision: first.Decision, CommandDigest: first.CommandDigest}, prepared.Request.Target, prepared.Request.Authority)
	if err != nil {
		t.Fatal(err)
	}
	edit.ExpectedRevision, edit.Command = 1, "different-candidate"
	edit.Draft.Goal.Title, edit.Draft.GoalRevision = "Different Goal", 2
	saved := localRequest(t, api, token, "/api/authoring/case/save", edit)
	var revision studio.AuthoringRevision
	if saved.Code != 200 || json.Unmarshal(saved.Body.Bytes(), &revision) != nil {
		t.Fatal(saved.Body.String())
	}
	second := localAuthoringQuery{Project: edit.Project, Case: edit.Case, Revision: revision.Revision, Digest: revision.Digest}
	other := authoringResultFixture(t, api, token, "prepare", second)
	second.Decision, second.CommandDigest = other.Preparation.Decision, other.Preparation.CommandDigest
	authoringResultFixture(t, api, token, "approve", second)
	recovery := authoringResultFixture(t, api, token, "publish", second)
	if !recovery.RecoveringPriorRegistration || recovery.Preparation.Decision != first.Decision || recovery.Receipt != nil {
		t.Fatalf("replaced unknown command: %+v", recovery)
	}
	published := authoringResultFixture(t, api, token, "publish", first)
	if published.Receipt == nil {
		t.Fatal("original command not recoverable")
	}
	assertAuthoringRegistration(t, rt.root.flow, first, *published.Receipt)
	again := authoringResultFixture(t, api, token, "publish", second)
	if !again.RecoveringPriorRegistration || again.Receipt == nil || *again.Receipt != *published.Receipt {
		t.Fatal("duplicate registration")
	}
}
