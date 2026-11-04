package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

type appInstallOptions struct {
	binary, current string
	revision        func(context.Context, string) (string, error)
	signal          func(string, string) error
	wake            func(context.Context, string) error
	shortcuts       func(context.Context, string) error
	warn            func(error)
	launch          func(string, []string) error
}

func installApp(ctx context.Context, self string) (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	opts := appInstallOptions{
		binary: filepath.Join(home, "theora.exe"), current: engine.BinaryRevision(),
		revision: readBinaryRevision, signal: writeRuntimeSignal,
		wake: func(ctx context.Context, root string) error {
			conn, err := dialProjectWake(ctx, root, "")
			if err != nil {
				return err
			}
			return conn.Close()
		},
		shortcuts: createAppShortcuts, launch: startAppWindow,
		warn: func(err error) {
			message := fmt.Sprintf(lang.Text(lang.Current(), "바로가기를 만들지 못했습니다: %v"), err)
			fmt.Fprintln(os.Stderr, message)
			if err := desktopNotice(message); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		},
	}
	return appInstall(ctx, self, opts)
}

// An empty result means the home launcher owns the remaining startup.
func appInstall(ctx context.Context, self string, opts appInstallOptions) (string, error) {
	self, err := gitops.PhysicalPath(self)
	if err != nil {
		return "", err
	}
	homeBinary, err := gitops.PhysicalPath(opts.binary)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	atHome := err == nil && strings.EqualFold(self, homeBinary)
	if !atHome {
		if err := publishAppBinary(ctx, self, opts); err != nil {
			return "", fmt.Errorf(lang.Text(lang.Current(), "앱 설치 실패: %v"), err)
		}
	}
	if err := opts.shortcuts(ctx, opts.binary); err != nil {
		opts.warn(err)
	}
	if atHome {
		return self, nil
	}
	return "", opts.launch(opts.binary, nil)
}

func publishAppBinary(ctx context.Context, self string, opts appInstallOptions) error {
	if head, err := opts.revision(ctx, opts.binary); err == nil && head == opts.current {
		return nil
	}
	posted, err := stageAppBinary(ctx, self, opts)
	if err != nil || !posted {
		return err
	}
	root := filepath.Dir(filepath.Dir(opts.binary))
	if err := opts.signal(root, "replace"); err != nil {
		return err
	}
	// The candidate remains consumable on the next cold start without a live engine.
	_ = opts.wake(ctx, root)
	return nil
}

func stageAppBinary(ctx context.Context, self string, opts appInstallOptions) (posted bool, err error) {
	release, err := codex.LockFile(ctx, opts.binary+".lock")
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, release()) }()
	_, err = os.Lstat(opts.binary)
	first := errors.Is(err, os.ErrNotExist)
	if err != nil && !first {
		return false, err
	}
	if !first {
		head, err := opts.revision(ctx, opts.binary)
		if err != nil || head == opts.current {
			return false, err
		}
	}
	target := opts.binary
	if !first {
		target += ".new"
		if head, err := opts.revision(ctx, target); err == nil && head == opts.current {
			return true, nil
		}
	}
	temp := opts.binary + ".install"
	defer func() {
		if removeErr := os.Remove(temp); !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	if err := copyAppBinary(self, temp); err != nil {
		return false, err
	}
	head, err := opts.revision(ctx, temp)
	if err != nil {
		return false, err
	}
	if head != opts.current {
		return false, fmt.Errorf("installed copy revision %q differs from %q", head, opts.current)
	}
	if err := fileio.Rename(temp, target); err != nil {
		return false, err
	}
	return !first, nil
}

func copyAppBinary(source, target string) (err error) {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("app binary must be a regular file")
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, err = io.Copy(output, input)
	return errors.Join(err, output.Close())
}

func createAppShortcuts(ctx context.Context, binary string) error {
	// Known folders include redirected desktops, unlike a guessed home/Desktop path.
	output, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); [Environment]::GetFolderPath('Programs'); [Environment]::GetFolderPath('DesktopDirectory')").Output()
	if err != nil {
		return err
	}
	folders := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(folders) != 2 {
		return fmt.Errorf("Windows shortcut folders are unavailable")
	}
	return appShortcuts(ctx, binary, folders, func(ctx context.Context, path, target, icon string) error {
		quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
		script := "$ErrorActionPreference='Stop'; $s=(New-Object -ComObject WScript.Shell).CreateShortcut(" + quote(path) + "); $s.TargetPath=" + quote(target) + "; $s.Arguments=''; $s.IconLocation=" + quote(icon) + "; $s.Save()"
		return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).Run()
	})
}

func appShortcuts(ctx context.Context, binary string, folders []string, create func(context.Context, string, string, string) error) error {
	icon := filepath.Join(filepath.Dir(binary), "theora.ico")
	data, err := appICO()
	if err != nil {
		return err
	}
	// Rewrite a missing or older icon so existing shortcuts pick up the current logo.
	if current, err := os.ReadFile(icon); errors.Is(err, os.ErrNotExist) || (err == nil && !bytes.Equal(current, data)) {
		if err := os.WriteFile(icon, data, 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	var failures []error
	for _, folder := range folders {
		folder = strings.TrimSpace(folder)
		path := filepath.Join(folder, "Theora.lnk")
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			if folder == "" {
				failures = append(failures, fmt.Errorf("Windows shortcut folder is empty"))
				continue
			}
			err = os.MkdirAll(folder, 0700)
			if err == nil {
				err = create(ctx, path, binary, icon)
			}
			failures = append(failures, err)
		} else if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
