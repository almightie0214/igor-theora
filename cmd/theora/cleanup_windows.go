package main

import (
	"errors"
	"fmt"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func separationDenied(err error) bool { return errors.Is(err, windows.ERROR_ACCESS_DENIED) }

func separationWarning(err error) error {
	return fmt.Errorf("작업 개체에서 분리하지 못했습니다. 작업 개체 전체가 종료되면 남은 샌드박스는 다음에 켤 때 정리합니다 · %w", err)
}

func (p *cleanupProcess) start(detached bool) error {
	var sa windows.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	sa.InheritHandle = 1
	job, err := windows.CreateJobObject(&sa, nil)
	if err != nil {
		return err
	}
	flags := uint32(windows.CREATE_NO_WINDOW)
	if detached {
		flags |= windows.CREATE_BREAKAWAY_FROM_JOB
	}
	p.cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(job)}}
	p.cmd.Args = append(p.cmd.Args, strconv.FormatUint(uint64(job), 10))
	if err := p.cmd.Start(); err != nil {
		return errors.Join(err, windows.CloseHandle(job))
	}
	p.workers.Job = job
	p.closeWorkers = func() error { return windows.CloseHandle(job) }
	return nil
}

func prepareWatcher(handle uintptr) func(time.Duration) error {
	return func(stall time.Duration) error {
		return waitWorkerJob(windows.Handle(handle), stall)
	}
}

// Associate only at EOF so an idle watcher never queues a session's job traffic.
// Check membership after association to cover the last exit racing the setup.
func waitWorkerJob(job windows.Handle, stall time.Duration) error {
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(port)
	assoc := struct {
		Key  uintptr
		Port windows.Handle
	}{Port: port}
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectAssociateCompletionPortInformation, uintptr(unsafe.Pointer(&assoc)), uint32(unsafe.Sizeof(assoc))); err != nil {
		return err
	}
	var a struct {
		Times                             [4]int64
		Faults, Total, Active, Terminated uint32
		IO                                windows.IO_COUNTERS
	}
	var previous windows.IO_COUNTERS
	var lastActive uint32
	since := time.Now()
	for {
		err = windows.QueryInformationJobObject(job, windows.JobObjectBasicAndIoAccountingInformation, uintptr(unsafe.Pointer(&a)), uint32(unsafe.Sizeof(a)), nil)
		if err != nil || a.Active == 0 {
			return err
		}
		if a.Active != lastActive || a.IO != previous {
			lastActive, previous, since = a.Active, a.IO, time.Now()
		}
		left := stall - time.Since(since)
		if left <= 0 {
			return fmt.Errorf("워커 종료 중 %s 동안 진전 없음 · 프로세스 %d개 남음", stall, a.Active)
		}
		var msg uint32
		var key uintptr
		var pid *windows.Overlapped
		ms := min((left-1)/time.Millisecond+1, time.Duration(windows.INFINITE-1))
		err = windows.GetQueuedCompletionStatus(port, &msg, &key, &pid, uint32(ms))
		if err != nil && !errors.Is(err, windows.WAIT_TIMEOUT) {
			return err
		}
	}
}
