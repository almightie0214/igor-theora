package sandbox

import (
	"crypto/rand"
	"errors"
	"strings"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/elevated"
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
	h, err := elevated.OpenHandle(path, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil {
		return "", err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return "", elevated.ErrTargetChanged
	}
	return elevated.FileID(h)
}

func CheckVolumeWrite(path string) error {
	if !volumeRoot(path) {
		return nil
	}
	h, err := elevated.OpenHandle(path, windows.WRITE_DAC)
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
	h, err := elevated.OpenHandle(dir, windows.WRITE_DAC)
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

func multipleLinks(err error) bool { return errors.Is(err, elevated.ErrMultipleLinks) }

func verifyGrantTarget(path, id string) (bool, error) {
	h, file, err := elevated.OpenTarget(path, id, 0)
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
	h, _, err := elevated.OpenTarget(path, id, windows.WRITE_DAC)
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
	args := []string{elevated.GrantFolder, mode, d.path, d.id, sid}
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
	if exit == elevated.GrantFailed {
		var buf [elevated.GrantBuffer]byte
		var n uint32
		if err := windows.ReadFile(pipe, buf[:], &n, nil); err != nil {
			return lang.Errorf("%s 권한 변경 결과 읽기 실패: %w", path, err)
		}
		return lang.Errorf("%s 권한 변경 실패 · %s", path, buf[:n])
	}
	if exit == elevated.GrantReplyFailed {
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
	return windows.CreateNamedPipe(windows.StringToUTF16Ptr(elevated.GrantPipe+nonce), windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_REJECT_REMOTE_CLIENTS|windows.PIPE_NOWAIT, 1, 0, elevated.GrantBuffer, 0, &sa)
}
