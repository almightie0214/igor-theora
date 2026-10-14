package engine

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// RetroCard is the local card, including its exact source for chat attachments.
type RetroCard struct {
	ID, Status, Synced, Notified, Goal, Reason, Title, Body string
	Issue                                                   int
	Source                                                  []byte
}

func cardName(id string) bool { return regexp.MustCompile(`^R[0-9]+\.[0-9]+$`).MatchString(id) }

func cardRoot(project string) (*os.Root, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenRoot(".theora/retro/cards")
}

// ReadRetroCards reads bounded, root-confined files; malformed cards are reported.
func ReadRetroCards(project string, warn func(string, error)) ([]RetroCard, error) {
	root, err := cardRoot(project)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	entries, err := dir.ReadDir(-1)
	err = errors.Join(err, dir.Close())
	if err != nil {
		return nil, err
	}
	var cards []RetroCard
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".md")
		if !strings.HasSuffix(entry.Name(), ".md") || !cardName(id) {
			continue
		}
		c, err := readCard(root, id)
		if err != nil {
			if warn != nil {
				warn(entry.Name(), err)
			}
			continue
		}
		cards = append(cards, c)
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].ID < cards[j].ID })
	return cards, nil
}

func readCard(root *os.Root, id string) (RetroCard, error) {
	c := RetroCard{ID: id}
	file, err := root.Open(id + ".md")
	if err != nil {
		return c, err
	}
	data, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	err = errors.Join(err, file.Close())
	if err != nil {
		return c, err
	}
	if len(data) > 64<<10 {
		return c, fmt.Errorf("exceeds 64 KiB")
	}
	lines := strings.SplitN(string(data), "\n", 8)
	if len(lines) != 8 || lines[6] != "---" {
		return c, fmt.Errorf("requires six header lines and ---")
	}
	values := make([]string, 6)
	for i, key := range []string{"status:", "issue:", "synced:", "notified:", "goal:", "reason:"} {
		if !strings.HasPrefix(lines[i], key) {
			return c, fmt.Errorf("invalid header %s", key)
		}
		values[i] = strings.TrimSpace(strings.TrimPrefix(lines[i], key))
	}
	c.Status, c.Synced, c.Notified, c.Goal, c.Reason = values[0], values[2], values[3], values[4], values[5]
	c.Issue, err = strconv.Atoi(values[1])
	if err != nil || c.Issue < 0 {
		return c, fmt.Errorf("invalid issue number")
	}
	if c.Status != "open" && c.Status != "adopted" && c.Status != "dropped" {
		return c, fmt.Errorf("invalid status")
	}
	c.Body, c.Source = lines[7], data
	for _, line := range strings.Split(c.Body, "\n") {
		if strings.HasPrefix(line, "# ") {
			c.Title = strings.TrimPrefix(line, "# ")
			break
		}
	}
	return c, nil
}

// Check both current bytes and the completed sync head before admitting a body
// or making a remote change. Reserve the full int width for an unknown issue
// and graph.validID's 40 bytes for a future adoption. A drop reason is supplied
// by the user and checked with that decision, not silently clipped.
func checkCardSize(c RetroCard) error {
	size := len(c.bytes())
	if c.Issue == 0 {
		c.Issue = int(^uint(0) >> 1)
	}
	c.Synced = c.hash()
	// Body sync is recorded before notification, so its intermediate head must fit too.
	size = max(size, len(c.bytes()))
	if c.Status == "open" && c.Goal == "" {
		c.Status, c.Goal, c.Notified = "adopted", strings.Repeat("g", 40), "adopted"
	}
	if c.Status == "dropped" {
		c.Notified = "dropped"
	}
	if c.Status == "adopted" && c.Notified != "closed" {
		c.Notified = "adopted"
	}
	if size > 64<<10 || len(c.bytes()) > 64<<10 {
		return fmt.Errorf("exceeds 64 KiB including completed card header")
	}
	return nil
}

func (c RetroCard) hash() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Body))) }
func (c RetroCard) bytes() []byte {
	return []byte(fmt.Sprintf("status: %s\nissue: %d\nsynced: %s\nnotified: %s\ngoal: %s\nreason: %s\n---\n%s", c.Status, c.Issue, c.Synced, c.Notified, c.Goal, c.Reason, c.Body))
}
