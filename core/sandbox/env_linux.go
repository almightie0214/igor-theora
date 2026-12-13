package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// ShellName is the interpreter used for worker commands.
const ShellName = "/bin/sh"

var statePaths = map[string]string{"HOME": ".", "TMPDIR": "temp", "XDG_CONFIG_HOME": "config", "XDG_CACHE_HOME": "cache", "XDG_DATA_HOME": "data", "XDG_STATE_HOME": "state"}
var hostEnv map[string]string

func envKey(key string) string       { return key }
func normalizedRoot(p string) string { return filepath.Clean(p) }
func underRoot(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

func shellCommand(line string) (*exec.Cmd, error) { return exec.Command(ShellName, "-c", line), nil }
func childVariables(vars map[string]string) (map[string]string, error) {
	cmd := exec.Command("/usr/bin/env", "-0")
	cmd.Env, _ = childEnv(vars, nil)
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("child environment probe: %w", err)
	}
	actual := map[string]string{}
	for pair := range strings.SplitSeq(string(data), "\x00") {
		k, v, _ := strings.Cut(pair, "=")
		actual[k] = v
	}
	return actual, nil
}

// srt on Linux starts its children as this user. Do not pass the host
// environment (in particular provider tokens) into the namespace.
func launcherEnv() []string {
	env := []string{}
	for _, k := range []string{"HOME", "PATH", "LANG", "LC_ALL", "LD_LIBRARY_PATH", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"} {
		if value, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+value)
		}
	}
	return env
}

func stateParentID(f *os.File) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0077 != 0 {
		return "", os.ErrPermission
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}
