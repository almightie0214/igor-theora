package sandbox_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type backgroundProvider struct{ id, turn int }

func (*backgroundProvider) RefreshWindow(context.Context, string, string) (int, int, error) {
	return 1000, 1000, nil
}

func (*backgroundProvider) Window(context.Context, string, string) (int, error) { return 1000, nil }

func (p *backgroundProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	last := req.Items[len(req.Items)-1]
	var name, args string
	switch last.Name {
	case "":
		name, args = "shell", `{"command":"echo listening & powershell -NoProfile -Command Start-Sleep 60","background":true}`
	case "shell":
		id, err := strconv.Atoi(strings.TrimPrefix(last.Output, "id="))
		if err != nil {
			return codex.Response{}, fmt.Errorf("background start: %s", last.Output)
		}
		p.id = id
		name = "shell_output"
	case "shell_output":
		if !strings.HasPrefix(last.Output, "running") {
			return codex.Response{}, fmt.Errorf("expected running command: %s", last.Output)
		}
		name = "shell_stop"
		if !strings.Contains(last.Output, "listening") {
			select {
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
			name = "shell_output"
		}
	case "shell_stop":
		if last.Output != "ok" {
			return codex.Response{}, fmt.Errorf("stop: %s", last.Output)
		}
		name, args = "report", `{"status":"done","summary":"observed background output and stop"}`
	default:
		return codex.Response{}, fmt.Errorf("unexpected tool %s", last.Name)
	}
	if args == "" {
		args = fmt.Sprintf(`{"id":%d}`, p.id)
	}
	p.turn++
	call := codex.Item{Kind: "function_call", CallID: strconv.Itoa(p.turn), Name: name, Arguments: args}
	return codex.Response{Status: "completed", Items: []codex.Item{call}}, nil
}

func checkBackgroundSession(t *testing.T, w *sandbox.Worker) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result, err := implement.Run(ctx, implement.Session{Transcript: filepath.Join(testdir.New(t), "transcript.jsonl"), Executor: w, Provider: new(backgroundProvider), Goal: "background shell"})
	if err != nil || result.Reason != implement.Reported || result.Report.Status != "done" {
		t.Fatalf("%+v %v", result, err)
	}
}
