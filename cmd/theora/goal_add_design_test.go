package main

import (
	"context"
	"encoding/json"

	"fmt"

	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleGoalAddDesign(t *testing.T) {
	t.Parallel()
	for _, cli := range []bool{false, true} {
		t.Run(fmt.Sprint(cli), func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			design := "# Design\n\n설계 내용"
			for _, tc := range []struct {
				design any
				valid  bool
			}{{design, true}, {strings.Repeat("x", 256*1024+1), false}, {17, false}} {
				body, err := json.Marshal(map[string]any{"id": "design-goal", "title": "Goal", "spec": "spec", "design": tc.design, "tasks": []any{map[string]any{"id": "t", "title": "Task", "spec": "spec", "touches": []string{"t.txt"}}}})
				if err != nil {
					t.Fatal(err)
				}
				if cli {
					path := filepath.Join(dir, "goal.json")
					writeTestFile(t, path, string(body))
					code, _, stderr := invoke(t, dir, "goal", "add", path)
					want := 2
					if tc.valid {
						want = 0
					}
					if code != want {
						t.Fatal(code, stderr)
					}
				} else {
					response := consolePost(h, "/goal/add", string(body))
					want := 400
					if tc.valid {
						want = 200
					}
					if response.Code != want {
						t.Fatal(response.Code, response.Body.String())
					}
				}
				goal, err := s.Goal(context.Background(), "design-goal")
				if err != nil || goal.Design != design {
					t.Fatal(goal, err)
				}
			}
		})
	}
}
