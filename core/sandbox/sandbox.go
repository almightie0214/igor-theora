// Package sandbox runs tool calls in a resident srt worker.
package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

// Policy grants reads on ReadOnly paths. Keep them disjoint from AllowWrite roots.
// DenyWrite keeps paths inside AllowWrite roots unwritable.
type Policy struct {
	Stall                                                  time.Duration
	Network                                                networkPolicy
	AllowWrite, AllowCreate, ReadOnly, DenyRead, DenyWrite []string
	Private                                                []string // Required protected paths verified at startup.
}

type Env struct {
	State, Cache string
	// Profile is the user profile whose secrets the worker must not read. It stays on the host.
	Home, Profile string `json:"-"`
}

type Command struct {
	Line, Dir, OutputFile string
	Env                   map[string]string
	Timeout, Stall        time.Duration
}

const DefaultStall = 20 * time.Minute

// StopText says in words why the worker stopped a command.
func StopText(stopped string) string {
	switch stopped {
	case "stalled":
		return "출력·입출력 없이 멈춤"
	case "timeout":
		return "시간 제한에 걸림"
	case "canceled":
		return "취소됨"
	case "closed":
		return "세션이 끝나 멈춤"
	}
	return stopped
}

// Outcome is an exit code, with the reason the worker stopped the command.
func Outcome(exit int, stopped string) string {
	if stopped == "" {
		return fmt.Sprintf("exit %d", exit)
	}
	return fmt.Sprintf("exit %d, %s", exit, StopText(stopped))
}

type Result struct {
	Stdout, Stderr []byte
	Truncated      bool
	Exit           int
	Stopped        string
	Note           string `json:",omitempty"` // facts about the run that are not output: where it ran, blocked connections, leftover children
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
	Finished uint64 `json:",omitzero"`
	Printed  uint64 `json:",omitzero"` // the background command whose output Data carries
	ID       uint64
	Result
	Data  []byte
	Error string
	Path  string
	Done  bool
}

type Worker struct {
	WriteWarning            error // startup warning for the conversation that initiated this grant
	ready, closing, aborted chan struct{}
	abortErr                error
	transferred             atomic.Uint64
	closingOnce             sync.Once
	Note                    string
	commands                map[uint64]*runningCommand
	input                   *os.File
	cancel                  context.CancelFunc
	done                    chan struct{}
	err                     error // published by closing done
	writeMu                 sync.Mutex
	next                    atomic.Uint64
	mu                      sync.Mutex
	pending                 map[uint64]chan response
	broken                  error
	finished                func(uint64, Result) // set by OnFinish
	printed                 func(uint64, []byte) // set by OnOutput
}

//go:embed launch.mjs
var launcher string

// Start launches the trusted, prebuilt worker executable under srt. Policy
// paths are absolute, and dir is the base for relative tool paths. ctx owns
// the lifetime of the session. Call Close to release it.
func Start(ctx context.Context, executable, dir string, policy Policy, env Env) (*Worker, error) {
	root, err := policy.protectState(env)
	if err != nil {
		return nil, err
	}
	if root != nil {
		defer root.Close()
	}
	secrets, err := policy.secretPaths(executable, dir, env.Profile)
	if err != nil {
		return nil, err
	}

	note, err := policy.profilePrograms(env.Profile, secrets)
	if err != nil {
		return nil, err
	}
	if err := env.validate(policy); err != nil {
		return nil, err
	}
	runtimeDir, err := srtRuntimeDir()
	if err != nil {
		return nil, err
	}
	index := filepath.Join(runtimeDir, "dist", "index.js")
	if root != nil {
		if err = VerifyStatePath(root); err != nil {
			return nil, err
		}
	}
	w, err := startPlatform(ctx, executable, dir, policy, env, index, secrets)
	if err != nil && ctx.Err() == nil {
		return nil, runtimeFailure(runtimeDir, err)
	}
	if err == nil && root != nil {
		if check := VerifyStatePath(root); check != nil {
			return nil, errors.Join(check, w.Close())
		}
	}
	if err == nil {
		w.Note = note
	}
	return w, err
}

//go:embed srt-version.txt
var supportedRuntime string

