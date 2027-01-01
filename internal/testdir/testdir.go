// Package testdir supplies temporary directories for isolated test homes.
package testdir

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// repoBase finds the test homes folder for packages two levels below the repository root.
// Only this package writes there, so a sweep never meets a person's files.
func repoBase() (string, error) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".theora", "testdirs"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	return root, nil
}

// baseDir checks once whether the scratch root can actually host private credential directories.
var baseDir = sync.OnceValues(func() (string, error) {
	root, err := repoBase()
	if err == nil {
		var probe string
		probe, err = os.MkdirTemp(root, "probe-")
		if err == nil {
			err = fileio.EnsurePrivateDirectory(filepath.Join(probe, "private"))
			if cleanErr := fileio.RemoveAll(probe); cleanErr != nil {
				return "", errors.Join(err, cleanErr)
			}
		}
	}
	if errors.Is(err, os.ErrPermission) || readOnlyFilesystem(err) {
		temp, err := profileTemp()
		if err != nil {
			return "", err
		}
		root = filepath.Join(temp, "theora-testdirs")
		return root, os.MkdirAll(root, 0700)
	}
	return root, err
})

// owner names this test process in its scratch directories. It is random rather than
// the PID: a sandbox's own PID namespace repeats PIDs and hides the processes outside it.
var owner = strings.ToLower(rand.Text()[:16])

// The sweep uses the prefix to identify directories of an exited test process.
var scratchPrefix = owner + "-"

// ownerOf reads the owner from a name this package makes, <owner>-<digits> for a
// directory and <owner>.lock for its lock; it refuses every other name.
func ownerOf(name string) (string, bool) {
	other, suffix, dir := strings.Cut(name, "-")
	if !dir {
		var lock bool
		if other, lock = strings.CutSuffix(name, ".lock"); !lock {
			return "", false
		}
		suffix = "0"
	}
	_, err := strconv.ParseUint(suffix, 10, 32)
	return other, err == nil && len(other) == 16 && strings.Trim(other, "abcdefghijklmnopqrstuvwxyz234567") == ""
}

// heldLock keeps this process's lock referenced: an unreachable lock file would be
// closed by its finalizer, releasing the lock while the process still runs.
var heldLock func() error

// start runs once, before this process makes its first directory. It takes the lock
// that marks this process's directories as in use, which the process keeps until it
// ends (the OS releases it then, even on a kill), and removes what ended processes
// left. Both happen under one sweep lock, so no sweep sees a lock file between its
// creation and its locking, and none removes a lock file another process is taking.
var start = sync.OnceValues(func() (lockErr, sweepErr error) {
	root, err := baseDir()
	if err == nil {
		err = endChildrenWithProcess()
	}
	if err != nil {
		return err, nil
	}
	// Like other lock files, it stays: waiting processes must all lock the same file.
	release, err := fileio.LockFile(context.Background(), filepath.Join(root, "sweep.lock"), true)
	if err != nil {
		return err, nil
	}
	lock := filepath.Join(root, owner+".lock")
	var ok bool
	heldLock, ok, lockErr = fileio.TryLockFile(lock)
	if lockErr == nil && !ok {
		lockErr = fmt.Errorf("another process holds the test folder lock: %s", lock)
	}
	if lockErr == nil {
		sweepErr = sweep(root)
	}
	return lockErr, errors.Join(sweepErr, release())
})

// Temp creates a scratch directory that its caller must remove, including on test failure.
func Temp() (string, error) {
	root, err := baseDir()
	if err == nil {
		err, _ = start()
	}
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(root, scratchPrefix)
}

// sweep removes the scratch directories of test processes that ended without their
// cleanups (a run stopped or killed midway). A process owns its directories while it
// holds its lock file, so only those whose lock can be taken go.
func sweep(root string) error {
	entries, err := os.ReadDir(root)
	errs := []error{err}
	seen := map[string]bool{owner: true}
	for _, e := range entries {
		if other, ok := ownerOf(e.Name()); ok && !seen[other] {
			seen[other] = true
			errs = append(errs, removeOwner(root, other, entries))
		}
	}
	return errors.Join(errs...)
}

// removeOwner removes another test process's directories, their srt write grants and its
// lock file if that process has ended, which taking its lock shows.
func removeOwner(root, other string, entries []os.DirEntry) error {
	lock := filepath.Join(root, other+".lock")
	release, ok, err := fileio.TryLockFile(lock)
	if err != nil || !ok {
		return err // still running
	}
	if ownerInUse(filepath.Join(root, other+"-")) {
		return release()
	}
	var errs []error
	var dirs []string
	for _, e := range entries {
		if o, ok := ownerOf(e.Name()); ok && o == other && strings.HasPrefix(e.Name(), other+"-") {
			dirs = append(dirs, filepath.Join(root, e.Name()))
		}
	}
	// Recover private temp contents before attempting host-side deletion.
	if err := sandbox.ForgetUnder(context.Background(), sandbox.DefaultStall, dirs...); err != nil && !errors.Is(err, exec.ErrNotFound) {
		return errors.Join(err, release())
	}
	for _, dir := range dirs {
		if err := releaseDrive(dir); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, fileio.RemoveAll(dir))
	}
	// Windows removes a file only once nobody holds it open.
	errs = append(errs, release(), os.Remove(lock))
	return errors.Join(errs...)
}

