package gate

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// HiddenConsole creates an inheritable console without showing its window.
func HiddenConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_CONSOLE
	cmd.SysProcAttr.HideWindow = true
}

// Assign before execution so a fast child cannot spawn outside the job.
// Window visibility and job ownership are independent: background servers need owner-bound jobs too.
func startProcess(ctx context.Context, cmd *exec.Cmd, low, desktop, owned bool) (processGroup, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000004, HideWindow: !desktop} // CREATE_SUSPENDED
	if low {
		token, err := lowToken()
		if err != nil {
			return processGroup{}, err
		}
		defer token.Close()
		cmd.SysProcAttr.Token = syscall.Token(token)
	}
	dll := syscall.NewLazyDLL("kernel32.dll")
	job, _, callErr := dll.NewProc("CreateJobObjectW").Call(0, 0)
	if job == 0 {
		return processGroup{}, fmt.Errorf("create process job: %w", callErr)
	}
	if owned {
		if err := endWithOwner(job); err != nil {
			return processGroup{}, errors.Join(err, syscall.CloseHandle(syscall.Handle(job)))
		}
	}
	group := processGroup{
		terminate: func() error {
			ok, _, err := dll.NewProc("TerminateJobObject").Call(job, 1)
			if ok == 0 {
				return fmt.Errorf("terminate process job: %w", err)
			}
			return nil
		},
		release: func() error { return syscall.CloseHandle(syscall.Handle(job)) },
	}
	cmd.Cancel = group.terminate
	if err := cmd.Start(); err != nil {
		return processGroup{}, errors.Join(err, group.close())
	}
	err := assignJob(dll, job, cmd.Process.Pid)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = wakeProcessThread(dll, uint32(cmd.Process.Pid))
	}
	if err != nil {
		// If assignment failed, the job cannot kill the child, so kill it directly.
		killErr := cmd.Process.Kill()
		waitErr := cmd.Wait()
		return processGroup{}, errors.Join(err, killErr, waitErr, group.release())
	}
	return group, nil
}

// Owner exit must also end descendants whose launcher already exited.
func endWithOwner(job uintptr) error {
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err := windows.SetInformationJobObject(windows.Handle(job), windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		return fmt.Errorf("set process job owner limit: %w", err)
	}
	return nil
}

func assignJob(dll *syscall.LazyDLL, job uintptr, pid int) error {
	const access = 0x0100 | 0x0001 // PROCESS_SET_QUOTA | PROCESS_TERMINATE
	process, err := syscall.OpenProcess(access, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("open child for job assignment: %w", err)
	}
	defer syscall.CloseHandle(process)
	ok, _, callErr := dll.NewProc("AssignProcessToJobObject").Call(job, uintptr(process))
	if ok == 0 {
		return fmt.Errorf("assign child to job: %w", callErr)
	}
	return nil
}

type threadEntry struct {
	Size, Usage, ID, Owner uint32
	Base, Delta            int32
	Flags                  uint32
}

func wakeProcessThread(dll *syscall.LazyDLL, pid uint32) error {
	snapshot, err := syscall.CreateToolhelp32Snapshot(0x00000004, 0) // TH32CS_SNAPTHREAD
	if err != nil {
		return fmt.Errorf("snapshot child threads: %w", err)
	}
	defer syscall.CloseHandle(snapshot)
	entry := threadEntry{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	next := dll.NewProc("Thread32Next")
	ok, _, callErr := dll.NewProc("Thread32First").Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry)))
	for ok != 0 {
		if entry.Owner == pid {
			return wakeThread(dll, entry.ID)
		}
		entry.Size = uint32(unsafe.Sizeof(entry))
		ok, _, callErr = next.Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry)))
	}
	return fmt.Errorf("find suspended child thread: %w", callErr)
}

func wakeThread(dll *syscall.LazyDLL, id uint32) error {
	thread, _, callErr := dll.NewProc("OpenThread").Call(0x0002, 0, uintptr(id)) // THREAD_SUSPEND_RESUME
	if thread == 0 {
		return fmt.Errorf("open suspended child thread: %w", callErr)
	}
	defer syscall.CloseHandle(syscall.Handle(thread))
	count, _, callErr := dll.NewProc("ResumeThread").Call(thread)
	if uint32(count) == 0xffffffff {
		return fmt.Errorf("start suspended child thread: %w", callErr)
	}
	return nil
}
