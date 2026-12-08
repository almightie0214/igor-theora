package taskloop_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func testShell(ctx context.Context, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /v:off /s /c "` + line + `"`}
	return cmd
}

func linkDirectory(t *testing.T, repo, outside string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", "mklink", "/j", "linked", outside)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("junction fixture: %v: %s", err, out)
	}
}

func checkPrivateHome(t *testing.T, home string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	want, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config", "data", "projects"} {
		sd, err := windows.GetNamedSecurityInfo(filepath.Join(home, name), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if sd.String() != want.String() {
			t.Errorf("%s DACL = %s, want %s", name, sd, want)
		}
	}
}

func TestWorkspaceCleanupFailure(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	p.turns = []codex.Response{reply(write("result", "candidate"), report("done", "ready")), reply(report("done", "pass"))}
	start := o.StartWorker
	var locked string
	o.StartWorker = func(ctx context.Context, exe, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		if filepath.Base(dir) == "work" && locked == "" {
			locked = filepath.Join(env.Cache, "held-open")
			f, err := os.Create(locked)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
		}
		return start(ctx, exe, dir, policy, env)
	}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || git(t, g.Repo, "rev-parse", g.Base) != res.Commit {
		t.Fatalf("export: %+v, %v", res, err)
	}
	saved := evidence(t, res.Dir, "result.json")
	if !strings.Contains(res.CleanupError, locked) || !strings.Contains(progress.String(), res.CleanupError) ||
		saved["cleanup_error"] != res.CleanupError || saved["reason"] != res.Reason || saved["commit"] != res.Commit {
		t.Fatalf("cleanup failure: %+v\n%s", saved, progress.String())
	}
}

func TestTaskSRTCleanupFailure(t *testing.T) {
	for _, name := range []string{"decision saved", "decision failed"} {
		t.Run(name, func(t *testing.T) {
			root := testdir.New(t)
			g, o, p := fixture(t, root)
			put(t, filepath.Join(root, "srt.cmd"), "")
			t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
			p.turns = []codex.Response{reply(write("result", "ready"), report("done", "ready")), reply(report("done", "pass"))}
			db := taskDB(t)
			if name == "decision failed" {
				_, err := db.Exec(`CREATE TRIGGER refuse_cleanup BEFORE INSERT ON decisions WHEN instr(NEW.reason, 'srt-win.exe')>0
					BEGIN SELECT RAISE(FAIL, 'cleanup decision unavailable'); END`)
				if err != nil {
					t.Fatal(err)
				}
			}
			var progress bytes.Buffer
			o.Progress = &progress
			res, err := run(t.Context(), g.ID, o)
			if err != nil || res.Reason != "passed" || res.Commit == "" || !strings.Contains(progress.String(), "srt-win.exe") {
				t.Fatalf("cleanup: %+v, %v\n%s", res, err, progress.String())
			}
			checkWorkspaceRemoved(t, progress.String(), o.Home)
			if name == "decision failed" {
				if !strings.Contains(res.CleanupError, "cleanup decision unavailable") || !strings.Contains(res.CleanupError, "srt-win.exe") {
					t.Fatal("missing cleanup errors:", res.CleanupError)
				}
				return
			}
			var reason string
			err = db.QueryRow("SELECT reason FROM decisions WHERE task_id=? AND kind='decision' AND actor='harness' AND instr(reason,'srt-win.exe')>0", g.ID).Scan(&reason)
			if err != nil || res.CleanupError != "" || !strings.Contains(reason, "srt-win.exe") || !strings.Contains(progress.String(), reason) {
				t.Fatalf("cleanup decision: %q, %v, cleanup_error=%q", reason, err, res.CleanupError)
			}
		})
	}
}

func TestLandingLocalFailureCanResume(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	for _, name := range []string{"a.txt", "z.txt"} {
		put(t, filepath.Join(g.Repo, name), "old")
	}
	git(t, g.Repo, "add", "a.txt", "z.txt")
	git(t, g.Repo, "commit", "-m", "files to update")
	base := git(t, g.Repo, "rev-parse", g.Base)
	path, err := windows.UTF16PtrFromString(filepath.Join(g.Repo, "z.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lock, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	p.turns = []codex.Response{reply(write("a.txt", "new"), write("z.txt", "new"), report("done", "ready")), reply(report("done", "pass"))}
	first, runErr := run(t.Context(), g.ID, o)
	if err := windows.CloseHandle(lock); err != nil {
		t.Fatal(err)
	}
	if first.Reason != "landing_failed" || git(t, g.Repo, "rev-parse", g.Base) != base || get(t, g.Repo, "a.txt") != "old" || get(t, g.Repo, "z.txt") != "old" || git(t, g.Repo, "status", "--porcelain") != "" {
		t.Fatalf("half-applied local update: %+v, %v", first, runErr)
	}
	empty := &script{}
	o.Orchestrator, o.Implementer, o.Reviewer = empty, empty, empty
	res := runPassed(t, g, o)
	if res.Commit != first.Commit || len(empty.requests) != 0 || get(t, g.Repo, "a.txt") != "new" || get(t, g.Repo, "z.txt") != "new" {
		t.Fatalf("local landing retry %+v -> %+v", first, res)
	}
}

// running reports whether any of pids still exists. The host cannot open
// the sandbox account's processes, so it lists them.
func running(pids []uint32, _ string) (bool, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snap)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if slices.Contains(pids, entry.ProcessID) {
			return true, nil
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		err = nil
	}
	return false, err
}
