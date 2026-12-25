package conversation

import (
	"context"
	"fmt"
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
	return diffTool(ctx, folderOf(c))
}

// diffTool reads only the person's own settings: the program starts outside the sandbox, and the repository may be anyone's.
func diffTool(ctx context.Context, dir string) (name string, err error) {
	if top, err := gitTop(dir); err != nil || top == "" {
		return "", err
	}
	cmd, err := gitops.ProjectCommand(ctx, dir, "config", "-z", "--show-scope", "--get-regexp", `^diff\.(gui)?tool$`)
	if err != nil {
		return "", err
	}
	out, err := cmd.Output()
	if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 {
		return "", nil // Neither is set.
	}
	window := false
	for fields := strings.Split(string(out), "\x00"); len(fields) > 1; fields = fields[2:] {
		scope := fields[0]
		key, value, _ := strings.Cut(fields[1], "\n")
		if gui := key == "diff.guitool"; scope != "local" && scope != "worktree" && (gui || !window) {
			name, window = value, gui
		}
	}
	return name, err
}

// inTool starts the person's program for git diff as git difftool does. The settings and variables that Git hands on to
// all that it starts would go on to that program, which stays open for a commit too, so it takes them back first.
const inTool = "unset GIT_CONFIG_PARAMETERS GIT_LITERAL_PATHSPECS GIT_PAGER; GIT_DIFFTOOL_NO_PROMPT=true GIT_DIFF_TOOL='%s' git-difftool--helper"

// CompareOutside is the command that shows what changed in a file since the last commit in that program.
func (e *Engine) CompareOutside(ctx context.Context, id, path string) (git string, args []string, err error) {
	d, err := e.difference(ctx, id, "work")
	if err != nil {
		return "", nil, err
	}
	dir := d.(*gitChanges).dir
	name, err := diffTool(ctx, dir)
	if err != nil {
		return "", nil, err
	}
	if name == "" {
		return "", nil, lang.Errorf("Git 전역 설정에 비교 도구(diff.tool)가 없습니다")
	}
	cmd, err := gitops.ProjectCommand(ctx, dir, "-C", dir, "--literal-pathspecs", "--no-pager",
		"-c", "diff.external="+fmt.Sprintf(inTool, strings.ReplaceAll(name, "'", `'\''`)),
		"diff", "--ext-diff", "--ignore-submodules=dirty", "--submodule=short", "HEAD", "--", path)
	if err != nil {
		return "", nil, err
	}
	return cmd.Path, cmd.Args[1:], nil
}
