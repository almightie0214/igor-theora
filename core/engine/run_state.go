package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
type localMainState struct {
	Local  string `json:"local"`
	Theora string `json:"theora"`
}

type rebuildState struct {
	Stage    string     `json:"stage"`
	Head     string     `json:"head"`
	At       time.Time  `json:"at"`
	Deadline *time.Time `json:"deadline,omitempty"`
	Error    string     `json:"error,omitempty"`
}

// HostState is the process observation; the host combines project observations.
type HostState struct {
	WriterPID         int           `json:"writer_pid"`
	Rebuild           *rebuildState `json:"rebuild,omitempty"`
	ColdDone          int           `json:"cold_done,omitempty"`
	BinaryRevision    string        `json:"binary_revision"`
	AuthPaused        *authState    `json:"auth_paused"`
	SetupNeeded       []string      `json:"setup_needed,omitempty"`
	LastRestart       *restartState `json:"last_restart"`
	JudgeUnauthorized *time.Time    `json:"judge_unauthorized,omitempty"`
}

type projectState struct {
	WriterPID         int                 `json:"writer_pid"`
	LocalMainDiverged *localMainState     `json:"local_main_diverged,omitempty"`
	PushFailed        *pushState          `json:"push_failed"`
	TouchWaits        map[string][]string `json:"touch_waits"`
}

type runState struct {
	HostState
	LocalMainDiverged *localMainState     `json:"local_main_diverged,omitempty"`
	PushFailed        *pushState          `json:"push_failed"`
	TouchWaits        map[string][]string `json:"touch_waits"`
}

// Serializes snapshots from admission, merge workers and rebuilds; no engine decision reads run.state.
func (e *Engine) writeStateLocked() {
	e.state.WriterPID = os.Getpid()
	var local any = e.state
	if e.deps.HostState != nil {
		s := e.state
		if err := e.deps.HostState(s.HostState); err != nil {
			e.deps.Logger.Warn("host run.state write failed", "error", err)
		}
		local = projectState{s.WriterPID, s.LocalMainDiverged, s.PushFailed, s.TouchWaits}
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
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	data, err := os.ReadFile(filepath.Join(e.deps.ProjectPath, ".theora", "data", "run.state"))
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
	current, err := os.ReadFile(path)
	if err == nil {
		if bytes.Equal(current, data) {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read run.state: %w", err)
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
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	if e.deps.StateChanged != nil {
		e.deps.StateChanged()
	}
	return nil
}

func (e *Engine) stateTouchWaits(waits map[string][]string) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	if !reflect.DeepEqual(e.state.TouchWaits, waits) {
		e.state.TouchWaits = waits
		e.writeStateLocked()
	}
}

func (e *Engine) stateSetup(needed []string) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	if !reflect.DeepEqual(e.state.SetupNeeded, needed) {
		e.state.SetupNeeded = needed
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

func (e *Engine) stateLocalMain(local, head string, diverged bool) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	var next *localMainState
	if diverged {
		next = &localMainState{local, head}
	}
	if reflect.DeepEqual(e.state.LocalMainDiverged, next) {
		return
	}
	first := e.state.LocalMainDiverged == nil
	e.state.LocalMainDiverged = next
	e.writeStateLocked()
	if next != nil && first {
		e.deps.Logger.Warn("local main diverged", "stage", "main", "local", local, "theora", head)
	}
}

func (e *Engine) stateUncheckedBranch(head string) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	if e.uncheckedHead != head {
		e.uncheckedHead = head
		e.deps.Logger.Warn("local "+e.deps.Branch+" not checked out; not advanced", "stage", "main")
	}
}

// Called under mu at build job creation or collection; never for lookup warnings.
func (e *Engine) stateRebuild(stage, head string, err error) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	next := &rebuildState{Stage: stage, Head: head, At: e.deps.Clock.Now().UTC()}
	if stage != "building" && e.switching != nil {
		next.Stage, next.Head = "ready", e.switching.head
		deadline := e.switching.since.Add(rebuildWaitCap).UTC()
		next.Deadline = &deadline
	} else if err != nil {
		text := []rune(strings.Join(strings.Fields(err.Error()), " "))
		if len(text) > 200 {
			text = text[:200]
		}
		next.Error = string(text)
	}
	e.state.Rebuild = next
	e.writeStateLocked()
}

func (e *Engine) stateRestart(reason string) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	e.state.LastRestart = &restartState{e.deps.Clock.Now().UTC(), reason}
	e.writeStateLocked()
}
