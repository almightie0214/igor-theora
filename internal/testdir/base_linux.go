package testdir

import (
	"bytes"
	"errors"
	"os"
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
	running, _ := homeProcesses([]byte("THEORA_HOME=" + prefix))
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
		running, commands := homeProcesses(marker)
		if len(running) == 0 {
			return
		}
		n, err := unix.Poll(running, 30000)
		for _, p := range running {
			if e := unix.Close(int(p.Fd)); e != nil {
				t.Error(e)
			}
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			t.Errorf("%d processes still use %s and none exited for 30s: %v\n%s", len(running), home, err, strings.Join(commands, "\n"))
			return
		}
	}
}

// homeProcesses opens a handle on every other live process whose environment has the marker.
// A process that cannot be read belongs to another account or has just ended. The command
// lines name the leftovers when the wait gives up.
func homeProcesses(marker []byte) (running []unix.PollFd, commands []string) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil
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
			command, _ := os.ReadFile("/proc/" + entry.Name() + "/cmdline")
			commands = append(commands, entry.Name()+" "+string(bytes.ReplaceAll(command, []byte{0}, []byte{32})))
		}
	}
	return running, commands
}

func releaseDrive(string) error { return nil }
