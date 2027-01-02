package elevated

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/windows"
)

const (
	GrantFolder      = "grant-folder-dac"
	GrantFailed      = 0x20010000
	GrantReplyFailed = 0x20020000
	GrantBuffer      = 65536
	GrantPipe        = `\\.\pipe\theora-grant-`
)

var ErrMultipleLinks = lang.Errorf("이름이 여럿인 파일이라 권한을 바꾸지 않음")
var errPartialGrant = lang.Errorf("하위 일부에 권리를 주지 못함")
var ErrTargetChanged = lang.Errorf("알림 뒤 대상이 바뀌어 권한을 주지 않음")

func FileID(h windows.Handle) (string, error) {
	var id [24]byte
	if err := windows.GetFileInformationByHandleEx(h, windows.FileIdInfo, &id[0], uint32(len(id))); err != nil {
		return "", err
	}
	return fmt.Sprintf("%016x:%x", binary.LittleEndian.Uint64(id[:8]), id[8:]), nil
}

// Normalized names an absolute path the same however it is spelled. It resolves no links.
func Normalized(path string) string {
	path = strings.ToLower(filepath.Clean(path))
	if unc, ok := strings.CutPrefix(path, `\\?\unc\`); ok {
		return `\\` + unc
	}
	return strings.TrimPrefix(path, `\\?\`)
}

// Compare the full FILE_ID_INFO and final path on the very handle we use.
// No write to a link, a hard-linked file, or a redirected ancestor.
func checkHandle(h windows.Handle, path, expected string) (bool, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return false, err
	}
	file := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return false, ErrTargetChanged
	}
	if file && info.NumberOfLinks > 1 {
		return false, fmt.Errorf("%w · %s", ErrMultipleLinks, path)
	}
	if file && info.NumberOfLinks == 0 {
		return false, ErrTargetChanged
	}
	id, err := FileID(h)
	if err != nil {
		return false, err
	}
	if id != expected {
		return false, ErrTargetChanged
	}
	final, err := nameOf(h)
	if err != nil {
		return false, err
	}
	if Normalized(final) != Normalized(path) {
		return false, ErrTargetChanged
	}
	return file, nil
}

func nameOf(h windows.Handle) (string, error) {
	var name [32768]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &name[0], uint32(len(name)), 0)
	if err != nil {
		return "", err
	}
	if n >= uint32(len(name)) {
		return "", ErrTargetChanged
	}
	return windows.UTF16ToString(name[:n]), nil
}

func OpenHandle(path string, access uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(name, access|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

func OpenTarget(path, expected string, access uint32) (windows.Handle, bool, error) {
	h, err := OpenHandle(path, access)
	if err != nil {
		return 0, false, err
	}
	file, err := checkHandle(h, path, expected)
	if err != nil {
		windows.CloseHandle(h)
		return 0, false, err
	}
	return h, file, nil
}

// Never accept an output path or allow the pipe server to impersonate
// the elevated client. The reply is diagnostic only, never authorization.
func GrantExit(args []string) int {
	if len(args) != 5 || len(args[4]) < 26 || len(args[4]) > 64 {
		return GrantReplyFailed
	}
	for _, ch := range args[4] {
		if !(ch >= 'A' && ch <= 'Z' || ch >= '2' && ch <= '7') {
			return GrantReplyFailed
		}
	}
	lang.Set(lang.Language(strings.ToLower(args[4][26:])))
	pipe, err := windows.CreateFile(windows.StringToUTF16Ptr(GrantPipe+args[4]), windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
	if err != nil {
		return GrantReplyFailed
	}
	defer windows.CloseHandle(pipe)
	if err = grantAccess(args[0], args[1], args[2], args[3]); err == nil {
		return 0
	}
	msg := []byte(err.Error())
	if len(msg) > GrantBuffer {
		msg = append(msg[:GrantBuffer-3], "..."...)
	}
	var n uint32
	if err := windows.WriteFile(pipe, msg, &n, nil); err != nil || int(n) != len(msg) {
		return GrantReplyFailed
	}
	return GrantFailed
}

func grantAccess(mode, path, expected, user string) error {
	if mode != "tree" && mode != "single" || !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == path {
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
	h, file, err := OpenTarget(path, expected, access)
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
