package theora

import (
	"net/http"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
)

// Archived entries contain only what the console can display without restoring them. The link is
// the conversation a Task was registered from or the Task a conversation was opened about, under
// the field name the live entry uses, so the list keeps the two together.
func archivedSummary(id, repo, title, status, created, opened, linkField, link string) map[string]any {
	summary := map[string]any{"id": id, "repo": repo, "title": title, "status": status, "created_at": created, "opened_at": opened, "archived": true}
	if link != "" {
		summary[linkField] = link
	}
	return summary
}
func (a *consoleAPI) listTasks(*http.Request) (any, error) {
	tasks, err := a.db.Tasks()
	if err != nil {
		return nil, err
	}
	list, attention := make([]any, len(tasks)), a.conversations.Attentions()
	for i, t := range tasks {
		list[i] = struct {
			store.TaskSummary
			Attention conversation.Attention `json:"attention"`
		}{t, attention[t.ID]}
		if t.Archived {
			list[i] = archivedSummary(t.ID, t.Repo, t.Title, t.Status, t.CreatedAt, t.OpenedAt, "origin_conversation", t.Origin)
		}
	}
	return list, nil
}
func (a *consoleAPI) listConversations(*http.Request) (any, error) {
	rows, err := a.conversations.List()
	if err != nil {
		return nil, err
	}
	list := make([]any, len(rows))
	for i, c := range rows {
		list[i] = c
		if c.Archived {
			list[i] = archivedSummary(c.ID, c.Repo, c.Title, c.Status, c.CreatedAt, c.OpenedAt, "task", c.Task)
		}
	}
	return list, nil
}
