// Package sandbox runs tool calls in a resident Windows srt worker.
package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Policy struct {
	AllowWrite, ReadOnly, DenyRead, AllowedDomains []string
}

type Result struct {
	Stdout, Stderr []byte
	ExitCode       int
}

type request struct {
	Op, Dir, Path, Command, Old, New string
	Data                             []byte
	Env                              map[string]string
	Timeout                          time.Duration
	Secrets                          []string
}

type response struct {
	Result
	Data     []byte
	Error    string
	TimedOut bool
}

type Worker struct {
	input     *os.File
	stdout    *os.File
	output    *json.Decoder
	mu        sync.Mutex // one outstanding request, including its response
	broken    error
	cancel    context.CancelFunc
	done      chan struct{}
	err       error // published by closing done
	closeOnce sync.Once
}

// Start launches the trusted, prebuilt worker executable under srt. Policy
// paths are absolute, and dir is the base for relative tool paths. ctx owns
// the lifetime of the session. Call Close to release it.
func Start(ctx context.Context, executable, dir string, policy Policy) (*Worker, error) {
	secrets, err := policy.secretPaths(executable, dir)
	if err != nil {
		return nil, err
	}

	// Invoke the npm-installed srt CLI directly so the host never interprets
	// its arguments through the srt.cmd shell shim.
	shim, err := exec.LookPath("srt.cmd")
	if err != nil {
		return nil, err
	}
	cli := filepath.Join(filepath.Dir(shim), "node_modules", "@anthropic-ai", "sandbox-runtime", "dist", "cli.js")
	input, err := requestPipe()
	if err != nil {
		return nil, err
	}
	settings, err := os.CreateTemp("", "theora-srt-*.json")
	if err != nil {
		input.Close()
		return nil, err
	}
	defer os.Remove(settings.Name())
	// The worker usually lives under the user's home, which the sandbox account
	// cannot read. Grant read on that one file only, never its directory.
	settingsErr := json.NewEncoder(settings).Encode(map[string]any{
		"filesystem": map[string][]string{
			"allowWrite": append([]string{}, policy.AllowWrite...), "denyRead": append([]string{}, policy.DenyRead...),
			"allowRead": append([]string{executable}, policy.ReadOnly...), "denyWrite": append([]string{}, policy.ReadOnly...),
		},
		"network": map[string][]string{"allowedDomains": append([]string{}, policy.AllowedDomains...), "deniedDomains": {}},
	})
	if err := errors.Join(settingsErr, settings.Close()); err != nil {
		input.Close()
		return nil, err
	}
	cmd := exec.Command("node.exe", cli, "--settings", settings.Name(), "-c", fmt.Sprintf(`"%s" %s`, executable, input.Name()))
	cmd.Dir = filepath.Dir(cmd.Path) // keep the host runtime out of the worktree
	reader, writer, err := os.Pipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = writer, &stderr
	ctx, cancel := context.WithCancel(ctx)
	w := &Worker{input: input, stdout: reader, output: json.NewDecoder(reader), cancel: cancel, done: make(chan struct{})}
	go func() {
		err := runJob(ctx, cmd)
		if err != nil {
			err = fmt.Errorf("srt: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
		w.err = err
		writer.Close()
		input.Close()
		close(w.done)
	}()
	// The worker announces that it opened the pipe before our first write.
	var ready string
	if err := w.output.Decode(&ready); err != nil || ready != "ready" {
		return nil, errors.Join(fmt.Errorf("worker handshake %q", ready), err, w.Close())
	}
	if _, err := w.call(request{Op: "init", Dir: dir, Secrets: secrets}); err != nil {
		return nil, errors.Join(err, w.Close())
	}
	return w, nil
}

func (policy Policy) secretPaths(executable, dir string) ([]string, error) {
	if !filepath.IsAbs(executable) || strings.ContainsAny(executable, "%!\"\r\n") {
		return nil, fmt.Errorf("worker needs an absolute path representable in cmd.exe: %q", executable)
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("worker directory must be absolute: %q", dir)
	}
	for _, paths := range [][]string{policy.AllowWrite, policy.ReadOnly, policy.DenyRead} {
		for _, path := range paths {
			if !filepath.IsAbs(path) || strings.ContainsAny(path, "*?") {
				return nil, fmt.Errorf("expected a literal absolute policy path: %q", path)
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("user profile must be absolute: %q", home)
	}
	secrets := append([]string{}, policy.DenyRead...)
	for _, name := range []string{".theora", ".ssh", ".codex", ".claude", ".aws", ".azure", ".gnupg"} {
		secrets = append(secrets, filepath.Join(home, name))
	}
	return secrets, nil
}

func requestPipe() (*os.File, error) {
	computer, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	sid, _, _, err := windows.LookupSID("", computer+`\srt-sandbox`)
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;OW)(A;;GR;;;" + sid.String() + ")")
	if err != nil {
		return nil, err
	}
	name := `\\.\pipe\theora-` + rand.Text()
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateNamedPipe(path, windows.PIPE_ACCESS_OUTBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 65536, 0, 0, &sa)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}

func (w *Worker) call(req request) (response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var res response
	if w.broken != nil {
		return res, w.broken
	}
	err := json.NewEncoder(w.input).Encode(req)
	if err == nil {
		err = w.output.Decode(&res)
	}
	if err != nil {
		w.broken = fmt.Errorf("worker connection: %w", err)
		w.cancel()
		return res, w.broken
	}
	if res.TimedOut {
		return res, context.DeadlineExceeded
	}
	if res.Error != "" {
		return res, errors.New(res.Error)
	}
	return res, nil
}

// Run executes a cmd.exe command. A nonzero exit is reported in Result.
// An empty dir uses the worker directory. Zero timeout means no deadline.
func (w *Worker) Run(command, dir string, env map[string]string, timeout time.Duration) (Result, error) {
	res, err := w.call(request{Op: "run", Command: command, Dir: dir, Env: env, Timeout: timeout})
	return res.Result, err
}

func (w *Worker) ReadFile(path string) ([]byte, error) {
	res, err := w.call(request{Op: "read", Path: path})
	return res.Data, err
}

func (w *Worker) WriteFile(path string, data []byte) error {
	_, err := w.call(request{Op: "write", Path: path, Data: data})
	return err
}

func (w *Worker) Edit(path, old, replacement string) error {
	_, err := w.call(request{Op: "edit", Path: path, Old: old, New: replacement})
	return err
}

func (w *Worker) Close() error {
	w.closeOnce.Do(func() {
		// EOF lets srt unwind its ACL session normally. Killing it early can
		// leave grants behind, so wait however long that takes; the caller's
		// context still bounds it.
		w.input.Close()
		w.stdout.Close()
		<-w.done
		w.cancel()
	})
	return w.err
}
