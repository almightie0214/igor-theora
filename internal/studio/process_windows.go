//go:build windows && amd64

package studio

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func executeProcess(c processRequest, r *processReceipt) {
	executeProcessWithAssignment(c, r, func(job windows.Handle, pi windows.ProcessInformation, _ *processPipes) error {
		return windows.AssignProcessToJobObject(job, pi.Process)
	})
}

// Assignment is injected per call so native fixtures can fail containment after
// suspended creation without global hooks or a production bypass flag.
func executeProcessWithAssignment(c processRequest, r *processReceipt, assign func(windows.Handle, windows.ProcessInformation, *processPipes) error) {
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
	pi, err := createProcessChild(c, r, p)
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
		_, err = windows.ResumeThread(pi.Thread)
	}
	if err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		r.Error = "containment or resume failed"
	} else {
		p.drain(r)
	}
	event, waitErr := windows.WaitForSingleObject(pi.Process, windows.INFINITE)
	var code uint32
	if waitErr == nil && event == windows.WAIT_OBJECT_0 && windows.GetExitCodeProcess(pi.Process, &code) == nil {
		r.Exited = true
		r.ExitCode = int(code)
	}
	if err == nil {
		p.finish(r)
	}
}

func createProcessChild(c processRequest, r *processReceipt, p *processPipes) (windows.ProcessInformation, error) {
	var pi windows.ProcessInformation
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return pi, err
	}
	defer attrs.Delete()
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
	si.Flags = windows.STARTF_USESTDHANDLES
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
	env := []uint16{0, 0}
	err = windows.CreateProcess(exe, line, nil, nil, true, windows.CREATE_SUSPENDED|windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT, &env[0], dir, &si.StartupInfo, &pi)
	return pi, err
}
