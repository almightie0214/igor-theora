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
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleExecutionRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/settings/execution", method: http.MethodGet, shell: true},
		{path: "/run", method: http.MethodGet, serve: func(w http.ResponseWriter, r *http.Request, _ consoleTarget, control *consoleControl) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Theora-Binary", control.binary)
			// Advertise the server's old-control protection, not the project's DB phase.
			w.Header().Set("Theora-Execution-Control", "1")
			_, _ = w.Write([]byte(uiRunState()))
		}},
	}
}

func consoleExecutionWriteRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/execution", method: http.MethodPost, fetchSite: true, owned: true, errorReply: consoleJSONError,
			body: consoleRouteBody{media: "execution", limit: 64 * 1024},
			serve: func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
				c.executionWrite(w, r, target)
			}},
		{path: "/execution/priority", method: http.MethodPost, fetchSite: true, owned: true, errorReply: consoleJSONError,
			body: consoleRouteBody{media: "execution", limit: 64 * 1024},
			serve: func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
				c.priorityWrite(w, r, target)
			}},
	}
}

func uiRunState() string {
	endpoint, err := readExecutionEndpoint()
	if err != nil {
		return "stopped"
	}
	return fmt.Sprintf("running %d", endpoint.PID)
}

type consoleExecutionInput struct {
	Project  string   `json:"project"`
	Scope    string   `json:"scope"`
	Action   string   `json:"action"`
	Target   *string  `json:"target"`
	Targets  []string `json:"targets,omitempty"`
	Expected *int64   `json:"expected_generation"`
	Enabled  *bool    `json:"enabled,omitempty"`
}

type consoleExecutionSupportError struct{ text string }

func (e *consoleExecutionSupportError) Error() string { return e.text }

type consoleExecutionProcess struct {
	pid  int
	done chan struct{}
	err  error // Published by closing done, never read before it closes.
}

func consoleExecutionDecode(data []byte) (consoleExecutionInput, error) {
	var input consoleExecutionInput
	if err := consoleExecutionKeys(data); err != nil {
		return input, err
	}
	if err := decodeConsole(data, &input); err != nil {
		return input, err
	}
	if input.Project == "" || input.Expected == nil || *input.Expected < 0 {
		return input, errors.New("project and nonnegative expected_generation are required")
	}
	targets := input.Targets
	if input.Scope == "tasks" {
		if input.Target != nil || input.Targets == nil {
			return input, errors.New("tasks scope requires targets and forbids target")
		}
	} else {
		if input.Target == nil || input.Targets != nil {
			return input, errors.New("scalar scope requires target and forbids targets")
		}
		targets = []string{*input.Target}
		if input.Scope == "project" && *input.Target == "" {
			targets = nil
		}
	}
	if err := consoleExecutionAction(input); err != nil {
		return input, err
	}
	_, err := graph.ExecutionScope(nil, nil, input.Scope, targets, false)
	if errors.Is(err, graph.ErrExecutionTargetUnknown) {
		err = nil // Existence is checked in the destination transaction.
	}
	return input, err
}

func consoleExecutionAction(input consoleExecutionInput) error {
	if input.Action == "auto" {
		if input.Scope != "project" || *input.Target != "" || input.Enabled == nil {
			return errors.New("auto requires project scope, empty target and enabled boolean")
		}
	} else if (input.Action != "start" && input.Action != "stop" && input.Action != "restart") || (input.Action == "restart" && input.Scope != "task") || input.Enabled != nil {
		return errors.New("invalid execution action or enabled field")
	}
	return nil
}

// encoding/json keeps the last duplicate; reject repeated fields, including generation.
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
		case "project", "scope", "action", "target", "targets", "expected_generation", "enabled":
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

func (c *consoleControl) executionWrite(w http.ResponseWriter, r *http.Request, target consoleTarget) {
	if !consoleReadSite(r) {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), 403)
		return
	}
	data, err := consoleBody(r)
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
	value, code, err := c.execute(r.Context(), target, input)
	if err != nil {
		value["error"] = strings.NewReplacer("\r", " ", "\n", " ").Replace(err.Error())
	}
	// Keep intent and acceptance on errors; consoleJSON's error form replaces the value and would drop them.
	consoleJSON(w, value, nil, code)
}

