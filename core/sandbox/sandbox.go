// Package sandbox runs tool calls in a resident srt worker.
package sandbox

import (
	"bytes"
	"cmp"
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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Policy grants reads on ReadOnly paths. Keep them out of AllowWrite roots, which may lie inside them.
// DenyWrite keeps paths inside AllowWrite roots unwritable.
type Policy struct {
	Stall                                                  time.Duration
	Network                                                networkPolicy
	AllowWrite, AllowCreate, ReadOnly, DenyRead, DenyWrite []string
	Private                                                []string // Required protected paths verified at startup.
}

type Env struct {
	State, Cache string
	Temp         string // Fresh, empty Windows session directory outside all policy roots.
	// Profile is the user profile whose secrets the worker must not read. It stays on the host.
	Home, Profile string `json:"-"`
}

type Command struct {
	// Printed receives a foreground command's output as it prints it, without consuming the result.
	Printed func([]byte) `json:"-"`
	// Leave ends the wait for a foreground command, which then goes on as a background one. Left hears the number it has as
	// one before the worker can tell its end.
	Leave                        context.Context `json:"-"`
	Left                         func(id uint64) `json:"-"`
	Line, Dir, OutputFile, Stdin string
	Env                          map[string]string
	Timeout, Stall               time.Duration
}

const DefaultStall = 20 * time.Minute

// StopText says in words why the worker stopped a command.
func StopText(stopped string) error {
	switch stopped {
	case "":
		return nil
	case "stalled":
		return lang.Errorf("출력·입출력 없이 멈춤")
	case "timeout":
		return lang.Errorf("시간 제한에 걸림")
	case "canceled":
		return lang.Errorf("취소됨")
	case "closed":
		return lang.Errorf("세션이 끝나 멈춤")
	}
	return errors.New(stopped)
}

// Outcome is an exit code, with the reason the worker stopped the command.
func Outcome(exit int, stopped string) string {
	code := lang.Say("exit %d", exit)
	if stopped == "" {
		return code
	}
	return lang.Say("%s, %v", code, StopText(stopped))
}

type Result struct {
	Stdout, Stderr []byte
	Truncated      bool
	Exit           int
	Stopped        string
	Left           uint64 `json:",omitzero"`  // the number of a command that was left running, as Command.Leave says
	Note           string `json:",omitempty"` // facts about the run that are not output: where it ran, blocked connections, leftover children
}

type request struct {
	Language                lang.Language
	ID, Target              uint64
	Limit                   int64
	Op, Path, Pattern, Glob string
	First, Last             int
	ContextLines            int
	PrintOutput             bool `json:",omitempty"`
	Edits                   []Edit
	Command
	Folders          Env
	Data             []byte
	Argv             []string
	Secrets, Private []string
}

type response struct {
	Search   *SearchResult `json:",omitempty"`
	Pages    *PDFPages     `json:",omitempty"`
	Finished uint64        `json:",omitzero"`
	Printed  uint64        `json:",omitzero"` // the command whose output Data carries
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
	err, releaseErr         error // published by closing done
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
	if err := env.validate(policy, executable); err != nil {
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

// Broken is a sandbox that the Windows app can mend, by its registration ("register") or by leave to read what the
// person installed in their profile ("profile").
type Broken struct {
	error
	Mend string
}

func (b *Broken) Unwrap() error { return b.error }

// Check gives the version of srt and why it cannot isolate commands.
func Check(ctx context.Context) (string, error) {
	dir, err := srtRuntimeDir()
	if err != nil {
		return "", err
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if _, err := fileio.ReadJSON(filepath.Join(dir, "package.json"), &pkg, false); err != nil {
		return "", err
	}
	return pkg.Version, checkSandbox(ctx)
}

//go:embed srt-version.txt
var supportedRuntime string

func start(ctx context.Context, executable, dir string, policy Policy, env Env, index string, secrets []string, config map[string]any) (*Worker, error) {
	input, err := requestPipe(env.State, true)
	if err != nil {
		return nil, err
	}
	// The worker usually lives under the user's home, which the sandbox account
	// cannot read. Grant read on that one file only, never its directory.
	fs := map[string][]string{
		"allowWrite": append([]string{}, policy.AllowWrite...), "denyRead": append([]string{}, policy.DenyRead...),
		"allowCreate": append([]string{}, policy.AllowCreate...),
		"allowRead":   append([]string{executable}, policy.ReadOnly...), "denyWrite": append([]string{}, policy.DenyWrite...),
	}
	if env.Temp != "" {
		fs["allowPrivateTemp"] = []string{env.Temp}
	}
	config["filesystem"] = fs
	config["network"] = map[string]any{"allowedDomains": []string{}, "deniedDomains": []string{}, "allowLocalBinding": true}
	prefix := "THEORA-" + rand.Text() + " "
	settings, err := json.Marshal(map[string]any{
		"config": config, "prefix": prefix, "runtimeVersion": strings.TrimSpace(supportedRuntime),
		"permissionIdleTimeoutMs": cmp.Or(policy.Stall, DefaultStall).Milliseconds(),
	})
	if err != nil {
		input.Close()
		return nil, err
	}
	cmd := exec.Command(NodePath(), "--input-type=module", "--eval", launcher, "--", index, workerCommand(executable, input.name))

	cmd.Env = launcherEnv()
	cmd.Dir = filepath.Dir(cmd.Path) // keep the host runtime out of the worktree
	return launchWorker(ctx, input, cmd, request{Op: "init", Command: Command{Dir: dir, Stall: policy.Stall}, Folders: env, Secrets: secrets, Private: policy.Private}, settings, prefix, policy)
}

func reinstallError(err error) error {
	return lang.Errorf("%w\n현재 등록보다 낮은 버전으로 바꾸지 마세요. 최신 Theora 설치 프로그램을 실행하거나 설정 → 앱과 상태 → 점검 결과에서 다시 등록하세요(관리자 승인 필요).", err)
}

func launcherError(err error, stderr string) error {
	failure := fmt.Errorf("srt: %w: %s", err, strings.TrimSpace(stderr))
	// srt-win exec can fail after initialization, before it starts the worker.
	if exit, ok := errors.AsType[exitStatus](err); ok && exit == 19 {
		for line := range strings.SplitSeq(stderr, "\n") {
			var detail struct{ Code string }
			if json.Unmarshal([]byte(line), &detail) == nil && detail.Code == "wfp_loopback_mismatch" {
				return reinstallError(failure)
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
				end(lang.Errorf("srt 설정 전달: %w", err))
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
			if messages.startFailure != nil {
				err = messages.startFailure
			} else if err != nil {
				err = launcherError(err, stderr.String())
			}
			err = errors.Join(err, messages.closeFailure)
			w.releaseErr = messages.releaseFailure
		} else if err != nil {
			err = lang.Errorf("대화 워커: %w: %s", err, strings.TrimSpace(stderr.String()))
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
		return nil, lang.Errorf("user profile must be absolute: %q", home)
	}
	return slices.Concat(policy.DenyRead, Secrets(home)), nil
}

// Secrets lists what no sandbox may read in a user profile.
func Secrets(profile string) (paths []string) {
	for _, name := range slices.Concat(profileSecrets, []string{".codex", ".claude"}, config.ProfileSecrets) {
		paths = append(paths, filepath.Join(profile, filepath.FromSlash(name)))
	}
	return paths
}

// BeginClose includes the final background output transfer in shutdown monitoring.
// It comes before the input closes, so a request that fails for that finds the worker closing.
func (w *Worker) BeginClose() { w.closingOnce.Do(func() { close(w.closing) }) }

func (w *Worker) Close() error { return errors.Join(w.CloseAndRelease()) }

// CloseAndRelease separates a reported permission release failure from
// worker errors, even if the owner canceled or the worker also failed.
func (w *Worker) CloseAndRelease() (workerErr, releaseErr error) {
	w.BeginClose()
	w.input.Close()
	defer w.cancel()
	select {
	case <-w.done:
		return w.err, w.releaseErr
	case <-w.aborted:
		return w.abortErr, nil
	}
}
