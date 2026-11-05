package console

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestMain owns this immutable tree. Each scenario has its own Node process.
var consoleReadRoot string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "theora-console-modules-")
	if err != nil {
		panic(err)
	}
	consoleReadRoot = dir
	if err := PrepareModules(dir, "."); err != nil {
		_ = os.RemoveAll(dir)
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(dir); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func runConsoleBrowser(t *testing.T, dir, script string) {
	t.Helper()
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		child, cancel := context.WithDeadline(ctx, deadline.Add(-time.Until(deadline)/10))
		t.Cleanup(cancel)
		ctx = child
	}
	cmd := exec.CommandContext(ctx, "node", script)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
}

func writeTestFile(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleTables(t *testing.T) {
	t.Parallel()
	for _, script := range []string{"console_table_test.mjs", "console_table_views_test.mjs"} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			runConsoleBrowser(t, consoleReadRoot, script)
		})
	}
}

func TestConsoleNavigation(t *testing.T) {
	t.Parallel()
	runConsoleScenarios(t, consoleReadRoot, "console_route_", "console_panel_head_test.mjs", "console_toolbar_test.mjs")
}

func TestConsoleSettings(t *testing.T) {
	t.Parallel()
	runConsoleScenarios(t, consoleReadRoot, "console_account_")
}

func TestConsoleExecution(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_board_columns_test.mjs")
}

func TestConsoleGraph(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_graph_interaction_test.mjs")
}

func TestConsoleScreen(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_rows_test.mjs")
}

func TestConsoleChatDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_chat_test.mjs")
}

func TestConsoleEngineMenuJS(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_engine_menu_test.mjs")
}

func TestConsoleTaskQuestionDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_task_question_test.mjs")
}

func TestConsoleHumanQuestionDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_human_question_test.mjs")
}

func TestConsoleRetroStart(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_retro_start_test.mjs")
}

func TestConsoleDesignChoiceMarkDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_choice_mark_test.mjs")
}

func TestConsoleDesignUnreadDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_unread_test.mjs")
}

func TestConsoleCycleNoticeDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_cycle_notice_test.mjs")
}

func TestPortalLoginAccountActions(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "hive_login_test.mjs")
}

func TestConsoleDesignContinuedLog(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "continued_log_test.mjs")
}

func TestGoalRevertButton(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "goal_revert_test.mjs")
}

func consoleScenarioFiles(dir, prefix string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, "_test.mjs") {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no %s scenarios prepared in %s", prefix, dir)
	}
	return names, nil
}

func consoleScenarioList(dir, prefix string, extra ...string) ([]string, error) {
	names, err := consoleScenarioFiles(dir, prefix)
	if err != nil {
		return nil, err
	}
	names = append(names, extra...)
	seen := make(map[string]bool)
	for _, name := range names {
		key := filepath.Clean(name)
		if seen[key] {
			return nil, fmt.Errorf("duplicate console scenario: %s", name)
		}
		seen[key] = true
	}
	return names, nil
}

func runConsoleScenarios(t *testing.T, dir, prefix string, extra ...string) {
	t.Helper()
	names, err := consoleScenarioList(dir, prefix, extra...)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runConsoleBrowser(t, dir, name)
		})
	}
}

func TestConsoleScenarioFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"console_route_b_test.mjs", "console_route_a_test.mjs", "console_route_setup.mjs", "other_test.mjs"} {
		writeTestFile(t, filepath.Join(dir, name), "")
	}
	if err := os.Mkdir(filepath.Join(dir, "console_route_dir_test.mjs"), 0700); err != nil {
		t.Fatal(err)
	}
	want := []string{"console_route_a_test.mjs", "console_route_b_test.mjs", "panel_test.mjs"}
	names, err := consoleScenarioList(dir, "console_route_", "panel_test.mjs")
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatal(names, err)
	}
	for _, extra := range [][]string{{"./console_route_a_test.mjs"}, {"panel_test.mjs", "panel_test.mjs"}} {
		if names, err := consoleScenarioList(dir, "console_route_", extra...); err == nil || names != nil || !strings.Contains(err.Error(), "duplicate console scenario") {
			t.Fatal("duplicate execution list accepted", names, err)
		}
	}
	for _, input := range []struct{ dir, prefix string }{{dir, "missing_"}, {filepath.Join(dir, "absent"), "console_route_"}} {
		if names, err := consoleScenarioList(input.dir, input.prefix); err == nil || names != nil {
			t.Fatal("missing scenarios accepted", names, err)
		}
	}
}
