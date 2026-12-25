package sandbox

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/unix"
)

var profileSecrets = []string{".theora/secrets"}

func startPlatform(ctx context.Context, executable, dir string, policy Policy, env Env, index string, secrets []string) (*Worker, error) {
	// Start checked that the profile is absolute.
	home := env.Profile
	// Mask the installation as a whole, then let srt restore only the declared
	// worker, workspace and cache paths. Verify secrets even in this layout.
	policy.DenyRead = append(append([]string{}, secrets...), filepath.Join(home, ".theora"))
	policy.DenyRead = append(policy.DenyRead, policy.Private...)
	if err := os.MkdirAll(env.Cache, 0700); err != nil {
		return nil, err
	}
	return start(ctx, executable, dir, policy, env, index, secrets, map[string]any{"linux": map[string][]string{"allowEnv": {"LD_LIBRARY_PATH"}}})
}

// NodePath is the Node.js that runs srt.
func NodePath() string { return "node" }

// checkSandbox looks for the programs that srt isolates with.
func checkSandbox(context.Context) error {
	for _, name := range []string{"bwrap", "socat"} {
		if _, err := exec.LookPath(name); err != nil {
			return lang.Errorf("샌드박스에 필요한 %s가 없습니다: %w", name, err)
		}
	}
	return nil
}

func srtRuntimeDir() (string, error) {
	shim, err := exec.LookPath("theora-srt")
	if err != nil {
		return "", fmt.Errorf("srt: %w", err)
	}
	cli, err := filepath.EvalSymlinks(shim)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(filepath.Dir(cli))
	if _, err = os.Stat(filepath.Join(dir, "dist", "index.js")); err != nil {
		return "", fmt.Errorf("srt runtime for %s: %w", shim, err)
	}
	return dir, nil
}

func validExecutable(path string) bool { return filepath.IsAbs(path) && !strings.ContainsRune(path, 0) }
func workerCommand(executable, _ string) string {
	return "exec '" + strings.ReplaceAll(executable, "'", "'\\''") + "' -"
}

// Connect in the host before starting srt. The sandbox inherits only the
// connected socket as stdin; opening unrelated host sockets stays blocked.
type requestChannel struct {
	writer, reader *os.File
	name           string
}

func requestPipe(state string, _ bool) (*requestChannel, error) {
	if err := os.MkdirAll(state, 0700); err != nil {
		return nil, err
	}
	dir, err := os.Open(state)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	// sockaddr_un has a short path limit even when the state path is valid.
	addr := &net.UnixAddr{Net: "unix", Name: fmt.Sprintf("/proc/self/fd/%d/request-%s", dir.Fd(), rand.Text())}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	peer, err := net.DialUnix("unix", nil, addr)
	if err != nil {
		return nil, err
	}
	defer peer.Close()
	conn, err := ln.AcceptUnix()
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	w, err := peer.File()
	if err != nil {
		return nil, err
	}
	r, err := conn.File()
	if err != nil {
		w.Close()
		return nil, err
	}
	return &requestChannel{writer: w, reader: r, name: "-"}, nil
}

func (c *requestChannel) attach(cmd *exec.Cmd) {
	if cmd.Stdin == nil {
		cmd.Stdin = c.reader
	} else {
		cmd.ExtraFiles = []*os.File{c.reader}
	}
}

func (c *requestChannel) Close() error { return errors.Join(c.writer.Close(), c.reader.Close()) }
func openInput(name string) (*os.File, error) {
	if name != "-" {
		return nil, fmt.Errorf("unexpected worker input %q", name)
	}
	return os.Stdin, nil
}

// Bubblewrap hides a directory behind a fresh tmpfs and a file behind
// /dev/null. Reading either mask succeeds without exposing the original.
func checkUnreadable(paths []string, _ bool) error {
	null, err := os.Stat(os.DevNull)
	if err != nil {
		return err
	}
	for _, p := range paths {
		info, err := os.Stat(p)
		if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("cannot verify protected path %s: %w", p, err)
		}
		if os.SameFile(null, info) {
			continue
		}
		if info.IsDir() {
			var stat unix.Statfs_t
			if err := unix.Statfs(p, &stat); err != nil {
				return err
			}
			if stat.Type == unix.TMPFS_MAGIC {
				entries, err := os.ReadDir(p)
				if err != nil {
					return err
				}
				if len(entries) == 0 {
					continue
				}
			}
		}
		return fmt.Errorf("sandbox can read protected path %s", p)
	}
	return nil
}

// Keep the mode of existing scripts and private files across atomic replacements.
func writeWorkerFile(path string, data []byte) error {
	mode := os.FileMode(0600)
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() {
		mode = info.Mode().Perm()
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return fileio.WriteFile(path, data, mode)
}
