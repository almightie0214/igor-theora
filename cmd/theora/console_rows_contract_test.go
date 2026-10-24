package main

import (
	"encoding/json"
	"testing"
)

func caseExecutionResponseWithoutSnapshot(t *testing.T) {
	testHome(t)
	_, _, b, _, id, _, h := consoleExecutionFixture(t)
	readyConsoleExecution(t, b)
	out := projectRequest(h, "POST", "/execution", "application/json", executionBody(id, "task", "start", "g/a", 0))
	var value consoleRow
	if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if out.Code != 200 || value["snapshot"] != nil || value["generation"] == nil || value["control"] == nil {
		t.Fatal(out.Code, value)
	}
}
