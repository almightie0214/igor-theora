package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/unix"
)

// SIGKILL targets the command group. A child that started a new session
// can still hold either pipe. Its writes must not postpone our reply.
func (j *runningJob) stop() (string, error) {
	if err := j.kill(0); err != nil {
		return "", err
	}
	for {
		live, err := j.processGroup.live()
		if err != nil {
			return "", err
		}
		if !live {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return j.streams.disconnectWriters(), nil
}

func (g processGroup) live() (bool, error) {
	if errors.Is(unix.Kill(-int(g), 0), unix.ESRCH) {
		return false, nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		group, err := unix.Getpgid(pid)
		if err != nil || group != int(g) {
			continue
		}
		// An unreaped zombie is still in the group but owns no resources.
		state, _, _, err := processStat(pid)
		if processGone(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		if state != "Z" && state != "X" {
			return true, nil
		}
	}
	return false, nil
}

// A hung-up pipe can still have buffered data. Let its copier reach EOF.
// Only disconnect pipes that still have writers outside the stopped group.
func (s *jobStreams) disconnectWriters() string {
	var held []string
	for i, r := range s.readers {
		raw, err := r.SyscallConn()
		if err != nil {
			continue
		}
		var pipe string
		var hungUp bool
		err = raw.Control(func(fd uintptr) {
			poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
			if _, err := unix.Poll(poll, 0); err == nil && poll[0].Revents&unix.POLLHUP != 0 {
				hungUp = true
				return
			}
			pipe, _ = os.Readlink(fmt.Sprintf("/proc/self/fd/%d", fd))
		})
		if err != nil || hungUp {
			continue
		}
		// Determine all owners before closing either pipe: a broken
		// stdout can cause the writer to exit and close stderr too.
		defer r.Close()
		stream := []string{lang.Say("표준 출력"), lang.Say("오류 출력")}[i]
		held = append(held, stream+" ("+pipeWriters(pipe)+")")
	}
	if len(held) == 0 {
		return ""
	}
	return lang.Say("명령의 프로세스 그룹은 끝났지만 그룹 밖에 출력을 쥔 자식 프로세스가 남아 다음 출력을 끊었습니다: %s", strings.Join(held, ", "))
}

func pipeWriters(pipe string) string {
	if pipe == "" {
		return lang.Say("PID 확인 불가")
	}
	entries, _ := os.ReadDir("/proc")
	var owners []string
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		dir := filepath.Join("/proc", entry.Name(), "fd")
		fds, _ := os.ReadDir(dir)
		for _, fd := range fds {
			if target, _ := os.Readlink(filepath.Join(dir, fd.Name())); target == pipe {
				owners = append(owners, "PID "+entry.Name())
				break
			}
		}
	}
	if len(owners) == 0 {
		return lang.Say("PID 확인 불가")
	}
	return strings.Join(owners, ", ")
}
