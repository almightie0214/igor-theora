package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var payload, programs, home, helper, record string

type installation struct {
	MachineSID string   `json:"machine_sid,omitempty"`
	ProfileSID string   `json:"profile_sid,omitempty"`
	Private    []string `json:"private,omitempty"`
	Shared     []string `json:"shared,omitempty"`
}

type plan struct {
	Tools        config.ToolPaths
	Installation installation
	Before       sandbox.Registration
}

func main() {
	if err := dispatch(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) > 1 && os.Args[1] == "admin" && !slices.Contains(os.Args, "silent") {
			windows.MessageBox(0, windows.StringToUTF16Ptr(strings.ReplaceAll(err.Error(), "\x00", " ")), windows.StringToUTF16Ptr("Theora"), windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
}

func dispatch() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	payload = filepath.Dir(exe)
	helper = filepath.Join(payload, "srt-win.exe")
	programs, err = windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return err
	}
	if len(os.Args) < 2 {
		return os.ErrInvalid
	}
	if os.Args[1] == "admin" {
		return machine(os.Args[2:])
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return err
	}
	home = filepath.Join(local, "Programs", "Theora")
	record = filepath.Join(home, "setup", "installed.json")
	switch os.Args[1] {
	case "plan":
		return inspect()
	case "apply":
		return apply(slices.Contains(os.Args, "grant"), slices.Contains(os.Args, "approved"))
	case "remove-plan":
		return removalPlan()
	case "forget":
		return forget()
	case "clean":
		return clean(slices.Contains(os.Args, "data"))
	case "stop":
		return stop()
	}
	return os.ErrInvalid
}

