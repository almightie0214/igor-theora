package release

import (
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"strings"
)

func goalCard(goal graph.Goal, tasks []graph.Task, merged ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\n## Summary\n\n%s\n\n## Specification\n\n%s\n\n## Tasks\n", goal.ID, goal.Title, goal.Summary, goal.Spec)
	for _, task := range tasks {
		mark := " "
		if task.Status == graph.Done || (len(merged) > 0 && task.ID == merged[0]) {
			mark = "x"
		}
		fmt.Fprintf(&b, "- [%s] %s: %s\n", mark, task.ID, task.Title)
	}
	fmt.Fprintf(&b, "\n## Design\n\n%s\n", goal.Design)
	return b.String()
}
