package sandbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

// Snapshot only the requested spelling and identity. Never redirect a
// command, an approval or a cleanup to a different path.
func requestedTargets(p Policy) grantTargets {
	targets := grantTargets{}
	add := func(paths []string, scope string) {
		for _, path := range paths {
			var id string
			if scope != "deny" {
				id, _ = directoryID(path)
			}
			targets[normalizedRoot(path)] = grantTarget{scope: scope, id: id}
		}
	}
	add(p.AllowCreate, "allowCreate")
	add(p.AllowWrite, "allowWrite")
	add(p.DenyWrite, "deny")
	add(p.DenyRead, "deny")
	return targets
}

func directoryID(path string) (string, error) {
	h, err := openGrantHandle(path, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil {
		return "", err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return "", errTargetChanged
	}
	return grantID(h)
}

func CheckVolumeWrite(path string) error {
	if !volumeRoot(path) {
		return nil
	}
	h, err := openGrantHandle(path, windows.WRITE_DAC)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return volumeGuidance(path)
	}
	if err != nil {
		return err
	}
	return windows.CloseHandle(h)
}

func grantID(h windows.Handle) (string, error) {
	var id [24]byte
	if err := windows.GetFileInformationByHandleEx(h, windows.FileIdInfo, &id[0], uint32(len(id))); err != nil {
		return "", err
	}
	return fmt.Sprintf("%016x:%x", binary.LittleEndian.Uint64(id[:8]), id[8:]), nil
}

var errPartialGrant = errors.New("하위 일부에 권리를 주지 못함")
var errTargetChanged = errors.New("알림 뒤 대상이 바뀌어 권한을 주지 않음")

// Compare the full FILE_ID_INFO and final path on the very handle we use.
// No write to a link, a hard-linked file, or a redirected ancestor.
func checkGrantHandle(h windows.Handle, path, expected string) (bool, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return false, err
	}
	file := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return false, errTargetChanged
	}
	if file && info.NumberOfLinks > 1 {
		return false, fmt.Errorf("%w · %s", errMultipleLinks, path)
	}
	if file && info.NumberOfLinks == 0 {
		return false, errTargetChanged
	}
	id, err := grantID(h)
	if err != nil {
		return false, err
	}
	if id != expected {
		return false, errTargetChanged
	}
	final, err := grantName(h)
	if err != nil {
		return false, err
	}
	if normalizedRoot(final) != normalizedRoot(path) {
		return false, errTargetChanged
	}
	return file, nil
}

func grantName(h windows.Handle) (string, error) {
	var name [32768]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &name[0], uint32(len(name)), 0)
	if err != nil {
		return "", err
	}
	if n >= uint32(len(name)) {
		return "", errTargetChanged
	}
	return windows.UTF16ToString(name[:n]), nil
}

func openGrantHandle(path string, access uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(name, access|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

func openGrantTarget(path, expected string, access uint32) (windows.Handle, bool, error) {
	h, err := openGrantHandle(path, access)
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
	// A person may already have repaired the denied object outside the
	// console. Verify its identity and avoid an unnecessary elevation.
	path, id := d.path, d.id
	if d.file != "" {
		path, id = d.file, d.fileID
		if _, err := verifyGrantTarget(d.path, d.id); err != nil {
			return err
		}
	}
	h, _, err := openGrantTarget(path, id, windows.WRITE_DAC)
	if err == nil {
		return windows.CloseHandle(h)
	}
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return err
	}
	if _, err = verifyGrantTarget(path, id); err != nil {
		return err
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
	case exit == linkedExit:
		return fmt.Errorf("%w · %s", errMultipleLinks, path)
	case exit == partialExit:
		return fmt.Errorf("%s 하위 일부에 권리를 주지 못했습니다. 셸 명령을 다시 실행하면 남은 항목을 알립니다.", path)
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
	partialExit        = 0x20030000
	linkedExit         = 0x20040000
)

// Only tagged codes carry a Windows error. Process failures (e.g. a Go
// panic) must never be mistaken for file-system diagnostics.
func GrantExit(args []string, diagnostics io.Writer) int {
	if len(args) != 4 {
		return windowsExit | int(windows.ERROR_INVALID_PARAMETER)
	}
	err := grantAccess(args[0], args[1], args[2], args[3])
	if err == nil {
		return 0
	}
	if errors.Is(err, errPartialGrant) {
		return partialExit
	}
	if errors.Is(err, errMultipleLinks) {
		fmt.Fprintln(diagnostics, err)
		return linkedExit
	}
	if errors.Is(err, errTargetChanged) {
		return changedExit
	}
	if code, ok := errors.AsType[windows.Errno](err); ok && code <= 0xffff {
		return windowsExit | int(code)
	}
	fmt.Fprintln(diagnostics, err)
	return 1
}

func grantAccess(mode, path, expected, user string) error {
	if mode != "tree" && mode != "single" || !filepath.IsAbs(path) || filepath.Clean(path) != path || volumeRoot(path) {
		return windows.ERROR_INVALID_PARAMETER
	}
	sid, err := windows.StringToSid(user)
	if err != nil {
		return err
	}
	access := uint32(windows.READ_CONTROL | windows.WRITE_DAC)
	if mode == "tree" {
		access |= windows.FILE_LIST_DIRECTORY
	}
	h, file, err := openGrantTarget(path, expected, access)
	if err != nil {
		return err
	}
	target := os.NewFile(uintptr(h), path)
	defer target.Close()
	if file {
		return windows.ERROR_DIRECTORY
	}
	var flags byte
	if mode == "tree" {
		flags = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE
	}
	var failures grantFailures
	if err := failures.addWriteDAC(target, sid, flags); err != nil {
		return err
	}
	if failures.partial {
		return errPartialGrant
	}
	return nil
}
