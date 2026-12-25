package sandbox

import (
	"errors"
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Job membership is installed by CreateProcess, even if the launcher dies during startup.
func startPlatformJob(cmd *exec.Cmd, isolateConsole bool) (*runningJob, error) {
	job, err := killingJob()
	if err != nil {
		return nil, err
	}
	var pid int
	wait, err := launchInJob(cmd, job, &pid, isolateConsole)
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	return &runningJob{processGroup: processGroup(job), wait: wait, pid: pid}, nil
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
	// Security descriptor writes count as other I/O in Windows jobs.
	return progress{io: a.io.ReadTransferCount + a.io.WriteTransferCount, output: output,
		otherOps: a.io.OtherOperationCount, otherBytes: a.io.OtherTransferCount}, err
}

type processGroup windows.Handle

func (job processGroup) close() error { return windows.CloseHandle(windows.Handle(job)) }

// Shell jobs do not allow breakaway. Wait for job membership to reach
// zero without using transfer activity as a reason to delay a stop.
func (j *runningJob) stop() (string, error) {
	return "", j.kill(0)
}

// interrupt can do nothing here. A program without a terminal takes no Ctrl+C from the shell that Git runs hooks with: that
// shell ignores it then, and so does all that it starts.
func (processGroup) interrupt(time.Duration) error { return nil }

func (job processGroup) kill(limit time.Duration) error {
	h := windows.Handle(job)
	if err := windows.TerminateJobObject(h, 1); err != nil {
		return err
	}
	// TerminateJobObject initiates termination. Wait until descendants have also exited.
	var list struct {
		assigned, count uint32
		ids             [256]uintptr
	}
	a := activity{since: time.Now(), limit: limit}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var remaining uint32
	for {
		err := windows.QueryInformationJobObject(h, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil)
		if err != nil && !errors.Is(err, windows.ERROR_MORE_DATA) {
			return err
		}
		if list.assigned == 0 {
			return nil
		}
		if limit == 0 {
			<-tick.C
			continue
		}
		if list.assigned != remaining {
			remaining = list.assigned
			a.since = time.Now()
		}
		stalled, err := a.stalled(job, 0)
		if err != nil {
			return err
		}
		if stalled {
			return lang.Errorf("작업 개체를 끝낸 뒤 프로세스가 남음 (PID %v)", list.ids[:min(list.count, uint32(len(list.ids)))])
		}
		<-tick.C
	}
}
