package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunToolUsesTempDir(t *testing.T) {
	t.Parallel()
	for _, exit := range []string{"0", "7"} {
		t.Run(exit, func(t *testing.T) {
			t.Parallel()
			argv := []string{os.Args[0], "-test.run=^TestRunTempProcess$", "--", exit}
			args, err := json.Marshal(map[string]any{"argv": argv})
			if err != nil {
				t.Fatal(err)
			}
			s, p := testSpec(t, response(call("run", string(args))), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			s.TempDir = filepath.Join(t.TempDir(), "run-temp")
			s.RunAllow = [][]string{argv}
			p.before = func() {
				if info, err := os.Stat(s.TempDir); err != nil || !info.IsDir() {
					t.Fatalf("agent temp absent during Run: %v", err)
				}
				if len(p.requests) == 2 {
					want, _ := json.Marshal(map[string]string{"TMP": s.TempDir, "TEMP": s.TempDir, "TMPDIR": s.TempDir})
					out := p.requests[1].Items[len(p.requests[1].Items)-1].Output
					env, tail, found := strings.Cut(out, "\n\n")
					if !found || env != string(want) || !strings.HasPrefix(tail, "[exit "+exit+"]") {
						t.Fatalf("child env and exit output=%q want env=%s", out, want)
					}
					if exit == "0" && tail != "[exit 0]" || exit == "7" && !strings.Contains(tail, "exit status 7") {
						t.Fatalf("unexpected child exit result: %q", tail)
					}
					if data, err := os.ReadFile(filepath.Join(s.TempDir, "child.txt")); err != nil || string(data) != "temporary" {
						t.Fatalf("child file=%q error=%v", data, err)
					}
				}
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "submit" || len(p.requests) != 2 {
				t.Fatalf("result=%+v err=%v requests=%d", r, err, len(p.requests))
			}
			if _, err := os.Stat(s.TempDir); !os.IsNotExist(err) {
				t.Fatalf("agent temp remains after Run: %v", err)
			}
		})
	}
}

func TestRunTempProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" || i+1 >= len(os.Args) {
			continue
		}
		env := map[string]string{}
		for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
			env[key] = os.Getenv(key)
		}
		if err := os.WriteFile(filepath.Join(env["TMP"], "child.txt"), []byte("temporary"), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(9)
		}
		if err := json.NewEncoder(os.Stdout).Encode(env); err != nil {
			os.Exit(9)
		}
		if os.Args[i+1] == "7" {
			os.Exit(7)
		}
		os.Exit(0)
	}
}

func TestAgentRunTempFailurePaths(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"invalid", "provider", "canceled", "creation"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s, p := testSpec(t)
			s.TempDir = filepath.Join(t.TempDir(), "run-temp")
			ctx := context.Background()
			switch mode {
			case "invalid":
				s.Role = "invalid"
			case "provider":
				p.err = errors.New("provider failed")
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "creation":
				if err := os.WriteFile(s.TempDir, []byte("block creation"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Run(ctx, s)
			if err == nil {
				t.Fatal("expected run error")
			}
			if mode == "creation" {
				var failure *RunError
				if !errors.As(err, &failure) || failure.Failure != "internal_error" || !strings.Contains(err.Error(), "create agent run temp") || len(p.requests) != 0 {
					t.Fatalf("creation error=%v requests=%d", err, len(p.requests))
				}
				return
			}
			if _, err := os.Stat(s.TempDir); !os.IsNotExist(err) {
				t.Fatalf("agent temp remains after %s: %v", mode, err)
			}
		})
	}
}
