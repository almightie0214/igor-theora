package bridge

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func authoringDraft() GoalDraft {
	return GoalDraft{Project: "project", RegistrationKey: strings.Repeat("ab", 32), Title: "목표", Description: "설명", Template: "development",
		Tasks: []GoalDraftTask{{Title: "A", Content: "A 구현"}, {Title: "B", Content: "B 구현"}, {Title: "C", Content: "C 구현"}, {Title: "D", Content: "합치기", Predecessors: []int{0, 1, 2}}}}
}

func TestGoalAuthoringPublishReplayAndNoExecution(t *testing.T) {
	api, token, rt := localAPICapacityFixture(t, true, 1, &ProjectDevelopmentConfig{IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "repo/main"}})
	c := authoringDraft()
	preview := localRequest(t, api, token, "/api/authoring/preview", c)
	if preview.Code != 200 {
		t.Fatal(preview.Body.String())
	}
	var checked authoringResult
	if err := json.Unmarshal(preview.Body.Bytes(), &checked); err != nil || len(checked.Errors) != 0 {
		t.Fatalf("preview: %s", preview.Body.String())
	}
	list, err := rt.root.flow.QueryTaskList(context.Background(), c.Project)
	if err != nil || len(list.Goals) != 0 {
		t.Fatal("preview published a Goal")
	}
	w := localRequest(t, api, token, "/api/authoring/publish", c)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var result authoringResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Receipt == nil {
		t.Fatalf("receipt: %s", w.Body.String())
	}
	replay := localRequest(t, api, token, "/api/authoring/publish", c)
	if replay.Code != 200 || replay.Body.String() != w.Body.String() {
		t.Fatal("exact replay changed receipt")
	}
	b, err := rt.root.flow.QueryBundle(context.Background(), c.Project, result.Receipt.GoalID, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertAuthoringBundle(t, rt.root.flow, b)
	c.Tasks[0].Content = "changed retry"
	if changed := localRequest(t, api, token, "/api/authoring/publish", c); changed.Code != 409 {
		t.Fatalf("changed replay: %d", changed.Code)
	}
	list, err = rt.root.flow.QueryTaskList(context.Background(), c.Project)
	if err != nil || len(list.Goals) != 1 {
		t.Fatal("duplicate Goal")
	}
}

func assertAuthoringBundle(t *testing.T, owner flow.Root, b flow.GoalBundle) {
	t.Helper()
	if len(b.Tasks) != 4 || len(b.Edges) != 3 || b.Description != "설명" {
		t.Fatalf("bundle: %+v", b)
	}
	for _, task := range b.Tasks {
		if task.Description == "" {
			t.Fatal("Task content lost")
		}
		raw, err := json.Marshal(task.Graph)
		if err != nil || strings.Contains(string(raw), "MaxRounds") {
			t.Fatalf("obsolete round ceiling in current graph: %s %v", raw, err)
		}
	}
	scope, err := owner.QueryExecutionScope(context.Background(), b.Project)
	if err != nil || scope.Revision != 0 {
		t.Fatalf("registration approved scope: %+v %v", scope, err)
	}
}

func TestGoalAuthoringFieldErrors(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		change      func(*GoalDraft)
	}{
		{"title", "Title", func(c *GoalDraft) { c.Title = " " }},
		{"content", "Tasks.1.Content", func(c *GoalDraft) { c.Tasks[1].Content = "" }},
		{"content template", "Tasks.0.Content", func(c *GoalDraft) { c.Tasks[0].Content = developmentTaskContentTemplate }},
		{"unknown", "Tasks.3.Predecessors", func(c *GoalDraft) { c.Tasks[3].Predecessors = []int{8} }},
		{"self", "Tasks.0.Predecessors", func(c *GoalDraft) { c.Tasks[0].Predecessors = []int{0} }},
		{"cycle", "Tasks.0.Predecessors", func(c *GoalDraft) { c.Tasks[0].Predecessors = []int{3} }},
		{"template", "Template", func(c *GoalDraft) { c.Template = "arbitrary-executor" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := authoringDraft()
			tc.change(&c)
			_, errors := authorGoal(c, "", "")
			for _, e := range errors {
				if e.Field == tc.field {
					return
				}
			}
			t.Fatalf("missing %s: %+v", tc.field, errors)
		})
	}
}

func TestGoalAuthoringAuthorityAndCatalog(t *testing.T) {
	api, token, _ := localAPIFixture(t, false)
	c := authoringDraft()
	if w := localRequest(t, api, token, "/api/authoring/publish", c); w.Code != 403 {
		t.Fatal(w.Code)
	}
	c.Project = "foreign"
	if w := localRequest(t, api, token, "/api/authoring/preview", c); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := localRequest(t, api, token, "/api/authoring/templates", localQuery{Project: "project"})
	var catalog struct {
		RegistrationKey string
		Templates       []struct{ ID, TaskContentTemplate string }
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &catalog) != nil || len(catalog.RegistrationKey) != 64 || len(catalog.Templates) != 1 || !strings.Contains(catalog.Templates[0].TaskContentTemplate, "## 완료 조건") {
		t.Fatal(w.Body.String())
	}
	if _, errors := authorGoal(GoalDraft{Project: "project", RegistrationKey: catalog.RegistrationKey, Template: catalog.Templates[0].ID, Title: "단일 작업", Tasks: []GoalDraftTask{{Title: "A", Content: "구현"}}}, "repo/main", "policy-v1"); len(errors) != 0 {
		t.Fatal(errors)
	}
}

func TestClaimDescriptionMaterial(t *testing.T) {
	rt, err := openRuntime(context.Background(), resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	b := harnessBundle()
	b.Description = "goal body"
	b.Tasks[0].Description = "task body"
	if _, err := rt.root.flow.Publish(context.Background(), flow.PublishCommand{Project: b.Project, CommandID: "descriptions", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
	q := harnessClaim(t, rt.root.flow, "description-producer")
	m, err := rt.root.flow.ReadClaimMaterial(context.Background(), q)
	if err != nil || m.GoalObjective != b.Objective+"\n\n"+b.Description || m.TaskObjective != b.Tasks[0].Objective+"\n\n"+b.Tasks[0].Description {
		t.Fatalf("material: %+v %v", m, err)
	}
}

func TestGoalAuthoringRequiresGitTargetBeforeRegistration(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	c := authoringDraft()
	response := localRequest(t, api, token, "/api/authoring/publish", c)
	var result authoringResult
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Receipt != nil || len(result.Errors) != 1 || result.Errors[0].Field != "Template" {
		t.Fatal(response.Body.String())
	}
	list, err := rt.root.flow.QueryTaskList(context.Background(), c.Project)
	if err != nil || len(list.Goals) != 0 {
		t.Fatal("unconfigured registration persisted", list, err)
	}
}
