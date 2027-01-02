package github

import "context"

// actionsList is the tool that lists GitHub Actions runs.
const actionsList = "actions_list"

// WorkflowRun is a GitHub Actions run that has not ended.
type WorkflowRun struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Number int    `json:"number,omitempty"`
	// Status is in_progress, queued, waiting or requested.
	Status string `json:"status"`
	Branch string `json:"branch,omitempty"`
	URL    string `json:"url,omitempty"`
}

// The statuses of runs that have not ended that GitHub's actions_list takes. pending is not among them.
var activeStatuses = []string{"in_progress", "queued", "waiting", "requested"}

// Active reads the runs of every branch of the repository that are still going or waiting, the going first. Each status
// is asked apart and paged through, so active runs are not lost behind recent finished ones.
func (r Repository) Active(ctx context.Context) ([]WorkflowRun, error) {
	list, seen := []WorkflowRun{}, map[int]bool{}
	for _, status := range activeStatuses {
		err := pages(func(page map[string]any) (int, error) {
			var got struct {
				Runs []struct {
					ID         int    `json:"id"`
					Name       string `json:"name"`
					RunNumber  int    `json:"run_number"`
					Status     string `json:"status"`
					HeadBranch string `json:"head_branch"`
					URL        string `json:"html_url"`
				} `json:"workflow_runs"`
			}
			args := map[string]any{
				"method":               "list_workflow_runs",
				"page":                 page["page"],
				"perPage":              page["perPage"],
				"workflow_runs_filter": map[string]any{"status": status},
			}
			if err := r.ask(ctx, actionsList, args, &got); err != nil {
				return 0, err
			}
			for _, run := range got.Runs {
				if seen[run.ID] {
					continue
				}
				seen[run.ID] = true
				list = append(list, WorkflowRun{ID: run.ID, Name: run.Name, Number: run.RunNumber, Status: run.Status, Branch: run.HeadBranch, URL: run.URL})
			}
			return len(got.Runs), nil
		})
		if err != nil {
			return list, err
		}
	}
	return list, nil
}
