package sandbox

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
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

// NeedsReadGrant reports whether the sandbox's account reads a folder only by a grant, and one can be given. What srt lets
// that account or its group do there does not count, as another session may take it back. A folder whose permissions cannot
// be read or changed stays as it is: srt would not start with a grant for it.
func NeedsReadGrant(dir string) bool {
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return false // Without a list everyone reads it.
	}
	missing := windows.ACCESS_MASK(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE)
	for i := range acl.AceCount {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, uint32(i), &ace); err != nil {
			return false
		}
		here := ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0
		if here && anyAccount((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			missing &^= ace.Mask
		}
	}
	if missing == 0 {
		return false
	}
	h, err := openGrantHandle(dir, windows.WRITE_DAC)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// anyAccount tells the groups that every account of this computer is in, and so the sandbox's.
func anyAccount(sid *windows.SID) bool {
	return sid.IsWellKnown(windows.WinWorldSid) || sid.IsWellKnown(windows.WinAuthenticatedUserSid) || sid.IsWellKnown(windows.WinBuiltinUsersSid)
}

func grantID(h windows.Handle) (string, error) {
	var id [24]byte
	if err := windows.GetFileInformationByHandleEx(h, windows.FileIdInfo, &id[0], uint32(len(id))); err != nil {
		return "", err
	}
	return fmt.Sprintf("%016x:%x", binary.LittleEndian.Uint64(id[:8]), id[8:]), nil
}

var errPartialGrant = lang.Errorf("하위 일부에 권리를 주지 못함")
var errTargetChanged = lang.Errorf("알림 뒤 대상이 바뀌어 권한을 주지 않음")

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
	program, err := config.AdminProgram("theora-admin.exe")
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
	// Keep the five arguments understood by installed helpers.
	nonce := rand.Text()[:26] + strings.ToUpper(string(lang.Current()))
	pipe, err := newGrantPipe(nonce)
	if err != nil {
		return lang.Errorf("권한 변경 결과 통로 준비 실패: %w", err)
	}
	defer windows.CloseHandle(pipe)
	args = append(args, nonce)
	exit, err := runElevated(program, args, system)
	if err != nil {
		return err
	}
	if exit == 0 {
		return nil
	}
	if exit == grantFailed {
		var buf [grantBuffer]byte
		var n uint32
		if err := windows.ReadFile(pipe, buf[:], &n, nil); err != nil {
			return lang.Errorf("%s 권한 변경 결과 읽기 실패: %w", path, err)
		}
		return lang.Errorf("%s 권한 변경 실패 · %s", path, buf[:n])
	}
	if exit == grantReplyFailed {
		return lang.Errorf("%s 권한 변경 결과를 전달하지 못했습니다", path)
	}
	return lang.Errorf("%s 권한 변경 도중 Theora가 종료됨 · 종료 코드 %d", path, exit)
}

func runElevated(program string, args []string, system string) (uint32, error) {
	// SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC | SEE_MASK_FLAG_NO_UI.
	s := shellExecuteInfo{mask: 0x40 | 0x100 | 0x400, verb: windows.StringToUTF16Ptr("runas"),
		file: windows.StringToUTF16Ptr(program), parameters: windows.StringToUTF16Ptr(windows.ComposeCommandLine(args)), directory: windows.StringToUTF16Ptr(system)}
	s.size = uint32(unsafe.Sizeof(s))
	proc := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	ok, _, err := proc.Call(uintptr(unsafe.Pointer(&s)))
	if ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, lang.Errorf("관리자 승인을 취소함")
		}
		return 0, lang.Errorf("%s 관리자 실행 실패 · %w", program, err)
	}
	defer windows.CloseHandle(s.process)
	if _, err = windows.WaitForSingleObject(s.process, windows.INFINITE); err != nil {
		return 0, err
	}
	var exit uint32
	if err = windows.GetExitCodeProcess(s.process, &exit); err != nil {
		return 0, err
	}
	return exit, nil
}

const (
	GrantFolderCommand = "grant-folder-dac"
	grantFailed        = 0x20010000
	grantReplyFailed   = 0x20020000
	grantBuffer        = 65536
	grantPrefix        = `\\.\pipe\theora-grant-`
)

// ShellExecuteEx cannot inherit a redirected stderr. The parent owns the
// only inbound instance. Reserve the whole reply so the child can exit
// before the parent reads it. A canceled launch never starts a read.
func newGrantPipe(nonce string) (windows.Handle, error) {
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;OW)(A;;GW;;;BA)")
	if err != nil {
		return 0, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	return windows.CreateNamedPipe(windows.StringToUTF16Ptr(grantPrefix+nonce), windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_REJECT_REMOTE_CLIENTS|windows.PIPE_NOWAIT, 1, 0, grantBuffer, 0, &sa)
}

// Never accept an output path or allow the pipe server to impersonate
// the elevated client. The reply is diagnostic only, never authorization.
func GrantExit(args []string) int {
	if len(args) != 5 || len(args[4]) < 26 || len(args[4]) > 64 {
		return grantReplyFailed
	}
	for _, ch := range args[4] {
		if !(ch >= 'A' && ch <= 'Z' || ch >= '2' && ch <= '7') {
			return grantReplyFailed
		}
	}
	lang.Set(lang.Language(strings.ToLower(args[4][26:])))
	pipe, err := windows.CreateFile(windows.StringToUTF16Ptr(grantPrefix+args[4]), windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
	if err != nil {
		return grantReplyFailed
	}
	defer windows.CloseHandle(pipe)
	if err = grantAccess(args[0], args[1], args[2], args[3]); err == nil {
		return 0
	}
	msg := []byte(err.Error())
	if len(msg) > grantBuffer {
		msg = append(msg[:grantBuffer-3], "..."...)
	}
	var n uint32
	if err := windows.WriteFile(pipe, msg, &n, nil); err != nil || int(n) != len(msg) {
		return grantReplyFailed
	}
	return grantFailed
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
	if failures.first != nil {
		return fmt.Errorf("%w · %w", errPartialGrant, failures.first)
	}
	return nil
}
