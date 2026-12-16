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
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"golang.org/x/sys/windows"
)

//go:embed registry.ps1
var registryScript string

func stop() error {
	app := filepath.Join(home, "bin", "theora-app.exe")
	if _, err := os.Stat(app); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := run(home, app, "--quit"); err != nil {
		return err
	}
	// The second instance returns when the request is delivered. Wait for
	// the actual window, cleanup and worker processes to release their images.
	for _, path := range []string{app, filepath.Join(home, "bin", "theora-worker.exe")} {
		if err := waitForExit(path); err != nil {
			return err
		}
	}
	return nil
}

func waitForExit(path string) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
		if err == nil {
			return windows.CloseHandle(h)
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s · 종료를 기다리는 중입니다. 앱의 진행 상황을 확인한 뒤 다시 시도하세요 · %w", path, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func removalPlan() error {
	i, err := load()
	if err != nil {
		return err
	}
	flags := "ok"
	for _, name := range []string{"node", "git", "webview"} {
		if slices.Contains(i.Shared, name) {
			flags += " " + name
		}
	}
	if i.MachineSID != "" || i.ProfileSID != "" {
		s, err := status()
		if err != nil {
			return err
		}
		if i.MachineSID != "" && i.MachineSID == s.User.SID && i.MachineSID == s.User.User.SID {
			flags += " remove"
		}
		if i.ProfileSID != "" && i.ProfileSID == s.User.SID && s.User.Profile.State != "none" {
			flags += " forget"
		}
	}
	fmt.Println(flags)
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

func removePrivate(i installation) error {
	var errs []error
	for _, name := range i.Private {
		if !slices.Contains([]string{"node", "git", "npm"}, name) {
			return fmt.Errorf("%s · 잘못된 폴더 %q", record, name)
		}
		errs = append(errs, os.RemoveAll(filepath.Join(home, name)))
	}
	return errors.Join(errs...)
}

func clean(data bool) error {
	i, err := load()
	if err != nil {
		return err
	}
	err = errors.Join(clearRegistry(), removePrivate(i), os.RemoveAll(filepath.Join(home, "bin")))
	if data {
		profile, e := config.Profile()
		if e != nil {
			return errors.Join(err, e)
		}
		secrets, e := config.SecretsDir(profile)
		if e != nil {
			return errors.Join(err, e)
		}
		err = errors.Join(err, os.RemoveAll(secrets))
		for _, path := range config.PrivateDirs(home) {
			err = errors.Join(err, os.RemoveAll(path))
		}
		for _, dir := range []string{"sandbox", "skills", "plugins", "skill-install", "mcp-test", "memory"} {
			err = errors.Join(err, os.RemoveAll(filepath.Join(home, dir)))
		}
	} else {
		err = errors.Join(err, removeFile(filepath.Join(home, "config", "tools.json")))
	}
	if err != nil {
		return err
	}
	return removeFile(record)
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
