package sandbox

import (
	"os"
	"os/exec"

	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Job membership is installed by CreateProcess, even if the launcher dies during startup.
func startJob(cmd *exec.Cmd) (*runningJob, error) {
	job, err := killingJob()
	if err != nil {
		return nil, err
	}
	wait, err := launchInJob(cmd, job)
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	return &runningJob{processGroup(job), wait}, nil
}

// killingJob is a job whose processes all end when its last handle closes, also when this process dies.
func killingJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

type accounting struct {
	user, kernel, periodUser, periodKernel int64
	faults, processes, active, terminated  uint32
	io                                     windows.IO_COUNTERS
}

func (job processGroup) sample(output uint64) (progress, error) {
	var a accounting
	err := windows.QueryInformationJobObject(windows.Handle(job), windows.JobObjectBasicAndIoAccountingInformation, uintptr(unsafe.Pointer(&a)), uint32(unsafe.Sizeof(a)), nil)
	return progress{a.io.ReadTransferCount + a.io.WriteTransferCount, output}, err
}

type processGroup windows.Handle

func (job processGroup) close() error { return windows.CloseHandle(windows.Handle(job)) }
func (job processGroup) kill() error  { return windows.TerminateJobObject(windows.Handle(job), 1) }

func (g processGroup) stopWorker(_ *os.File, _ <-chan struct{}, _ time.Duration) { g.kill() }
