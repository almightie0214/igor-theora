package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/theora"
	"golang.org/x/sys/windows"
)

func quitPipe(id string) *uint16 { return windows.StringToUTF16Ptr(`\\.\pipe\` + id + ".quit") }

// Only the desktop owner can request shutdown. The pipe lifetime is the
// application's, including when the window is closed to the tray.
func (d *desktop) serveQuit() error {
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;OW)")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	pipe, err := windows.CreateNamedPipe(quitPipe(d.id), windows.PIPE_ACCESS_OUTBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 65536, 0, 0, &sa)
	if err != nil {
		return err
	}
	go func() {
		f := os.NewFile(uintptr(pipe), "quit")
		defer f.Close()
		for {
			if err := windows.ConnectNamedPipe(pipe, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
				return
			}
			done := make(chan struct{})
			d.post(func() { defer close(done); d.shutdown(f) })
			<-done
			windows.FlushFileBuffers(pipe)
			if d.finished.Load() {
				return
			}
			if windows.DisconnectNamedPipe(pipe) != nil {
				return
			}
		}
	}()
	return nil
}

func quitInstalled() error {
	home, err := config.InstalledHome()
	if err != nil {
		return err
	}
	steps := make(chan string)
	done := make(chan error, 1)
	go func() {
		report := func(s string) { steps <- s }
		pipe, e := windows.CreateFile(quitPipe(config.DesktopID(home)), windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
		switch {
		case errors.Is(e, windows.ERROR_FILE_NOT_FOUND):
			done <- theora.StopInstalledHome(home, report)
		case e != nil:
			done <- e
		default:
			done <- waitDesktop(pipe, report)
		}
	}()
	last := "앱과 서버의 종료 응답 대기"
	idle := time.NewTimer(time.Minute)
	defer idle.Stop()
	fmt.Println(last)
	for {
		select {
		case err := <-done:
			return err
		case s := <-steps:
			if last != s && s != "" {
				last = s
				fmt.Println(s)
				idle.Reset(time.Minute)
			}
		case <-idle.C:
			return fmt.Errorf("%s · 1분 동안 진행 단계가 바뀌지 않았습니다. 앱에서 종료 상태를 확인하세요", last)
		}
	}
}

func waitDesktop(pipe windows.Handle, report func(string)) error {
	f := os.NewFile(uintptr(pipe), "quit")
	defer f.Close()
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(pipe, &pid); err != nil {
		return err
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := lines.Text()
		if why, ok := strings.CutPrefix(line, "!"); ok {
			return errors.New(why)
		}
		if line == "." {
			report("앱 프로세스 종료 대기")
			if _, err = windows.WaitForSingleObject(process, windows.INFINITE); err != nil {
				return err
			}
			var code uint32
			if err = windows.GetExitCodeProcess(process, &code); err != nil {
				return err
			}
			if code != 0 {
				return fmt.Errorf("앱 종료 코드 %d", code)
			}
			return nil
		}
		report(line)
	}
	return errors.Join(errors.New("앱에서 종료 결과를 받지 못했습니다"), lines.Err())
}
