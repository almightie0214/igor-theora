package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

func consoleProjectWriteRoutes() []consoleRoute {
	body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
	return []consoleRoute{
		consolePostRoute("/project/add", false, false, body, func(c *consoleControl, ctx context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
			return c.addProject(ctx, data)
		}),
		consolePostRoute("/project/path", false, false, body, func(c *consoleControl, ctx context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
			return c.moveProject(ctx, data)
		}),
		consolePostRoute("/project/prefix", true, false, body, func(c *consoleControl, _ context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
			return c.prefixProject(data)
		}),
		consolePostRoute("/project/remove", false, false, body, func(c *consoleControl, ctx context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
			return c.removeProject(ctx, data)
		}),
		consolePostRoute("/project/rename", false, false, body, func(c *consoleControl, _ context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
			return c.renameProject(data)
		}),
	}
}

// A browser request has no cwd, so an empty or relative path is refused before any project function runs.
func consoleProjectPathError(path string) error {
	if strings.TrimSpace(path) == "" || !filepath.IsAbs(path) {
		return errors.New("path must be an absolute project path")
	}
	return nil
}

func projectInspectInvalid(err error) consoleRow {
	return consoleRow{"state": "invalid", "branches": []string{}, "head": "", "actions": consoleRow{"init": false, "files": []string{}, "gate": "", "guide": false}, "failures": []string{err.Error()}}
}

func projectInspectRow(path, branch string, plan projectPlan, failures []error) consoleRow {
	lines := make([]string, 0, len(failures))
	for _, err := range failures {
		if err != nil {
			lines = append(lines, err.Error())
		}
	}
	if plan.Files == nil {
		plan.Files = []string{}
	}
	row := consoleRow{
		"state":   projectInspectState(path, failures),
		"branch":  branch,
		"actions": plan,
		"theora":  projectHasSettings(path),
	}
	if len(lines) > 0 {
		row["failures"] = lines
	}
	return row
}

type projectWriteOutput struct {
	bytes.Buffer
	warn bool
}

func (o *projectWriteOutput) projectWarning() { o.warn = true }

// Exit 2 and a duplicate name are the caller's input; other failures are 500.
// The command's lines stay in the error so a validation failure is not reduced to its summary.
func projectWriteResult(code int, err error, output *projectWriteOutput) (consoleRow, int, error) {
	if err != nil {
		status := 500
		if code == 2 || errors.Is(err, errProjectExists) {
			status = 400
		}
		return nil, status, fmt.Errorf("%s%w", output.String(), err)
	}
	result := consoleRow{"output": output.String()}
	if output.warn {
		result["warn"] = true
	}
	return result, 200, nil
}

func (c *consoleControl) addProject(ctx context.Context, data []byte) (consoleRow, int, error) {
	var input struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		Clone     string `json:"clone"`
		Branch    string `json:"branch"`
		NewBranch bool   `json:"new_branch"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if err := consoleProjectPathError(input.Path); err != nil {
		return nil, 400, err
	}
	var output projectWriteOutput
	a := arguments{project: filepath.Clean(input.Path), name: strings.TrimSpace(input.Name), clone: strings.TrimSpace(input.Clone), branch: input.Branch, newBranch: input.NewBranch}
	code, err := c.projectAdd(ctx, a, c.home, &output)
	return projectWriteResult(code, err, &output)
}

func (c *consoleControl) removeProject(ctx context.Context, data []byte) (consoleRow, int, error) {
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	var output projectWriteOutput
	code, err := c.projectRemove(ctx, input.Name, &output)
	return projectWriteResult(code, err, &output)
}

func (c *consoleControl) renameProject(data []byte) (consoleRow, int, error) {
	var input struct {
		Name    string `json:"name"`
		NewName string `json:"new_name"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	var output projectWriteOutput
	code, err := c.projectRename(input.Name, input.NewName, &output)
	return projectWriteResult(code, err, &output)
}

func (c *consoleControl) prefixProject(data []byte) (consoleRow, int, error) {
	var input struct {
		Name   string `json:"name"`
		Prefix string `json:"prefix"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	var output bytes.Buffer
	_, err := projectPrefixSet(input.Name, input.Prefix, &output)
	// Prefix edit failures all belong in the dialog, including list lock contention.
	if err != nil {
		return nil, 400, err
	}
	return consoleRow{"output": output.String()}, 200, nil
}

func (c *consoleControl) moveProject(ctx context.Context, data []byte) (consoleRow, int, error) {
	var input struct {
		Name  string `json:"name"`
		Path  string `json:"path"`
		Clone string `json:"clone"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if err := consoleProjectPathError(input.Path); err != nil {
		return nil, 400, err
	}
	var output projectWriteOutput
	code, err := c.projectPath(ctx, input.Name, input.Path, strings.TrimSpace(input.Clone), c.home, &output, consoleProjectInspect, projectCloneRepo)
	return projectWriteResult(code, err, &output)
}
