package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type consolePriorityInput struct {
	Project  string   `json:"project"`
	Goals    []string `json:"goals"`
	Expected *int64   `json:"expected_generation"`
}

func consolePriorityKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return errors.New("expected priority JSON object")
	}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return err
		}
		name := key.(string)
		if name != "project" && name != "goals" && name != "expected_generation" {
			return fmt.Errorf("unknown priority field %q", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate priority field %q", name)
		}
		seen[name] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return err
		}
	}
	return nil // decodeConsole checks the closing delimiter and trailing data.
}

func consolePriorityDecode(data []byte) (consolePriorityInput, error) {
	var input consolePriorityInput
	if err := consolePriorityKeys(data); err != nil {
		return input, err
	}
	if err := decodeConsole(data, &input); err != nil {
		return input, err
	}
	if input.Project == "" || input.Goals == nil || input.Expected == nil || *input.Expected < 0 {
		return input, errors.New("project, goals array and nonnegative expected_generation are required")
	}
	seen := map[string]bool{}
	for _, goal := range input.Goals {
		if goal == "" || seen[goal] {
			return input, errors.New("priority goals must be nonempty and unique")
		}
		seen[goal] = true
	}
	return input, nil
}

func (c *consoleControl) priorityWrite(w http.ResponseWriter, r *http.Request) {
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
	input, err := consolePriorityDecode(data)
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
	value, code, err := c.prioritize(r.Context(), input)
	if err != nil {
		value["error"] = strings.NewReplacer("\r", " ", "\n", " ").Replace(err.Error())
	}
	consoleJSON(w, value, nil, code)
}

func (c *consoleControl) prioritize(ctx context.Context, input consolePriorityInput) (value consoleRow, code int, err error) {
	value = consoleRow{"project": input.Project, "accepted": false}
	c.mu.Lock() // Priority and selection share one execution generation.
	defer c.mu.Unlock()
	source, err := consoleProjectSources(c.home).resolve(input.Project)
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
	generation, err := s.SetGoalPriority(ctx, input.Goals, *input.Expected)
	value["generation"] = generation
	value["accepted"] = err == nil
	control, readErr := s.ExecutionControl(ctx)
	if readErr == nil {
		value["generation"], value["control"] = control.Generation, consoleExecutionControl(control)
	}
	err = errors.Join(err, readErr)
	if err == nil {
		err = consolePriorityWake(ctx, source.Path)
	}
	return value, consoleExecutionCode(err), err
}

func consolePriorityWake(ctx context.Context, project string) error {
	parent, err := consoleExecutionParent(project)
	if err != nil || parent.PID <= 0 || !processAlive(parent.PID) {
		return err
	}
	conn, err := dialProjectWake(ctx, project, "")
	if err != nil {
		return err
	}
	return conn.Close()
}
