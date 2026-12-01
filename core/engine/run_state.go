package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type authState struct {
	Provider string    `json:"provider"`
	Since    time.Time `json:"since"`
}
type pushState struct {
	Since time.Time `json:"since"`
	Count int       `json:"count"`
}

type workState struct {
	Stage string    `json:"stage"`
	Run   int64     `json:"run,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// mergeLockState names who owns this project's merge lock; tasks use goal/task and other owners their kind.
type mergeLockState struct {
	Holder string    `json:"holder"`
	Run    int64     `json:"run,omitempty"`
	Since  time.Time `json:"since"`
}

// HostState is the process observation; the host combines project observations.
type HostState struct {
	WriterPID         int         `json:"writer_pid"`
	Background        []workState `json:"background,omitempty"`
	ColdDone          int         `json:"cold_done,omitempty"`
	BinaryRevision    string      `json:"binary_revision"`
	AuthPaused        *authState  `json:"auth_paused"`
	SetupNeeded       []string    `json:"setup_needed,omitempty"`
	JudgeUnauthorized *time.Time  `json:"judge_unauthorized,omitempty"`
}

type projectState struct {
	WriterPID  int                 `json:"writer_pid"`
	PushFailed *pushState          `json:"push_failed"`
	TouchWaits map[string][]string `json:"touch_waits"`
	MergeLock  *mergeLockState     `json:"merge_lock"`
}

type runState struct {
	HostState
	PushFailed *pushState          `json:"push_failed"`
	TouchWaits map[string][]string `json:"touch_waits"`
	MergeLock  *mergeLockState     `json:"merge_lock"`
}

// Serializes snapshots from admission and merge workers; no engine decision reads run.state.
func (e *Engine) writeStateLocked() {
	e.snapshot.state.WriterPID = os.Getpid()
	var local any = e.snapshot.state
	if e.deps.HostState != nil {
		s := e.snapshot.state
		if err := e.deps.HostState(s.HostState); err != nil {
			e.deps.Logger.Warn("host run.state write failed", "error", err)
		}
		local = projectState{WriterPID: s.WriterPID, PushFailed: s.PushFailed, TouchWaits: s.TouchWaits, MergeLock: s.MergeLock}
	}
	if err := e.writeRunState(local); err != nil {
		e.deps.Logger.Warn("run.state write failed", "error", err)
	}
}

// Drops a judge 401 an earlier child left in run.state so the stop does not outlive that child; other keys stay.
func (e *Engine) stateJudgeReset() {
	if e.deps.HostState != nil {
		return // The host resets its process observation once, not once per project.
	}
	e.snapshot.mu.Lock()
	defer e.snapshot.mu.Unlock()
	data, err := fileio.ReadFile(filepath.Join(e.deps.ProjectPath, ".theora", "data", "run.state"))
	state := map[string]json.RawMessage{}
	if err != nil || json.Unmarshal(data, &state) != nil || state["judge_unauthorized"] == nil {
		return
	}
	delete(state, "judge_unauthorized")
	if err := e.writeRunState(state); err != nil {
		e.deps.Logger.Warn("run.state write failed", "error", err)
	}
}

func (e *Engine) writeRunState(state any) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode run.state: %w", err)
	}
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "run.state")
	current, err := fileio.ReadFile(path)
	if err == nil {
		if bytes.Equal(current, data) {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read run.state: %w", err)
	}
	if err := fileio.WriteFile(path, data, 0600); err != nil {
		return err
	}
	if e.deps.StateChanged != nil {
		e.deps.StateChanged()
	}
	return nil
}

// Called under mu at the end of admission or final collection; all inputs are memory observations.
func (e *Engine) stateWork(touch map[string][]string) {
	background := e.background()
	e.snapshot.mu.Lock()
	defer e.snapshot.mu.Unlock()
	if !reflect.DeepEqual(e.snapshot.state.TouchWaits, touch) || !reflect.DeepEqual(e.snapshot.state.Background, background) {
		e.snapshot.state.TouchWaits, e.snapshot.state.Background = touch, background
		e.writeStateLocked()
	}
}

func (e *Engine) stateSetup(needed []string) {
	e.snapshot.mu.Lock()
	defer e.snapshot.mu.Unlock()
	if !reflect.DeepEqual(e.snapshot.state.SetupNeeded, needed) {
		e.snapshot.state.SetupNeeded = needed
		e.writeStateLocked()
	}
}

func (e *Engine) stateAuth(paused bool, provider string) {
	e.snapshot.mu.Lock()
	defer e.snapshot.mu.Unlock()
	e.snapshot.state.AuthPaused = nil
	if paused {
		e.snapshot.state.AuthPaused = &authState{provider, e.deps.Clock.Now().UTC()}
	}
	e.writeStateLocked()
}

func (e *Engine) statePush(failed bool) {
	e.snapshot.mu.Lock()
	defer e.snapshot.mu.Unlock()
	if failed {
		if e.snapshot.state.PushFailed == nil {
			e.snapshot.state.PushFailed = &pushState{Since: e.deps.Clock.Now().UTC()}
		}
		e.snapshot.state.PushFailed.Count++
	} else {
		e.snapshot.state.PushFailed = nil
	}
	e.writeStateLocked()
}
