package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

// 합류 context는 엔진 취소와 독립적이며, 시간 마감 대신 bubble이 막힘을 판정한다.
func testContext(t *testing.T) context.Context {
	return context.WithoutCancel(t.Context())
}

func fixtureFiles() map[string][]byte {
	return map[string][]byte{
		".gitignore":       []byte(".theora/\n"),
		"base.txt":         []byte("base\n"),
		"go.mod":           []byte("module example.org/project\n"),
		"theora.gate.json": []byte(gateFile(gateArgs("pass"))),
	}
}

// Never invokes the gate executor; an unknown script fails rather than passing.
type scriptGate struct{}

// Gate doubles for definitions without a prepare step fail if the engine still asks for one.
func unexpectedPrepare() ([]gate.CommandResult, func() error, error) {
	return nil, func() error { return nil }, errors.New("unexpected prepare execution")
}

func (scriptGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (scriptGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	report := gate.Report{Passed: true}
	for i, argv := range commands {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if opts.Observe != nil {
			opts.Observe(gate.Progress{Step: i + 1, Steps: len(commands), Argv: argv})
		}
		var option gate.CommandOptions
		if i < len(opts.CommandOptions) {
			option = opts.CommandOptions[i]
		}
		cwd := dir
		if option.Dir != "" {
			cwd = option.Dir
		}
		command, err := scriptCommand(cwd, argv)
		command.Label, command.ExpectFailure = option.Label, option.ExpectFailure
		err = gate.EvaluateCommand(&command, err == nil, ctx.Err(), err)
		report.Commands = append(report.Commands, command)
		if opts.Observe != nil {
			opts.Observe(gate.Progress{Step: i + 1, Steps: len(commands), Argv: argv, Result: &command})
		}
		if err != nil {
			report.Passed = false
			return report, err
		}
	}
	return report, nil
}

func (g *fakeGitBound) BaseCheckCommit(ctx context.Context, candidate, base string, paths []string) (string, error) {
	err := g.begin(ctx, "BaseCheckCommit", candidate, base, paths)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	after, ok := g.state.commits[candidate]
	if !ok {
		return "", errors.New("unknown candidate commit")
	}
	before, ok := g.state.commits[base]
	if !ok {
		return "", errors.New("unknown base commit")
	}
	files := fakeClone(after.files)
	for _, path := range paths {
		delete(files, path)
		if data, ok := before.files[path]; ok {
			files[path] = data
		}
	}
	return g.state.commit([]string{candidate}, files), nil
}

func scriptCommand(dir string, argv []string) (gate.CommandResult, error) {
	r := gate.CommandResult{Argv: argv}
	if len(argv) < 2 || (argv[0] != "fixture" && argv[0] != "./fixture") {
		return r, fmt.Errorf("unexpected gate argv: %v", argv)
	}
	switch argv[1] {
	case "pass":
		r.Stdout = []byte("gate passed\n")
	case "fail":
		r.ExitCode = 1
		r.Stderr = []byte("scripted gate failure\n")
	case "content":
		if len(argv) == 5 {
			test, err := os.ReadFile(filepath.Join(dir, argv[4]))
			if err != nil {
				return r, err
			}
			if string(test) != "new regression\n" {
				return r, fmt.Errorf("regression source changed: %q", test)
			}
		}
		data, err := os.ReadFile(filepath.Join(dir, argv[2]))
		if err != nil {
			return r, err
		}
		if string(data) != argv[3] {
			r.ExitCode = 1
			r.Stderr = []byte("gate expected corrected content, got " + string(data))
		}
	case "large":
		data, err := os.ReadFile(filepath.Join(dir, argv[2]))
		if err != nil {
			return r, err
		}
		if string(data) != "fixed\n" {
			r.ExitCode = 1
			r.Stdout = []byte(strings.Repeat("x", 500000) + strings.Repeat("한", 10000))
			r.Stderr = []byte("large gate stderr\nlarge gate requires corrected content\n")
		}
	default:
		return r, fmt.Errorf("unknown gate script %q", argv[1])
	}
	return r, nil
}
