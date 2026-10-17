package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleExecutionInput struct {
	Project  string  `json:"project"`
	Scope    string  `json:"scope"`
	Action   string  `json:"action"`
	Target   *string `json:"target"`
	Expected *int64  `json:"expected_generation"`
	Enabled  *bool   `json:"enabled,omitempty"`
}

type consoleExecutionSupportError struct{ text string }

func (e *consoleExecutionSupportError) Error() string { return e.text }

type consoleExecutionProcess struct {
	pid        int
	generation int64
	ready      bool
	done       chan struct{}
	err        error // Published by closing done, never read before it closes.
}

func consoleExecutionDecode(data []byte) (consoleExecutionInput, error) {
	var input consoleExecutionInput
	if err := consoleExecutionKeys(data); err != nil {
		return input, err
	}
	if err := decodeConsole(data, &input); err != nil {
		return input, err
	}
	if input.Project == "" || input.Target == nil || input.Expected == nil || *input.Expected < 0 {
		return input, errors.New("project, target and nonnegative expected_generation are required")
	}
	if input.Action == "auto" {
		if input.Scope != "project" || *input.Target != "" || input.Enabled == nil {
			return input, errors.New("auto requires project scope, empty target and enabled boolean")
		}
	} else if (input.Action != "start" && input.Action != "stop") || input.Enabled != nil {
		return input, errors.New("invalid execution action or enabled field")
	}
	_, err := graph.ExecutionScope(nil, nil, input.Scope, *input.Target, false)
	if errors.Is(err, graph.ErrExecutionTargetUnknown) {
		err = nil // Existence is checked in the destination transaction.
	}
	return input, err
}

// Strict decoding also rejects duplicate fields, including duplicate generations.
func consoleExecutionKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return errors.New("expected execution JSON object")
	}
	seen := make(map[string]bool)
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return err
		}
		name := key.(string)
		switch name {
		case "project", "scope", "action", "target", "expected_generation", "enabled":
		default:
			return fmt.Errorf("unknown execution field %q", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate execution field %q", name)
		}
		seen[name] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return err
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("null execution field %q", name)
		}
	}
	return nil // decodeConsole checks the closing delimiter and trailing data.
}

func (c *consoleControl) executionWrite(w http.ResponseWriter, r *http.Request) {
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && site != "same-origin" && site != "none" {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), 403)
		return
	}
	data, err := consoleBody(r, 64*1024)
	if err != nil {
		consoleJSON(w, nil, err, 400)
		return
	}
	input, err := consoleExecutionDecode(data)
	if err == nil {
		var request *http.Request
		var id string
		var explicit bool
		request, id, explicit, err = consoleDetailRequest(r)
		if err == nil && (request.URL.RawQuery != "" || explicit && id != input.Project) {
			err = errors.New("execution query must match body project with no other parameters")
		}
	}
	if err != nil {
		consoleJSON(w, nil, err, 400)
		return
	}
	value, code, err := c.execute(r.Context(), input)
	if err != nil {
		value["error"] = strings.NewReplacer("\r", " ", "\n", " ").Replace(err.Error())
	}
	// Retain intent and acceptance on errors; consoleJSON's generic error form
	// deliberately replaces its value, which would lose these execution details.
	consoleJSON(w, value, nil, code)
}

func (c *consoleControl) execute(ctx context.Context, input consoleExecutionInput) (value consoleRow, code int, err error) {
	value = consoleRow{"project": input.Project, "scope": input.Scope, "action": input.Action, "target": *input.Target, "expected_generation": *input.Expected, "accepted": false}
	if input.Enabled != nil {
		value["enabled"] = *input.Enabled
	}
	c.mu.Lock() // Selection and startup are one serial flow, including external sources.
	defer c.mu.Unlock()
	source, err := consoleProjectSources(c.project).resolve(input.Project)
	if err != nil {
		return value, 400, err
	}
	s, err := consoleExecutionStore(ctx, source)
	if err != nil {
		return value, consoleExecutionCode(err), err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil {
			code = consoleExecutionCode(err)
		}
	}()
	request := store.ExecutionRequest{Scope: input.Scope, Action: input.Action, Target: *input.Target, ExpectedGeneration: *input.Expected}
	check := request
	if check.Action == "auto" {
		check.Action = "stop"
	}
	if err := s.CheckExecution(ctx, check); err != nil {
		control, readErr := s.ExecutionControl(ctx)
		value["generation"] = control.Generation
		err = errors.Join(err, readErr)
		return value, consoleExecutionCode(err), err
	}
	generation, err := c.executionEngine(ctx, source.Path, s, request.ExpectedGeneration)
	if err != nil {
		return value, consoleExecutionCode(err), err
	}
	request.ExpectedGeneration = generation
	if input.Action == "auto" {
		generation, err = s.SetExecutionAutoStart(ctx, *input.Enabled, generation)
	} else {
		generation, err = s.SelectExecution(ctx, request)
	}
	value["generation"] = generation
	if err != nil {
		return value, consoleExecutionCode(err), err
	}
	value["accepted"] = true // This acknowledges intent, never completion of a stop.
	control, err := s.ExecutionControl(ctx)
	value["control"] = consoleRow{"supported": control.Supported, "contract": control.Contract, "auto_start": control.AutoStart, "generation": control.Generation}
	if err == nil {
		var connErr error
		conn, failure := dialProjectWake(ctx, source.Path, "")
		if failure == nil {
			connErr = conn.Close()
		}
		err = errors.Join(failure, connErr)
	}
	return value, consoleExecutionCode(err), err
}

