package theora

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

const reportStart = "--report-start"

func reportsStart(args []string) bool {
	return len(args) == 3 && args[0] == "run" && args[2] == reportStart
}

type RunStart struct {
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
		send.Encode(RunStart{Status: http.StatusOK})
	}
	err := taskloop.Run(ctx, id, opts)
	if !started && err != nil {
		status := http.StatusConflict
		if errors.Is(err, store.ErrTaskMissing) {
			status = http.StatusNotFound
		}
		send.Encode(RunStart{status, config.Language(opts.Home).Error(err)})
	}
	return err
}

// RunCommand and ReadRunStart define both ends of the child launch protocol.
// The run outlives the request and may outlive the console itself.
func RunCommand(executable, home, id string) *exec.Cmd {
	cmd := exec.Command(executable, "run", id, reportStart)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+home)
	detach(cmd)
	return cmd
}

func ReadRunStart(pipe io.Reader) (RunStart, error) {
	var reply RunStart
	err := json.NewDecoder(pipe).Decode(&reply)
	return reply, err
}

func (a *consoleAPI) startDetached(ctx context.Context, id string) error {
	leave, err := a.db.TrackRun()
	if errors.Is(err, store.ErrStopping) {
		return &apiError{409, err}
	}
	if err != nil {
		return err
	}
	if err := a.ctx.Err(); err != nil {
		return errors.Join(err, leave())
	}
	cmd := RunCommand(a.executable, a.home, id)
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
		start, decodeErr := ReadRunStart(pipe)
		if decodeErr == nil && start.Status == http.StatusOK {
			result <- nil
			cmd.Wait() // The Task's stop record carries post-start failures.
			if err := leave(); err != nil {
				a.output.report(lang.Textf("Task %s 실행 잠금 해제 실패", id), err)
			}
			if a.ctx.Err() != nil {
				return
			}
			if err := taskloop.EndDeadRun(a.db, id); err != nil && !errors.Is(err, store.ErrTaskMissing) {
				a.output.report(lang.Textf("Task %s 멈춤 기록 실패", id), err)
			}
			return
		}
		exit := errors.Join(cmd.Wait(), leave())
		if start.Reason != "" && decodeErr == nil {
			result <- &apiError{start.Status, errors.New(start.Reason)}
		} else if reason := strings.TrimSpace(diagnostic.String()); reason != "" {
			result <- errors.New(reason)
		} else {
			result <- lang.Errorf("Task %s 시작 결과를 받지 못했습니다: %w", id, errors.Join(decodeErr, exit))
		}
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
