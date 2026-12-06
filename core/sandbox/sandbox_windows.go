// Package sandbox runs tool calls in a resident Windows srt worker.
package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Policy struct {
	AllowWrite, ReadOnly, DenyRead []string
	Private                        []string // Required unreadable paths, probed only by the worker.
}

type Env struct{ State, Cache string }

type Command struct {
	Line, Dir, OutputFile string
	Env                   map[string]string
	Timeout, Stall        time.Duration
}

const DefaultStall = 20 * time.Minute

type Result struct {
	Stdout, Stderr []byte
	Truncated      bool
	Exit           int
	Stopped        string
}

type request struct {
	ID, Target         uint64
	Limit              int64
	Op, Path, Old, New string
	Command
	Folders          Env
	Data             []byte
	Argv             []string
	Secrets, Private []string
}

type response struct {
	ID uint64
	Result
	Data  []byte
	Error string
	Path  string
	Done  bool
}

type Worker struct {
	input   *os.File
	cancel  context.CancelFunc
	done    chan struct{}
	err     error // published by closing done
	writeMu sync.Mutex
	next    atomic.Uint64
	mu      sync.Mutex
	pending map[uint64]chan response
	broken  error
}

//go:embed launch.mjs
var launcher string

// Start launches the trusted, prebuilt worker executable under srt. Policy
// paths are absolute, and dir is the base for relative tool paths. ctx owns
// the lifetime of the session. Call Close to release it.
func Start(ctx context.Context, executable, dir string, policy Policy, env Env) (*Worker, error) {
	if err := env.validate(policy); err != nil {
		return nil, err
	}
	secrets, err := policy.secretPaths(executable, dir)
	if err != nil {
		return nil, err
	}

	shim, err := exec.LookPath("srt.cmd")
	if err != nil {
		return nil, err
	}
	index := filepath.Join(filepath.Dir(shim), "node_modules", "@anthropic-ai", "sandbox-runtime", "dist", "index.js")
	return startWithPorts(ctx, func(low, high int) (*Worker, error) {
		return start(ctx, executable, dir, policy, env, index, secrets, low, high)
	})
}

func start(ctx context.Context, executable, dir string, policy Policy, env Env, index string, secrets []string, low, high int) (*Worker, error) {
	input, err := requestPipe(true)
	if err != nil {
		return nil, err
	}
	// The worker usually lives under the user's home, which the sandbox account
	// cannot read. Grant read on that one file only, never its directory.
	settings, err := json.Marshal(map[string]any{
		"filesystem": map[string][]string{
			"allowWrite": append([]string{}, policy.AllowWrite...), "denyRead": append([]string{}, policy.DenyRead...),
			"allowRead": append([]string{executable}, policy.ReadOnly...), "denyWrite": append([]string{}, policy.ReadOnly...),
		},
		// Loopback is open so that stdio MCP servers and test servers can use
		// local sockets; srt-win must be installed with --allow-loopback to match.
		"network": map[string]any{"allowedDomains": []string{}, "deniedDomains": []string{}, "allowLocalBinding": true},
		"windows": map[string][]int{"proxyPortRange": {low, high}},
	})
	if err != nil {
		input.Close()
		return nil, err
	}
	cmd := exec.Command("node.exe", "--input-type=module", "--eval", launcher, "--", index, fmt.Sprintf(`"%s" %s`, executable, input.Name()))
	cmd.Stdin = bytes.NewReader(settings)
	cmd.Dir = filepath.Dir(cmd.Path) // keep the host runtime out of the worktree
	return launchWorker(ctx, input, cmd, request{Op: "init", Command: Command{Dir: dir}, Folders: env, Secrets: secrets, Private: policy.Private})
}

func launchWorker(ctx context.Context, input *os.File, cmd *exec.Cmd, init request) (*Worker, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = writer, &stderr
	ctx, cancel := context.WithCancel(ctx)
	w := &Worker{input: input, cancel: cancel, done: make(chan struct{}), pending: make(map[uint64]chan response)}
	decoder := json.NewDecoder(reader)
	if init.Op == "init" {
		liveSRT.Add(1)
	}
	go func() {
		err := runJob(ctx, cmd)
		if init.Op == "init" {
			liveSRT.Add(-1)
			if err != nil {
				err = fmt.Errorf("srt: %w: %s", err, strings.TrimSpace(stderr.String()))
				if strings.Contains(stderr.String(), "wfp_loopback_mismatch") {
					err = fmt.Errorf("%w\nsrt-win을 --allow-loopback으로 다시 설치해야 함 (관리자 승인 한 번): srt windows-install --allow-loopback --force", err)
				}
			}
		} else if err != nil {
			err = fmt.Errorf("대화 워커: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
		w.err = err
		writer.Close()
		input.Close()
		close(w.done)
	}()
	// The worker announces that it opened the pipe before our first write.
	var ready string
	if err := decoder.Decode(&ready); err != nil || ready != "ready" {
		reader.Close()
		return nil, errors.Join(fmt.Errorf("worker handshake %q", ready), err, w.Close())
	}
	go w.receive(decoder, reader)
	if _, err := w.call(init); err != nil {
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
	for _, paths := range [][]string{policy.AllowWrite, policy.ReadOnly, policy.DenyRead, policy.Private} {
		for _, path := range paths {
			if !filepath.IsAbs(path) || strings.ContainsAny(path, "*?") {
				return nil, fmt.Errorf("expected a literal absolute policy path: %q", path)
			}
		}
	}
	// A denied ancestor can mask a missing leaf in the sandbox.
	for _, path := range policy.Private {
		if _, err := os.Stat(path); err != nil {
			return nil, err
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

func sandboxPipeACL() (string, error) {
	computer, err := os.Hostname()
	if err != nil {
		return "", err
	}
	sid, _, _, err := windows.LookupSID("", computer+`\srt-sandbox`)
	if err != nil {
		return "", err
	}
	return "(A;;GR;;;" + sid.String() + ")", nil
}

func requestPipe(sandboxed bool) (*os.File, error) {
	acl := "D:P(A;;GA;;;OW)"
	if sandboxed {
		extra, err := sandboxPipeACL()
		if err != nil {
			return nil, err
		}
		acl += extra
	}
	sd, err := windows.SecurityDescriptorFromString(acl)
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

func (w *Worker) Close() error {
	w.input.Close() // EOF lets the worker stop every job and srt unwind its ACLs.
	<-w.done
	w.cancel()
	return w.err
}
