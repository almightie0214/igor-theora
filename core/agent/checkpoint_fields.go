package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

func checkpointChangedFiles(ctx context.Context, spec Spec) ([]string, error) {
	if spec.Worktree == "" || spec.Role == "designer" {
		return []string{}, nil
	}
	var status, stat strings.Builder
	if err := spec.commands().ReadGit(ctx, spec.Worktree, &status, "status", "--porcelain"); err != nil {
		return nil, err
	}
	if err := spec.commands().ReadGit(ctx, spec.Worktree, &stat, "diff", "--stat", "--no-ext-diff", "--no-textconv", "--end-of-options", spec.BaseCommit, "--"); err != nil {
		return nil, err
	}
	if status.Len() == 0 && stat.Len() == 0 {
		return []string{}, nil
	}
	return []string{status.String(), stat.String()}, nil
}

func checkpointMechanical(ctx context.Context, spec Spec, items []codex.Item, removed []int) (checkpoint, error) {
	changed, err := checkpointChangedFiles(ctx, spec)
	if err != nil {
		return checkpoint{}, err
	}
	result := checkpoint{ChangedFiles: changed}
	paired, err := toolOutputCalls(items)
	if err != nil {
		return checkpoint{}, err
	}
	outputs := make(map[int]string)
	for _, index := range removed {
		item := items[index]
		if item.Kind == "function_call_output" {
			outputs[paired[index]] = item.Output
		}
	}
	for _, index := range removed {
		item := items[index]
		if item.Kind == "function_call" {
			output := outputs[index]
			outputID := OutputReference(item.CallID)
			if item.Name == "run" {
				command, executed, err := checkpointRun(item.CallID, item.Arguments, output)
				if err != nil {
					return checkpoint{}, compactionError(err)
				}
				if executed {
					result.Commands = append(result.Commands, command)
					outputID = command.CallID
				}
			}
			args := []rune(item.Arguments)
			result.RetiredOutputs = append(result.RetiredOutputs, checkpointOutput{CallID: outputID, Tool: item.Name, Args: string(args[:min(80, len(args))]), Bytes: len(output)})
		}
		if round, ok := checkpointRoundMessage(item); ok {
			result.Rounds = append(result.Rounds, round)
		}
	}
	return result, nil
}

func checkpointRoundMessage(item codex.Item) (checkpointRound, bool) {
	if item.Kind != "message" || item.Role != "user" {
		return checkpointRound{}, false
	}
	heading, body, _ := strings.Cut(item.Text, "\n")
	if !strings.HasPrefix(heading, "# Round ") {
		return checkpointRound{}, false
	}
	number, err := strconv.Atoi(strings.TrimPrefix(heading, "# Round "))
	if err != nil || number < 1 {
		return checkpointRound{}, false
	}
	result := checkpointRound{Round: number, Kind: "gate"}
	if _, section, ok := strings.Cut(body, "# Findings\n"); ok {
		result.Kind = "review"
		section, _, _ = strings.Cut(section, "# Dispositions")
		count := 0
		for _, line := range strings.Split(section, "\n") {
			prefix, _, ok := strings.Cut(line, ". ")
			if n, err := strconv.Atoi(prefix); ok && err == nil && n > 0 {
				count++
			}
		}
		result.Findings = &count
	} else {
		// Engine adds gate feedback only when the gate failed.
		passed := false
		result.Passed = &passed
	}
	return result, true
}

func checkpointRun(id, arguments, output string) (checkpointCommand, bool, error) {
	lines := strings.Split(output, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := lines[index]
		if !strings.HasPrefix(line, "[exit ") || !strings.HasSuffix(line, "]") {
			continue
		}
		exit, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(line, "[exit "), "]"))
		if err == nil {
			var args struct {
				Argv []string `json:"argv"`
			}
			if err := json.Unmarshal([]byte(arguments), &args); err != nil {
				return checkpointCommand{}, false, err
			}
			outputID := OutputReference(id)
			if reference := issuedRunReference(output); reference != "" {
				outputID = reference
			}
			return checkpointCommand{CallID: outputID, Argv: args.Argv, Exit: exit}, true, nil
		}
	}
	// A process may print these prefixes itself, so check the exit line first.
	if output == unknownTool("run") || strings.HasPrefix(output, "tool_denied:") || strings.HasPrefix(output, "tool_error:") {
		return checkpointCommand{}, false, nil
	}
	return checkpointCommand{}, false, fmt.Errorf("run %s has no exit line", id)
}
