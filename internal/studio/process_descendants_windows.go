//go:build windows && amd64

package studio

import (
	"golang.org/x/sys/windows"
	"time"
	"unsafe"
)

// Keep the owned Job handle until active-process accounting confirms cleanup;
// closing a kill-on-close Job alone is not termination evidence.
func settleProcessJob(job windows.Handle, r *processReceipt) {
	if err := windows.TerminateJobObject(job, 1); err != nil {
		r.DescendantError = err.Error()
		return
	}
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, including its 64-bit time fields.
	var accounting struct {
		UserTime, KernelTime, PeriodUserTime, PeriodKernelTime           int64
		PageFaults, TotalProcesses, ActiveProcesses, TerminatedProcesses uint32
	}
	deadline := time.Now().Add(time.Second)
	for {
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
		if err != nil {
			r.DescendantError = err.Error()
			return
		}
		if accounting.ActiveProcesses == 0 {
			r.DescendantsCleared = true
			return
		}
		if time.Now().After(deadline) {
			r.DescendantError = "Job descendants remain"
			return
		}
		time.Sleep(time.Millisecond)
	}
}
