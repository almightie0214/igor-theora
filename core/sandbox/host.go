package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// StartHost launches the same protocol worker in the current user's environment.
func StartHost(ctx context.Context, executable, dir, state string, stall time.Duration) (*Worker, error) {
	if !filepath.IsAbs(executable) || !filepath.IsAbs(dir) || !filepath.IsAbs(state) {
		return nil, lang.Errorf("워커 실행 파일, 프로젝트 및 상태 폴더는 절대 경로여야 함")
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		return nil, err
	}
	input, err := requestPipe(state, false)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(executable, input.name)
	cmd.Dir = dir
	return launchWorker(ctx, input, cmd, request{Op: "init-host", Command: Command{Dir: dir, Stall: stall}, Folders: Env{State: state}}, nil, "", Policy{})
}
