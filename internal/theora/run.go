package theora

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

const reportStart = "--report-start"

func reportsStart(args []string) bool {
	return len(args) == 3 && args[0] == "run" && args[2] == reportStart
}

type runStart struct {
	Status int
	Reason string
}

// Report this child's outcome, never the state transition of another run.
// A detached run must survive the loss of the console reading the pipe.
func runReportingStart(ctx context.Context, id string, opts taskloop.Options, out io.Writer) error {
	ignoreBrokenPipe()
	opts.Progress = io.Discard
	started := false
	send := json.NewEncoder(out)
	opts.Started = func() {
		started = true
		send.Encode(runStart{Status: http.StatusOK})
	}
	err := taskloop.Run(ctx, id, opts)
	if !started && err != nil {
		status := http.StatusConflict
		if errors.Is(err, store.ErrTaskMissing) {
			status = http.StatusNotFound
		}
		send.Encode(runStart{status, err.Error()})
	}
	return err
}

func (a *consoleAPI) startDetached(ctx context.Context, id string) error {
	leave, err := a.db.TrackRun()
	if errors.Is(err, store.ErrStopping) {
		return &apiError{409, err.Error()}
	}
	if err != nil {
		return err
	}
	if err := a.ctx.Err(); err != nil {
		return errors.Join(err, leave())
	}
	cmd := exec.Command(a.executable, "run", id, reportStart)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+a.home)
	detach(cmd)
	// CLI errors can precede opening the store or even parsing the settings.
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return errors.Join(err, leave())
	}
	if err := cmd.Start(); err != nil {
		return errors.Join(err, leave())
	}
	result := make(chan error, 1)
	go func() {
		var start runStart
		decodeErr := json.NewDecoder(pipe).Decode(&start)
		if decodeErr == nil && start.Status == http.StatusOK {
			result <- nil
			cmd.Wait() // The Task's stop record carries post-start failures.
			if err := leave(); err != nil {
				a.output.report("Task "+id+" 실행 잠금 해제 실패", err)
			}
			return
		}
		exit := errors.Join(cmd.Wait(), leave())
		if start.Reason != "" && decodeErr == nil {
			result <- &apiError{start.Status, start.Reason}
		} else if reason := strings.TrimSpace(diagnostic.String()); reason != "" {
			result <- errors.New(reason)
		} else {
			result <- fmt.Errorf("Task %s 시작 결과를 받지 못했습니다: %w", id, errors.Join(decodeErr, exit))
		}
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
