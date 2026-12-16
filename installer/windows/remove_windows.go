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
	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed registry.ps1
var registryScript string

func removalPlan() error {
	exe, _ := removableRegistration()
	if exe != "" {
		fmt.Println("remove")
	}
	return nil
}

// Inspect both when explaining removal and immediately before requesting it.
// An inaccessible or unrecognized registration must never be removed.
func removableRegistration() (string, string) {
	s, err := status()
	if err != nil {
		return "", err.Error()
	}
	if s.User.SID == "" && s.User.User.SID == "" && !s.User.User.Group {
		return "", ""
	}
	if err = s.CheckVersion(); err != nil {
		return "", err.Error()
	}
	other, err := otherDesktop()
	if err != nil {
		return "", err.Error()
	}
	if other {
		return "", "다른 Windows 사용자의 Theora가 있습니다."
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, machineKey, registry.QUERY_VALUE)
	if err != nil {
		return "", err.Error()
	}
	defer key.Close()
	sid, _, err := key.GetStringValue(desktopAccount)
	if err != nil || sid == "" || sid != s.User.SID || sid != s.User.User.SID {
		return "", "현재 등록은 이 데스크톱 설치가 만든 것으로 확인되지 않습니다."
	}
	exe, err := sandbox.MatchingAdminHelper(helper)
	if err != nil {
		return "", err.Error()
	}
	return exe, ""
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
	exe, reason := removableRegistration()
	if exe != "" {
		if requested {
			if err := run(filepath.Dir(exe), exe, "uninstall"); err == nil {
				return nil
			} else {
				reason = err.Error()
				if s, e := status(); e == nil && s.User.SID == "" && s.User.User.SID == "" {
					reason = ""
				}
			}
		} else {
			reason = "PC 전체 등록을 제거하지 않았습니다."
		}
	}
	if reason != "" {
		fmt.Println(strings.Join(strings.Fields(reason), " "))
	}
	// Grants belong to the calling Windows user, across all of their homes.
	// Do not pull permissions out from under a live session of another home.
	err := errors.Join(run(payload, helper, "acl", "forget", "--all", "--unless-held-by-others", strconv.Itoa(os.Getpid())), forget())
	if err != nil {
		return fmt.Errorf("같은 Windows 계정에서 실행 중인 다른 Theora 세션을 닫고 권한 회수를 다시 시도하세요 · %w", err)
	}
	return nil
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
	for _, name := range []string{"failure.txt", "download.txt", "theora-admin.exe", "srt-win.exe"} {
		err = errors.Join(err, removeFile(filepath.Join(dir, name)))
	}
	return errors.Join(err, removeFile(dir))
}

func clean(data bool, i installation) error {
	if data {
		return deleteData()
	}
	err := errors.Join(os.RemoveAll(filepath.Join(home, "bin")), removeFile(filepath.Join(home, "config", "tools.json")))
	for _, name := range i.Private {
		if !slices.Contains([]string{"node", "git", "npm"}, name) {
			err = errors.Join(err, fmt.Errorf("%s · 잘못된 폴더 %q", record, name))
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
		return fmt.Errorf("%s · 실제 설치 폴더가 아닙니다", home)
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
