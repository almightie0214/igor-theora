//go:build windows

package fileio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

const maxReparseDataBufferSize = 16 * 1024

// LinkDir creates a Windows NTFS directory junction at link pointing to target.
func LinkDir(target, link string) error {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	info, err := os.Stat(absTarget)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("link target is not a directory: %s", target)
	}
	buf, err := mountPointReparseData(absTarget)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
		return err
	}
	if err := os.Mkdir(link, 0755); err != nil {
		return err
	}
	if err := setMountPoint(link, buf); err != nil {
		return errors.Join(err, os.Remove(link))
	}
	return nil
}

// IsDirLink reports whether path is a directory junction or symlink.
func IsDirLink(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0, nil
}

// UnlinkDir removes link only when it is a directory link, leaving the target directory intact.
func UnlinkDir(link string) error {
	ok, err := IsDirLink(link)
	if err != nil {
		return err
	}
	if !ok {
		if _, statErr := os.Lstat(link); errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("not a directory link: %s", link)
	}
	err = retry(func() error { return os.Remove(link) }, time.Sleep, transientError)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func mountPointReparseData(absTarget string) ([]byte, error) {
	printName := strings.TrimPrefix(filepath.Clean(absTarget), `\\?\`)
	subUTF16 := utf16.Encode([]rune(`\??\` + printName))
	printUTF16 := utf16.Encode([]rune(printName))
	subBytes, printBytes := len(subUTF16)*2, len(printUTF16)*2
	dataLen := 8 + subBytes + 2 + printBytes + 2
	if 8+dataLen > maxReparseDataBufferSize {
		return nil, fmt.Errorf("junction target path too long: %s", absTarget)
	}
	buf := make([]byte, 8+dataLen)
	binary.LittleEndian.PutUint32(buf[0:4], windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(dataLen))
	binary.LittleEndian.PutUint16(buf[10:12], uint16(subBytes))
	binary.LittleEndian.PutUint16(buf[12:14], uint16(subBytes+2))
	binary.LittleEndian.PutUint16(buf[14:16], uint16(printBytes))
	offset := 16
	for _, r := range subUTF16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], r)
		offset += 2
	}
	offset += 2
	for _, r := range printUTF16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], r)
		offset += 2
	}
	return buf, nil
}

func setMountPoint(link string, buf []byte) error {
	linkPtr, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(
		linkPtr,
		windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return os.NewSyscallError("CreateFile", err)
	}
	var returned uint32
	ioctlErr := windows.DeviceIoControl(
		handle,
		windows.FSCTL_SET_REPARSE_POINT,
		&buf[0],
		uint32(len(buf)),
		nil,
		0,
		&returned,
		nil,
	)
	closeErr := windows.CloseHandle(handle)
	if ioctlErr != nil {
		return errors.Join(os.NewSyscallError("DeviceIoControl", ioctlErr), closeErr)
	}
	return closeErr
}
