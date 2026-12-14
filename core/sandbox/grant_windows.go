package sandbox

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Bound diagnostics independently of the number of inaccessible entries.
type grantFailures struct {
	count   int
	details []string
}

func (f *grantFailures) record(path string, err error) {
	f.count++
	if len(f.details) < 3 {
		f.details = append(f.details, fmt.Sprintf("%s · %v", path, err))
	}
}

func (f *grantFailures) Error() string {
	summary := fmt.Sprintf("하위 항목 %d곳의 권한 변경 실패 · 완료한 변경은 유지됩니다. 다음 샌드박스 실행 때 남은 권한 문제를 다시 확인합니다.", f.count)
	if f.count > len(f.details) {
		summary += fmt.Sprintf(" 처음 %d곳만 표시합니다.", len(f.details))
	}
	return summary + "\n" + strings.Join(f.details, "\n")
}

// The file provider can infer protection and inheritance on older ACLs.
// Read the stored descriptor and write only that object. Recomputing the
// entire tree from its parent can also change unrelated inherited entries.
func (failures *grantFailures) addWriteDAC(target *os.File, sid *windows.SID, flags byte) error {
	h := windows.Handle(target.Fd())
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	if flags&windows.INHERITED_ACE != 0 && control&windows.SE_DACL_PROTECTED != 0 {
		return nil
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return windows.ERROR_INVALID_ACL
	}
	updated, err := insertWriteDAC(acl, sid, flags)
	if err != nil {
		return err
	}
	if updated != nil {
		if err := writeGrantACL(h, updated, control); err != nil {
			return err
		}
	}
	if flags&windows.CONTAINER_INHERIT_ACE == 0 {
		return nil
	}
	children, err := target.ReadDir(-1)
	if err != nil {
		failures.record(target.Name(), fmt.Errorf("하위 목록 읽기 실패: %w", err))
	}
	for _, child := range children {
		if err := failures.grantChild(target, child, sid); err != nil {
			failures.record(filepath.Join(target.Name(), child.Name()), err)
		}
	}
	return nil
}

// Keep the original revision, order and bytes, including other grants to
// this SID. SetEntriesInAcl would merge masks instead of adding one ACE.
func insertWriteDAC(old *windows.ACL, sid *windows.SID, flags byte) (*windows.ACL, error) {
	const header = int(unsafe.Sizeof(windows.ACL{}))
	const sidOffset = int(unsafe.Offsetof(windows.ACCESS_ALLOWED_ACE{}.SidStart))
	entry := make([]byte, sidOffset+sid.Len())
	ace := (*windows.ACCESS_ALLOWED_ACE)(unsafe.Pointer(&entry[0]))
	ace.Header = windows.ACE_HEADER{AceType: windows.ACCESS_ALLOWED_ACE_TYPE, AceFlags: flags, AceSize: uint16(len(entry))}
	ace.Mask = windows.WRITE_DAC
	copy(entry[sidOffset:], unsafe.Slice((*byte)(unsafe.Pointer(sid)), sid.Len()))

	data := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(old)), header)...)
	inserted := false
	for i := range old.AceCount {
		var a *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(old, uint32(i), &a); err != nil {
			return nil, err
		}
		raw := unsafe.Slice((*byte)(unsafe.Pointer(a)), a.Header.AceSize)
		if bytes.Equal(raw, entry) {
			return nil, nil
		}
		// An explicit allow precedes inherited entries. An inherited
		// allow must not jump ahead of an existing inherited deny.
		if !inserted && flags&windows.INHERITED_ACE == 0 && a.Header.AceFlags&windows.INHERITED_ACE != 0 {
			data = append(data, entry...)
			inserted = true
		}
		data = append(data, raw...)
	}
	if !inserted {
		data = append(data, entry...)
	}
	if len(data) > 0xffff {
		return nil, windows.ERROR_ALLOTTED_SPACE_EXCEEDED
	}
	// AclSize is the WORD following the revision and padding.
	binary.LittleEndian.PutUint16(data[2:4], uint16(len(data)))
	next := (*windows.ACL)(unsafe.Pointer(&data[0]))
	next.AceCount++
	return next, nil
}

func writeGrantACL(h windows.Handle, acl *windows.ACL, control windows.SECURITY_DESCRIPTOR_CONTROL) error {
	next, err := windows.NewSecurityDescriptor()
	if err != nil {
		return err
	}
	if err = next.SetDACL(acl, true, false); err != nil {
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

// Open one component relative to the verified parent. Never follow a
// junction or grant through a hard link to an object outside the tree.
func (failures *grantFailures) grantChild(parent *os.File, child os.DirEntry, sid *windows.SID) error {
	name, err := windows.NewNTUnicodeString(child.Name())
	if err != nil {
		return err
	}
	attr := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(parent.Fd()), ObjectName: name, Attributes: windows.OBJ_DONT_REPARSE}
	attr.Length = uint32(unsafe.Sizeof(attr))
	access := uint32(windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE)
	if child.IsDir() {
		access |= windows.FILE_LIST_DIRECTORY
	}
	var h windows.Handle
	open := func(rights uint32) error {
		return windows.NtCreateFile(&h, rights, &attr, &windows.IO_STATUS_BLOCK{}, nil, 0,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
			windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	}
	err = open(access | windows.WRITE_DAC)
	if errors.Is(err, windows.STATUS_ACCESS_DENIED) {
		// A protected child need not grant WRITE_DAC or directory access.
		err = open(windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE)
	}
	if errors.Is(err, windows.STATUS_OBJECT_NAME_NOT_FOUND) {
		return nil
	}
	if status, ok := errors.AsType[windows.NTStatus](err); ok {
		return status.Errno()
	}
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), filepath.Join(parent.Name(), child.Name()))
	defer f.Close()
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return nil
	}
	flags := byte(windows.INHERITED_ACE)
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		flags |= windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE
	} else if info.NumberOfLinks != 1 {
		return nil
	}
	return failures.addWriteDAC(f, sid, flags)
}
