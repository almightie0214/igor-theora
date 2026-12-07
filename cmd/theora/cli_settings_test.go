package main_test

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// D41: what theora.json, language.json and THEORA_HOME say reaches the person running theora.
func TestCLISettingsFiles(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	id := c.add()
	c.fakeProvider("planner")
	config := filepath.Join(c.home, "config", "theora.json")
	raw, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	for setting, want := range map[string]string{
		`"compaction_percent":101`: "compaction_percent must be between 1 and 100",
		`"no_progress_minutes":-1`: "no_progress_minutes must be a nonnegative duration",
		// Too short to wait for any output: under a millisecond.
		`"no_progress_minutes":1e-6`: "no_progress_minutes must be a nonnegative duration",
	} {
		writeFile(t, config, "{"+setting+","+string(raw[1:]))
		c.fails(want, "run", id)
	}

	// The login callback port is taken, so login stops with a message in the configured language.
	if busy, err := net.Listen("tcp4", "127.0.0.1:1455"); err == nil {
		defer busy.Close()
	}
	// Like theora, the child reads the language through THEORA_HOME.
	childFails := func(want string, env []string, args ...string) {
		t.Helper()
		if out, err := cliStart(t, env, "", args...)(); err == nil || !strings.Contains(out, want) {
			t.Fatalf("%v: %s %v, want %s", args, out, err, want)
		}
	}
	env := placeEnv(c.home, c.profile)
	// A user profile that is not an absolute folder stops the command before it reads anything.
	childFails("user profile must be absolute", placeEnv(c.home, "profile"), "status")
	childFails("1455 포트를 쓰는 프로세스를 종료하라", env, "login", "codex")
	writeFile(t, filepath.Join(c.home, "config", "language.json"), `{"language":"en"}`)
	childFails("login listener: Stop the process using port 1455", env, "login", "codex")

	for _, value := range []string{"relative", ""} {
		childFails("THEORA_HOME must be absolute", append(placeEnv(c.home, c.profile), "THEORA_HOME="+value), "status")
	}

	// Without THEORA_HOME theora uses the folder above its bin folder, and outside one it says what to do.
	home := filepath.Join(c.home, "installed")
	exe := filepath.Join(home, "BiN", filepath.Base(os.Args[0]))
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, exe, string(data))
	if err := os.Chmod(exe, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ exe, want string }{{exe, "T-1 등록"}, {os.Args[0], "set THEORA_HOME or place the executable in <home>\\bin\\"}} {
		cmd := cliCommand(t.Context(), t, tc.exe, "", env, "task", "add", c.path)
		cmd.Env = slices.DeleteFunc(cmd.Env, func(v string) bool { return strings.HasPrefix(strings.ToUpper(v), "THEORA_HOME=") })
		if out, _ := cmd.CombinedOutput(); !strings.Contains(string(out), tc.want) {
			t.Fatalf("%s: %s", tc.exe, out)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "data", "theora.sqlite3")); err != nil {
		t.Fatal(err)
	}
}
