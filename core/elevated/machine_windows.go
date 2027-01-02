// Package elevated is what the app has the administrator copy in Program Files do: register the sandbox again and change
// the permissions of a folder. An installed copy goes on doing it for newer releases of the app, until setup replaces it
// with an approval, and setup asks for one when this package changed (installer/windows/admin_code.go). So nothing else
// belongs here, and this package uses no other of this module but the texts.
package elevated

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	MachineKey     = `SOFTWARE\theora-sandbox`
	DesktopAccount = "TheoraDesktopSid"
	// Failure is the file beside the copy that tells why it failed.
	Failure = "failure.txt"
)

type Registration struct {
	User struct {
		Credentials bool   `json:"cred_present"`
		Installed   int    `json:"marker_version"`
		Required    int    `json:"setup_version"`
		SID         string `json:"marker_user_sid"`
		User        struct {
			SID   string
			Group bool `json:"group_exists"`
		}
		Profile struct{ State string } `json:"profile_grant"`
		Grants  struct {
			State          string
			Roots, Pending []string
		} `json:"persistent_grants"`
	}
	WFP struct {
		Loopback bool `json:"allow_loopback"`
	}
}

func (s Registration) Current() bool {
	u := s.User
	return u.Credentials && u.SID != "" && u.SID == u.User.SID && u.User.Group && u.Installed == u.Required && s.WFP.Loopback
}

func (s Registration) CheckVersion() error {
	if s.User.Required == 0 {
		return lang.Errorf("샌드박스 등록 버전을 확인할 수 없습니다")
	}
	if s.User.Installed > s.User.Required {
		return lang.Errorf("PC의 샌드박스 등록 버전 %d가 지원 버전 %d보다 높습니다. 새 Theora 설치 프로그램을 사용하세요", s.User.Installed, s.User.Required)
	}
	return nil
}

func Run(dir, program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s · %w\n%s", program, strings.Join(args, " "), err, out)
	}
	return nil
}

// Machine does what changes the whole PC, in the copy that only administrators can write. install does what setup alone
// asks for, before the registration.
func Machine(programs, payload string, actions []string, install func(sys, dir string) error) error {
	if !windows.GetCurrentProcessToken().IsElevated() || !strings.EqualFold(filepath.Dir(payload), programs) {
		return lang.Errorf("Program Files의 관리자 사본으로 실행하세요")
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	dir := filepath.Join(programs, "TheoraSetup-"+rand.Text())
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;OICI;RC;;;OW)(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if err = windows.CreateDirectory(windows.StringToUTF16Ptr(dir), &sa); err != nil {
		return fmt.Errorf("%s · %w", dir, err)
	}
	err = environment(programs, sys, dir)
	if err == nil {
		err = install(sys, dir)
		if slices.Contains(actions, "register") {
			err = errors.Join(err, register(filepath.Join(payload, "srt-win.exe")))
		}
	}
	err = errors.Join(err, os.RemoveAll(dir))
	if err != nil {
		return errors.Join(err, os.WriteFile(filepath.Join(payload, Failure), []byte(err.Error()), 0600))
	}
	return nil
}

func environment(programs, sys, dir string) error {
	env := map[string]string{
		// Windows resolves common shell folders such as ProgramData through %SystemDrive%.
		"SystemDrive": filepath.VolumeName(sys), "SystemRoot": filepath.Dir(sys), "WINDIR": filepath.Dir(sys), "PATH": sys,
		"ComSpec": filepath.Join(sys, "cmd.exe"), "TEMP": dir, "TMP": dir,
		"ProgramFiles": programs, "PATHEXT": ".COM;.EXE;.BAT;.CMD",
	}
	for key, folder := range map[string]*windows.KNOWNFOLDERID{
		"APPDATA": windows.FOLDERID_RoamingAppData, "LOCALAPPDATA": windows.FOLDERID_LocalAppData, "ProgramData": windows.FOLDERID_ProgramData,
		"USERPROFILE": windows.FOLDERID_Profile, "PUBLIC": windows.FOLDERID_Public,
	} {
		path, err := windows.KnownFolderPath(folder, 0)
		if err != nil {
			return err
		}
		env[key] = path
	}
	os.Clearenv()
	for k, v := range env {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	return nil
}

// Written by both setup and desktop repair. The identity belongs to the
// machine registration, not to the profile that performed the first install.
func register(helper string) error {
	before, err := read(helper)
	if err != nil {
		return err
	}
	if err = before.CheckVersion(); err != nil {
		return err
	}
	// The native public install command does only the machine-wide part.
	args := []string{"install", "--allow-loopback"}
	if before.User.Installed != 0 && !before.WFP.Loopback {
		args = append(args, "--force")
	}
	if err = Run(filepath.Dir(helper), helper, args...); err != nil {
		return err
	}
	after, err := read(helper)
	if err != nil {
		return err
	}
	if !after.Current() {
		return lang.Errorf("Windows 샌드박스 등록을 확인하지 못했습니다")
	}
	if before.User.User.SID == after.User.SID {
		return nil
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, MachineKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(DesktopAccount, after.User.SID)
}

func read(helper string) (s Registration, err error) {
	// The helper says nothing until it is done. Nobody can end an elevated process that hangs without an approval.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, "status")
	cmd.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return s, fmt.Errorf("%s status · %w · %s", helper, err, exit.Stderr)
	}
	if err == nil {
		err = json.Unmarshal(out, &s)
	}
	if err != nil {
		return s, fmt.Errorf("%s status · %w", helper, err)
	}
	return s, nil
}
