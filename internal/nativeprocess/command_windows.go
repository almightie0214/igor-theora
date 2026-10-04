package nativeprocess

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"time"
	"unsafe"
)

type commandPlatform struct {
	job     windows.Handle
	done    chan struct{}
	monitor chan struct{}
	waited  bool
}

func (c *Cmd) Start() (err error) {
	if c.Process != nil {
		return errors.New("process already started")
	}
	defer func() {
		closeFiles(c.childFiles)
		c.childFiles = nil
		if err != nil {
			closeFiles(c.parentFiles)
		}
	}()
	if c.Err != nil {
		return c.Err
	}
	if err = c.ctx.Err(); err != nil {
		return err
	}
	files, err := c.stdio()
	if err != nil {
		return err
	}
	job, err := newJob()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = windows.CloseHandle(job)
		}
	}()
	pi, err := c.create(job, files)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)
	process, err := os.FindProcess(int(pi.ProcessId))
	if err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_, _ = windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		return err
	}
	if err = c.ctx.Err(); err == nil {
		_, err = windows.ResumeThread(pi.Thread)
	}
	if err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_, _ = windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		_ = process.Release()
		return err
	}
	c.Process = process
	c.platform = commandPlatform{job: job, done: make(chan struct{}), monitor: make(chan struct{})}
	for _, copyIO := range c.copies {
		result := make(chan error, 1)
		c.drains = append(c.drains, result)
		go func() { result <- copyIO() }()
	}
	go func() {
		defer close(c.platform.monitor)
		select {
		case <-c.ctx.Done():
			_ = DrainJob(job)
		case <-c.platform.done:
		}
	}()
	return nil
}

func (c *Cmd) Wait() error {
	if c.Process == nil {
		return errors.New("process not started")
	}
	if c.platform.waited {
		return errors.New("process already waited")
	}
	c.platform.waited = true
	state, err := c.Process.Wait()
	c.ProcessState = state
	// Direct child exit does not imply descendant exit. Kill and observe the
	// observed Job members before pipe drainage and return to the caller.
	cleanupErr := DrainJob(c.platform.job)
	close(c.platform.done)
	<-c.platform.monitor
	if cleanupErr != nil {
		return errors.Join(ErrCleanupIncomplete, err, cleanupErr)
	}
	_ = windows.CloseHandle(c.platform.job)
	for _, drain := range c.drains {
		err = errors.Join(err, <-drain)
	}
	closeFiles(c.parentFiles)
	if err == nil && state != nil && !state.Success() {
		err = &exec.ExitError{ProcessState: state}
	}
	return err
}
func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}
func waitJobEmpty(job windows.Handle) error {
	for {
		var info jobAccounting
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
		if err != nil {
			return err
		}
		if info.ActiveProcesses == 0 {
			return nil
		}
		time.Sleep(time.Millisecond)
	}
}

type jobAccounting struct {
	TotalUserTime, TotalKernelTime, ThisPeriodTotalUserTime, ThisPeriodTotalKernelTime int64
	TotalPageFaultCount, TotalProcesses, ActiveProcesses, TotalTerminatedProcesses     uint32
}
