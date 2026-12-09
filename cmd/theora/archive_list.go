package main

import "net/http"

// Archived entries contain only what the console can display without restoring them.
func archivedSummary(id, repo, title, status, created, opened string) map[string]any {
	return map[string]any{"id": id, "repo": repo, "title": title, "status": status, "created_at": created, "opened_at": opened, "archived": true}
}
func (a *consoleAPI) listTasks(*http.Request) (any, error) {
	tasks, err := a.db.Tasks()
	if err != nil {
		return nil, err
	}
	list := make([]any, len(tasks))
	for i, t := range tasks {
		list[i] = t
		if t.Archived {
			list[i] = archivedSummary(t.ID, t.Repo, t.Title, t.Status, t.CreatedAt, t.OpenedAt)
		}
	}
	return list, nil
}
func (a *consoleAPI) listConversations(r *http.Request) (any, error) {
	rows, err := a.conversations.List(r.URL.Query().Get("project"))
	if err != nil {
		return nil, err
	}
	list := make([]any, len(rows))
	for i, c := range rows {
		list[i] = c
		if c.Archived {
			list[i] = archivedSummary(c.ID, c.Repo, c.Title, c.Status, c.CreatedAt, c.OpenedAt)
		}
	}
	return list, nil
}
