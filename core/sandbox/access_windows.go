package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var dacMessage = regexp.MustCompile(`'((?:\\\\\?\\)?[a-zA-Z]:\\[^:\r\n]+)' \(owner: (.+)\): WRITE_DAC 권리가 없음`)

func accessError(detail string, fallback error) error {
	var denials []error
	for _, m := range dacMessage.FindAllStringSubmatch(detail, -1) {
		if denied := accessDenied(m); denied != nil {
			denials = append(denials, denied)
		}
	}
	if len(denials) == 0 {
		return fallback
	}
	return errors.Join(denials...)
}

func accessDenied(m []string) *AccessDenied {
	path := strings.TrimPrefix(m[1], `\\?\`)
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	owner := m[2]
	if sid, err := windows.StringToSid(owner); err == nil {
		if _, _, _, err = sid.LookupAccount(""); errors.Is(err, windows.ERROR_NONE_MAPPED) {
			owner += " (이전 Windows 설치의 계정으로 보임)"
		}
	}
	return &AccessDenied{path, owner, info}
}

// ShellExecuteEx, unlike ShellExecute, returns a process handle and an exit status.
type shellExecuteInfo struct {
	size, mask                        uint32
	hwnd                              windows.Handle
	verb, file, parameters, directory *uint16
	show                              int32
	instance, idList, class, key      windows.Handle
	hotkey                            uint32
	icon, process                     windows.Handle
}

func (d *AccessDenied) Grant() error {
	info, err := os.Lstat(d.path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !os.SameFile(d.folder, info) {
		return errors.New("알림 뒤 폴더가 바뀌어 권한을 주지 않음")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	args := windows.ComposeCommandLine([]string{d.path, "/grant", "*" + user.User.Sid.String() + ":(OI)(CI)(WDAC)"})
	// SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC | SEE_MASK_FLAG_NO_UI.
	s := shellExecuteInfo{mask: 0x40 | 0x100 | 0x400, verb: windows.StringToUTF16Ptr("runas"),
		file: windows.StringToUTF16Ptr(filepath.Join(system, "icacls.exe")), parameters: windows.StringToUTF16Ptr(args), directory: windows.StringToUTF16Ptr(system)}
	s.size = uint32(unsafe.Sizeof(s))
	proc := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	ok, _, err := proc.Call(uintptr(unsafe.Pointer(&s)))
	if ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("관리자 승인을 취소함")
		}
		return fmt.Errorf("권한 변경 실행 실패: %w", err)
	}
	defer windows.CloseHandle(s.process)
	if _, err = windows.WaitForSingleObject(s.process, windows.INFINITE); err != nil {
		return err
	}
	var exit uint32
	if err = windows.GetExitCodeProcess(s.process, &exit); err != nil {
		return err
	}
	if exit != 0 {
		return fmt.Errorf("%s 권한 변경 실패 · icacls 종료 코드 %d", d.path, exit)
	}
	return nil
}
