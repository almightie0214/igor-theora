package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestReadOutputGateResult(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate(childArgs("large", "t1.txt"))
	f.e.deps.Limits.MaxFixRounds = 1
	f.e.deps.Limits.MaxAttempts = 2
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "broken\n"), nil
		case 1:
			task := f.task("t1")
			if task.Attempt != 2 {
				t.Errorf("expected a new attempt, got %d", task.Attempt)
			}
			text := requestText(req)
			requireText(t, text, "# Previous attempt", "stdout 530000 bytes", "large gate requires corrected content")
			id := summaryOutputID(t, text)
			old := f.e.attemptOutputs(task, 1)
			if err := os.RemoveAll(old); err != nil {
				t.Fatal(err)
			}
			dir := f.e.attemptOutputs(task, task.Attempt)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, id+".txt"), []byte("not gate output"), 0600); err != nil {
				t.Fatal(err)
			}
			return response(toolCall("read_output", map[string]any{"call_id": id, "offset": 9, "limit": 2000})), nil
		default:
			out := req.Items[len(req.Items)-1].Output
			requireText(t, out, "showing 9-", "large gate stderr", "large gate requires corrected content")
			if strings.Contains(out, "not gate output") {
				t.Error("gate output file took precedence over stored events")
			}
			return writeSubmit("t1.txt", "fixed\n"), nil
		}
	})
	f.done()
	if task := f.task("t1"); task.Attempt != 2 || f.provider.count("t1/implementer") != 3 {
		t.Fatalf("gate repair did not finish in the new attempt: %+v", task)
	}
}