var errWarningProtocol = errors.New("샌드박스 포크의 쓰기 제한 안내 형식이 맞지 않습니다")

// Only an actual protocol mismatch can prompt an upgrade. Never gate
// startup or cleanup on metadata or replace an unrelated failure.
func runtimeFailure(dir string, cause error) error {
	if !errors.Is(cause, errWarningProtocol) {
		return cause
	}
	supported := strings.TrimSpace(supportedRuntime)
	var pkg struct{ Version string }
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || json.Unmarshal(data, &pkg) != nil {
		return cause
	}
	prefix, rev, ok := strings.Cut(supported, "-theora.")
	got, match := strings.CutPrefix(pkg.Version, prefix+"-theora.")
	installed, e1 := strconv.ParseUint(got, 10, 64)
	required, e2 := strconv.ParseUint(rev, 10, 64)
	if !ok || !match || e1 != nil || e2 != nil || installed >= required {
		return cause
	}
	return fmt.Errorf("설치된 Theora용 샌드박스 포크 %s에서는 쓰기 제한 안내를 받을 수 없습니다. 이 엔진에 맞는 %s를 설치하세요. 원래 오류: %w", pkg.Version, supported, cause)
}

func start(ctx context.Context, executable, dir string, policy Policy, env Env, index string, secrets []string, config map[string]any) (*Worker, error) {
	input, err := requestPipe(env.State, true)
	if err != nil {
		return nil, err
	}
	// The worker usually lives under the user's home, which the sandbox account
	// cannot read. Grant read on that one file only, never its directory.
	config["filesystem"] = map[string][]string{
		"allowWrite": append([]string{}, policy.AllowWrite...), "denyRead": append([]string{}, policy.DenyRead...),
		"allowCreate": append([]string{}, policy.AllowCreate...),
		"allowRead":   append([]string{executable}, policy.ReadOnly...), "denyWrite": append([]string{}, policy.DenyWrite...),
	}
	config["network"] = map[string]any{"allowedDomains": []string{}, "deniedDomains": []string{}, "allowLocalBinding": true}
	prefix := "THEORA-" + rand.Text() + " "
	settings, err := json.Marshal(map[string]any{"config": config, "prefix": prefix})
	if err != nil {
		input.Close()
		return nil, err
	}
	cmd := exec.Command("node", "--input-type=module", "--eval", launcher, "--", index, workerCommand(executable, input.name))

	cmd.Env = launcherEnv()
	cmd.Dir = filepath.Dir(cmd.Path) // keep the host runtime out of the worktree
	return launchWorker(ctx, input, cmd, request{Op: "init", Command: Command{Dir: dir, Stall: policy.Stall}, Folders: env, Secrets: secrets, Private: policy.Private}, settings, prefix, policy)
}

func loopbackError(err error) error {
	return fmt.Errorf("%w\nsrt-win을 --allow-loopback으로 다시 설치해야 함 (관리자 승인 한 번): theora-srt windows-install --allow-loopback --force", err)
}

func launcherError(err error, stderr string) error {
	failure := fmt.Errorf("srt: %w: %s", err, strings.TrimSpace(stderr))
	// srt-win exec can fail after initialization, before it starts the worker.
	if exit, ok := errors.AsType[exitStatus](err); ok && exit == 19 {
		for line := range strings.SplitSeq(stderr, "\n") {
			var detail struct{ Code string }
			if json.Unmarshal([]byte(line), &detail) == nil && detail.Code == "wfp_loopback_mismatch" {
				return loopbackError(failure)
			}
		}
	}
	return failure
}

