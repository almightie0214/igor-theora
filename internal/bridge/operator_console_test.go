package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestOperatorConsoleOneTimeLoginAndSafeStatus(t *testing.T) {
	f := &loginFixture{}
	h, token, err := newOperatorCommands(nil, f, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	input := strings.Join([]string{
		`{"RequestID":"begin","Action":"begin","Account":"account","Revision":1}`,
		`{"RequestID":"begin","Action":"begin","Account":"account","Revision":1}`,
		`{"RequestID":"status","Action":"status","Attempt":"attempt"}`,
		`{"RequestID":"cancel","Action":"cancel","Attempt":"attempt"}`,
	}, "\n")
	var output bytes.Buffer
	if err = operatorConsole(context.Background(), h, token, io.NopCloser(strings.NewReader(input)), &output); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), token) || strings.Count(output.String(), "state=private") != 1 || f.begins != 1 || f.cancels != 1 {
		t.Fatal("console secret/replay boundary")
	}
	d := json.NewDecoder(&output)
	for _, status := range []int{200, 409, 200, 200} {
		var item struct{ Status int }
		if d.Decode(&item) != nil || item.Status != status {
			t.Fatal("command response")
		}
	}
}

func TestOperatorConsoleRuntimeLeaseAndReopen(t *testing.T) {
	config := Config{DataDir: t.TempDir(), SpawnID: strings.Repeat("a", 32)}
	var out bytes.Buffer
	create := `{"RequestID":"create","Action":"create","Name":"local account"}`
	if err := RunOperatorConsole(context.Background(), config, io.NopCloser(strings.NewReader(create)), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"Auth":"required"`) {
		t.Fatal("metadata inferred ready")
	}
	out.Reset()
	list := `{"RequestID":"list","Action":"list"}`
	if err := RunOperatorConsole(context.Background(), config, io.NopCloser(strings.NewReader(list)), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "local account") {
		t.Fatal("operator account not durable")
	}
}
