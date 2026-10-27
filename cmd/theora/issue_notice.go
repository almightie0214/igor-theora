package main

import "github.com/almightie0214/igor-theora/core/graph"

func goalIssueCloseFailure(tasks []graph.Task, notes map[string]int) int {
	for _, task := range tasks {
		if number := notes[task.GoalID+"/"+task.ID]; number > 0 {
			return number
		}
	}
	return 0
}
