package main

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/theora"
	"golang.org/x/sys/windows"
)

const waitAccess = windows.SYNCHRONIZE | windows.PROCESS_QUERY_LIMITED_INFORMATION

// Every caller observes the same shutdown. A stalled or disconnected reader
// only holds its own pipe instance, never the window thread or the listener.
type quitStatus struct {
	sync.Mutex
	current *quitAttempt
}

type quitAttempt struct {
	line    string
	changed chan struct{}
}

// Called with the status locked. A caller stays with the attempt it joined
// even if a retry starts before it has read the previous failure.
func (q *quitStatus) attempt() *quitAttempt {
	if q.current == nil {
		q.current = &quitAttempt{changed: make(chan struct{})}
	}
	return q.current
}

func (d *desktop) publishQuit(line string) {
	q := &d.quitting
	q.Lock()
	defer q.Unlock()
	a := q.attempt()
	a.line = line
	close(a.changed)
	if strings.HasPrefix(line, "!") {
		q.current = nil
		d.closing.Store(false)
	} else if line != "." {
		a.changed = make(chan struct{})
	}
}

func (d *desktop) replyQuit(pipe windows.Handle) {
	f := os.NewFile(uintptr(pipe), "quit")
	defer f.Close()
	q := &d.quitting
	q.Lock()
	start := q.current == nil && !d.closing.Load()
	attempt := q.attempt()
	q.Unlock()
	if start {
		d.post(func() {
			q.Lock()
			current := q.current == attempt
			q.Unlock()
			if current {
				d.quit()
			}
		})
	}
	for {
		q.Lock()
		line, changed := attempt.line, attempt.changed
		q.Unlock()
		if line != "" {
			if _, err := fmt.Fprintln(f, line); err != nil {
				return
			}
			if line == "." || strings.HasPrefix(line, "!") {
				windows.FlushFileBuffers(pipe)
				return
			}
		}
		<-changed
	}
}

// A standard token of the same user can wait on an elevated desktop and
// inspect its exit code, without receiving any control over the process.
func allowWait(sid *windows.SID) error {
	proc := windows.CurrentProcess()
	sd, err := windows.GetSecurityInfo(proc, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	old, _, err := sd.DACL()
	if err != nil {
		return err
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{AccessPermissions: waitAccess, AccessMode: windows.GRANT_ACCESS,
		Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_USER, TrusteeValue: windows.TrusteeValueFromSID(sid)}}}, old)
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(proc, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func pipeName(sid, nonce string) *uint16 {
	return windows.StringToUTF16Ptr(`\\.\pipe\Theora.quit.` + sid + "." + nonce)
}

func (d *desktop) serveQuit() error {
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	if token.IsElevated() {
		if err = allowWait(user.User.Sid); err != nil {
			return err
		}
	}
	sid := user.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;;GA;;;" + sid + ")")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	nonce := rand.Text()
	name := pipeName(sid, nonce)
	listen := func(flags uint32) (windows.Handle, error) {
		return windows.CreateNamedPipe(name, windows.PIPE_ACCESS_OUTBOUND|flags, windows.PIPE_REJECT_REMOTE_CLIENTS, windows.PIPE_UNLIMITED_INSTANCES, 65536, 0, 0, &sa)
	}
	pipe, err := listen(windows.FILE_FLAG_FIRST_PIPE_INSTANCE)
	if err != nil {
		return err
	}
	if err = publishQuit(d.home, nonce, sa); err != nil {
		windows.CloseHandle(pipe)
		return err
	}
	go func() {
		for {
			if e := windows.ConnectNamedPipe(pipe, nil); e != nil && !errors.Is(e, windows.ERROR_PIPE_CONNECTED) {
				windows.CloseHandle(pipe)
				if errors.Is(e, windows.ERROR_NO_DATA) {
					pipe, e = listen(0)
					if e == nil {
						continue
					}
				}
				d.post(func() { d.report(e) })
				return
			}
			go d.replyQuit(pipe)
			next, e := listen(0)
			if e != nil {
				d.post(func() { d.report(e) })
				return
			}
			pipe = next
		}
	}()
	return nil
}

