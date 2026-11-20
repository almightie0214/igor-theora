package gate

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"time"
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
	// Cancel can run as soon as cmd.Start returns, before job assignment completes.
	started := make(chan struct{})
	var once sync.Once
	var stopped error
	group := processGroup{
		terminate: func() error {
			<-started
			once.Do(func() { stopped = terminateJob(ctx, windows.Handle(job)) })
			return stopped
		},
		release: func() error { return syscall.CloseHandle(syscall.Handle(job)) },
	}
	cmd.Cancel = group.terminate
	if err := cmd.Start(); err != nil {
		close(started)
		return processGroup{}, errors.Join(err, group.close())
	}
	err := assignJob(dll, job, cmd.Process.Pid)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = wakeProcessThread(dll, uint32(cmd.Process.Pid))
	}
	// Unblock cancellation before Wait, which itself joins cmd.Cancel.
	close(started)
	if err != nil {
		// If assignment failed, the job cannot kill the child, so kill it directly.
		killErr := cmd.Process.Kill()
		waitErr := cmd.Wait()
		return processGroup{}, errors.Join(err, killErr, waitErr, group.release())
	}
	return group, nil
}

func terminateJob(parent context.Context, job windows.Handle) (err error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	fenceErr := fenceJobCreation(job)
	handles, captureErr := jobProcessHandles(ctx, job)
	defer func() {
		for _, handle := range handles {
			err = errors.Join(err, windows.CloseHandle(handle))
		}
	}()
	// Even incomplete observation must not abandon termination of the owned job.
	killErr := windows.TerminateJobObject(job, 1)
	if killErr != nil {
		killErr = fmt.Errorf("terminate process job: %w", killErr)
	}
	return errors.Join(fenceErr, captureErr, killErr, waitJobProcesses(ctx, handles))
}

func fenceJobCreation(job windows.Handle) error {
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	size := uint32(unsafe.Sizeof(limits))
	if err := windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), size, nil); err != nil {
		return fmt.Errorf("read process job limits: %w", err)
	}
	// Every creator is itself active: a successful new child would require at least two slots.
	// Setting this before enumeration closes admission without suspending existing processes.
	limits.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	limits.BasicLimitInformation.ActiveProcessLimit = 1
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), size); err != nil {
		return fmt.Errorf("close process job admission: %w", err)
	}
	return nil
}

func jobProcessHandles(ctx context.Context, job windows.Handle) ([]windows.Handle, error) {
	ids, err := jobProcessIDs(ctx, job)
	if err != nil {
		return nil, err
	}
	var handles []windows.Handle
	inJob := syscall.NewLazyDLL("kernel32.dll").NewProc("IsProcessInJob")
	for _, pid := range ids {
		handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			// A nonzero PID no longer exists: its process object has already been released.
			continue
		}
		if err != nil {
			return handles, fmt.Errorf("capture job process %d: %w", pid, err)
		}
		handles = append(handles, handle)
		var member int32
		ok, _, callErr := inJob.Call(uintptr(handle), uintptr(job), uintptr(unsafe.Pointer(&member)))
		if ok == 0 {
			return handles, fmt.Errorf("check job process %d: %w", pid, callErr)
		}
		if member == 0 {
			return handles[:len(handles)-1], errors.Join(fmt.Errorf("job process %d changed membership before capture", pid), windows.CloseHandle(handle))
		}
	}
	return handles, nil
}

func jobProcessIDs(ctx context.Context, job windows.Handle) ([]uintptr, error) {
	capacity := 8
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("enumerate process job: %w", err)
		}
		// JOBOBJECT_BASIC_PROCESS_ID_LIST has two DWORDs followed by pointer-sized PIDs.
		data := make([]uintptr, capacity+2)
		header := (*[2]uint32)(unsafe.Pointer(&data[0]))
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList,
			uintptr(unsafe.Pointer(&data[0])), uint32(len(data))*uint32(unsafe.Sizeof(data[0])), nil)
		if errors.Is(err, windows.ERROR_MORE_DATA) {
			capacity = max(capacity*2, int(header[0]))
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("enumerate process job: %w", err)
		}
		ids := unsafe.Slice((*uintptr)(unsafe.Add(unsafe.Pointer(&data[0]), 8)), int(header[1]))
		return append([]uintptr(nil), ids...), nil
	}
}

func waitJobProcesses(ctx context.Context, handles []windows.Handle) error {
	deadline, _ := ctx.Deadline()
	for _, handle := range handles {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return fmt.Errorf("wait for process job termination: %w", context.DeadlineExceeded)
		}
		state, err := windows.WaitForSingleObject(handle, uint32(remaining/time.Millisecond)+1)
		if err != nil {
			return fmt.Errorf("wait for job process: %w", err)
		}
		if state == uint32(windows.WAIT_TIMEOUT) {
			return fmt.Errorf("wait for process job termination: %w", context.DeadlineExceeded)
		}
		if state != windows.WAIT_OBJECT_0 {
			return fmt.Errorf("unexpected job process wait state: %d", state)
		}
	}
	return nil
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
