package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Set by the builder after checking the upstream archives.
var nodeHash, gitHash, bundleHash, helperHash, version string

func run(dir, program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s · %w\n%s", program, strings.Join(args, " "), err, out)
	}
	return nil
}

// Copy into a fresh protected directory before checking. Never run a host
// Node, a user npm package or a script from PATH with the elevated token.
func verified(dir, name, hash string) (string, error) {
	path := filepath.Join(dir, name)
	src, err := os.Open(filepath.Join(payload, name))
	if err != nil {
		return "", err
	}
	defer src.Close()
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(dst, h), src)
	if err = errors.Join(err, dst.Close()); err != nil {
		return "", err
	}
	if !strings.EqualFold(fmt.Sprintf("%x", h.Sum(nil)), hash) {
		return "", fmt.Errorf("%s · SHA-256 불일치", path)
	}
	return path, nil
}

func extract(archive, dest string, strip bool) error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	if err = os.Mkdir(dest, 0755); err != nil {
		return err
	}
	args := []string{"-xf", archive, "-C", dest}
	if strip {
		args = append(args, "--strip-components=1")
	}
	return run(dest, filepath.Join(sys, "tar.exe"), args...)
}

func publish(dir, dest, sub string) (err error) {
	if _, e := os.Lstat(dest); !errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("%s · 기존 폴더를 덮어쓸 수 없습니다 · %v", dest, e)
	}
	const key = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	path, kind, err := k.GetStringValue("Path")
	if err != nil {
		return err
	}
	if err = os.Rename(dir, dest); err != nil {
		return err
	}
	newPath := filepath.Join(dest, sub)
	if slices.ContainsFunc(filepath.SplitList(path), func(s string) bool { return strings.EqualFold(s, newPath) }) {
		return nil
	}
	path = strings.TrimRight(path, ";") + ";" + newPath
	if kind == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", path)
	} else {
		err = k.SetStringValue("Path", path)
	}
	if err != nil {
		return errors.Join(fmt.Errorf("HKLM\\%s\\Path · %w", key, err), os.RemoveAll(dest))
	}
	return nil
}

func unpack(dir, name, hash string, strip bool) (string, error) {
	path, err := verified(dir, name, hash)
	if err != nil {
		return "", err
	}
	dest := strings.TrimSuffix(path, filepath.Ext(path))
	return dest, extract(path, dest, strip)
}

func machine(actions []string) (err error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("관리자 승인이 필요합니다")
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(programs, "TheoraSetup-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if err = machineEnvironment(sys, dir); err != nil {
		return err
	}
	return installMachine(dir, actions)
}

func machineEnvironment(sys, dir string) error {
	env := map[string]string{
		"SystemRoot": filepath.Dir(sys), "WINDIR": filepath.Dir(sys), "PATH": sys,
		"ComSpec": filepath.Join(sys, "cmd.exe"), "TEMP": dir, "TMP": dir,
		"ProgramFiles": programs, "PATHEXT": ".COM;.EXE;.BAT;.CMD",
	}
	for key, folder := range map[string]*windows.KNOWNFOLDERID{
		"LOCALAPPDATA": windows.FOLDERID_LocalAppData, "ProgramData": windows.FOLDERID_ProgramData,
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

func installMachine(dir string, actions []string) error {
	if slices.Contains(actions, "remove") {
		exe, e := verified(dir, "srt-win.exe", helperHash)
		if e != nil {
			return e
		}
		// Plain uninstall also forgets grants belonging to the approving user.
		return run(dir, exe, "uninstall", "--elevated-step")
	}
	if slices.Contains(actions, "git") {
		git, e := unpack(dir, "git.zip", gitHash, false)
		if e != nil {
			return e
		}
		if e = publish(git, filepath.Join(programs, "MinGit"), "cmd"); e != nil {
			return e
		}
	}
	register := slices.Contains(actions, "register")
	if !register && !slices.Contains(actions, "node") {
		return nil
	}
	node, err := unpack(dir, "node.zip", nodeHash, true)
	if err != nil {
		return err
	}
	if slices.Contains(actions, "node") {
		dest := filepath.Join(programs, "nodejs")
		if err = publish(node, dest, ""); err != nil {
			return err
		}
		node = dest
	}
	if !register {
		return nil
	}
	pkg, err := unpack(dir, "offline.tgz", bundleHash, true)
	if err != nil {
		return err
	}
	return run(dir, filepath.Join(node, "node.exe"), "--no-global-search-paths", filepath.Join(pkg, "dist", "cli.js"), "windows-install", "--allow-loopback", "--force", "--skip-profile-grant")
}
