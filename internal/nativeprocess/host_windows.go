package nativeprocess

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"strings"
	"sync"
	"unsafe"
)

type Host struct {
	job    windows.Handle
	name   string
	closed bool
}

var hostMu sync.Mutex
var currentHost *Host

// OpenHost is called under the canonical directory's exclusive OS lease.
// Reopening the stable kernel Job terminates its members and joins observable
// process handles before admission. It cannot prove completion of pending I/O
// from processes already absent from the Job. The host is never a member.
func OpenHost(directory string) (*Host, error) {
	hostMu.Lock()
	defer hostMu.Unlock()
	if currentHost != nil && !currentHost.closed {
		return nil, errors.New("child host already open")
	}
	jobName := fmt.Sprintf("Global\\TheoraChildren-%x", sha256.Sum256([]byte(strings.ToLower(directory))))
	name, err := windows.UTF16PtrFromString(jobName)
	if err != nil {
		return nil, err
	}
	job, err := windows.CreateJobObject(nil, name)
	if err != nil {
		return nil, err
	}
	err = DrainJob(job)
	if err != nil {
		return &Host{job: job, name: jobName}, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		return &Host{job: job, name: jobName}, err
	}
	currentHost = &Host{job: job, name: jobName}
	return currentHost, nil
}
func (h *Host) Close() error {
	hostMu.Lock()
	defer hostMu.Unlock()
	if h.closed {
		return nil
	}
	if err := DrainJob(h.job); err != nil {
		return err
	}
	h.closed = true
	if currentHost == h {
		currentHost = nil
	}
	return windows.CloseHandle(h.job)
}

// ChildJobs holds the host boundary through CreateProcess. No child can be
// created outside the group while Close is terminating it.
func ChildJobs(host *Host, local windows.Handle) ([]windows.Handle, func(), error) {
	hostMu.Lock()
	if host != nil && host.closed {
		hostMu.Unlock()
		return nil, nil, errors.New("child host closed")
	}
	jobs := []windows.Handle{local}
	if host != nil {
		jobs = []windows.Handle{host.job, local}
	}
	return jobs, hostMu.Unlock, nil
}

func CurrentHost() *Host { hostMu.Lock(); defer hostMu.Unlock(); return currentHost }
