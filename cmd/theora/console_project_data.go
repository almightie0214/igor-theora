package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Project reads observe execution support and intent without changing control,
// migrating databases, or consulting engine settings, quotas or inbox state.
type consoleProjectData struct {
	Projects      []consoleProjectSource `json:"projects"`
	Execution     map[string]consoleRow  `json:"execution"`
	Partial       bool                   `json:"partial"`
	RegistryError string                 `json:"registry_error,omitempty"`
	Counts        map[string]int         `json:"counts"`
	Goals         []consoleRow           `json:"goals"`
	Tasks         []consoleRow           `json:"tasks"`
	GoalTasks     []consoleRow           `json:"goal_tasks"`
	GraphSources  []consoleRow           `json:"graph_sources"`
	Done          []consoleRow           `json:"-"`
}

func consoleProjectAPI(r *http.Request, project string) (any, error, int) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid("invalid project query encoding"), 400
	}
	query, err = consoleProjectQuery(query, r.URL.Path == "/api/project-done")
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	data, err := consoleReadProjects(r.Context(), project, query)
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	if r.URL.Path == "/api/projects" {
		return consoleRow{"projects": data.Projects, "execution": data.Execution, "partial": data.Partial, "registry_error": data.RegistryError}, nil, 200
	}
	if r.URL.Path == "/api/project-done" {
		return consoleProjectDonePage(data, query), nil, 200
	}
	return data, nil, 200
}

func consoleProjectQuery(query url.Values, done bool) (url.Values, error) {
	for key, values := range query {
		if len(values) != 1 || !(key == "project" || key == "q" || done && (key == "page" || key == "sort")) {
			return nil, consoleInvalid("unknown or repeated project query argument")
		}
	}
	if text := query.Get("page"); text != "" {
		if n, err := strconv.Atoi(text); err != nil || n < 1 {
			return nil, consoleInvalid("page must be a positive integer")
		}
	}
	if order := query.Get("sort"); order != "" && order != "done" && order != "goal" {
		return nil, consoleInvalid("sort must be done or goal")
	}
	return query, nil
}

func consoleReadProjects(ctx context.Context, project string, query url.Values) (consoleProjectData, error) {
	sources := consoleProjectSources(project)
	d := consoleProjectData{Projects: sources.Sources, Execution: map[string]consoleRow{}, RegistryError: sources.Error, Partial: sources.Error != "",
		Counts: consoleProjectCounts(), Goals: []consoleRow{}, Tasks: []consoleRow{}, GoalTasks: []consoleRow{}, GraphSources: []consoleRow{}, Done: []consoleRow{}}
	selected := query.Get("project")
	if selected != "" {
		if _, err := sources.resolve(selected); err != nil {
			return d, consoleInvalid(err.Error())
		}
	}
	for i := range d.Projects {
		source := &d.Projects[i]
		if source.Error != "" {
			d.Partial = true
			continue
		}
		goals, tasks, execution, err := consoleProjectRows(ctx, sources, *source)
		if err != nil {
			source.Error, d.Partial = err.Error(), true
			continue
		}
		d.Execution[source.ID] = execution
		source.Counts = consoleProjectCounts()
		if selected == "" || source.ID == selected {
			consoleProjectBoard(&d, *source, goals, tasks, query.Get("q"))
		}
		// Project list progress is independent of the selected search scope.
		board := consoleData{Counts: source.Counts, Tasks: []consoleRow{}, GraphTasks: []consoleRow{}}
		open, closed := consoleProjectGoals(goals)
		consoleBoardRows(&board, tasks, open, closed)
	}
	return d, nil
}

