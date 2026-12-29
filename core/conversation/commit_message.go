package conversation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/store"
)

// What the model that writes a commit message is given at most.
const (
	messagePatch = 64 << 10
	messageFiles = 300
	rulesLimit   = 32 << 10
)

// CommitMessage has the judge model write a message for what the next commit would hold. Nothing is committed.
func (e *Engine) CommitMessage(ctx context.Context, id string, amend bool) (string, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", err
	}
	files, next, err := e.Uncommitted(ctx, id, "staged")
	between := "staged"
	if err == nil && next.Staged == 0 {
		between = "work"
		files, _, err = e.Uncommitted(ctx, id, between)
	}
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", lang.Errorf("커밋할 것이 없습니다")
	}
	work, err := e.commitWork(ctx, c, between, files, amend)
	if err != nil {
		return "", err
	}
	return e.writer(c).CommitMessage(ctx, work)
}

// writer is the judge model that writes for a person, at the cost of the conversation.
func (e *Engine) writer(c store.Conversation) judge.Checker {
	e.mu.Lock()
	defer e.mu.Unlock()
	checker := e.judgeFor(c.Model)
	checker.Usage = func(response codex.Response) error { return e.Store.ConversationUsage(c.ID, "judge", response) }
	return checker
}

// PullWords has the judge model write the title and the rest of a pull request of the branch that a conversation works on. The
// branch that it goes into is the one at origin.
func (e *Engine) PullWords(ctx context.Context, id, base string) (title, body string, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", "", err
	}
	d, err := gitDifference(ctx, c.Folder, "base", "origin/"+base)
	if err != nil {
		return "", "", err
	}
	// What is not committed does not go into it.
	d.between, d.now = append(d.between, "HEAD"), false
	files, err := d.files(ctx)
	if err != nil {
		return "", "", err
	}
	if len(files) == 0 {
		return "", "", lang.Errorf("견줄 커밋이 없습니다")
	}
	log, err := readProjectGit(ctx, d.dir, nil, "log", "-z", "--max-count=50", "--no-show-signature", "--format=%B", strings.Join(d.between, ".."))
	if err != nil {
		return "", "", err
	}
	work := judge.PullWork{Changes: countLines(files)}
	for message := range strings.SplitSeq(strings.Trim(string(log), "\x00\n"), "\x00") {
		work.Commits = append(work.Commits, store.Cut(strings.TrimSpace(message), 2000))
	}
	if work.Rules, err = e.projectRules(c); err != nil {
		return "", "", err
	}
	if work.Patch, err = e.patchFor(ctx, c, d, files, messagePatch); err != nil {
		return "", "", err
	}
	words, err := e.writer(c).PullWords(ctx, work)
	title, body, _ = strings.Cut(words, "\n")
	return strings.TrimSpace(strings.TrimPrefix(title, "# ")), strings.TrimSpace(body), err
}

func (e *Engine) commitWork(ctx context.Context, c store.Conversation, between string, files []ChangedFile, amend bool) (judge.CommitWork, error) {
	var work judge.CommitWork
	compared, err := e.difference(ctx, c.ID, between)
	if err != nil {
		return work, err
	}
	d := compared.(*gitChanges)
	last, err := commitID(ctx, d.dir, "HEAD")
	if err != nil {
		return work, err
	}
	var commits []Commit
	if last != "" {
		if commits, err = lastCommits(ctx, d.dir, 30); err != nil {
			return work, err
		}
	}
	for _, commit := range commits[:min(len(commits), 10)] {
		work.Recent = append(work.Recent, commit.Title)
	}
	if amend {
		index, err := openIndex(d.dir)
		if err != nil {
			return work, err
		}
		last, err := index.last(ctx)
		if err != nil {
			return work, err
		}
		work.Last = last.Message
	}
	work.Changes = countLines(files)
	if work.Rules, err = e.projectRules(c); err != nil {
		return work, err
	}
	work.Patch, err = e.patchFor(ctx, c, d, files, messagePatch)
	return work, err
}

// projectRules reads what the project tells every model that works on it.
func (e *Engine) projectRules(c store.Conversation) (string, error) {
	path := filepath.Join(folderOf(c), "AGENTS.md")
	if ok, err := e.readable(c, path); err != nil || !ok {
		return "", err
	}
	rules, err := readCapped(path, rulesLimit)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return string(rules.Data), err
}

// countLines names the files of a comparison for a model.
func countLines(files []ChangedFile) (lines []string) {
	for _, f := range files[:min(len(files), messageFiles)] {
		lines = append(lines, countLine(f))
	}
	if more := len(files) - messageFiles; more > 0 {
		lines = append(lines, lang.Say("… %d more files", more))
	}
	return lines
}

func countLine(f ChangedFile) string {
	line := f.Path
	if f.Kind != "" {
		line += " (" + f.Kind + ")"
	}
	if f.Added == nil {
		return line + lang.Say(" (binary or large)")
	}
	return fmt.Sprintf("%s +%d -%d", line, *f.Added, *f.Deleted)
}

// patchFor writes the changes of files for a model up to a limit: not of those that it may not read, nor what programs wrote.
func (e *Engine) patchFor(ctx context.Context, c store.Conversation, d difference, files []ChangedFile, limit int) (string, error) {
	var text string
	for _, f := range files {
		if f.Made || !inPatch(f) {
			continue
		}
		if len(text) >= limit {
			break
		}
		change, err := e.changeFor(ctx, c, d, f.Path, limit-len(text))
		if err != nil {
			return "", err
		}
		text += change
	}
	return text, nil
}

// changeFor writes the change of one file for a model, empty when it may not read the file.
func (e *Engine) changeFor(ctx context.Context, c store.Conversation, d difference, path string, limit int) (string, error) {
	if ok, err := e.readable(c, diskPath(folderOf(c), path)); err != nil || !ok {
		return "", err
	}
	lines, err := d.lines(ctx, path)
	if err != nil {
		return "", err
	}
	text, cut := linediff.Write(lines.lines, hunkLines, limit)
	if cut {
		text += lang.Say("… cut\n")
	}
	return "--- " + path + "\n" + lines.mode + text, nil
}

// readable tells whether the rules let a model of the conversation read a file without asking.
func (e *Engine) readable(c store.Conversation, path string) (bool, error) {
	e.settings.Lock()
	rules, err := e.loadRules()
	e.settings.Unlock()
	return err == nil && rules.Decide(placeOf(c), c.Mode, "read", path).Effect == "allow", err
}
