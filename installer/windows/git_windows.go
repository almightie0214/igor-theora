package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/elevated"
	"github.com/almightie0214/igor-theora/core/lang"
)

const gitFailure = "git-failure.txt"

func installGit(path string) error {
	dir := filepath.Dir(path)
	log := filepath.Join(dir, "git-install.log")
	err := elevated.Run(dir, path, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/ALLUSERS", "/NOCANCEL", "/SP-", "/LOG="+log)
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return err
	}
	data, readErr := os.ReadFile(log)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	return lang.Errorf("Git 설치 실패 · 종료 코드 %d\n%s", exit.ExitCode(), gitDiagnostic(string(data)))
}

// Inno logs the exception and suppressed dialog before rolling back. The tail alone
// can contain thousands of successful removals instead of the original error.
func gitDiagnostic(log string) string {
	log = strings.TrimSpace(strings.ReplaceAll(log, "\r\n", "\n"))
	before, _, _ := strings.Cut(log, "Rolling back changes.")
	const limit = 1200
	nextEntry := regexp.MustCompile(`\n\d{4}-\d\d-\d\d \d\d:\d\d:\d\d`)
	for _, marker := range []string{"Fatal exception", "Exception message:"} {
		at := strings.LastIndex(before, marker)
		if at < 0 {
			continue
		}
		// A message can span several lines. Only the next entry starts with a timestamp.
		entry := nextEntry.Split(before[at:], 2)[0]
		_, message, _ := strings.Cut(entry, "\n")
		if text := []rune(strings.TrimSpace(message)); len(text) > 0 {
			return string(text[:min(limit, len(text))])
		}
	}
	// Git logs the directory it tried separately, before the suppressed dialog.
	// Keep that context, not the unrelated shutdown messages after the dialog.
	if at := strings.LastIndex(before, "for suppressed message box"); at >= 0 {
		if next := nextEntry.FindStringIndex(before[at:]); next != nil {
			before = before[:at+next[0]]
		}
	}
	tail := []rune(before)
	return string(tail[max(0, len(tail)-limit):])
}

func minGitPath() string {
	return filepath.Join(home, "git", "cmd", "git.exe")
}

func (p *plan) hasMinGit() bool {
	return slices.Contains(p.Installation.Private, "git") && checkVersion(minGitPath(), 2, 31) == nil
}

// Keep failure of the reporting channel separate from failure of Git.
func readGitFailure() (cause, reportErr error) {
	dir, err := config.AdminDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, gitFailure)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return errors.New(string(data)), os.Remove(path)
}

func (p *plan) configureGit(attempted bool) (gitErr, reportErr error) {
	var cause error
	if p.InstallGit && attempted {
		cause, reportErr = readGitFailure()
	}
	// A failed installer may leave a partial Git tree. Only probe after success.
	if p.InstallGit && cause == nil {
		paths := gitPaths()
		p.Tools.Git = find("git.exe", paths...)
		if p.Tools.Git == "" {
			p.Tools.Git = paths[0]
		}
		cause = checkVersion(p.Tools.Git, 2, 31)
	} else if p.Tools.Git != "" {
		_, cause = os.Stat(p.Tools.Git)
	}
	if cause == nil && p.Tools.Git != "" {
		return nil, errors.Join(reportErr, p.discard("git"))
	}
	p.Tools.Git = ""
	if !p.hasMinGit() {
		if err := p.installPrivate("git", gitZip, minGitPath(), 2, 31); err != nil {
			return errors.Join(cause, err), reportErr
		}
	}
	p.Tools.Git = minGitPath()
	if cause != nil {
		fmt.Println(cause)
	}
	return nil, reportErr
}
