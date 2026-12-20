package testdir

import (
	"errors"
	"os"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

type taskTree struct{ job windows.Handle }

func prepareTaskTree(_ *exec.Cmd) (*taskTree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, errors.Join(err, windows.CloseHandle(job))
	}
	return &taskTree{job}, nil
}

func (tree *taskTree) attach(p *os.Process) error {
	var assignErr error
	err := p.WithHandle(func(h uintptr) { assignErr = windows.AssignProcessToJobObject(tree.job, windows.Handle(h)) })
	return errors.Join(err, assignErr)
}

func (tree *taskTree) close() error { return windows.CloseHandle(tree.job) }

func (tree *taskTree) activity() (uint64, error) {
	n, _, err := JobIO(tree.job)
	return n, err
}

// JobIO includes processes that have already exited.
func JobIO(job windows.Handle) (uint64, uint32, error) {
	var a struct {
		user, kernel, periodUser, periodKernel int64
		faults, processes, active, terminated  uint32
		io                                     windows.IO_COUNTERS
	}
	err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAndIoAccountingInformation, uintptr(unsafe.Pointer(&a)), uint32(unsafe.Sizeof(a)), nil)
	return a.io.ReadTransferCount + a.io.WriteTransferCount + a.io.OtherTransferCount + a.io.OtherOperationCount, a.active, err
}

func (tree *taskTree) kill() error {
	if err := windows.TerminateJobObject(tree.job, 1); err != nil {
		return err
	}
	return waitTaskTree(func() (bool, error) {
		_, active, err := JobIO(tree.job)
		return active == 0, err
	}, tree.activity)
}
