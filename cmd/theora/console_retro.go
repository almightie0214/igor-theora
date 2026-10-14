package main

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/almightie0214/igor-theora/core/engine"
)

func consoleRetroInbox(d *consoleData, project, repo string) error {
	cards, err := engine.ReadRetroCards(project, func(name string, err error) { slog.Warn("ignore invalid retro card", "file", name, "error", err) })
	if err != nil {
		return err
	}
	for _, c := range cards {
		if c.Status != "open" {
			continue
		}
		url := ""
		if c.Issue > 0 && repo != "" {
			url = fmt.Sprintf("%s/issues/%d", strings.TrimRight(repo, "/"), c.Issue)
		}
		problem := ""
		for _, line := range strings.Split(c.Body, "\n") {
			if strings.HasPrefix(line, "**문제.** ") {
				problem = strings.TrimPrefix(line, "**문제.** ")
				break
			}
		}
		d.Inbox = append(d.Inbox, consoleRow{"kind": "retro", "id": c.ID, "title": c.Title, "text": problem, "url": url, "source": c.Source})
	}
	return nil
}
