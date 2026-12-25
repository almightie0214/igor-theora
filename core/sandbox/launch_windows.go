package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// os/exec does not expose PROC_THREAD_ATTRIBUTE_JOB_LIST. Pass both the job
// and the precise set of inheritable handles in the creation attributes.
func launchInJob(cmd *exec.Cmd, job windows.Handle, pid *int, isolateConsole bool) (func() (int, error), error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	handles := make([]windows.Handle, 3)
	for i, stream := range []any{cmd.Stdin, cmd.Stdout, cmd.Stderr} {
		file, ok := stream.(*os.File)
		if stream == nil {
			var err error
			file, err = os.OpenFile(os.DevNull, os.O_RDWR, 0)
			if err != nil {
				return nil, err
			}
			defer file.Close()
		} else if !ok {
			return nil, os.ErrInvalid
		}
		if err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(file.Fd()), windows.CurrentProcess(), &handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return nil, err
		}
		defer windows.CloseHandle(handles[i])
	}
	var flags uint32
	if isolateConsole {
		// Keep workers and permission helpers off the harness console.
		// A worker's shell and MCP children share the worker's console.
		flags = windows.CREATE_NO_WINDOW
	}
	if cmd.SysProcAttr != nil {
		for _, h := range cmd.SysProcAttr.AdditionalInheritedHandles {
			handles = append(handles, windows.Handle(h))
		}
	}
	info, err := createJobProcess(cmd, job, handles, 0, flags)
	if err != nil {
		return nil, err
	}
	*pid = int(info.ProcessId)
	windows.CloseHandle(info.Thread)
	return func() (int, error) {
		defer windows.CloseHandle(info.Process)
		_, err := windows.WaitForSingleObject(info.Process, windows.INFINITE)
		var code uint32
		if err == nil {
			err = windows.GetExitCodeProcess(info.Process, &code)
		}
		return int(code), err
	}, nil
}

// createJobProcess starts cmd in job with either the given inheritable handles, first those for stdio,
// or, when console is set, attached to that pseudo console and inheriting nothing.
func createJobProcess(cmd *exec.Cmd, job windows.Handle, handles []windows.Handle, console windows.Handle, flags uint32) (windows.ProcessInformation, error) {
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
	flags |= windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT
	inherit := console == 0
	if inherit {
		if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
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
	err = windows.CreateProcess(exe, line, nil, nil, inherit, flags, &block[0], dir, &si.StartupInfo, &info)
	return info, err
}
