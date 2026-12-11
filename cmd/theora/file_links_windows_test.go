package main_test

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// linkCases makes the paths the file view must refuse and those it reads through a
// link to dir\sub\ok.txt. A junction needs no privilege, so the one aimed at a share
// is always checked; symbolic links are checked when Windows lets the test make them.
func linkCases(t *testing.T, dir string) (refused, readable []string) {
	t.Helper()
	at := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	refused = []string{`\\localhost\c$\Windows\win.ini`, `\\?\C:\Windows\win.ini`, `\\.\NUL`, at("share-junction", "win.ini"), at("device-junction", "win.ini")}
	mountPoint(t, at("share-junction"), `\??\UNC\localhost\c$\Windows`)
	mountPoint(t, at("device-junction"), `\??\GLOBALROOT\Device\HarddiskVolume1\Windows`)
	mklink(t, dir, "/J", "junction", "sub")
	// A folder mounted by its volume's GUID name stays on this machine and is read.
	volume := volumeName(t, dir)
	mountPoint(t, at("volume-junction"), `\??\`+strings.TrimPrefix(volume, `\\?\`)+strings.TrimPrefix(at("sub"), filepath.VolumeName(dir)+`\`))
	readable = []string{at("junction", "ok.txt"), at("volume-junction", "ok.txt")}
	if mklink(t, dir, "", "share", `\\localhost\c$\Windows\win.ini`) {
		mklink(t, dir, "/D", "shares", `\\localhost\c$\Windows`)
		mklink(t, dir, "", "loop", "loop")
		mklink(t, dir, "", "ok-link", `sub\ok.txt`)
		refused = append(refused, at("share"), at("shares", "win.ini"), at("loop"))
		readable = append(readable, at("ok-link"))
	}
	return refused, readable
}

// volumeName gives the GUID name of the volume that holds path, ending in a backslash.
func volumeName(t *testing.T, path string) string {
	t.Helper()
	mount, name := make([]uint16, windows.MAX_PATH), make([]uint16, 64)
	p, err := windows.UTF16PtrFromString(path)
	if err == nil {
		err = windows.GetVolumePathName(p, &mount[0], uint32(len(mount)))
	}
	if err == nil {
		err = windows.GetVolumeNameForVolumeMountPoint(&mount[0], &name[0], uint32(len(name)))
	}
	if err != nil {
		t.Fatalf("volume of %s: %v", path, err)
	}
	return windows.UTF16ToString(name)
}

// mklink reports false when Windows refuses a symbolic link for lack of privilege.
func mklink(t *testing.T, dir, flag, name, target string) bool {
	t.Helper()
	args := []string{"/c", "mklink"}
	if flag != "" {
		args = append(args, flag)
	}
	cmd := exec.Command("cmd", append(args, name, target)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		if flag == "/J" {
			t.Fatalf("mklink %s: %v %s", name, err, out)
		}
		t.Logf("Windows refused to create the symbolic link %s, so the symbolic link cases are skipped: %v %s", name, err, out)
		return false
	}
	return true
}

// mountPoint makes link a junction whose stored target is any NT path, as a program
// can without privilege; mklink /J accepts only local folders.
func mountPoint(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Mkdir(link, 0700); err != nil {
		t.Fatal(err)
	}
	var name []byte
	for _, u := range utf16.Encode([]rune(target)) {
		name = binary.LittleEndian.AppendUint16(name, u)
	}
	// REPARSE_DATA_BUFFER: tag, data length, reserved, then substitute name (offset,
	// length), print name (offset, length) and the names, each ending in NUL.
	buf := binary.LittleEndian.AppendUint32(nil, windows.IO_REPARSE_TAG_MOUNT_POINT)
	for _, v := range []int{8 + len(name) + 4, 0, 0, len(name), len(name) + 2, 0} {
		buf = binary.LittleEndian.AppendUint16(buf, uint16(v))
	}
	buf = append(append(buf, name...), 0, 0, 0, 0)
	path, err := windows.UTF16PtrFromString(link)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var n uint32
	if err := windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &buf[0], uint32(len(buf)), nil, 0, &n, nil); err != nil {
		t.Fatalf("junction %s → %s: %v", link, target, err)
	}
}
