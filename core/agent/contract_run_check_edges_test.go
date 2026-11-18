package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkJoinedExecutionReferences(t *testing.T) {
	bad := call("submit", `{"summary":"join","tests_run":["missing"]}`)
	bad.CallID = "bad"
	join := call("submit", `{"summary":"join","tests_run":["42/check"]}`)
	join.CallID = "join"
	end := roleEnd("implementer")
	end.CallID = "end"
	s, p := testSpec(t, response(bad), response(join), response(end))
	joins, checks, finalChecks := 0, 0, 0
	s.CheckTestsRun = func(_ context.Context, refs []string) error {
		checks++
		if len(refs) > 0 && refs[0] != "42/check" {
			return errors.New("unknown execution")
		}
		return nil
	}
	s.Join = func(context.Context) (string, error) {
		joins++
		if joins == 1 {
			return "lane join notice", nil
		}
		return "", nil
	}
	s.CheckSubmit = func() error {
		finalChecks++
		if joins != 2 {
			return errors.New("final check ran before joining")
		}
		return nil
	}
	events := cliEvents(&s)
	result, err := Run(t.Context(), s)
	if err != nil || result.Submit == nil || joins != 2 || checks != 3 || finalChecks != 1 || len(p.requests) != 3 {
		t.Fatalf("result=%+v err=%v joins=%d checks=%d", result, err, joins, checks)
	}
	if out := skillOutput(t, p.requests[1].Items, "bad"); !strings.Contains(out, "tool_error:") {
		t.Fatal(out)
	}
	if out := p.requests[2].Items[len(p.requests[2].Items)-1].Output; out != "lane join notice" {
		t.Fatal(out)
	}
	seen := map[string]bool{}
	for _, event := range *events {
		if event.Kind != ToolResult {
			continue
		}
		var value struct {
			ID      string `json:"call_id"`
			Checked bool   `json:"submit_checked"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
			t.Fatal(err)
		}
		seen[value.ID] = value.Checked
	}
	if !reflect.DeepEqual(seen, map[string]bool{"bad": false, "join": true, "end": true}) {
		t.Fatal(seen)
	}
}

func checkOpaqueRunIDs(t *testing.T) {
	for i, id := range []string{"check:1", "check/1", `check\1`, "check%1", "..", "한글\n# row", strings.Repeat("x", 300), strings.Repeat("x", 65408)} {
		t.Run(fmt.Sprintf("case-%d", i), func(t *testing.T) {
			item := call("run", `{"argv":["node","verify.mjs"]}`)
			item.CallID = id
			offset := 10000
			if len(id) > 1000 {
				offset = 1
			}
			query, _ := json.Marshal(map[string]any{"call_id": RunReference("42", id), "offset": offset, "limit": 10})
			s, p := testSpec(t, response(item), response(call("read_output", string(query))), response(roleEnd("implementer")))
			s.RunID, s.RunOutputDir = "42", t.TempDir()
			s.ReadOutput = func(ref string) (string, error) {
				if ref != RunReference("42", id) {
					return "", errors.New("wrong reference")
				}
				return ReadRunOutput(s.RunOutputDir, id)
			}
			s.ObserveRun = func(context.Context) func(context.Context) RunCheck {
				return func(context.Context) RunCheck { return RunCheck{} }
			}
			body := strings.Repeat("recorded line\n", 10000) + "LAST"
			if len(id) > 1000 {
				body = "LAST"
			}
			s.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
				return gate.CommandResult{Stdout: []byte(body)}, nil
			}}
			result, err := Run(t.Context(), s)
			if err != nil || result.Submit == nil {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			out := skillOutput(t, p.requests[1].Items, id)
			_, ref, _ := strings.Cut(out, "[exit 0]\n")
			run, call, err := ParseRunReference(ref)
			if err != nil || run != 42 || call != id || strings.ContainsAny(ref, "\n\r") {
				t.Fatalf("reference=%q call=%q err=%v", ref, call, err)
			}
			if len(body) > toolOutputLimit && !strings.Contains(out, fmt.Sprintf("full output: read_output %q", ref)) {
				t.Fatal("run guidance does not name its full output", out)
			}
			page := skillOutput(t, p.requests[2].Items, "read_output")
			if !strings.Contains(page, "LAST") || len(page) > toolOutputLimit {
				t.Fatalf("reference page=%q", page)
			}
			stored, err := ReadRunOutput(s.RunOutputDir, call)
			if err != nil || stored != body {
				t.Fatalf("output=%q err=%v", stored, err)
			}
		})
	}
}

func checkLogicalRunArgv(t *testing.T) {
	argv := []string{"node", "verify.mjs", "{tmp}", "{tools}/shared/main.txt"}
	for _, cli := range []bool{false, true} {
		t.Run(fmt.Sprint(cli), func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"argv": argv})
			first := response(call("run", string(raw)))
			first.Agent = cli
			s, _ := testSpec(t, first, response(roleEnd("implementer")))
			s.TempDir, s.AssetHome = t.TempDir(), t.TempDir()
			putSkillText(t, filepath.Join(s.AssetHome, "tools", "shared", "main.txt"), "tool")
			putSkillText(t, filepath.Join(s.AssetHome, "tools", "shared", "tool.json"), `{"name":"shared","description":"tool"}`)
			s.ObserveRun = func(context.Context) func(context.Context) RunCheck {
				return func(context.Context) RunCheck { return RunCheck{} }
			}
			var executed []string
			s.executor = &scriptedExecutor{run: func(_ context.Context, _ string, args []string, _ gate.Options) (gate.CommandResult, error) {
				executed = args
				return gate.CommandResult{}, nil
			}}
			events := cliEvents(&s)
			_, err := Run(t.Context(), s)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"node", "verify.mjs", s.TempDir, filepath.Join(s.AssetHome, "tools", "shared", "main.txt")}
			if !reflect.DeepEqual(executed, want) {
				t.Fatalf("executed=%q want=%q", executed, want)
			}
			found := false
			for _, event := range *events {
				if event.Kind != ToolResult {
					continue
				}
				var value struct {
					Check *RunCheck `json:"run_check"`
				}
				if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
					t.Fatal(err)
				}
				if value.Check != nil {
					found = true
					if !reflect.DeepEqual(value.Check.Argv, argv) {
						t.Fatalf("logical argv=%q", value.Check.Argv)
					}
				}
			}
			if !found {
				t.Fatal("missing command record")
			}
		})
	}
}
