package engine

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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
		if _, err := root.Lstat(name); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "status: open\nissue: 0\nsynced:\nnotified:\ngoal:\nreason:\n---\n# %s\n**문제.** %s\n**개선.** %s\n**효과.** %s\n## 근거\n", c.Title, c.Problem, c.Improvement, c.Effect)
		for _, ev := range c.Evidence {
			fmt.Fprintf(&b, "- %s = %.2f (runs %v)\n", ev.Metric, ev.Value, result.Metrics.Values[ev.Metric].Runs)
		}
		fmt.Fprintf(&b, "## 제안\n%s\n", c.Proposal)
		if b.Len() > 64<<10 {
			e.deps.Logger.Warn("ignore invalid retro card", "file", name, "error", "exceeds 64 KiB")
			continue
		}
		if err := writeRetroFile(root, name, []byte(b.String())); err != nil {
			return err
		}
	}
	return nil
}

func writeRetroFile(root *os.Root, name string, data []byte) error {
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
	dir := filepath.Join(e.retroDir(), "cards")
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	entries, err := directory.ReadDir(-1)
	err = errors.Join(err, directory.Close())
	if err != nil {
		return nil, err
	}
	var heads []retroCardHead
	for _, entry := range entries {
		if !regexp.MustCompile(`^R[0-9]+\.[0-9]+\.md$`).MatchString(entry.Name()) {
			continue
		}
		head, err := readRetroHead(root, entry.Name())
		if err != nil {
			e.deps.Logger.Warn("ignore invalid retro card", "file", entry.Name(), "error", err)
			continue
		}
		heads = append(heads, head)
	}
	return heads, nil
}

func readRetroHead(root *os.Root, name string) (retroCardHead, error) {
	var head retroCardHead
	file, err := root.Open(name)
	if err != nil {
		return head, err
	}
	data, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	err = errors.Join(err, file.Close())
	if err != nil {
		return head, err
	}
	if len(data) > 64<<10 {
		return head, fmt.Errorf("exceeds 64 KiB")
	}
	lines := strings.SplitN(string(data), "\n", 8)
	if len(lines) != 8 || lines[6] != "---" {
		return head, fmt.Errorf("requires six header lines and ---")
	}
	values := make([]string, 6)
	for i, key := range []string{"status:", "issue:", "synced:", "notified:", "goal:", "reason:"} {
		if !strings.HasPrefix(lines[i], key) {
			return head, fmt.Errorf("invalid header %s", key)
		}
		values[i] = strings.TrimSpace(strings.TrimPrefix(lines[i], key))
	}
	for _, line := range strings.Split(lines[7], "\n") {
		if strings.HasPrefix(line, "# ") {
			head.Title = strings.TrimPrefix(line, "# ")
			break
		}
	}
	head.ID, head.Status, head.Goal, head.Reason = strings.TrimSuffix(name, ".md"), values[0], values[4], values[5]
	return head, nil
}
