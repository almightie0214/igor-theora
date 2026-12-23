package theora

import (
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Only the recovery watcher may fall back to the console's job. Start
// each attempt with fresh pipes because a failed Start consumes them.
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
	p, retry := start(0)
	if retry != nil {
		return nil, lang.Errorf("작업 개체 이탈 실패: %w · 일반 실행 실패: %w", err, retry)
	}
	p.warning = lang.Errorf("정리 프로세스를 작업 개체에서 분리하지 못했습니다. 작업 개체 전체가 종료되면 다음에 켤 때 정리합니다 · %w", err)
	return p, nil
}

func ignoreBrokenPipe() {}
