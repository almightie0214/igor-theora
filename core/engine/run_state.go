package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"
)

type authState struct {
	Provider string    `json:"provider"`
	Since    time.Time `json:"since"`
}
type pushState struct {
	Since time.Time `json:"since"`
	Count int       `json:"count"`
}
type restartState struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}
type runState struct {
	Parent         json.RawMessage     `json:"parent,omitempty"`
	BinaryRevision string              `json:"binary_revision"`
	AuthPaused     *authState          `json:"auth_paused"`
	PushFailed     *pushState          `json:"push_failed"`
	LastRestart    *restartState       `json:"last_restart"`
	TouchWaits     map[string][]string `json:"touch_waits"`
	// JudgeUnauthorized is set by a judge 401 and lives until this child ends.
	JudgeUnauthorized *time.Time `json:"judge_unauthorized,omitempty"`
}

// stateMu serializes snapshots from admission, merge workers and rebuilds.
// This is write-only observation: no engine decision reads run.state.
func (e *Engine) writeStateLocked() {
	if err := writeRunState(e.deps.ProjectPath, e.state); err != nil {
		e.deps.Logger.Warn("run.state write failed", "error", err)
	}
}

// stateJudgeReset drops a judge 401 that an earlier child left in run.state, so
// the stop and its status last only for that child (§17.35-3). Other keys stay.
func (e *Engine) stateJudgeReset() {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	data, err := os.ReadFile(filepath.Join(e.deps.ProjectPath, ".theora", "data", "run.state"))
	state := map[string]json.RawMessage{}
	if err != nil || json.Unmarshal(data, &state) != nil || state["judge_unauthorized"] == nil {
		return
	}
	delete(state, "judge_unauthorized")
	if err := writeRunState(e.deps.ProjectPath, state); err != nil {
		e.deps.Logger.Warn("run.state write failed", "error", err)
	}
}

func writeRunState(project string, state any) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode run.state: %w", err)
	}
	dir := filepath.Join(project, ".theora", "data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "run-state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(dir, "run.state"))
}

func (e *Engine) stateTouchWaits(waits map[string][]string) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	if !reflect.DeepEqual(e.state.TouchWaits, waits) {
		e.state.TouchWaits = waits
		e.writeStateLocked()
	}
}

func (e *Engine) stateAuth(paused bool, provider string) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	e.state.AuthPaused = nil
	if paused {
		e.state.AuthPaused = &authState{provider, e.deps.Clock.Now().UTC()}
	}
	e.writeStateLocked()
}

func (e *Engine) statePush(failed bool) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	if failed {
		if e.state.PushFailed == nil {
			e.state.PushFailed = &pushState{Since: e.deps.Clock.Now().UTC()}
		}
		e.state.PushFailed.Count++
	} else {
		e.state.PushFailed = nil
	}
	e.writeStateLocked()
}

func (e *Engine) stateRestart(reason string) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	e.state.LastRestart = &restartState{e.deps.Clock.Now().UTC(), reason}
	e.writeStateLocked()
}
