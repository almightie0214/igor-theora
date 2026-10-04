//go:build windows && amd64

package studio

import (
	"context"
	"errors"
	"strings"
	"unsafe"

	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"golang.org/x/sys/windows"
)

// Windows crypto initialization needs the system directory. Resolve it from the
// OS, not inherited environment values, and record it before dispatch intent.
func processEnvironment() ([]string, error) {
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		return nil, err
	}
	return []string{"SystemRoot=" + root}, nil
}

func executeProcess(ctx context.Context, c processRequest, r *processReceipt) {
	executeProcessWithAssignment(ctx, c, r, func(job windows.Handle, pi windows.ProcessInformation, _ *processPipes) error {
		return nil
	})
}

// Assignment is injected per call so native fixtures can fail containment after
// suspended creation without global hooks or a production bypass flag.
func executeProcessWithAssignment(ctx context.Context, c processRequest, r *processReceipt, assign func(windows.Handle, windows.ProcessInformation, *processPipes) error) {
	host := nativeprocess.CurrentHost()
	p, err := newProcessPipes(r)
	if err != nil {
		r.Status = ToolFailed
		r.Error = "stdio allocation failed"
		return
	}
	defer p.close()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		r.Status = ToolFailed
		r.Error = "Job allocation failed"
		return
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		r.Status = ToolFailed
		r.Error = "Job configuration failed"
		return
	}
	pi, err := createProcessChild(ctx, c, r, p, job, host)
	if err != nil {
		r.Status = ToolFailed
		r.Error = "process spawn failed"
		return
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)
	r.PID = int(pi.ProcessId)
	err = assign(job, pi, p)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		_, err = windows.ResumeThread(pi.Thread)
	}
	if err != nil {
		if stopErr := windows.TerminateProcess(pi.Process, 1); stopErr != nil {
			r.SignalError = stopErr.Error()
		}
		r.Error = "containment or resume failed"
	} else {
		r.Activated = true
		p.drain(r)
	}
	settleProcess(ctx, r, func() processExit {
		event, waitErr := windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		if waitErr != nil {
			return processExit{Err: waitErr}
		}
		if event != windows.WAIT_OBJECT_0 {
			return processExit{Err: errors.New("unexpected process wait event")}
		}
		var code uint32
		if e := windows.GetExitCodeProcess(pi.Process, &code); e != nil {
			return processExit{Err: e}
		}
		return processExit{Exited: true, Code: int(code)}
	}, func() error { return nativeprocess.DrainJob(job) })
	if err == nil {
		settleProcessJob(job, r)
		p.finish(r)
	}
}

func createProcessChild(ctx context.Context, c processRequest, r *processReceipt, p *processPipes, job windows.Handle, host *nativeprocess.Host) (windows.ProcessInformation, error) {
	var pi windows.ProcessInformation
	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return pi, err
	}
	defer attrs.Delete()
	// PROC_THREAD_ATTRIBUTE_JOB_LIST (Windows 10+). The child belongs to the
	// kill-on-close Job when creation returns; there is no unassigned child gap.
	const jobListAttribute = 0x0002000D
	jobs, unlock, err := nativeprocess.ChildJobs(host, job)
	if err != nil {
		return pi, err
	}
	defer unlock()
	if err = attrs.Update(jobListAttribute, unsafe.Pointer(&jobs[0]), uintptr(len(jobs))*unsafe.Sizeof(jobs[0])); err != nil {
		return pi, err
	}
	handles := []windows.Handle{windows.Handle(p.input.Fd()), windows.Handle(p.output.Fd()), windows.Handle(p.diagnostic.Fd())}
	for _, h := range handles {
		if err = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return pi, err
		}
		defer windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, 0)
	}
	if err = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return pi, err
	}
	si := windows.StartupInfoEx{}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
	si.ShowWindow = windows.SW_HIDE
	si.StdInput = handles[0]
	si.StdOutput = handles[1]
	si.StdErr = handles[2]
	si.ProcThreadAttributeList = attrs.List()
	args := []string{windows.EscapeArg(c.Executable)}
	for _, a := range c.Args {
		args = append(args, windows.EscapeArg(a))
	}
	exe, err := windows.UTF16PtrFromString(c.Executable)
	if err != nil {
		return pi, err
	}
	line, err := windows.UTF16PtrFromString(strings.Join(args, " "))
	if err != nil {
		return pi, err
	}
	dir, err := windows.UTF16PtrFromString(r.Workspace)
	if err != nil {
		return pi, err
	}
	env := []uint16{0}
	for _, value := range r.Environment {
		encoded, e := windows.UTF16FromString(value)
		if e != nil {
			return pi, e
		}
		env = append(env[:len(env)-1], encoded...)
		env = append(env, 0)
	}
	if len(env) == 1 {
		env = append(env, 0)
	}
	if err = ctx.Err(); err != nil {
		return pi, err
	}
	// One hidden console is inherited by descendants; stdio still uses the explicit handles.
	err = windows.CreateProcess(exe, line, nil, nil, true, windows.CREATE_SUSPENDED|windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_NEW_CONSOLE, &env[0], dir, &si.StartupInfo, &pi)
	return pi, err
}
