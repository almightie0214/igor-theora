package bridge

import "testing"

func TestLocalAPILogBatchFence(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "logs-claim")
	manifest := admitDetailFixture(t, rt, run)
	query := localLogsQuery{Project: "project", Goal: "goal", Task: run.Task, Sources: []localLogSource{{Run: run.RunID, Agent: manifest.ID}}}
	batch := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	if len(batch.Pages) != 1 || batch.Pages[0].Manifest.NodeRun != run.RunID {
		t.Fatal(batch)
	}
	query.Task = "foreign"
	if w := localRequest(t, api, token, "/api/run/logs/query", query); w.Code == 200 {
		t.Fatal("foreign task exposed")
	}
	query.Task = run.Task
	query.Sources = append(query.Sources, localLogSource{Run: run.RunID, Agent: "foreign"})
	if w := localRequest(t, api, token, "/api/run/logs/query", query); w.Code == 200 {
		t.Fatal("partially unbound batch accepted")
	}
	query.Project = "foreign"
	if w := localRequest(t, api, token, "/api/run/logs/query", query); w.Code != 403 {
		t.Fatal("foreign project accepted", w.Code)
	}
	if w := localRequest(t, api, "wrong", "/api/run/logs/query", query); w.Code != 401 {
		t.Fatal("unauthenticated batch accepted", w.Code)
	}
}