func (c *consoleControl) execute(ctx context.Context, target consoleTarget, input consoleExecutionInput) (value consoleRow, code int, err error) {
	value = consoleRow{"project": input.Project, "scope": input.Scope, "action": input.Action, "accepted": false}
	request := store.ExecutionRequest{Scope: input.Scope, Action: input.Action, Targets: input.Targets, ExpectedGeneration: *input.Expected}
	if input.Scope == "tasks" {
		value["targets"] = input.Targets
	} else {
		request.Target = *input.Target
		value["target"] = request.Target
	}
	c.mu.Lock() // Selection and startup are one serial flow, including external sources.
	defer c.mu.Unlock()
	source, err := consoleProjectSources(c.home).resolve(input.Project)
	if err != nil {
		return value, 400, err
	}
	s, err := consoleExecutionStore(target, source)
	if err != nil {
		return value, consoleExecutionCode(err), err
	}
	defer func() {
		if s != target.Store {
			err = errors.Join(err, s.Close())
		}
		if err != nil {
			code = consoleExecutionCode(err)
		}
	}()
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
	value["control"] = consoleExecutionControl(control)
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

func consoleExecutionStore(target consoleTarget, source consoleProjectSource) (*store.Store, error) {
	path, err := consoleProjectDatabase(source.Path)
	if err != nil {
		return nil, err
	}
	current, err := consoleProjectPath(target.Path)
	if err != nil {
		return nil, err
	}
	if current == source.Path {
		return target.Store, nil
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
	case errors.Is(err, graph.ErrExecutionTargetUnknown):
		return 400
	case errors.Is(err, store.ErrExecutionGeneration), errors.Is(err, store.ErrExecutionTargetEnded), errors.Is(err, store.ErrExecutionSequenceFull):
		return 409
	default:
		return 500
	}
}

func (c *consoleControl) executionEngine(ctx context.Context, project string, s *store.Store, expected int64) (int64, error) {
	parent, err := readParentState()
	if err != nil {
		return expected, err
	}
	live := parent.PID > 0 && processAlive(parent.PID)
	flight := c.executionProcess()
	if !live && uiRunState() != "stopped" {
		return expected, &consoleExecutionSupportError{"execution child has no supported parent; restart theora run"}
	}
	// Subscribe before the launch so no readiness write is missed.
	changes, remove, err := c.signals.subscribeChanges(c.home, []string{"run.state"})
	if err != nil {
		return expected, err
	}
	defer remove()
	if !live && flight == nil {
		flight, err = c.launchExecution(ctx)
		if err != nil {
			return expected, err
		}
		// Only this request crossed the cold-start reset; other projects keep their own generation.
		expected++
	}
	return expected, waitConsoleExecution(ctx, project, s, expected, flight, changes)
}

// The control mutex owns the process entry; Wait only publishes through done.
func (c *consoleControl) executionProcess() *consoleExecutionProcess {
	flight := c.execution
	if flight != nil {
		select {
		case <-flight.done:
			c.execution = nil
			return nil
		default:
		}
	}
	return flight
}

func (c *consoleControl) launchExecution(ctx context.Context) (*consoleExecutionProcess, error) {
	if c.binaryError != nil {
		return nil, c.binaryError
	}
	binary := c.binary
	root, err := engineRoot()
	if err != nil {
		return nil, err
	}
	pid, wait, err := c.start(binary, []string{"run"}, root, "run.log")
	if err != nil {
		return nil, fmt.Errorf("start target engine: %w", err)
	}
	flight := &consoleExecutionProcess{pid: pid, done: make(chan struct{})}
	c.execution = flight
	go func() {
		flight.err = wait()
		c.signals.engineChanged(c.home)
		close(flight.done)
	}()
	return flight, nil
}

func waitConsoleExecution(ctx context.Context, project string, s *store.Store, generation int64, flight *consoleExecutionProcess, changes <-chan struct{}) error {
	// No-progress limit, not a total one: cold start admits projects one by one and each admission sends a run.state notice.
	const idleLimit = 10 * time.Second
	idle := time.NewTimer(idleLimit)
	defer idle.Stop()
	var exited <-chan struct{}
	if flight != nil {
		exited = flight.done
	}
	asked := false
	for {
		ready, err := consoleExecutionReady(ctx, project, s, generation, flight)
		if errors.Is(err, errExecutionProjectIdle) {
			if !asked {
				connectProjectWake(project, "")
				asked = true
			}
			ready, err = false, nil
		}
		if err != nil || ready {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("target engine not ready: %w", ctx.Err())
		case <-idle.C:
			return fmt.Errorf("target engine not ready: no progress for %s", idleLimit)
		case <-exited:
			return fmt.Errorf("target engine exited before ready: %v", flight.err)
		case <-changes:
			idle.Reset(idleLimit)
		}
	}
}

func consoleExecutionHostReady(project string, flight *consoleExecutionProcess) (bool, error) {
	parent, err := readParentState()
	if err != nil {
		return false, err
	}
	if parent.PID <= 0 || !processAlive(parent.PID) {
		return false, nil
	}
	if flight != nil && parent.PID != flight.pid {
		return false, errors.New("target engine parent changed during startup")
	}
	if _, err := readExecutionEndpoint(); err != nil {
		return false, nil
	}
	if parent.ColdStart != 0 {
		state, err := readEngineState()
		if err != nil {
			return false, err
		}
		var done int
		_ = json.Unmarshal(state["cold_done"], &done)
		if done != parent.PID {
			return false, nil
		}
	}
	return true, nil
}

func consoleExecutionReady(ctx context.Context, project string, s *store.Store, generation int64, flight *consoleExecutionProcess) (bool, error) {
	ready, err := consoleExecutionHostReady(project, flight)
	if err != nil || !ready {
		return false, err
	}
	if s == nil {
		return true, nil
	}
	if err := consoleExecutionProject(project); err != nil {
		return false, err
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return false, err
	}
	if control.Generation != generation {
		return false, store.ErrExecutionGeneration
	}
	return true, nil
}

// The host prepares the project once asked; the readiness wait asks and keeps waiting.
var errExecutionProjectIdle = errors.New("project not prepared yet")

func consoleExecutionProject(project string) error {
	state, err := readEngineState()
	if err != nil {
		return err
	}
	var projects []hostProjectState
	if err := json.Unmarshal(state["projects"], &projects); err != nil {
		return err
	}
	for _, p := range projects {
		if !sameProjectPath(p.Path, project) {
			continue
		}
		if p.Status == "idle" || p.Status == "preparing" {
			return errExecutionProjectIdle
		}
		if p.Status != "running" {
			return &consoleExecutionSupportError{p.Reason}
		}
		return nil
	}
	return &consoleExecutionSupportError{lang.Text(lang.Current(), "엔진이 이 프로젝트를 맡지 않았습니다")}
}
