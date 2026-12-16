package testdir

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// readOnlyFilesystem identifies read-only mounts as unsuitable for test homes.
func readOnlyFilesystem(err error) bool { return errors.Is(err, unix.EROFS) }

// endChildrenWithProcess has no process-wide form on Linux: the fixtures that start
// long-lived children give each a parent-death signal (cmd/theora childCLI).
func endChildrenWithProcess() error { return nil }

func createProfile(path string) error { return os.Mkdir(path, 0700) }

// profileTemp returns the user's temporary directory on Linux.
func profileTemp() (string, error) { return os.TempDir(), nil }

// A detached watcher can still use the dead test owner's home. Leave the
// entire owner (including the profile and repositories) for a later sweep.
func ownerInUse(prefix string) bool {
	running, _, _ := homeProcesses([]byte("THEORA_HOME=" + prefix))
	for _, p := range running {
		unix.Close(int(p.Fd))
	}
	return len(running) > 0
}

// waitHomeProcesses blocks until no process started for this Theora home is left. A Task run
// is detached from its console and keeps writing under the home after the console exits,
// and a directory that is still gaining files cannot be removed. The product starts every
// run with THEORA_HOME set, which is what identifies them here.
func waitHomeProcesses(t *testing.T, home string) {
	t.Helper()
	marker := []byte("THEORA_HOME=" + home + "\x00")
	for {
		running, pids, commands := homeProcesses(marker)
		if len(running) == 0 {
			return
		}
		n, err := waitHomeExit(running, pids)
		for _, p := range running {
			if e := unix.Close(int(p.Fd)); e != nil {
				t.Error(e)
			}
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			t.Errorf("%d processes still use %s and no exit or I/O for 30s: %v\n%s", len(running), home, err, strings.Join(commands, "\n"))
			return
		}
	}
}

func waitHomeExit(running []unix.PollFd, pids []string) (int, error) {
	previous, err := ProcessTreeIO(pids...)
	if err != nil {
		return 0, err
	}
	for {
		n, pollErr := unix.Poll(running, 30000)
		if n != 0 || pollErr != nil {
			return n, pollErr
		}
		now, err := ProcessTreeIO(pids...)
		if err != nil || now == previous {
			return 0, err
		}
		previous = now
	}
}

// homeProcesses opens a handle on every other live process whose environment has the marker.
// A process that cannot be read belongs to another account or has just ended. The command
// lines name the leftovers when the wait gives up.
func homeProcesses(marker []byte) (running []unix.PollFd, pids, commands []string) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil, nil
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		env, err := os.ReadFile("/proc/" + entry.Name() + "/environ")
		if err != nil || !bytes.HasPrefix(env, marker) && !bytes.Contains(env, append([]byte{0}, marker...)) {
			continue
		}
		if fd, err := unix.PidfdOpen(pid, 0); err == nil {
			running = append(running, unix.PollFd{Fd: int32(fd), Events: unix.POLLIN})
			pids = append(pids, entry.Name())
			command, _ := os.ReadFile("/proc/" + entry.Name() + "/cmdline")
			commands = append(commands, entry.Name()+" "+string(bytes.ReplaceAll(command, []byte{0}, []byte{32})))
		}
	}
	return running, pids, commands
}

func releaseDrive(string) error { return nil }

// ProcessTreeIO sums the same transfer counters as the sandbox monitor.
// A child can belong to any thread and may enter a new session or group.
func ProcessTreeIO(roots ...string) (uint64, error) {
	var total uint64
	seen := make(map[string]bool)
	queue := roots
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		dir := "/proc/" + pid
		data, err := procFile(dir + "/io")
		if err != nil {
			return 0, err
		}
		for line := range strings.SplitSeq(data, "\n") {
			key, value, _ := strings.Cut(line, ": ")
			if key == "rchar" || key == "wchar" {
				n, err := strconv.ParseUint(value, 10, 64)
				if err != nil {
					return 0, err
				}
				total += n
			}
		}
		children, err := ChildPIDs(pid)
		if err != nil {
			return 0, err
		}
		queue = append(queue, children...)
	}
	return total, nil
}

// ChildPIDs includes children created by any thread in the process.
func ChildPIDs(pid string) ([]string, error) {
	lists, err := filepath.Glob("/proc/" + pid + "/task/*/children")
	if err != nil {
		return nil, err
	}
	var pids []string
	for _, list := range lists {
		children, err := procFile(list)
		if err != nil {
			return nil, err
		}
		pids = append(pids, strings.Fields(children)...)
	}
	return pids, nil
}

// Processes may exit or temporarily lose access to their I/O data at exec.
func procFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) || errors.Is(err, os.ErrPermission) {
		return "", nil
	}
	return string(data), err
}
