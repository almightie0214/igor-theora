package nativeprocess

import (
	"errors"
	"golang.org/x/sys/windows"
	"unsafe"
)

// Job accounting alone can reach zero before a process handle is signaled.
// Retain exact handles before termination and join them before releasing the
// caller's physical ownership. Never terminate a process by a later reused PID.
func DrainJob(job windows.Handle) error {
	if err := stopJobAdmissions(job); err != nil {
		return err
	}
	handles, err := jobProcessHandles(job)
	if err != nil {
		return err
	}
	defer func() {
		for _, h := range handles {
			_ = windows.CloseHandle(h)
		}
	}()
	if err = windows.TerminateJobObject(job, 1); err != nil {
		return err
	}
	if err = waitJobEmpty(job); err != nil {
		return err
	}
	for _, h := range handles {
		status, e := windows.WaitForSingleObject(h, windows.INFINITE)
		if e != nil {
			return e
		}
		if status != windows.WAIT_OBJECT_0 {
			return errors.New("unexpected child wait state")
		}
	}
	return nil
}

func jobProcessHandles(job windows.Handle) ([]windows.Handle, error) {
	ids, err := jobProcessIDs(job)
	if err != nil {
		return nil, err
	}
	var handles []windows.Handle
	for _, id := range ids {
		h, e := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(id))
		if errors.Is(e, windows.ERROR_INVALID_PARAMETER) {
			continue
		}
		if e != nil {
			for _, opened := range handles {
				_ = windows.CloseHandle(opened)
			}
			return nil, e
		}
		member, e := processInJob(h, job)
		if e != nil || !member {
			_ = windows.CloseHandle(h)
			if e != nil {
				for _, opened := range handles {
					_ = windows.CloseHandle(opened)
				}
				return nil, e
			}
			continue
		}
		handles = append(handles, h)
	}
	return handles, nil
}

var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

func processInJob(process, job windows.Handle) (bool, error) {
	var member uint32
	result, _, err := isProcessInJob.Call(uintptr(process), uintptr(job), uintptr(unsafe.Pointer(&member)))
	if result == 0 {
		return false, err
	}
	return member != 0, nil
}
func jobProcessIDs(job windows.Handle) ([]uintptr, error) {
	for size := 64; ; size *= 2 {
		header := 8 / int(unsafe.Sizeof(uintptr(0)))
		buffer := make([]uintptr, size+header)
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&buffer[0])), uint32(len(buffer))*uint32(unsafe.Sizeof(buffer[0])), nil)
		if errors.Is(err, windows.ERROR_MORE_DATA) {
			continue
		}
		if err != nil {
			return nil, err
		}
		count := *(*uint32)(unsafe.Add(unsafe.Pointer(&buffer[0]), 4))
		return buffer[header : header+int(count)], nil
	}
}

func stopJobAdmissions(job windows.Handle) error {
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	limits.BasicLimitInformation.ActiveProcessLimit = 0
	_, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	return err
}
