package theora

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func launchWatcher(exe string) (*cleanupProcess, error) {
	start := func(flags uint32) (*cleanupProcess, error) {
		cmd := exec.Command(exe, cleanupCommand)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | flags}
		return startCleanupProcess(cmd)
	}
	p, err := start(windows.CREATE_BREAKAWAY_FROM_JOB)
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return p, err
	}
	p, failure := start(0)
	if failure != nil {
		return nil, errors.Join(err, failure)
	}
	p.warning = fmt.Errorf("작업 개체에서 분리하지 못했습니다. 작업 개체 전체가 종료되면 남은 샌드박스는 다음에 켤 때 정리합니다 · %w", err)
	return p, nil
}

func prepareWatcher() {}
