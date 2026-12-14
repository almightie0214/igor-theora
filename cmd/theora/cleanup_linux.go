package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func separationDenied(err error) bool { return errors.Is(err, unix.EPERM) }
func separationWarning(err error) error {
	return fmt.Errorf("새 세션을 열지 못했습니다. 터미널이나 프로세스 그룹 전체가 종료되면 남은 샌드박스는 다음에 켤 때 정리합니다 · %w", err)
}

func (p *cleanupProcess) start(detached bool) error {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	r := os.NewFile(uintptr(pair[0]), "worker exits")
	defer r.Close()
	w := os.NewFile(uintptr(pair[1]), "worker registration")
	if detached {
		detach(p.cmd)
	}
	p.cmd.ExtraFiles = []*os.File{r}
	p.cmd.Args = append(p.cmd.Args, "3")
	if err := p.cmd.Start(); err != nil {
		return errors.Join(err, w.Close())
	}
	p.workers.Socket = w
	p.closeWorkers = w.Close
	return nil
}

func prepareWatcher(handle uintptr) func(time.Duration) error {
	signal.Ignore(syscall.SIGPIPE)
	progress := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() { done <- trackWorkers(int(handle), progress) }()
	return func(stall time.Duration) error {
		timer := time.NewTimer(stall)
		defer timer.Stop()
		for {
			select {
			case err := <-done:
				return err
			case <-progress:
				timer.Reset(stall)
			case <-timer.C:
				return fmt.Errorf("워커 종료 중 %s 동안 진전 없음", stall)
			}
		}
	}
}

// The srt launcher waits for its child and resets the runtime before it
// exits. A host worker closes its pipe after shutting down its commands.
func trackWorkers(socket int, progress chan<- struct{}) error {
	defer unix.Close(socket)
	var workers sync.WaitGroup
	var result error
	var mu sync.Mutex
	for {
		f, err := workerPipe(socket)
		if err != nil {
			return err
		}
		if f == nil {
			break
		}
		workers.Go(func() {
			_, err := io.Copy(io.Discard, f)
			if err = errors.Join(err, f.Close()); err != nil {
				mu.Lock()
				result = errors.Join(result, err)
				mu.Unlock()
			}
			select {
			case progress <- struct{}{}:
			default:
			}
		})
	}
	workers.Wait()
	return result
}

func workerPipe(socket int) (*os.File, error) {
	var b [1]byte
	oob := make([]byte, unix.CmsgSpace(4))
	for {
		n, m, _, _, err := unix.Recvmsg(socket, b[:], oob, unix.MSG_CMSG_CLOEXEC)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			return nil, err
		}
		msgs, err := unix.ParseSocketControlMessage(oob[:m])
		if err != nil || len(msgs) != 1 {
			return nil, fmt.Errorf("워커 종료 파이프 수신 실패: %v", err)
		}
		fds, err := unix.ParseUnixRights(&msgs[0])
		if err != nil || len(fds) != 1 {
			return nil, fmt.Errorf("워커 종료 파이프 열기 실패: %v", err)
		}
		if err := unix.SetNonblock(fds[0], true); err != nil {
			return nil, errors.Join(err, unix.Close(fds[0]))
		}
		return os.NewFile(uintptr(fds[0]), "worker exit"), nil
	}
}
