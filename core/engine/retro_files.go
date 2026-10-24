package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (e *Engine) writeRetroCards(run int64, result retroResult) error {
	if len(result.Cards) == 0 {
		return nil
	}
	dir := filepath.Join(e.retroDir(), "cards")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for i, c := range result.Cards {
		name := fmt.Sprintf("R%d.%d.md", run, i+1)
		if err := e.publishRetroCard(root, name, c, result); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) publishRetroCard(root *os.Root, name string, c agent.Card, result retroResult) error {
	lock := e.cardLock(strings.TrimSuffix(name, ".md"))
	lock.Lock()
	defer lock.Unlock()
	if _, err := root.Lstat(name); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	code := lang.Current()
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n**%s.** %s\n**%s.** %s\n**%s.** %s\n## %s\n", c.Title, lang.Text(code, "문제"), c.Problem, lang.Text(code, "개선"), c.Improvement, lang.Text(code, "효과"), c.Effect, lang.Text(code, "근거"))
	for _, ev := range c.Evidence {
		fmt.Fprintf(&b, "- %s = %.2f (runs %v)\n", ev.Metric, ev.Value, result.Metrics.Values[ev.Metric].Runs)
	}
	fmt.Fprintf(&b, "## %s\n%s\n", lang.Text(code, "제안"), c.Proposal)
	if err := checkCardSize(RetroCard{Status: "open", Body: b.String()}); err != nil {
		e.deps.Logger.Warn("ignore invalid retro card", "file", name, "error", err)
		return nil
	}
	return writeRetroFile(root, name, []byte("status: open\nissue: 0\nsynced:\nnotified:\ngoal:\nreason:\n---\n"+b.String()))
}

func writeRetroFile(root *os.Root, name string, data []byte) error {
	if len(data) > 64<<10 {
		return fmt.Errorf("exceeds 64 KiB")
	}
	tmp := name + ".tmp"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, writeErr := file.Write(data)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

type retroCardHead struct{ ID, Status, Goal, Reason, Title string }

func (e *Engine) readRetroCards() ([]retroCardHead, error) {
	cards, err := ReadRetroCards(e.deps.ProjectPath, func(name string, err error) {
		e.deps.Logger.Warn("ignore invalid retro card", "file", name, "error", err)
	})
	if err != nil {
		return nil, err
	}
	var heads []retroCardHead
	for _, c := range cards {
		heads = append(heads, retroCardHead{ID: c.ID, Status: c.Status, Goal: c.Goal, Reason: c.Reason, Title: c.Title})
	}
	return heads, nil
}
