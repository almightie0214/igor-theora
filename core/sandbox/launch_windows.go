package sandbox

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// os/exec does not expose PROC_THREAD_ATTRIBUTE_JOB_LIST. Pass both the job
// and the precise set of inheritable stdio handles in the creation attributes.
func launchInJob(cmd *exec.Cmd, job windows.Handle, pid *int) (func() (int, error), error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	var streams jobStreams
	defer streams.closeChild()
	if err := streams.prepare(cmd); err != nil {
		streams.closeParent()
		return nil, err
	}
	info, err := createJobProcess(cmd, job, &streams.handles, 0)
	if err != nil {
		streams.closeParent()
		return nil, err
	}
	*pid = int(info.ProcessId)
	windows.CloseHandle(info.Thread)
	for _, pump := range streams.pumps {
		go pump()
	}
	return func() (int, error) {
		defer windows.CloseHandle(info.Process)
		_, err := windows.WaitForSingleObject(info.Process, windows.INFINITE)
		var code uint32
		if err == nil {
			err = windows.GetExitCodeProcess(info.Process, &code)
		}
		return int(code), errors.Join(err, streams.drain())
	}, nil
}

// createJobProcess starts cmd in job with either the given inheritable stdio handles
// or, when console is set, attached to that pseudo console and inheriting nothing.
func createJobProcess(cmd *exec.Cmd, job windows.Handle, handles *[3]windows.Handle, console windows.Handle) (windows.ProcessInformation, error) {
	var info windows.ProcessInformation
	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return info, err
	}
	defer attrs.Delete()
	const jobList = 0x0002000D // PROC_THREAD_ATTRIBUTE_JOB_LIST
	if err := attrs.Update(jobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return info, err
	}
	si := windows.StartupInfoEx{}
	si.Cb = uint32(unsafe.Sizeof(si))
	inherit := console == 0
	if inherit {
		if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(*handles)); err != nil {
			return info, err
		}
		si.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
		si.ShowWindow = windows.SW_HIDE
		si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[2]
	} else {
		// The attribute's value is the console handle itself, not its address.
		if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
			return info, err
		}
		// Empty standard handles, or the child takes this process's redirected ones over the console's.
		si.Flags = windows.STARTF_USESTDHANDLES
	}
	si.ProcThreadAttributeList = attrs.List()
	path := cmd.Path
	if !filepath.IsAbs(path) && cmd.Dir != "" {
		path = filepath.Join(cmd.Dir, path)
	}
	path, err = exec.LookPath(path)
	if err != nil {
		return info, err
	}
	exe, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return info, err
	}
	args := windows.ComposeCommandLine(cmd.Args)
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.CmdLine != "" {
		args = cmd.SysProcAttr.CmdLine
	}
	line, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return info, err
	}
	var dir *uint16
	if cmd.Dir != "" {
		dir, err = windows.UTF16PtrFromString(cmd.Dir)
		if err != nil {
			return info, err
		}
	}
	env := cmd.Environ()
	slices.SortStableFunc(env, func(a, b string) int {
		a, _, _ = strings.Cut(a, "=")
		b, _, _ = strings.Cut(b, "=")
		return strings.Compare(strings.ToUpper(a), strings.ToUpper(b))
	})
	block := utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))
	err = windows.CreateProcess(exe, line, nil, nil, inherit, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, &block[0], dir, &si.StartupInfo, &info)
	return info, err
}

type jobStreams struct {
	handles [3]windows.Handle
	parents []*os.File
	pumps   []func()
	copied  chan error
}

func (s *jobStreams) prepare(cmd *exec.Cmd) error {
	s.copied = make(chan error, 3)
	for i, stream := range []any{cmd.Stdin, cmd.Stdout, cmd.Stderr} {
		file, ok := stream.(*os.File)
		if !ok {
			var err error
			file, err = s.pipe(i, stream)
			if err != nil {
				return err
			}
			defer file.Close()
		}
		if err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(file.Fd()), windows.CurrentProcess(), &s.handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return err
		}
	}
	return nil
}

func (s *jobStreams) pipe(i int, stream any) (*os.File, error) {
	if stream == nil {
		return os.OpenFile(os.DevNull, os.O_RDWR, 0)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	child, parent := w, r
	var pump func() error
	if i == 0 {
		child, parent = r, w
		pump = func() error { _, err := io.Copy(w, stream.(io.Reader)); return err }
	} else {
		pump = func() error { _, err := io.Copy(stream.(io.Writer), r); return err }
	}
	s.parents = append(s.parents, parent)
	s.pumps = append(s.pumps, func() {
		err := pump()
		parent.Close()
		s.copied <- err
	})
	return child, nil
}

func (s *jobStreams) closeChild() {
	for _, h := range s.handles {
		if h != 0 {
			windows.CloseHandle(h)
		}
	}
}

func (s *jobStreams) closeParent() {
	for _, f := range s.parents {
		f.Close()
	}
}

func (s *jobStreams) drain() error {
	// Match the runner's bounded drain when a descendant inherits a pipe.
	timer := time.AfterFunc(time.Second, s.closeParent)
	defer timer.Stop()
	var err error
	for range s.pumps {
		err = errors.Join(err, <-s.copied)
	}
	return err
}
