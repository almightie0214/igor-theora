package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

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

func openGrantFolder(path string, access uint32) (*os.File, string, error) {
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), access|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, "", err
	}
	f := os.NewFile(uintptr(h), path)
	id, err := folderID(h)
	if err != nil {
		f.Close()
		return nil, "", err
	}
	return f, id, nil
}

func (d *AccessDenied) Grant() error {
	folder, id, err := openGrantFolder(d.path, 0)
	if err != nil {
		return err
	}
	defer folder.Close()
	info, err := folder.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(d.folder, info) {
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
	sid := user.User.Sid.String()
	program := filepath.Join(system, "icacls.exe")
	args := []string{d.path, "/grant", "*" + sid + ":(OI)(CI)(WDAC)"}
	if !d.tree {
		program, err = os.Executable()
		if err != nil {
			return err
		}
		args = []string{GrantFolderCommand, d.path, id, sid}
	}
	return runGrant(program, args, system, d.path)
}

func runGrant(program string, args []string, system, path string) error {
	// SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC | SEE_MASK_FLAG_NO_UI.
	s := shellExecuteInfo{mask: 0x40 | 0x100 | 0x400, verb: windows.StringToUTF16Ptr("runas"),
		file: windows.StringToUTF16Ptr(program), parameters: windows.StringToUTF16Ptr(windows.ComposeCommandLine(args)), directory: windows.StringToUTF16Ptr(system)}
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
		if args[0] == GrantFolderCommand {
			return fmt.Errorf("%s 권한 변경 실패: %w", path, windows.Errno(exit))
		}
		return fmt.Errorf("%s 권한 변경 실패 · icacls 종료 코드 %d", path, exit)
	}
	return nil
}

const GrantFolderCommand = "grant-folder-dac"

// GrantFolder changes only the opened directory. Even without inheritance,
// icacls walks the descendants. Do not fall back to a propagating write.
func GrantFolder(path, expected, user string) error {
	sid, err := windows.StringToSid(user)
	if err != nil {
		return err
	}
	folder, id, err := openGrantFolder(path, windows.READ_CONTROL|windows.WRITE_DAC)
	if err != nil {
		return err
	}
	defer folder.Close()
	h := windows.Handle(folder.Fd())
	if id != expected {
		return windows.ERROR_FILE_INVALID
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return windows.ERROR_INVALID_ACL
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	var pin runtime.Pinner
	pin.Pin(sid)
	defer pin.Unpin()
	entry := windows.EXPLICIT_ACCESS{AccessPermissions: windows.WRITE_DAC, AccessMode: windows.GRANT_ACCESS,
		Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_USER, TrusteeValue: windows.TrusteeValueFromSID(sid)}}
	next, err := windows.BuildSecurityDescriptor(nil, nil, []windows.EXPLICIT_ACCESS{entry}, nil, sd)
	if err != nil {
		return err
	}
	// Windows retains the auto-inherited flag only with the request bit.
	if control&windows.SE_DACL_AUTO_INHERITED != 0 {
		control |= windows.SE_DACL_AUTO_INHERIT_REQ
	}
	const mask = windows.SE_DACL_AUTO_INHERITED | windows.SE_DACL_AUTO_INHERIT_REQ | windows.SE_DACL_PROTECTED
	if err = next.SetControl(mask, control&mask); err != nil {
		return err
	}
	return windows.SetKernelObjectSecurity(h, windows.DACL_SECURITY_INFORMATION, next)
}