func write(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

func load() (installation, error) {
	var i installation
	_, err := fileio.ReadJSON(record, &i, true)
	if errors.Is(err, os.ErrNotExist) {
		return installation{}, nil
	}
	return i, err
}

func status() (sandbox.Registration, error) {
	return sandbox.ReadRegistration(context.Background(), helper)
}

func find(name string, paths ...string) string {
	if p, e := exec.LookPath(name); e == nil && filepath.IsAbs(p) && !insideHome(p) {
		return p
	}
	for _, p := range paths {
		if info, e := os.Stat(p); e == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func insideHome(path string) bool {
	rel, err := filepath.Rel(home, path)
	return err == nil && filepath.IsLocal(rel)
}

func supported(path string, major, minor int) bool {
	if path == "" {
		return false
	}
	out, err := exec.Command(path, "--version").Output()
	match := regexp.MustCompile(`^(?:git version |v)([0-9]+\.[0-9]+)\.`).FindSubmatch(out)
	if err != nil || match == nil {
		return false
	}
	var a, b int
	_, err = fmt.Sscanf(string(match[1]), "%d.%d", &a, &b)
	return err == nil && (a > major || a == major && b >= minor)
}

func gitPaths() []string {
	paths := []string{filepath.Join(programs, "Git", "cmd", "git.exe"), filepath.Join(programs, "MinGit", "cmd", "git.exe"), filepath.Join(filepath.Dir(home), "Git", "cmd", "git.exe")}
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `SOFTWARE\GitForWindows`, registry.QUERY_VALUE)
		if err == nil {
			dir, _, e := k.GetStringValue("InstallPath")
			k.Close()
			if e == nil && filepath.IsAbs(dir) {
				paths = append(paths, filepath.Join(dir, "cmd", "git.exe"))
			}
		}
	}
	return paths
}

func matchingSRT() string {
	path := find("theora-srt.cmd", filepath.Join(os.Getenv("APPDATA"), "npm", "theora-srt.cmd"))
	if path == "" {
		return ""
	}
	dir := filepath.Join(filepath.Dir(path), "node_modules", "@almightie0214", "sandbox-runtime")
	var pkg struct{ Version string }
	if _, e := fileio.ReadJSON(filepath.Join(dir, "package.json"), &pkg, false); e != nil || pkg.Version != version {
		return ""
	}
	if _, e := os.Stat(filepath.Join(dir, "dist", "index.js")); e != nil {
		return ""
	}
	return path
}

func inspect() error {
	i, err := load()
	if err != nil {
		return err
	}
	before, err := status()
	if err != nil {
		return err
	}
	p := plan{Installation: i, Before: before}
	p.Tools.Node = find("node.exe", filepath.Join(programs, "nodejs", "node.exe"), filepath.Join(filepath.Dir(home), "nodejs", "node.exe"))
	p.Tools.Git = find("git.exe", gitPaths()...)
	var flags []string
	if p.Tools.Node == "" {
		flags = append(flags, "node")
		p.Tools.Node = filepath.Join(programs, "nodejs", "node.exe")
	} else if !supported(p.Tools.Node, 22, 12) {
		p.Tools.Node = ""
		flags = append(flags, "private-node")
	}
	if p.Tools.Git == "" {
		flags = append(flags, "git")
		p.Tools.Git = filepath.Join(programs, "MinGit", "cmd", "git.exe")
	} else if !supported(p.Tools.Git, 2, 31) {
		p.Tools.Git = ""
		flags = append(flags, "private-git")
	}
	if p.Tools.Node != "" {
		p.Tools.SRT = matchingSRT()
	}
	if p.Tools.SRT == "" {
		flags = append(flags, "npm")
	}
	if !before.Current() {
		flags = append(flags, "register")
	}
	if before.User.SID != "" || before.User.User.SID != "" {
		flags = append(flags, "existing")
	}
	if before.User.Profile.State == "none" {
		flags = append(flags, "profile")
	}
	if err = write(filepath.Join(payload, "plan.json"), p); err != nil {
		return err
	}
	fmt.Println("ok", strings.Join(flags, " "))
	return nil
}

func (p *plan) remember(approved bool) error {
	for _, name := range []string{"node", "git", "webview"} {
		if slices.Contains(os.Args, name) && !slices.Contains(p.Installation.Shared, name) {
			p.Installation.Shared = append(p.Installation.Shared, name)
		}
	}
	if approved && !p.Before.Current() {
		after, err := status()
		if err != nil {
			return err
		}
		if !after.Current() {
			return errors.New("srt-win status · Windows 등록을 확인할 수 없습니다")
		}
		u := p.Before.User
		if u.SID == "" && u.User.SID == "" && !u.User.Group {
			p.Installation.MachineSID = after.User.SID
		}
	}
	return write(record, p.Installation)
}

func apply(grant, approved bool) error {
	var p plan
	if _, err := fileio.ReadJSON(filepath.Join(payload, "plan.json"), &p, true); err != nil {
		return err
	}
	if err := p.remember(approved); err != nil {
		return err
	}
	if err := p.configure(); err != nil {
		return err
	}
	if !grant || !approved || p.Before.User.Profile.State != "none" {
		return nil
	}
	current, err := status()
	if err != nil || !current.Current() || current.User.Profile.State != "none" {
		return err
	}
	grantErr := run(payload, helper, sandbox.ProfileGrantArgs(home)...)
	after, err := status()
	if err != nil {
		return errors.Join(grantErr, err)
	}
	if after.User.Profile.State == "present" {
		p.Installation.ProfileSID = current.User.SID
		return errors.Join(grantErr, write(record, p.Installation))
	}
	return errors.Join(grantErr, fmt.Errorf("%s · 프로필 읽기 허용을 확인할 수 없습니다", helper))
}

func (p *plan) configure() error {
	for _, dir := range config.PrivateDirs(home) {
		if err := fileio.EnsurePrivateDirectory(dir); err != nil {
			return err
		}
	}
	if err := removePrivate(p.Installation); err != nil {
		return err
	}
	p.Installation.Private = nil
	if !exists(p.Tools.Node) {
		dir, err := p.reserve("node")
		if err != nil {
			return err
		}
		if err = extract(filepath.Join(payload, "node.zip"), dir, true); err != nil {
			return err
		}
		p.Tools.Node = filepath.Join(dir, "node.exe")
	}
	if !exists(p.Tools.Git) {
		dir, err := p.reserve("git")
		if err != nil {
			return err
		}
		if err = extract(filepath.Join(payload, "git.zip"), dir, false); err != nil {
			return err
		}
		p.Tools.Git = filepath.Join(dir, "cmd", "git.exe")
	}
	if p.Tools.SRT == "" {
		if err := p.installSRT(); err != nil {
			return err
		}
	}
	if err := write(record, p.Installation); err != nil {
		return err
	}
	return write(filepath.Join(home, "config", "tools.json"), p.Tools)
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (p *plan) reserve(name string) (string, error) {
	dir := filepath.Join(home, name)
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s · 기존 폴더를 덮어쓸 수 없습니다 · %v", dir, err)
	}
	p.Installation.Private = append(p.Installation.Private, name)
	return dir, write(record, p.Installation)
}

func (p *plan) installSRT() error {
	dir, err := p.reserve("npm")
	if err != nil {
		return err
	}
	cli := filepath.Join("node_modules", "npm", "bin", "npm-cli.js")
	npm := filepath.Join(filepath.Dir(p.Tools.Node), cli)
	if _, err = os.Stat(npm); err != nil {
		temp := filepath.Join(payload, "node")
		if err = extract(filepath.Join(payload, "node.zip"), temp, true); err != nil {
			return err
		}
		npm = filepath.Join(temp, cli)
	}
	err = run(payload, p.Tools.Node, npm, "install", "-g", "--prefix", dir, "--offline", "--ignore-scripts", "--no-audit", "--no-fund", "--no-update-notifier", "--bin-links", "--cache", filepath.Join(payload, "cache"), filepath.Join(payload, "offline.tgz"))
	if err != nil {
		return err
	}
	p.Tools.SRT = filepath.Join(dir, "theora-srt.cmd")
	_, err = os.Stat(p.Tools.SRT)
	return err
}
