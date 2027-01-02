package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/elevated"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

var version string

// adminCode changes only with what the app has the administrator copy do later, without replacing it: what core/elevated
// does. Replacing it takes an approval. build.ps1 sets this.
var adminCode string

// adminCurrent tells whether the administrator copies already do what this release needs of them. A copy from before
// adminCode does not know the command.
func adminCurrent() bool {
	if _, err := sandbox.MatchingAdminHelper(helper); err != nil {
		return false
	}
	admin, err := config.AdminProgram("theora-admin.exe")
	if err != nil {
		return false
	}
	out, err := exec.Command(admin, "code").Output()
	return err == nil && strings.TrimSpace(string(out)) == adminCode
}

const (
	nodeURL  = "https://nodejs.org/dist/v24.24.0/node-v24.24.0-"
	gitURL   = "https://github.com/git-for-windows/git/releases/download/v2.56.1.windows.2/"
	nodeMSI  = nodeURL + "x64.msi"
	gitSetup = gitURL + "Git-2.56.1.2-64-bit.exe"
	nodeZip  = nodeURL + "win-x64.zip"
	gitZip   = gitURL + "MinGit-2.56.1.2-64-bit.zip"
	webSetup = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
)

var hashes = map[string]string{
	nodeMSI:  "50f26ad6f4edf20c2e85800d344addc9c8173b174c2920cb926d4514282622c6",
	gitSetup: "4666c08263a3d9e2b2631cc27a4b4b4fac67ce9815470b8fe10219dc09bd8b1f",
	nodeZip:  "97cde0e6f2bfc44422cdb37ea507ca06f257b8bd70852ee532d44684e46561fc",
	gitZip:   "e9a9cad9be796c049d2bf709aadb728d85615011675b8e0c67548bda66f30d28",
}

// Keep all downloads and adjacent files in one fresh directory. Elevated
// callers use Program Files, never the invoking user's temporary directory.
func download(parent, url, name string, use func(string) error) (err error) {
	dir, err := os.MkdirTemp(parent, "TheoraSetup-")
	if err != nil {
		return fmt.Errorf("%s · %w", url, err)
	}
	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
		if err != nil {
			err = fmt.Errorf("%s · %w", url, err)
		}
	}()
	path := filepath.Join(dir, name)
	if err = fetch(url, path); err != nil {
		return err
	}
	return use(path)
}

//go:embed verify-webview.ps1
var checkMicrosoft string

func verifyMicrosoft(path string) error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", checkMicrosoft)
	cmd.Env = append(os.Environ(), "THEORA_WEBVIEW="+path)
	if out, e := cmd.CombinedOutput(); e != nil {
		return fmt.Errorf("%s · %w · %s", path, e, out)
	}
	return nil
}

func webview() error {
	return download(payload, webSetup, "MicrosoftEdgeWebview2Setup.exe", func(path string) error {
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(h)
		if err = verifyMicrosoft(path); err != nil {
			return err
		}
		return elevated.Run(filepath.Dir(path), path, "/silent", "/install")
	})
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
	return elevated.Run(dest, filepath.Join(sys, "tar.exe"), args...)
}

// installMachine runs only from the copy of this setup: an approval for it replaces the copies first.
func installMachine(sys, dir string, actions []string) error {
	var errs []error
	if slices.Contains(actions, "node") {
		errs = append(errs, download(dir, nodeMSI, "node.msi", func(path string) error {
			err := elevated.Run(dir, filepath.Join(sys, "msiexec.exe"), "/i", path, "/qn", "/norestart", "ALLUSERS=1")
			if e, ok := errors.AsType[*exec.ExitError](err); ok && e.ExitCode() == 3010 {
				return nil
			}
			return err
		}))
	}
	if slices.Contains(actions, "git") {
		// Only the caller running as the user can decide whether MinGit recovered this failure.
		if err := download(dir, gitSetup, "git-setup.exe", installGit); err != nil {
			if e := os.WriteFile(filepath.Join(payload, gitFailure), []byte(err.Error()), 0600); e != nil {
				errs = append(errs, err, e)
			}
		}
	}
	return errors.Join(append(errs, removeFile(filepath.Join(payload, "download.txt")))...)
}