func consoleProjectRows(ctx context.Context, sources consoleProjects, source consoleProjectSource) ([]consoleRow, []consoleRow, consoleRow, error) {
	s, err := sources.open(source.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	view, err := consoleExecutionSnapshot(ctx, s, source.ID)
	err = errors.Join(err, s.Close())
	if err != nil {
		return nil, nil, nil, err
	}
	goals, tasks := view["goals"].([]consoleRow), view["tasks"].([]consoleRow)
	for _, rows := range [][]consoleRow{goals, tasks} {
		for _, row := range rows {
			row["project"], row["project_name"] = source.ID, source.Name
		}
	}
	return goals, tasks, view["execution"].(consoleRow), nil
}

func consoleProjectCounts() map[string]int {
	return map[string]int{"blocked": 0, "running": 0, "ready": 0, "pending": 0, "done": 0}
}

func consoleProjectGoals(goals []consoleRow) (map[string]bool, map[string]bool) {
	open, closed := map[string]bool{}, map[string]bool{}
	for _, g := range goals {
		id := g["id"].(string)
		closed[id] = g["closed"].(bool)
		open[id] = g["status"] != "done" && g["status"] != "closed"
	}
	return open, closed
}

func consoleProjectBoard(d *consoleProjectData, source consoleProjectSource, goals, all []consoleRow, search string) {
	matched, tasks := map[string]bool{}, []consoleRow{}
	q := strings.ToLower(search)
	for _, t := range all {
		text := fmt.Sprint(t["project_name"], " ", t["goal"], " ", t["goal_title"], " ", t["id"], " ", t["title"], " ", t["spec"])
		if strings.Contains(strings.ToLower(text), q) {
			tasks = append(tasks, t)
			matched[t["goal"].(string)] = true
			if t["status"] == graph.Done {
				d.Done = append(d.Done, t)
			}
			d.GoalTasks = append(d.GoalTasks, t)
		}
	}
	for _, g := range goals {
		if q == "" || matched[g["id"].(string)] {
			d.Goals = append(d.Goals, g)
		}
	}
	board := consoleData{Counts: consoleProjectCounts(), Tasks: []consoleRow{}, GraphTasks: []consoleRow{}}
	open, closed := consoleProjectGoals(goals)
	consoleBoardRows(&board, tasks, open, closed)
	board.GraphTasks = consoleGraphSources(board.Tasks, board.GraphTasks, all)
	consoleDepths(board.Tasks, board.GraphTasks)
	d.Tasks = append(d.Tasks, board.Tasks...)
	d.GraphSources = append(d.GraphSources, consoleRow{"project": source.ID, "tasks": board.Tasks, "graph_tasks": board.GraphTasks})
	for status, count := range board.Counts {
		d.Counts[status] += count
	}
}

func consoleProjectDonePage(d consoleProjectData, query url.Values) consoleRow {
	rows := d.Done
	sort.Slice(rows, func(i, j int) bool { return consoleProjectDoneLess(rows[i], rows[j], query.Get("sort") == "goal") })
	page := 1
	if text := query.Get("page"); text != "" {
		page, _ = strconv.Atoi(text) // validated at the request boundary
	}
	total, start := len(rows), len(rows)
	if page <= total/50+1 {
		start = min((page-1)*50, total)
	}
	rows = rows[start:min(start+50, total)]
	groups := []consoleRow{}
	if query.Get("sort") == "goal" {
		for _, row := range rows {
			if len(groups) == 0 || groups[len(groups)-1]["project"] != row["project"] || groups[len(groups)-1]["goal"] != row["goal"] {
				groups = append(groups, consoleRow{"project": row["project"], "project_name": row["project_name"], "goal": row["goal"], "goal_title": row["goal_title"], "rows": []consoleRow{}})
			}
			g := groups[len(groups)-1]
			g["rows"] = append(g["rows"].([]consoleRow), row)
		}
	}
	return consoleRow{"projects": d.Projects, "execution": d.Execution, "partial": d.Partial, "registry_error": d.RegistryError, "counts": d.Counts, "rows": rows, "groups": groups, "total": total, "page": page}
}

func consoleProjectDoneLess(a, b consoleRow, grouped bool) bool {
	key := func(row consoleRow) string { return row["project"].(string) + "/" + row["goal"].(string) }
	if grouped && key(a) != key(b) {
		return key(a) < key(b)
	}
	at, _ := time.Parse(time.RFC3339Nano, a["updated_at"].(string))
	bt, _ := time.Parse(time.RFC3339Nano, b["updated_at"].(string))
	if !at.Equal(bt) {
		return at.After(bt)
	}
	return key(a)+"/"+a["id"].(string) < key(b)+"/"+b["id"].(string)
}
