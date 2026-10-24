package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (e *Engine) cardLock(id string) *sync.Mutex {
	e.cardMu.Lock()
	defer e.cardMu.Unlock()
	if e.cardLocks == nil {
		e.cardLocks = map[string]*sync.Mutex{}
	}
	if e.cardLocks[id] == nil {
		e.cardLocks[id] = &sync.Mutex{}
	}
	return e.cardLocks[id]
}

func (e *Engine) cardReady(id string) bool {
	e.cardMu.Lock()
	defer e.cardMu.Unlock()
	return !e.deps.Clock.Now().Before(e.cardRetry[id])
}

// cardStep also checks registration without requiring a designer run.
func (e *Engine) cardStep(ctx context.Context, c *RetroCard) (string, string, error) {
	if c.Status == "open" && c.Goal == "" {
		goals, err := e.deps.Store.DesignChatGoalsByPrefix(ctx, "retro 카드 "+c.ID)
		if err != nil {
			return "", "", err
		}
		if len(goals) > 0 {
			c.Status, c.Goal = "adopted", goals[0]
		}
	}
	if e.deps.Hosting == nil {
		return "", "", nil
	}
	if c.Issue == 0 {
		return "create", "", nil
	}
	if c.hash() != c.Synced {
		return "edit", "", nil
	}
	if c.Status == "dropped" && c.Notified != "dropped" {
		return "drop", c.Reason, nil
	}
	if c.Status != "adopted" || c.Notified == "closed" {
		return "", "", nil
	}
	return e.cardGoalStep(ctx, c)
}

func (e *Engine) cardGoalStep(ctx context.Context, c *RetroCard) (string, string, error) {
	if c.Notified != "adopted" {
		goal, err := e.deps.Store.Goal(ctx, c.Goal)
		if err != nil {
			return "", "", err
		}
		if goal.Issue == 0 {
			return "", "", nil
		}
		return "comment", fmt.Sprintf("Goal %s (#%d)", c.Goal, goal.Issue), nil
	}
	tasks, err := e.deps.Store.Tasks(ctx, c.Goal)
	if err != nil {
		return "", "", err
	}
	if len(tasks) > 0 && graph.GoalStatus(tasks) == "done" {
		return "close", "", nil
	}
	return "", "", nil
}

