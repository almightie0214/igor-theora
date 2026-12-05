package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

// Serve is the entry point of the sandboxed worker executable.
func Serve(pipe string) error {
	input, err := os.Open(pipe)
	if err != nil {
		return err
	}
	defer input.Close()
	in, out := json.NewDecoder(input), json.NewEncoder(os.Stdout)
	if err := out.Encode("ready"); err != nil {
		return err
	}
	for {
		var req request
		if err := in.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var res response
		err := handle(req, &res)
		if err != nil {
			res.Error = err.Error()
			res.TimedOut = errors.Is(err, context.DeadlineExceeded)
		}
		if err := out.Encode(res); err != nil {
			return err
		}
		if req.Op == "init" && err != nil {
			return nil
		}
	}
}

func handle(req request, res *response) error {
	switch req.Op {
	case "init":
		for _, path := range req.Secrets {
			p, err := windows.UTF16PtrFromString(path)
			if err != nil {
				return err
			}
			// Request only read-data (list-directory for a directory).
			// A denial of some unrelated generic-read right isn't enough.
			f, err := windows.CreateFile(p, windows.FILE_READ_DATA,
				windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
				nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
			if err == nil {
				windows.CloseHandle(f)
				return fmt.Errorf("sandbox can read protected path %s", path)
			}
			if !errors.Is(err, os.ErrPermission) && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("cannot verify protected path %q: %w", path, err)
			}
		}
		return os.Chdir(req.Dir)
	case "read":
		var err error
		res.Data, err = os.ReadFile(req.Path)
		return err
	case "write":
		return fileio.WriteFile(req.Path, req.Data, 0666)
	case "edit":
		data, err := os.ReadFile(req.Path)
		if err != nil {
			return err
		}
		old := []byte(req.Old)
		i := bytes.Index(data, old)
		if len(old) == 0 || i < 0 || bytes.Contains(data[i+1:], old) {
			return fmt.Errorf("edit %q: expected exactly one occurrence", req.Path)
		}
		return fileio.WriteFile(req.Path, bytes.Replace(data, old, []byte(req.New), 1), 0666)
	case "run":
		return runShell(req, &res.Result)
	default:
		return fmt.Errorf("unknown operation %q", req.Op)
	}
}

// Match the model's 8 KiB excerpt budget, including the truncation marker.
const (
	shellOutputLimit = 8 << 10
	truncationMarker = "\n[... truncated ...]\n"
	headEnd          = (shellOutputLimit - len(truncationMarker)) / 2
	tailStart        = headEnd + len(truncationMarker)
)

type shellOutput struct {
	data      []byte
	truncated bool
}

func (b *shellOutput) Write(p []byte) (int, error) {
	n := len(p)
	fill := min(n, shellOutputLimit-len(b.data))
	b.data = append(b.data, p[:fill]...)
	if fill < n {
		b.truncated = true
		tail := b.data[tailStart:]
		fresh := p[max(fill, n-len(tail)):]
		kept := copy(tail, tail[len(fresh):])
		copy(tail[kept:], fresh)
	}
	return n, nil
}

func (b *shellOutput) bytes() []byte {
	if !b.truncated {
		return b.data
	}
	// Keep UTF-8 characters whole at the two cut points.
	head, tail := headEnd, tailStart
	for head > headEnd-utf8.UTFMax+1 && !utf8.RuneStart(b.data[head]) {
		head--
	}
	for tail < tailStart+utf8.UTFMax-1 && !utf8.RuneStart(b.data[tail]) {
		tail++
	}
	out := append(b.data[:head], truncationMarker...)
	return append(out, b.data[tail:]...)
}

func runShell(req request, result *Result) error {
	result.ExitCode = -1
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(system, "cmd.exe"))
	cmd.Dir = req.Dir
	// cmd /s strips exactly the outer quote pair. MSVCRT argv escaping
	// would instead introduce backslashes in the user's shell source.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /v:off /s /c "` + req.Command + `"`}
	cmd.Env = os.Environ()
	for key, value := range req.Env {
		if key == "" || strings.ContainsRune(key, '=') {
			return fmt.Errorf("invalid environment variable name %q", key)
		}
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	var stdout, stderr shellOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	ctx := context.Background()
	if req.Timeout < 0 {
		return errors.New("negative shell timeout")
	}
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	err = runJob(ctx, cmd)
	result.Stdout, result.Stderr = stdout.bytes(), stderr.bytes()
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil
	}
	return err
}