func launchWorker(ctx context.Context, input *requestChannel, cmd *exec.Cmd, init request, settings []byte, prefix string, policy Policy) (*Worker, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = writer, &stderr
	life, end := context.WithCancelCause(ctx)
	cancel := func() { end(nil) }
	w := &Worker{ready: make(chan struct{}), closing: make(chan struct{}), aborted: make(chan struct{}), input: input.writer, cancel: cancel, done: make(chan struct{}), pending: make(map[uint64]chan response), commands: make(map[uint64]*runningCommand)}
	var replies, launcherIn *os.File
	var messages *launcherMessages
	var callbacks sync.WaitGroup
	if settings != nil {
		launcherIn, replies, err = os.Pipe()
		if err != nil {
			cancel()
			input.Close()
			reader.Close()
			writer.Close()
			return nil, err
		}
		cmd.Stdin = launcherIn
		messages = &launcherMessages{
			prefix: prefix, targets: requestedTargets(policy),
			answer: func(q networkQuery) { callbacks.Go(func() { w.answerNetwork(life, q, policy.Network, replies) }) },
		}
		cmd.Stderr = messages
		go func() {
			if _, err := replies.Write(append(settings, '\n')); err != nil {
				end(fmt.Errorf("srt 설정 전달: %w", err))
			}
		}()
	}
	input.attach(cmd)
	cmd.Stderr = countedStream{cmd.Stderr, &w.transferred}
	decoder := json.NewDecoder(io.TeeReader(reader, countedStream{io.Discard, &w.transferred}))
	go func() {
		err := w.runJob(life, cmd, init, reader)
		if ctx.Err() == nil { // a failure that ended the worker from here, not its owner
			err = errors.Join(err, context.Cause(life))
		}
		if messages != nil {
			cancel()
			launcherIn.Close()
			replies.Close()
			callbacks.Wait()
			stderr.Write(messages.diagnostic.Bytes())
			stderr.Write(messages.partial)
		}
		if init.Op == "init" {
			if err != nil {
				if messages.failure != nil {
					err = messages.failure
				} else {
					err = launcherError(err, stderr.String())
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
	// The worker announces that it opened the pipe before our first write. A start
	// cut short by ctx says so: the worker's own exit then carries no error.
	var ready string
	if settings != nil {
		err = w.readWarnings(decoder, messages.targets)
	}
	if err == nil {
		err = decoder.Decode(&ready)
	}
	if err != nil || ready != "ready" {
		reader.Close()
		if closeErr := w.Close(); closeErr != nil {
			if errors.Is(err, errWarningProtocol) {
				return nil, errors.Join(err, closeErr, ctx.Err())
			}
			return nil, errors.Join(closeErr, ctx.Err())
		}
		return nil, errors.Join(fmt.Errorf("worker handshake %q", ready), err, ctx.Err())
	}
	go w.receive(decoder, reader)
	if _, err := w.call(init); err != nil {
		return nil, errors.Join(w.Close(), err, ctx.Err())
	}
	close(w.ready)
	return w, nil
}

func (w *Worker) readWarnings(decoder *json.Decoder, targets grantTargets) error {
	var warnings []struct {
		Message string
		Denial  *deniedPath
	}
	if err := decoder.Decode(&warnings); err != nil {
		if _, mismatch := errors.AsType[*json.UnmarshalTypeError](err); mismatch {
			return fmt.Errorf("%w: %w", errWarningProtocol, err)
		}
		return err
	}
	var issues []error
	for _, warning := range warnings {
		if warning.Denial != nil {
			issues = append(issues, targets.failure(*warning.Denial))
		} else {
			issues = append(issues, errors.New(warning.Message))
		}
	}
	w.WriteWarning = errors.Join(issues...)
	return nil
}

func (policy Policy) secretPaths(executable, dir, home string) ([]string, error) {
	if !validExecutable(executable) {
		return nil, fmt.Errorf("worker needs an absolute executable path representable in the worker shell: %q", executable)
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("worker directory must be absolute: %q", dir)
	}
	for _, paths := range [][]string{policy.AllowWrite, policy.AllowCreate, policy.ReadOnly, policy.DenyRead, policy.DenyWrite, policy.Private} {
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
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("user profile must be absolute: %q", home)
	}
	secrets := append([]string{}, policy.DenyRead...)
	for _, name := range append(append(profileSecrets, ".codex", ".claude"), config.ProfileSecrets...) {
		secrets = append(secrets, filepath.Join(home, filepath.FromSlash(name)))
	}
	return secrets, nil
}

// BeginClose includes the final background output transfer in shutdown monitoring.
func (w *Worker) BeginClose() { w.closingOnce.Do(func() { close(w.closing) }) }

func (w *Worker) Close() error {
	w.BeginClose()
	w.input.Close()
	defer w.cancel()
	select {
	case <-w.done:
		return w.err
	case <-w.aborted:
		return w.abortErr
	}
}
