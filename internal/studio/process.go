package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type processRequest struct {
	Lane                         LaneRef
	Run                          AgentRunID
	Invocation, Call, Executable string
	Args                         []string
	dispatch                     string
}

type processReceipt struct {
	Dispatch, Invocation, Call         string
	Run                                AgentRunID
	Workspace, Scratch, Executable     string
	RequestDigest                      [32]byte
	ExecutableDigest                   [32]byte
	Approval                           ProcessApproval
	Environment                        []string
	StdinID, StdoutID, StderrID        string
	PID                                int
	Activated                          bool
	Exited                             bool
	ExitCode                           int
	Status                             ToolStatus
	Stdout, Stderr                     []byte
	Truncated                          bool
	OutputLimit                        int // Internal executor cap; zero uses the Tool limit.
	Error                              string
	StopReason, SignalError, WaitError string
	StdoutError, StderrError           string
	DrainComplete                      bool
	DescendantsCleared                 bool
	DescendantError                    string
}

// spawnProcess is owned by the native Tool executor; lifecycle evidence alone
// does not release Flow resources or confer operator authority.
// currentAuthority must revalidate the Project operator's current policy/scope;
// neither a model request nor a stored approval can supply that authority.
func (s *Store) spawnProcess(ctx context.Context, c processRequest, currentAuthority func(context.Context, ProcessApproval) error, owned ...*WorktreeReceipt) (processReceipt, error) {
	m, err := s.authorizeProcess(ctx, c, currentAuthority, owned...)
	if err != nil {
		return processReceipt{Status: ToolFailed}, err
	}
	environment, err := processEnvironment()
	if err != nil {
		return processReceipt{Status: ToolFailed}, err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return processReceipt{Status: ToolFailed}, err
	}
	r := processReceipt{Run: c.Run, Invocation: c.Invocation, Call: c.Call, RequestDigest: sha256.Sum256(data), Workspace: m.Admission.Execution.Workspace, Scratch: m.Admission.Execution.Scratch, Executable: c.Executable, Approval: *m.Admission.Approval, Environment: environment, Status: ToolEffectUnknown}
	fresh, err := s.processIntent(ctx, &r)
	if err != nil || !fresh {
		return r, err
	}
	// Recheck after durable intent, before any external effect.
	var recheckErr error
	if err = validateLoopEffect(ctx); err != nil {
		r.Status = ToolFailed
		r.Error = "process claim revoked before activation"
	} else if _, err = s.authorizeProcess(ctx, c, currentAuthority, owned...); err != nil {
		recheckErr = err
		r.Status = ToolFailed
		r.Error = "process admission recheck failed"
	} else if path, digest, e := resolveProcessExecutable(c.Executable); e != nil {
		r.Status = ToolFailed
		r.Error = "executable identity unavailable"
	} else {
		c.Executable, r.Executable = path, path
		r.ExecutableDigest = digest
		if !processAdmissionCancelled(ctx, &r) {
			executeProcess(ctx, c, &r)
		}
	}
	settleNativeProcess(&r)
	return s.retainProcessExecution(ctx, c, r, recheckErr)
}

// Only a fresh execution enters this persistence boundary. Historical receipt
// reads never acquire live cleanup authority from their stored flags.
func (s *Store) retainProcessExecution(ctx context.Context, c processRequest, r processReceipt, recheckErr error) (out processReceipt, err error) {
	defer func() { err = errors.Join(err, processCleanupError(r)) }()
	receipt, _ := json.Marshal(r)
	persist := context.WithoutCancel(ctx)
	var prepared *preparedRunLogBatch
	if c.dispatch != "" {
		value, prepareErr := prepareRunLogUpdate(c.Run, c.dispatch, publicRunLogUpdate("call/"+c.Call+"/receipt", c.Invocation, "call", c.Call, "call_receipt", "process.run", string(r.Status)))
		if prepareErr != nil {
			r.Status = ToolEffectUnknown
			return r, prepareErr
		}
		prepared = &value
	}
	var publication runLogCommit
	err = s.transactionAfterCommit(persist, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(context.WithoutCancel(ctx), `UPDATE studio_process_calls SET receipt=? WHERE run_id=? AND call_id=?`, receipt, c.Run, c.Call)
		if e != nil {
			return e
		}
		if prepared == nil {
			return nil
		}
		return publication.appendPreparedTx(persist, tx, *prepared)
	}, func() { publication.publishLocked(s) })
	err = toolPersistenceError(err)
	if err != nil {
		r.Status = ToolEffectUnknown
		return r, err
	}
	return r, recheckErr
}

