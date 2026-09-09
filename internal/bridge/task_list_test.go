package bridge

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestLocalAPITaskListPublishReplay(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	query := map[string]string{"Project": "project"}
	empty := localResult[flow.TaskListProjection](t, api, token, "/api/flow/tasks/query", query)
	if len(empty.Goals) != 0 {
		t.Fatal("expected empty owner list")
	}
	before, err := rt.root.flow.QueryExecutionScope(context.Background(), "project")
	if err != nil {
		t.Fatal(err)
	}
	command := flow.PublishCommand{Project: "project", CommandID: "list-input", Bundle: harnessBundle()}
	first := localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", command)
	replay := localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", command)
	if !reflect.DeepEqual(first, replay) {
		t.Fatal("replay changed receipt")
	}
	list := localResult[flow.TaskListProjection](t, api, token, "/api/flow/tasks/query", query)
	if len(list.Goals) != 1 || len(list.Goals[0].Bundle.Tasks) != len(command.Bundle.Tasks) {
		t.Fatalf("duplicate or missing tasks: %+v", list)
	}
	bundle, err := rt.root.flow.QueryBundle(context.Background(), "project", first.GoalID, 0)
	if err != nil || !reflect.DeepEqual(bundle, list.Goals[0].Bundle) {
		t.Fatalf("not owner definition: %v", err)
	}
	if list.Goals[0].State != flow.GoalActive || len(list.Goals[0].Tasks) != len(bundle.Tasks) {
		t.Fatal("missing lifecycle projection")
	}
	again := localResult[flow.TaskListProjection](t, api, token, "/api/flow/tasks/query", query)
	if !reflect.DeepEqual(list, again) {
		t.Fatal("query mutated projection")
	}
	after, err := rt.root.flow.QueryExecutionScope(context.Background(), "project")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("publish/list changed active scope")
	}
	command.Bundle.Tasks[0].Objective = "changed duplicate"
	if w := localRequest(t, api, token, "/api/flow/publish", command); w.Code != 409 {
		t.Fatal("changed command accepted")
	}
}

func TestLocalAPITaskListProjectFence(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "list-input", Bundle: harnessBundle()})
	other, err := rt.root.flow.QueryTaskList(context.Background(), "other-project")
	if err != nil || len(other.Goals) != 0 {
		t.Fatal("cross-project data leak")
	}
	if w := localRequest(t, api, token, "/api/flow/tasks/query", map[string]string{"Project": "other-project"}); w.Code != 403 {
		t.Fatal("project fence bypassed")
	}
}
