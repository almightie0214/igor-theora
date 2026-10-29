package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func caseBuildGoRoot(t *testing.T) {
	for _, mode := range []string{"pass", "query_error", "query_exit", "query_stdout", "query_stderr"} {
		t.Run(mode, func(t *testing.T) { checkBuildGoRoot(t, mode) })
	}
}

func checkBuildGoRoot(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	f.commit(map[string]string{"go.mod": "module github.com/almightie0214/igor-theora\n"})
	f.e.deps.BinaryPath = filepath.Join(f.dir, "theora")
	root, queryCount, buildCount, versionCount := filepath.Join(f.dir, "selected toolchain"), 0, 0, 0
	f.e.deps.BuildCommand = func(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
		if reflect.DeepEqual(argv, []string{"go", "env", "GOROOT"}) {
			queryCount++
			if opts.GoRoot != nil || dir != f.dir || opts.Env["GOCACHE"] != filepath.Join(f.dir, "build-cache") {
				return gate.CommandResult{}, fmt.Errorf("query lost build environment or callback isolation")
			}
			r := gate.CommandResult{Stdout: []byte(root + "\n")}
			switch mode {
			case "query_error":
				return r, fmt.Errorf("query failed")
			case "query_exit":
				r.ExitCode = 1
			case "query_stdout":
				r.StdoutTruncated = true
			case "query_stderr":
				r.StderrTruncated = true
			}
			return r, nil
		}
		if opts.GoRoot == nil {
			return gate.CommandResult{}, fmt.Errorf("build lost Go root callback")
		}
		env := append(gate.Environment(opts.Env), "GOCACHE="+filepath.Join(f.dir, "build-cache"))
		selected, err := opts.GoRoot(ctx, dir, argv, env)
		if err != nil {
			return gate.CommandResult{}, err
		}
		if argv[0] == "go" {
			if selected != root || !strings.Contains(strings.Join(argv, " "), "BuildRevision="+f.base) {
				return gate.CommandResult{}, fmt.Errorf("build lost root or revision: %q %v", selected, argv)
			}
			buildCount++
		} else {
			if selected != "" {
				return gate.CommandResult{}, fmt.Errorf("Go toolchain injected into version command")
			}
			versionCount++
		}
		return gate.CommandResult{Stdout: []byte(f.base)}, nil
	}
	err := f.e.buildCommands(f.ctx, f.dir, f.base)
	failed := mode != "pass"
	if (err != nil) != failed || queryCount != 1 {
		t.Fatalf("build query result: %v query count=%d", err, queryCount)
	}
	want := 1
	if failed {
		want = 0
	}
	if buildCount != want || versionCount != want {
		t.Fatalf("query failure did not stop build/version: build=%d version=%d", buildCount, versionCount)
	}
}
