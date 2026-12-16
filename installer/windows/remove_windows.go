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
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

//go:embed registry.ps1
var registryScript string

func removalPlan() error {
	i, err := load()
	if err != nil {
		return err
	}
	if i.MachineSID != "" {
		s, e := status()
		if e != nil {
			return e
		}
		if owns(i, s) {
			fmt.Println("remove")
			return nil
		}
	}
	fmt.Println("ok")
	return nil
}

func owns(i installation, s sandbox.Registration) bool {
	return i.MachineSID != "" && i.MachineSID == s.User.SID && i.MachineSID == s.User.User.SID
}

func (i installation) revoke(explained bool) error {
	if i.MachineSID == "" && i.ProfileSID == "" {
		return nil
	}
	s, err := status()
	if err != nil {
		return err
	}
	if owns(i, s) {
		if !explained {
			return errors.New("샌드박스 등록 상태가 달라졌습니다. 제거를 다시 실행하세요")
		}
		if err = s.CheckVersion(); err != nil {
			return err
		}
		exe, e := config.AdminProgram("srt-win.exe")
		if e != nil {
			return e
		}
		// The public entry point checks for live sessions, elevates only the
		// machine step and revokes both kinds of grants as the original user.
		return run(filepath.Dir(exe), exe, "uninstall")
	}
	if i.MachineSID != "" && s.User.SID == "" {
		// The public uninstall may already have removed the account before
		// failing to reach a volume. Retry only the user's pending revocations.
		return errors.Join(run(payload, helper, "acl", "forget", "--all"), forget())
	}
	if i.ProfileSID != "" && i.ProfileSID == s.User.SID && s.User.Profile.State != "none" {
		return forget()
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
	var revokeErr error
	if readErr == nil {
		revokeErr = i.revoke(explained)
	}
	err := errors.Join(readErr, revokeErr, clearRegistry(), clean(data, i))
	if err != nil {
		if readErr == nil && revokeErr == nil {
			i.MachineSID, i.ProfileSID = "", ""
			err = errors.Join(err, write(record, i))
		}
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
	for _, name := range []string{"failure.txt", "theora-admin.exe", "srt-win.exe"} {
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
