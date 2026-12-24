package conversation

import (
	"context"
	"os/exec"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

// DiffTool names the program that the person's Git settings compare files with, empty when they name none.
func (e *Engine) DiffTool(ctx context.Context, id string) (string, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", err
	}
	name, _, err := diffTool(ctx, projectFolder(c))
	return name, err
}

func diffTool(ctx context.Context, dir string) (name string, window bool, err error) {
	if top, err := gitTop(dir); err != nil || top == "" {
		return "", false, err
	}
	cmd, err := gitops.ProjectCommand(ctx, dir, "config", "--get-regexp", `^diff\.(gui)?tool$`)
	if err != nil {
		return "", false, err
	}
	out, err := cmd.Output()
	if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 {
		return "", false, nil // Neither is set.
	}
	for line := range strings.Lines(string(out)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		if gui := key == "diff.guitool"; gui || !window {
			name, window = value, gui
		}
	}
	return name, window, err
}

// CompareOutside is the command that shows what changed in a file since the last commit in that program.
func (e *Engine) CompareOutside(ctx context.Context, id, path string) (git string, args []string, err error) {
	d, err := e.difference(ctx, id, "work")
	if err != nil {
		return "", nil, err
	}
	dir := d.(*gitChanges).dir
	if err = gitops.CheckPrograms(ctx, dir); err != nil {
		return "", nil, err
	}
	name, window, err := diffTool(ctx, dir)
	if err != nil {
		return "", nil, err
	}
	if name == "" {
		return "", nil, lang.Errorf("Git 설정에 비교 도구(diff.tool)가 없습니다")
	}
	if git, err = exec.LookPath("git"); err != nil {
		return "", nil, err
	}
	args = []string{"-C", dir, "--literal-pathspecs", "difftool", "--no-prompt", "--ignore-submodules=dirty"}
	if window {
		args = append(args, "--gui")
	}
	return git, append(args, "HEAD", "--", path), nil
}
