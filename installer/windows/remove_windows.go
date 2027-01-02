package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/elevated"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed registry.ps1
var registryScript string

func removalPlan() error {
	s, err := status()
	if err != nil {
		return err
	}
	if allowed, _ := removableRegistration(s); allowed {
		fmt.Println("remove")
	}
	return nil
}

// Inspect both when explaining removal and immediately before requesting it.
// An inaccessible or unrecognized registration must never be removed.
func removableRegistration(s elevated.Registration) (bool, error) {
	if s.User.SID == "" && s.User.User.SID == "" && !s.User.User.Group {
		return false, nil
	}
	if err := s.CheckVersion(); err != nil {
		return false, err
	}
	other, err := otherDesktop()
	if err != nil {
		return false, err
	}
	if other {
		return false, lang.Errorf("다른 Windows 사용자의 Theora가 있습니다.")
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, elevated.MachineKey, registry.QUERY_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()
	sid, _, err := key.GetStringValue(elevated.DesktopAccount)
	if err != nil || sid == "" || sid != s.User.SID || sid != s.User.User.SID {
		return false, lang.Errorf("현재 등록은 이 데스크톱 설치가 만든 것으로 확인되지 않습니다.")
	}
	return true, nil
}

func otherDesktop() (bool, error) {
	own, err := config.AdminDir()
	if err != nil {
		return false, err
	}
	dirs, err := os.ReadDir(programs)
	if err != nil {
		return false, err
	}
	for _, d := range dirs {
		if d.IsDir() && strings.HasPrefix(strings.ToLower(d.Name()), "theora-s-") && !strings.EqualFold(d.Name(), filepath.Base(own)) {
			return true, nil
		}
	}
	return false, nil
}

func revoke(requested bool) error {
	s, err := status()
	if err != nil {
		return err
	}
	allowed, reason := removableRegistration(s)
	if allowed && requested {
		exe, err := sandbox.MatchingAdminHelper(helper)
		if err == nil {
			err = elevated.Run(filepath.Dir(exe), exe, "uninstall")
		}
		if err == nil {
			return nil
		}
		reason = err
		// Uninstall may already have removed the account and some grants.
		s, err = status()
		if err != nil {
			return err
		}
		if s.User.SID == "" && s.User.User.SID == "" {
			reason = nil
		}
	} else if allowed {
		reason = lang.Errorf("PC 전체 등록을 제거하지 않았습니다.")
	}
	if reason != nil {
		fmt.Println(strings.Join(strings.Fields(reason.Error()), " "))
	}
	return revokeUser(s)
}

func revokeUser(s elevated.Registration) error {
	// Even a no-op forget takes the init lock and creates a session store.
	// Pending roots on disconnected volumes can have state "none".
	var writeErr, profileErr error
	g := s.User.Grants
	if g.State != "none" || len(g.Roots) != 0 || len(g.Pending) != 0 {
		writeErr = elevated.Run(payload, helper, "acl", "forget", "--all", "--unless-held-by-others", strconv.Itoa(os.Getpid()))
	}
	if s.User.Profile.State != "none" {
		profileErr = forget()
	}
	err := errors.Join(writeErr, profileErr)
	for _, cause := range []error{writeErr, profileErr} {
		if exit, ok := errors.AsType[*exec.ExitError](cause); ok && exit.ExitCode() == 22 {
			return lang.Errorf("같은 Windows 계정에서 실행 중인 다른 Theora 세션을 닫고 권한 회수를 다시 시도하세요 · %w", err)
		}
	}
	return err
}

func forget() error {
	cmd := exec.Command(helper, "profile", "forget", "--json")
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Errorf("%s · %w · %s %s", helper, err, exit.Stderr, out)
	}
	if err != nil {
		return err
	}
	var result struct{ Deferred, Failed []json.RawMessage }
	if err = json.Unmarshal(out, &result); err != nil {
		return fmt.Errorf("%s · %w", helper, err)
	}
	if len(result.Deferred)+len(result.Failed) > 0 {
		return fmt.Errorf("%s · %s", helper, out)
	}
	return nil
}

func remove(data, explained bool) error {
	i, readErr := load()
	err := errors.Join(readErr, revoke(explained), clearRegistry(), clean(data, i))
	if err != nil {
		return err
	}
	if err = removeAdmin(); err != nil {
		return err
	}
	return removeFile(record)
}

func removeAdmin() error {
	dir, err := config.AdminDir()
	if err != nil {
		return err
	}
	// The installer grants DELETE but no writes or child creation.
	for _, name := range []string{elevated.Failure, gitFailure, "download.txt", "theora-admin.exe", "srt-win.exe"} {
		err = errors.Join(err, removeFile(filepath.Join(dir, name)))
	}
	return errors.Join(err, removeFile(dir))
}

func clean(data bool, i installation) error {
	// A setup that the app downloaded for an update, which the person then called off.
	err := os.RemoveAll(filepath.Join(home, "setup", "update"))
	if data {
		return errors.Join(err, deleteData())
	}
	err = errors.Join(err, os.RemoveAll(filepath.Join(home, "bin")), removeFile(filepath.Join(home, "config", "tools.json")))
	for _, name := range i.Private {
		if !slices.Contains([]string{"node", "git", "npm"}, name) {
			err = errors.Join(err, lang.Errorf("%s · 잘못된 폴더 %q", record, name))
			continue
		}
		err = errors.Join(err, os.RemoveAll(filepath.Join(home, name)))
	}
	return err
}

func deleteData() error {
	info, err := os.Lstat(home)
	if err != nil {
		return err
	}
	if info.Mode().Type() != os.ModeDir {
		return lang.Errorf("%s · 실제 설치 폴더가 아닙니다", home)
	}
	entries, err := os.ReadDir(home)
	for _, e := range entries {
		if !strings.EqualFold(e.Name(), "setup") {
			err = errors.Join(err, os.RemoveAll(filepath.Join(home, e.Name())))
		}
	}
	profile, e := config.Profile()
	if e != nil {
		return errors.Join(err, e)
	}
	secrets, e := config.SecretsDir(profile)
	if e != nil {
		return errors.Join(err, e)
	}
	return errors.Join(err, os.RemoveAll(secrets))
}

func removeFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func clearRegistry() error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	exe := filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(exe, "-NoProfile", "-NonInteractive", "-Command", registryScript)
	cmd.Env = append(os.Environ(), "THEORA_DESKTOP_ID="+config.DesktopID(home), "THEORA_DESKTOP_EXE="+filepath.Join(home, "bin", "theora-app.exe"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("HKCU · %w · %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
