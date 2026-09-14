package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
)

func TestCaptureNodeRunRequestValidatesAndDetachesRawMaterial(t *testing.T) {
	payload := []byte{0xff, 0x00, 'r'}
	binding := json.RawMessage(`{"ID":"artifact","Project":"project","ProducerRun":"producer","Type":"text"}`)
	request := NodeRunRequest{
		Project:        "project",
		Goal:           "goal",
		Task:           "task",
		Node:           "node",
		ExecutorKey:    "executor",
		TaskGraph:      json.RawMessage(`{"ID":"goal","Revision":1}`),
		ExecutionGraph: json.RawMessage(`{"ID":"task","Revision":2}`),
		Inputs:         json.RawMessage(`{"source":{"ID":"artifact","Project":"project","ProducerRun":"producer","Type":"text"}}`),
		Material: &TaskMaterial{
			GoalObjective: "goal objective",
			TaskObjective: "task objective",
			Node:          json.RawMessage(`{"ID":"node"}`),
			Inputs: map[string]InputMaterial{
				"source": {Binding: binding, Digest: sha256.Sum256(payload), Payload: payload, Sources: []string{"source"}},
			},
		},
	}
	captured, err := CaptureNodeRunRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	request.TaskGraph[0] = '['
	payload[0] = 'x'
	if captured.TaskGraph[0] == '[' || captured.Material.Inputs["source"].Payload[0] == 'x' {
		t.Fatal("captured request aliases caller bytes")
	}

	bad := captured
	bad.ExecutionGraph = json.RawMessage(`{"broken"`)
	if _, err = CaptureNodeRunRequest(bad); !errors.Is(err, ErrConflict) {
		t.Fatalf("malformed raw material error = %v", err)
	}
	bad = captured
	bad.Material = cloneTaskMaterial(captured.Material)
	bad.Material.Node = json.RawMessage(`{"ID":"other"}`)
	if _, err = CaptureNodeRunRequest(bad); !errors.Is(err, ErrConflict) {
		t.Fatalf("mismatched material error = %v", err)
	}
	if !bytes.Equal(captured.Material.Inputs["source"].Payload, []byte{0xff, 0x00, 'r'}) {
		t.Fatal("captured payload changed after rejected input")
	}
}
