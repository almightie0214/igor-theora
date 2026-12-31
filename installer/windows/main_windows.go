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
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var payload, programs, home, helper, record string

type installation struct {
	Private []string `json:"private,omitempty"`
}

type plan struct {
	Tools        config.ToolPaths
	Installation installation
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == sandbox.GrantFolderCommand {
		os.Exit(sandbox.GrantExit(os.Args[2:]))
	}
	lang.Set(lang.Language(os.Args[len(os.Args)-1]))
	if err := dispatch(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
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
	switch os.Args[1] {
	case "admin":
		return machine(os.Args[2:])
	case "code":
		fmt.Println(adminCode)
		return nil
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return err
	}
	home = filepath.Join(local, "Programs", "Theora")
	record = filepath.Join(home, "setup", "installed.json")
	switch os.Args[1] {
	case "identity":
		dir, err := config.AdminDir()
		if err == nil {
			fmt.Println(strings.TrimPrefix(filepath.Base(dir), "Theora-"))
		}
		return err
	case "webview":
		return webview()
	case "plan":
		return inspect()
	case "apply":
		return apply(slices.Contains(os.Args, "grant"), slices.Contains(os.Args, "attempted"))
	case "remove-plan":
		return removalPlan()
	case "remove":
		return remove(slices.Contains(os.Args, "data"), slices.Contains(os.Args, "registration"))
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
	paths := []string{filepath.Join(programs, "Git", "cmd", "git.exe"), filepath.Join(filepath.Dir(home), "Git", "cmd", "git.exe")}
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
	// An unreadable registration is never treated as absent. Recheck it
	// during apply and report failure without blocking unrelated tools.
	before, err := status()
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
	}
	p := plan{Installation: i}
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
		p.Tools.Git = filepath.Join(programs, "Git", "cmd", "git.exe")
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
	flags = append(flags, registrationFlags(before)...)
	if err = write(filepath.Join(payload, "plan.json"), p); err != nil {
		return err
	}
	fmt.Println("ok", strings.Join(flags, " "))
	return nil
}

// registrationFlags tells what is left to do for the sandbox and the administrator copies.
func registrationFlags(before sandbox.Registration) []string {
	var flags []string
	if !adminCurrent() {
		flags = append(flags, "admin")
	}
	if !before.Current() && before.CheckVersion() == nil {
		flags = append(flags, "register")
	}
	if before.User.SID != "" || before.User.User.SID != "" {
		flags = append(flags, "existing")
	}
	if before.User.Profile.State == "none" {
		flags = append(flags, "profile")
	}
	return flags
}

func apply(grant, attempted bool) error {
	var p plan
	if _, err := fileio.ReadJSON(filepath.Join(payload, "plan.json"), &p, true); err != nil {
		return err
	}
	var errs []error
	if attempted {
		errs = append(errs, sandbox.AdminFailure())
	}
	current, err := status()
	if err == nil {
		err = current.CheckVersion()
	}
	errs = append(errs, err)

	for _, dir := range config.PrivateDirs(home) {
		errs = append(errs, fileio.EnsurePrivateDirectory(dir))
	}
	errs = append(errs, config.FirstLanguage(home), p.configure())
	if grant && err == nil && current.Current() && current.User.Profile.State == "none" {
		errs = append(errs, run(payload, helper, sandbox.ProfileGrantArgs(home)...))
	}
	return errors.Join(errs...)
}

func (p *plan) configure() error {
	gitErr := p.tool("git", &p.Tools.Git, gitZip, filepath.Join("cmd", "git.exe"), gitSetup)
	if gitErr != nil {
		p.Tools.GitError = gitErr.Error()
	}
	nodeErr := p.tool("node", &p.Tools.Node, nodeZip, "node.exe", nodeMSI)
	if nodeErr == nil {
		if p.Tools.SRT == "" {
			nodeErr = p.installSRT()
		} else {
			nodeErr = p.discard("npm")
		}
	}
	if nodeErr != nil {
		p.Tools.SRT = ""
		p.Tools.SandboxError = nodeErr.Error()
	}
	return errors.Join(gitErr, nodeErr, write(record, p.Installation), write(filepath.Join(home, "config", "tools.json"), p.Tools))
}

func (p *plan) discard(name string) error {
	i := slices.Index(p.Installation.Private, name)
	if i < 0 {
		return nil
	}
	if err := os.RemoveAll(filepath.Join(home, name)); err != nil {
		return err
	}
	p.Installation.Private = slices.Delete(p.Installation.Private, i, i+1)
	return nil
}

// Only replace an existing private copy once a verified replacement is available.
func (p *plan) tool(name string, target *string, url, rel, official string) error {
	if *target != "" {
		if _, err := os.Stat(*target); err != nil {
			*target = ""
			return fmt.Errorf("%s · %w", official, err)
		}
		return p.discard(name)
	}
	path := filepath.Join(home, name, rel)
	if slices.Contains(p.Installation.Private, name) && ((name == "git" && supported(path, 2, 31)) || (name == "node" && supported(path, 22, 12))) {
		*target = path
		return nil
	}
	return download(payload, url, name+".zip", func(archive string) error {
		dir, err := p.reserve(name)
		if err != nil {
			return err
		}
		if err = extract(archive, dir, name == "node"); err != nil {
			return err
		}
		if _, err = os.Stat(path); err != nil {
			return err
		}
		*target = path
		return nil
	})
}

func (p *plan) reserve(name string) (string, error) {
	if err := p.discard(name); err != nil {
		return "", err
	}
	dir := filepath.Join(home, name)
	if _, err := os.Lstat(dir); err == nil {
		return "", lang.Errorf("%s · 기존 폴더를 덮어쓸 수 없습니다", dir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	p.Installation.Private = append(p.Installation.Private, name)
	return dir, write(record, p.Installation)
}

func (p *plan) installSRT() error {
	npm := filepath.Join(filepath.Dir(p.Tools.Node), "node_modules", "npm", "bin", "npm-cli.js")
	if _, err := os.Stat(npm); err != nil {
		return lang.Errorf("npm이 포함된 Node.js가 필요합니다 · %s · %w", nodeMSI, err)
	}
	dir, err := p.reserve("npm")
	if err != nil {
		return err
	}
	err = run(payload, p.Tools.Node, npm, "install", "-g", "--prefix", dir, "--offline", "--ignore-scripts", "--no-audit", "--no-fund", "--no-update-notifier", "--bin-links", "--cache", filepath.Join(payload, "cache"), filepath.Join(payload, "offline.tgz"))
	if err != nil {
		return err
	}
	p.Tools.SRT = filepath.Join(dir, "theora-srt.cmd")
	_, err = os.Stat(p.Tools.SRT)
	return err
}