func (e *Engine) startCardSync(ctx context.Context) error {
	if e.cardSync != nil {
		return nil
	}
	cards, err := ReadRetroCards(e.deps.ProjectPath, func(name string, err error) {
		e.deps.Logger.Warn("ignore invalid retro card", "file", name, "error", err)
	})
	if err != nil {
		return err
	}
	if e.deps.Hosting == nil {
		return e.localCards(ctx, cards)
	}
	var ids []string
	for _, c := range cards {
		if !e.cardReady(c.ID) {
			continue
		}
		before := c.Status
		step, _, err := e.cardStep(ctx, &c)
		if err != nil {
			return err
		}
		if step != "" || c.Status != before {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	e.startBackground(ctx, &e.cardSync, &backgroundJob{}, func(workCtx context.Context) error {
		return e.syncCards(workCtx, ids)
	})
	return nil
}

// Local adoption has no remote job, call budget or retry state.
func (e *Engine) localCards(ctx context.Context, cards []RetroCard) error {
	if len(cards) == 0 {
		return nil
	}
	root, err := cardRoot(e.deps.ProjectPath)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, c := range cards {
		if err := e.localCard(ctx, root, c.ID); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) localCard(ctx context.Context, root *os.Root, id string) error {
	lock := e.cardLock(id)
	lock.Lock()
	defer lock.Unlock()
	c, err := readCard(root, id)
	if err != nil {
		return err
	}
	before := string(c.bytes())
	if _, _, err := e.cardStep(ctx, &c); err != nil {
		return err
	}
	if before == string(c.bytes()) {
		return nil
	}
	if err := checkCardSize(c); err != nil {
		return err
	}
	return writeRetroFile(root, id+".md", c.bytes())
}

func (e *Engine) syncCards(ctx context.Context, ids []string) error {
	root, err := cardRoot(e.deps.ProjectPath)
	if err != nil {
		return err
	}
	defer root.Close()
	budget := 5
	for _, id := range ids {
		if budget == 0 || ctx.Err() != nil {
			break
		}
		lock := e.cardLock(id)
		lock.Lock()
		err := e.syncCard(ctx, root, id, &budget)
		lock.Unlock()
		if err != nil {
			e.deps.Logger.Warn("retro card sync failed", "card", id, "error", err)
			e.cardMu.Lock()
			if e.cardRetry == nil {
				e.cardRetry = map[string]time.Time{}
			}
			e.cardRetry[id] = e.deps.Clock.Now().Add(5 * time.Minute)
			e.cardMu.Unlock()
			e.wakeInRun(5 * time.Minute)
		}
	}
	return nil
}

func (e *Engine) syncCard(ctx context.Context, root *os.Root, id string, budget *int) error {
	c, err := readCard(root, id)
	if err != nil {
		return err
	}
	for *budget > 0 && ctx.Err() == nil {
		before := string(c.bytes())
		step, text, err := e.cardStep(ctx, &c)
		if err != nil {
			return err
		}
		if err := checkCardSize(c); err != nil {
			return err
		}
		// Adoption is local and independent of hosting availability.
		if before != string(c.bytes()) {
			if err := writeRetroFile(root, id+".md", c.bytes()); err != nil {
				return err
			}
		}
		if step == "" {
			return nil
		}
		*budget--
		if err := e.cardCall(ctx, &c, step, text); err != nil {
			return err
		}
		if err := writeRetroFile(root, id+".md", c.bytes()); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) cardCall(ctx context.Context, c *RetroCard, step, text string) error {
	ctx, cancel := e.deps.Clock.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if e.deps.Hosting == nil {
		return errors.New("card hosting is not configured")
	}
	if step == "close" || step == "drop" {
		_, err := e.deps.Hosting.CloseIssue(ctx, c.Issue, text)
		if err == nil {
			c.Notified = "closed"
			if step == "drop" {
				c.Notified = "dropped"
			}
		}
		return err
	}
	if step != "comment" {
		text = fmt.Sprintf(lang.Text(lang.Current(), "로컬 `.theora/retro/cards/%s.md`의 사본\n\n%s"), c.ID, c.Body)
	}
	file, err := os.CreateTemp(e.retroDir(), "issue-*.md")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	_, err = file.WriteString(text)
	err = errors.Join(err, file.Close())
	if err != nil {
		return err
	}
	switch step {
	case "create":
		n, _, _, err := e.deps.Hosting.CreateIssue(ctx, "[retro] "+c.Title, name)
		if err != nil {
			return err
		}
		c.Issue = n
		c.Synced = c.hash()
	case "edit":
		if _, err := e.deps.Hosting.EditIssue(ctx, c.Issue, name); err != nil {
			return err
		}
		c.Synced = c.hash()
	case "comment":
		if _, err := e.deps.Hosting.CommentIssue(ctx, c.Issue, name); err != nil {
			return err
		}
		c.Notified = "adopted"
	}
	return nil
}

func checkCardUpdate(id, status, reason string) error {
	if !cardName(id) {
		return fmt.Errorf("invalid card id")
	}
	if status != "" && status != "dropped" {
		return fmt.Errorf("status must be dropped")
	}
	if strings.ContainsAny(reason, "\r\n") {
		return fmt.Errorf("reason must be one line")
	}
	if status == "dropped" && strings.TrimSpace(reason) == "" {
		return fmt.Errorf("dropped requires reason")
	}
	return nil
}

func checkCardBody(body string) error {
	labels := lang.All("문제")
	for _, line := range strings.Split(body, "\n") {
		for _, label := range labels {
			if strings.HasPrefix(line, "**"+label+".** ") {
				return nil
			}
		}
	}
	return errors.New("card body requires a problem label")
}

func (a designActions) UpdateCard(id, status, reason string, body *string) (string, error) {
	if err := checkCardUpdate(id, status, reason); err != nil {
		return "", err
	}
	lock := a.e.cardLock(id)
	lock.Lock()
	defer lock.Unlock()
	if err := a.ctx.Err(); err != nil {
		return "", err
	}
	root, err := cardRoot(a.e.deps.ProjectPath)
	if err != nil {
		return "", err
	}
	defer root.Close()
	c, err := readCard(root, id)
	if err != nil {
		return "", err
	}
	if status != "" {
		if c.Status != "open" {
			return "", fmt.Errorf("card decision is final")
		}
		c.Status, c.Reason = status, reason
	} else if reason != "" {
		return "", fmt.Errorf("reason requires dropped status")
	}
	if body != nil {
		if err := checkCardBody(*body); err != nil {
			return "", err
		}
		c.Body = *body
	}
	data := c.bytes()
	if err := checkCardSize(c); err != nil {
		return "", err
	}
	if err := writeRetroFile(root, id+".md", data); err != nil {
		return "", err
	}
	a.e.Wake()
	return "updated " + filepath.Base(id), nil
}
