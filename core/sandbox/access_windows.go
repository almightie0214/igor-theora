package sandbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// Snapshot the requested names before starting the fork. A substituted
// drive is a DOS-device alias; directory links are never roots by alias.
func requestedTargets(p Policy) grantTargets {
	targets := grantTargets{}
	add := func(paths []string, scope string) {
		for _, path := range paths {
			targets[requestedName(path)] = scope
		}
	}
	add(p.AllowCreate, "allowCreate")
	add(p.AllowWrite, "allowWrite")
	add(p.DenyWrite, "deny")
	add(p.DenyRead, "deny")
	return targets
}

func requestedName(path string) string {
	path = normalizedRoot(path)
	volume := filepath.VolumeName(path)
	if len(volume) == 2 {
		var buf [32768]uint16
		if _, err := windows.QueryDosDevice(windows.StringToUTF16Ptr(volume), &buf[0], uint32(len(buf))); err == nil {
			if base, ok := strings.CutPrefix(windows.UTF16ToString(buf[:]), `\??\`); ok && filepath.IsAbs(base) {
				return normalizedRoot(filepath.Join(base, path[2:]))
			}
		}
	}
	return path
}

var errTargetChanged = errors.New("알림 뒤 대상이 바뀌어 권한을 주지 않음")

// Compare the full FILE_ID_INFO and final path on the very handle we use.
// No write to a link, a hard-linked file, or a redirected ancestor.
func checkGrantHandle(h windows.Handle, path, expected string) (bool, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return false, err
	}
	file := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || file && info.NumberOfLinks != 1 {
		return false, errTargetChanged
	}
	var id [24]byte
	if err := windows.GetFileInformationByHandleEx(h, windows.FileIdInfo, &id[0], uint32(len(id))); err != nil {
		return false, err
	}
	if fmt.Sprintf("%016x:%x", binary.LittleEndian.Uint64(id[:8]), id[8:]) != expected {
		return false, errTargetChanged
	}
	var name [32768]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &name[0], uint32(len(name)), 0)
	if err != nil {
		return false, err
	}
	if n >= uint32(len(name)) || normalizedRoot(windows.UTF16ToString(name[:n])) != normalizedRoot(path) {
		return false, errTargetChanged
	}
	return file, nil
}

func openGrantTarget(path, expected string, access uint32) (windows.Handle, bool, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, false, err
	}
	h, err := windows.CreateFile(name, access|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, false, err
	}
	file, err := checkGrantHandle(h, path, expected)
	if err != nil {
		windows.CloseHandle(h)
		return 0, false, err
	}
	return h, file, nil
}

func verifyGrantTarget(path, id string) (bool, error) {
	h, file, err := openGrantTarget(path, id, 0)
	if err != nil {
		return false, err
	}
	return file, windows.CloseHandle(h)
}

func (d *AccessDenied) Grant() error {
	h, _, err := openGrantTarget(d.path, d.id, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	sid := user.User.Sid.String()
	program, err := os.Executable()
	if err != nil {
		return err
	}
	mode := "single"
	if d.tree {
		mode = "tree"
	}
	args := []string{GrantFolderCommand, mode, d.path, d.id, sid}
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
	switch {
	case exit == 0:
		return nil
	case exit == changedExit:
		return errTargetChanged
	case exit&0xffff0000 == windowsExit:
		return fmt.Errorf("%s 권한 변경 실패: %w", path, windows.Errno(exit&0xffff))
	default:
		return fmt.Errorf("%s 권한 변경 도중 Theora가 종료됨 · 종료 코드 %d", path, exit)
	}
}

const (
	GrantFolderCommand = "grant-folder-dac"
	changedExit        = 0x20010000
	windowsExit        = 0x20020000
)

// Only tagged codes carry a Windows error. Process failures (e.g. a Go
// panic) must never be mistaken for file-system diagnostics.
func GrantExit(mode, path, expected, user string) int {
	err := grantAccess(mode, path, expected, user)
	if err == nil {
		return 0
	}
	if errors.Is(err, errTargetChanged) {
		return changedExit
	}
	if code, ok := errors.AsType[windows.Errno](err); ok && code <= 0xffff {
		return windowsExit | int(code)
	}
	fmt.Fprintln(os.Stderr, err)
	return 1
}

func grantAccess(mode, path, expected, user string) error {
	if mode != "tree" && mode != "single" || !filepath.IsAbs(path) || filepath.Clean(path) != path || mode == "tree" && filepath.Dir(path) == path {
		return windows.ERROR_INVALID_PARAMETER
	}
	sid, err := windows.StringToSid(user)
	if err != nil {
		return err
	}
	h, file, err := openGrantTarget(path, expected, windows.READ_CONTROL|windows.WRITE_DAC)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if file && mode == "tree" {
		return windows.ERROR_DIRECTORY
	}
	return addWriteDAC(h, sid, mode == "tree")
}

func addWriteDAC(h windows.Handle, sid *windows.SID, tree bool) error {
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
	if tree {
		entry.Inheritance = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
		updated, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{entry}, acl)
		if err != nil {
			return err
		}
		return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, updated, nil)
	}
	// Do not propagate or enumerate descendants for a single object.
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