// Publish only after reserving a fresh pipe. The kernel closes the
// non-inheritable file and deletes the endpoint even on process failure.
func publishQuit(home, nonce string, sa windows.SecurityAttributes) error {
	path := config.DesktopQuitPath(home)
	if err := fileio.EnsurePrivateDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	busy, err := config.CleanDesktopQuit(home)
	if err != nil {
		return err
	}
	if busy {
		return lang.Errorf("다른 프로그램이 Theora 종료 파일을 사용 중입니다. 실행 중인 Theora를 끝낸 뒤 다시 시도하세요 · %s", path)
	}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_WRITE|windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, &sa, windows.CREATE_NEW, windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err != nil {
		return fmt.Errorf("%s · %w", path, err)
	}
	var n uint32
	if err = windows.WriteFile(h, []byte(fmt.Sprintf("%d %s", os.Getpid(), nonce)), &n, nil); err != nil {
		return fmt.Errorf("%s · %w", path, errors.Join(err, windows.CloseHandle(h)))
	}
	return nil
}

func requestQuit(home string, report func(string)) error {
	busy, err := config.CleanDesktopQuit(home)
	if err != nil {
		return err
	}
	if !busy {
		return theora.StopInstalledHome(home, report)
	}
	path := config.DesktopQuitPath(home)
	name := windows.StringToUTF16Ptr(path)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if errors.Is(err, os.ErrNotExist) {
		return theora.StopInstalledHome(home, report)
	}
	if err != nil {
		return fmt.Errorf("%s · %w", path, err)
	}
	f := os.NewFile(uintptr(h), path)
	var pid uint32
	var nonce string
	_, err = fmt.Fscan(f, &pid, &nonce)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("%s · %w", path, err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	process, err := windows.OpenProcess(waitAccess, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return theora.StopInstalledHome(home, report)
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	pipe := pipeName(user.User.Sid.String(), nonce)
	if err = connectQuit(pipe, pid, report); err != nil {
		return err
	}
	report(lang.Say("앱 프로세스 종료 대기"))
	if _, err = windows.WaitForSingleObject(process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err = windows.GetExitCodeProcess(process, &code); err != nil {
		return err
	}
	if code != 0 {
		return lang.Errorf("앱 종료 코드 %d", code)
	}
	return nil
}

func connectQuit(pipe *uint16, pid uint32, report func(string)) error {
	for {
		handle, e := windows.CreateFile(pipe, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
		if errors.Is(e, windows.ERROR_PIPE_BUSY) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if e == nil {
			e = readReply(handle, pid, report)
		}
		// The app may have finished a tray-initiated shutdown before the
		// request arrived. Only the process handle determines success.
		if errors.Is(e, os.ErrNotExist) || errors.Is(e, windows.ERROR_BROKEN_PIPE) || errors.Is(e, windows.ERROR_PIPE_NOT_CONNECTED) || errors.Is(e, windows.ERROR_NO_DATA) {
			return nil
		}
		return e
	}
}

func readReply(pipe windows.Handle, expected uint32, report func(string)) error {
	f := os.NewFile(uintptr(pipe), "quit")
	defer f.Close()
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(pipe, &pid); err != nil {
		return err
	}
	if expected != pid {
		return lang.Errorf("종료 응답을 보낸 프로그램이 실행 중인 앱과 다릅니다")
	}
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := lines.Text()
		if why, ok := strings.CutPrefix(line, "!"); ok {
			return errors.New(why)
		}
		if line == "." {
			return nil
		}
		report(line)
	}
	return lines.Err()
}

func quitInstalled() error {
	home, err := config.InstalledHome()
	if err != nil {
		return err
	}
	steps := make(chan string)
	done := make(chan error, 1)
	go func() { done <- requestQuit(home, func(s string) { steps <- s }) }()
	last := lang.Say("앱과 서버의 종료 응답 대기")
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
			return lang.Errorf("%s · 1분 동안 진행 단계가 바뀌지 않았습니다. 앱에서 종료 상태를 확인하세요", last)
		}
	}
}
