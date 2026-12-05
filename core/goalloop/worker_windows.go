package goalloop

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Worker interface {
	implement.Executor
	Close() error
}

type executor struct {
	Worker
	defaults map[string]string
}

func (e executor) Run(command, dir string, env map[string]string, timeout time.Duration) (sandbox.Result, error) {
	merged := maps.Clone(e.defaults)
	for key, value := range env {
		// The Windows environment is case-insensitive.
		merged[strings.ToUpper(key)] = value
	}
	return e.Worker.Run(command, dir, merged, timeout)
}

func shellDefaults(work, cache string) map[string]string {
	return map[string]string{
		"GOCACHE": filepath.Join(cache, "go-build"), "GOMODCACHE": filepath.Join(cache, "go-mod"),
		"NPM_CONFIG_CACHE": filepath.Join(cache, "npm"), "GOTMPDIR": cache, "TEMP": cache, "TMP": cache,
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "safe.directory", "GIT_CONFIG_VALUE_0": filepath.ToSlash(work),
	}
}

// Use only cmd builtins with a reconstructed, quoted literal argument. A
// reviewer never runs scripts, executables, command chains or redirections in
// the implementer's writable worker.
type reviewerTools struct{ executor }

var readCommand = regexp.MustCompile(`(?i)^(dir|type)([ \t]+/[bs]([ \t]+/[bs])?)?([ \t]+(.+))?$`)
var errReadOnly = errors.New("review is read-only: use read, dir [/b] [/s] [path], or type path")

func (e reviewerTools) Run(command, dir string, env map[string]string, timeout time.Duration) (sandbox.Result, error) {
	m := readCommand.FindStringSubmatch(strings.TrimSpace(command))
	if m == nil || len(env) != 0 || (dir != "" && !filepath.IsLocal(dir)) {
		return sandbox.Result{ExitCode: -1}, errReadOnly
	}
	path := m[5]
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	if strings.EqualFold(m[1], "type") && (path == "" || m[2] != "") {
		return sandbox.Result{ExitCode: -1}, errReadOnly
	}
	cmd := m[1] + m[2]
	if path != "" {
		if !filepath.IsLocal(path) || strings.ContainsAny(path, "\x00\r\n\"%!:&|<>^") {
			return sandbox.Result{ExitCode: -1}, errReadOnly
		}
		cmd += fmt.Sprintf(" \"%s\"", filepath.FromSlash(path))
	}
	return e.executor.Run(cmd, dir, nil, timeout)
}

func (reviewerTools) WriteFile(string, []byte) error    { return errReadOnly }
func (reviewerTools) Edit(string, string, string) error { return errReadOnly }