var reportLeftovers sync.Once
var dirsMu sync.Mutex
var testDirs = make(map[*testing.T][]string)

// New creates an isolated scratch directory and reports any removal failure at test cleanup.
func New(t *testing.T) string {
	t.Helper()
	dir, err := Temp()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := start(); err != nil {
		reportLeftovers.Do(func() { t.Errorf("지난 테스트 실행이 남긴 폴더를 지우지 못함: %v", err) })
	}
	// Register once, before Home and the fixtures register their process cleanups.
	// Each subtest owns its own directories, even when its parent called SRT.
	dirsMu.Lock()
	if len(testDirs[t]) == 0 {
		t.Cleanup(func() { cleanupDirs(t) })
	}
	testDirs[t] = append(testDirs[t], dir)
	dirsMu.Unlock()
	return dir
}

func cleanupDirs(t *testing.T) {
	t.Helper()
	dirsMu.Lock()
	dirs := testDirs[t]
	delete(testDirs, t)
	srt := usesSRT(t.Name())
	if !srt {
		for _, dir := range dirs {
			plainDirs[dir] = t.Name()
		}
	}
	dirsMu.Unlock()

	if srt {
		CheckGrants(t, dirs)
	}
	for _, dir := range slices.Backward(dirs) {
		if err := releaseDrive(dir); err != nil {
			t.Error(err)
			continue
		}
		if err := fileio.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	}
}

// Home creates independent application and profile roots with private storage for fixture credentials.
func Home(t *testing.T) (home, profile string) {
	t.Helper()
	home, profile = New(t), filepath.Join(New(t), "profile")
	if err := createProfile(profile); err != nil {
		t.Fatal(err)
	}
	// Wait before checking the home and the grants and removing this test's directories.
	t.Cleanup(func() {
		waitHomeProcesses(t, home)
		checkOwnPlaces(t, home, profile)
	})
	if _, err := taskloop.PrepareHome(home); err != nil {
		t.Fatal(err)
	}
	// The sandbox must be able to reach granted programs below the profile.
	// Only the credential trees need private permissions before any files exist.
	for _, name := range []string{".theora", ".theora/secrets", ".codex", ".claude"} {
		if err := fileio.EnsurePrivateDirectory(filepath.Join(profile, name)); err != nil {
			t.Fatal(err)
		}
	}
	return home, profile
}

// checkOwnPlaces fails for whatever Theora made in its home that a conversation's tools may write, other than what
// conversations are to keep there. A new place belongs in config.OwnPlaces.
func checkOwnPlaces(t *testing.T, home, profile string) {
	t.Helper()
	rules, err := permission.Load(home, profile)
	if err != nil {
		t.Error(err)
		return
	}
	for _, pattern := range []string{"*", "projects/*/*"} {
		places, err := filepath.Glob(filepath.Join(home, pattern))
		if err != nil {
			t.Error(err)
		}
		for _, place := range places {
			switch filepath.Base(place) {
			case "memory", "memory.md", "plugins", "projects", "skills", "theora-work":
				continue
			}
			if got := rules.Decide(permission.Place{}, "full", "write", place).Effect; got != "deny" {
				t.Errorf("a conversation's tools may write %s: %s", place, got)
			}
		}
	}
}

// Write creates the parent directories and writes a text fixture with private permissions.
func Write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func WriteJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	Write(t, path, string(data))
}

// WriteMCPServers saves servers that the person has turned on.
func WriteMCPServers(t *testing.T, home, profile string, servers map[string]config.MCPServer) {
	t.Helper()
	WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "mcp.json"), map[string]any{"servers": servers})
	WriteJSON(t, filepath.Join(home, "config", "turned-on.json"), map[string]any{"mcp": slices.Sorted(maps.Keys(servers))})
}

// Finish checks what the tests left and removes the installation that they shared. TestMain calls it once after them.
func Finish(installation string) error {
	return errors.Join(checkPlainGrants(), removeInstallation(installation))
}

// removeInstallation unlinks the built files by name before removing the seed repository.
// On Windows, a scanner can still hold an image after all test processes exit.
// Go's recursive unlinkat forces an image-section check even when DeleteFile succeeds.
func removeInstallation(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var cleanErr error
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			err = fileio.RemoveAll(path)
		} else {
			err = os.Remove(path)
		}
		cleanErr = errors.Join(cleanErr, err)
	}
	if cleanErr != nil {
		return cleanErr
	}
	return os.Remove(dir)
}

// WriteProgram writes a file that the test will run. A child forked while the file is open
// for writing keeps it open until it execs, and Linux refuses to run a file that is open for
// writing ("text file busy"), so no child of this process starts during the write.
func WriteProgram(path string, data []byte) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, data, 0700)
}

// CleanupBinary unlinks a test-built program before its containing directory is removed.
func CleanupBinary(t *testing.T, path string) {
	t.Helper()
	t.Cleanup(func() {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
	})
}