func consoleExecutionStore(ctx context.Context, source consoleProjectSource) (*store.Store, error) {
	path, err := consoleProjectDatabase(source.Path)
	if err != nil {
		return nil, err
	}
	s, err := store.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	control, err := s.ExecutionControl(ctx)
	err = errors.Join(err, s.Close())
	if err != nil {
		return nil, err
	}
	if !control.Supported {
		return nil, store.ErrExecutionSchemaUnsupported
	}
	if control.Contract != 1 {
		return nil, store.ErrExecutionContractInactive
	}
	return store.Open(path)
}

func consoleExecutionCode(err error) int {
	var unsupported *consoleExecutionSupportError
	switch {
	case errors.As(err, &unsupported):
		return 503
	case err == nil:
		return 200
	case errors.Is(err, store.ErrExecutionContractInactive), errors.Is(err, store.ErrExecutionSchemaUnsupported):
		return 503
	case errors.Is(err, graph.ErrExecutionTargetUnknown):
		return 400
	case errors.Is(err, store.ErrExecutionGeneration), errors.Is(err, store.ErrExecutionTargetEnded), errors.Is(err, store.ErrExecutionSequenceFull):
		return 409
	default:
		return 500
	}
}

func consoleExecutionParent(project string) (parentState, error) {
	state, err := readRunState(project)
	var parent parentState
	if err == nil && len(state["parent"]) > 0 {
		err = json.Unmarshal(state["parent"], &parent)
	}
	return parent, err
}

func (c *consoleControl) executionEngine(ctx context.Context, project string, s *store.Store, expected int64) (int64, error) {
	parent, err := consoleExecutionParent(project)
	if err != nil {
		return expected, err
	}
	if parent.PID > 0 && processAlive(parent.PID) && parent.ExecutionContract < 1 {
		return expected, &consoleExecutionSupportError{"execution requires a supported parent; restart theora run"}
	}
	flight := c.executionProcess(project)
	live := parent.PID > 0 && processAlive(parent.PID)
	if !live && uiRunState(project) != "stopped" {
		return expected, &consoleExecutionSupportError{"execution child has no supported parent; restart theora run"}
	}
	if !live && flight == nil {
		flight, err = c.launchExecution(ctx, project, expected+1)
		if err != nil {
			return expected, err
		}
	}
	if flight != nil && !flight.ready {
		expected = flight.generation
	}
	if err := waitConsoleExecution(ctx, project, s, expected, flight); err != nil {
		return expected, err
	}
	if flight != nil {
		flight.ready = true
	}
	return expected, nil
}

// The control mutex owns process entries; Wait only publishes through done.
func (c *consoleControl) executionProcess(project string) *consoleExecutionProcess {
	flight := c.execution[project]
	if flight != nil {
		select {
		case <-flight.done:
			delete(c.execution, project)
			return nil
		default:
		}
	}
	return flight
}

func (c *consoleControl) launchExecution(ctx context.Context, project string, generation int64) (*consoleExecutionProcess, error) {
	binary, err := c.executable()
	if err != nil {
		return nil, err
	}
	probe := c.support
	if probe == nil {
		probe = readExecutionSupport
	}
	support, err := probe(ctx, binary)
	if err != nil {
		return nil, err
	}
	if support.Parent < 1 || support.Child < 1 {
		return nil, &consoleExecutionSupportError{"binary does not support execution contract 1; restart with a supported binary"}
	}
	pid, wait, err := c.start(binary, []string{"run"}, project, "run.log")
	if err != nil {
		return nil, fmt.Errorf("start target engine: %w", err)
	}
	flight := &consoleExecutionProcess{pid: pid, generation: generation, done: make(chan struct{})}
	if c.execution == nil {
		c.execution = make(map[string]*consoleExecutionProcess)
	}
	c.execution[project] = flight
	go func() {
		flight.err = wait()
		close(flight.done)
		c.signals.change(project, []string{"run.state"})
	}()
	return flight, nil
}

func waitConsoleExecution(ctx context.Context, project string, s *store.Store, generation int64, flight *consoleExecutionProcess) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var exited <-chan struct{}
	if flight != nil {
		exited = flight.done
	}
	for {
		ready, err := consoleExecutionReady(ctx, project, s, generation, flight)
		if err != nil || ready {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("target engine not ready: %w", ctx.Err())
		case <-exited:
			return fmt.Errorf("target engine exited before ready: %v", flight.err)
		case <-ticker.C:
		}
	}
}

func consoleExecutionReady(ctx context.Context, project string, s *store.Store, generation int64, flight *consoleExecutionProcess) (bool, error) {
	parent, err := consoleExecutionParent(project)
	if err != nil {
		return false, err
	}
	if parent.PID <= 0 || !processAlive(parent.PID) {
		return false, nil
	}
	if parent.ExecutionContract < 1 {
		return false, &consoleExecutionSupportError{"restart theora run with a supported parent"}
	}
	if flight != nil && parent.PID != flight.pid {
		return false, errors.New("target engine parent changed during startup")
	}
	if _, err := readExecutionEndpoint(project); err != nil {
		return false, nil
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return false, err
	}
	if control.Contract != 1 {
		return false, store.ErrExecutionContractInactive
	}
	if flight != nil {
		flight.ready = true
	}
	if control.Generation != generation {
		return false, store.ErrExecutionGeneration
	}
	return true, nil
}
