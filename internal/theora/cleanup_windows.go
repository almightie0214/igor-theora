package theora

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Retry only a denied breakaway. A failed Start consumes the command's
// pipes, so each attempt must construct a fresh command and its resources.
func startOutsideJob(start func(uint32) error) (warning, err error) {
	err = start(windows.CREATE_BREAKAWAY_FROM_JOB)
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return nil, err
	}
	if retry := start(0); retry != nil {
		return nil, fmt.Errorf("작업 개체 이탈 실패: %w · 일반 실행 실패: %w", err, retry)
	}
	return fmt.Errorf("작업 개체에서 분리하지 못했습니다. 작업 개체 전체가 종료되면 이 프로그램도 함께 종료됩니다 · %w", err), nil
}

func launchWatcher(exe string) (*cleanupProcess, error) {
	var p *cleanupProcess
	warning, err := startOutsideJob(func(flags uint32) error {
		cmd := exec.Command(exe, cleanupCommand)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | flags}
		var failure error
		p, failure = startCleanupProcess(cmd)
		return failure
	})
	if warning != nil {
		p.warning = fmt.Errorf("정리 프로세스 · %w · 강제 종료로 남은 샌드박스는 다음에 켤 때 정리합니다", warning)
	}
	return p, err
}

func ignoreBrokenPipe() {}