func (s *Store) authorizeProcess(ctx context.Context, c processRequest, current func(context.Context, ProcessApproval) error, owned ...*WorktreeReceipt) (RunManifest, error) {
	if current == nil {
		return RunManifest{}, ErrProcessAuthority
	}
	if err := ctx.Err(); err != nil {
		return RunManifest{}, err
	}
	if err := validateProcessRequest(c); err != nil {
		return RunManifest{}, invalidArgument(err.Error(), nil)
	}
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return m, err
	}
	if m.Admission.Review != nil {
		return m, permissionDeniedError(errors.New("Reviewer processes denied"))
	}
	var crew struct{ Tools []string }
	if err = json.Unmarshal(m.Admission.Crew, &crew); err != nil {
		return m, err
	}
	if !slices.Contains(crew.Tools, "process.run") {
		return m, permissionDeniedError(errors.New("process Tool denied"))
	}
	if m.Admission.Approval == nil || m.Admission.Execution.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		return m, capabilityUnavailableError(errors.New("process profile unavailable"))
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		a, e := loadAdmissionApproval(ctx, tx, c.Lane.Room.Project, m.Admission.Execution)
		if errors.Is(e, sql.ErrNoRows) {
			return capabilityUnavailableError(e)
		}
		if e != nil {
			return e
		}
		if a == nil || *a != *m.Admission.Approval {
			return capabilityUnavailableError(errors.New("process approval changed"))
		}
		return validateApproval(a.Payload)
	})
	if err != nil {
		return m, err
	}
	if err = current(ctx, *m.Admission.Approval); err != nil {
		return m, err
	}
	if err = validateProcessDirectories(ctx, m.Admission.Execution, owned); err != nil {
		return m, capabilityUnavailableError(err)
	}
	return m, nil
}

func validateProcessRequest(c processRequest) error {
	if !validKey(c.Call) || !validKey(c.Invocation) || !validProcessExecutable(c.Executable) || len(c.Args) > 256 {
		return errors.New("invalid process admission")
	}
	for _, arg := range c.Args {
		if len(arg) > 32768 || strings.ContainsRune(arg, 0) {
			return errors.New("invalid process argument")
		}
	}
	return nil
}

func validProcessExecutable(path string) bool {
	if path == "" || strings.ContainsRune(path, 0) {
		return false
	}
	return filepath.IsAbs(path) || (path != "." && path != ".." && !strings.ContainsAny(path, `/\:`))
}

// Resolve only at fresh dispatch. The request digest retains the caller's name;
// receipt replay never searches a changed PATH or starts a replacement program.
func resolveProcessExecutable(name string) (string, [32]byte, error) {
	path := name
	if !filepath.IsAbs(path) {
		var err error
		path, err = exec.LookPath(name)
		if err != nil {
			return "", [32]byte{}, err
		}
	}
	if !filepath.IsAbs(path) {
		return "", [32]byte{}, errors.New("absolute resolved executable required")
	}
	digest, err := processExecutable(path)
	return path, digest, err
}

// The allocator/operator must keep executable and directory identities stable
// during dispatch. Trusted-local is not a hostile concurrent mutation sandbox.
func processExecutable(path string) ([32]byte, error) {
	var out [32]byte
	info, err := os.Lstat(path)
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() {
		return out, errors.New("executable must be regular")
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return out, err
	}
	copy(out[:], h.Sum(nil))
	return out, nil
}

func processDirectory(path string, requireNonGit bool) error {
	if !filepath.IsAbs(path) {
		return errors.New("absolute process directory required")
	}
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("process directory link denied")
		}
		// Only an unowned working directory must exclude ancestor Git metadata.
		// Scratch is not the child's CWD and may live under .theora in a repo.
		if requireNonGit {
			if _, err := os.Lstat(filepath.Join(p, ".git")); !os.IsNotExist(err) {
				return errors.New("Git workspace requires allocator verification")
			}
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

func (s *Store) processIntent(ctx context.Context, r *processReceipt) (fresh bool, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if e := fenceToolExecutor(ctx, tx, r.Run, r.Call, true); e != nil {
			return e
		}
		var data []byte
		e := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, r.Run, r.Call).Scan(&data)
		if e == nil {
			var old processReceipt
			if e = json.Unmarshal(data, &old); e != nil {
				return e
			}
			if old.RequestDigest != r.RequestDigest {
				return ErrConflict
			}
			*r = old
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return toolPersistenceError(e)
		}
		r.Dispatch, e = newID("process-")
		if e != nil {
			return e
		}
		r.StdinID = r.Dispatch + "/stdin"
		r.StdoutID = r.Dispatch + "/stdout"
		r.StderrID = r.Dispatch + "/stderr"
		data, e = json.Marshal(r)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_process_calls VALUES(?,?,?)`, r.Run, r.Call, data)
		fresh = e == nil
		return toolPersistenceError(e)
	})
	err = toolTransactionPersistenceError(err)
	return
}
