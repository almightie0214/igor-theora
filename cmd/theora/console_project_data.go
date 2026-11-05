package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleProjectRoutes() []consoleRoute {
	api := func(r *http.Request, _ *store.Store, project string) (any, error, int) {
		return consoleProjectAPI(r, project)
	}
	return []consoleRoute{
		{path: "/api/projects", method: http.MethodGet, api: api},
		{path: "/api/project-board", method: http.MethodGet, api: api},
		{path: "/api/project-done", method: http.MethodGet, api: api},
		{path: "/api/project-search", method: http.MethodGet,
			api: func(r *http.Request, _ *store.Store, project string) (any, error, int) {
				return consoleSearchAPI(r, project)
			}},
	}
}

// These reads must not change control, migrate databases, or consult engine settings, quotas or inbox state.
type consoleProjectData struct {
	Projects      []consoleProjectSource `json:"projects"`
	Execution     map[string]consoleRow  `json:"execution"`
	Engines       map[string]consoleRow  `json:"engines"`
	Partial       bool                   `json:"partial"`
	RegistryError string                 `json:"registry_error,omitempty"`
	Counts        map[string]int         `json:"counts"`
	Goals         []consoleRow           `json:"goals"`
	GoalTasks     []consoleRow           `json:"goal_tasks"`
	Done          []consoleRow           `json:"-"`
	History       map[string]consoleRow  `json:"-"`
}

func consoleProjectAPI(r *http.Request, project string) (any, error, int) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid("invalid project query encoding"), 400
	}
	kind := consoleProjectsOnly
	if r.URL.Path == "/api/project-board" {
		kind = consoleProjectHeads
	} else if r.URL.Path == "/api/project-done" {
		kind = consoleProjectTasks
	}
	if kind == consoleProjectHeads {
		query, err = consoleProjectBoardQuery(query)
	} else {
		query, err = consoleProjectQuery(query, kind == consoleProjectTasks)
	}
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	data, err := consoleReadProjects(r.Context(), project, query, query.Get("q") != "", kind)
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	if r.URL.Path == "/api/projects" {
		return consoleRow{"projects": data.Projects, "execution": data.Execution, "engines": data.Engines, "partial": data.Partial, "registry_error": data.RegistryError}, nil, 200
	}
	if r.URL.Path == "/api/project-done" {
		return consoleProjectDonePage(data, query), nil, 200
	}
	return consoleProjectBoardPage(data, query)
}

func consoleProjectBoardPage(data consoleProjectData, query url.Values) (any, error, int) {
	selected := query.Get("project")
	for _, source := range data.Projects {
		if source.ID == selected && source.Error != "" {
			return nil, fmt.Errorf("read project board: %s", source.Error), 500
		}
	}
	goals := []consoleRow{}
	finished := query.Get("finished") == "1"
	for _, goal := range data.Goals {
		if (goal["status"] == "done" || goal["status"] == "closed") != finished {
			continue
		}
		if finished && query.Get("summary") != "1" {
			goal = consoleBoardGoal(goal)
		}
		goals = append(goals, goal)
	}
	if finished {
		return consoleRow{"goals": goals}, nil, 200
	}
	return consoleRow{"goals": goals, "execution": map[string]consoleRow{selected: data.Execution[selected]}}, nil, 200
}

func consoleProjectBoardQuery(query url.Values) (url.Values, error) {
	if len(query["project"]) != 1 || query.Get("project") == "" {
		return nil, consoleInvalid("project is required")
	}
	for key, values := range query {
		if len(values) != 1 || key != "project" && key != "finished" && key != "summary" {
			return nil, consoleInvalid("unknown or repeated project board argument")
		}
		if key != "project" && values[0] != "1" {
			return nil, consoleInvalid("project board " + key + " must be 1")
		}
	}
	if query.Has("summary") && !query.Has("finished") {
		return nil, consoleInvalid("summary requires finished=1")
	}
	return query, nil
}

func consoleProjectQuery(query url.Values, done bool) (url.Values, error) {
	allowed := map[string]bool{"project": true, "q": true, "page": done, "sort": done, "view": done, "dir": done, "goal": done}
	for key, values := range query {
		if !allowed[key] || key != "goal" && len(values) != 1 {
			return nil, consoleInvalid("unknown or repeated project query argument")
		}
	}
	if text := query.Get("page"); text != "" {
		if n, err := strconv.Atoi(text); err != nil || n < 1 {
			return nil, consoleInvalid("page must be a positive integer")
		}
	}
	for key, choices := range map[string][]string{"view": {"goals", "tasks"}, "sort": {"goal", "task", "attempt", "completed"}, "dir": {"asc", "desc"}} {
		if values, ok := query[key]; ok && !slices.Contains(choices, values[0]) {
			return nil, consoleInvalid("invalid done " + key)
		}
	}

	for _, value := range query["goal"] {
		source, goal, _ := strings.Cut(value, "/")
		if source == "" || goal == "" || strings.Contains(goal, "/") {
			return nil, consoleInvalid("goal must be a source/Goal key")
		}
	}
	return query, nil
}

type consoleProjectReadKind int

const (
	consoleProjectsOnly consoleProjectReadKind = iota
	consoleProjectHeads
	consoleProjectTasks
)

func consoleReadProjects(ctx context.Context, project string, query url.Values, needSpecs bool, kind consoleProjectReadKind) (consoleProjectData, error) {
	sources := consoleProjectSources(project)
	d := consoleProjectData{Projects: sources.Sources, Execution: map[string]consoleRow{}, Engines: map[string]consoleRow{}, RegistryError: sources.Error, Partial: sources.Error != "",
		Counts: consoleProjectCounts(), Goals: []consoleRow{}, GoalTasks: []consoleRow{}, Done: []consoleRow{}}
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
		readRows := kind != consoleProjectsOnly && (selected == "" || source.ID == selected)
		goals, tasks, execution, err := consoleProjectRows(ctx, sources, *source, readRows, needSpecs)
		if err != nil {
			source.Error, d.Partial = err.Error(), true
			continue
		}
		engine := consoleEngineView(source.Path)
		consoleSwitchWaits(tasks, engine)
		delete(engine, "touch_waits")
		delete(engine, "switch_held")
		d.Engines[source.ID] = engine
		d.Execution[source.ID] = execution
		if !readRows {
			continue
		}
		d.Goals = append(d.Goals, goals...)
		if kind == consoleProjectTasks {
			consoleProjectResults(&d, *source, goals, tasks, query.Get("q"))
		}
	}
	return d, nil
}

func consoleProjectRows(ctx context.Context, sources consoleProjects, source consoleProjectSource, readRows, needSpecs bool) ([]consoleRow, []consoleRow, consoleRow, error) {
	s, err := sources.open(source.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	view := consoleRow{"goals": []consoleRow{}, "tasks": []consoleRow{}}
	if readRows {
		for attempt := 0; attempt < 3; attempt++ {
			view, err = consoleExecutionSnapshot(ctx, s, source.ID)
			if !errors.Is(err, store.ErrExecutionGeneration) {
				break
			}
		}
	} else {
		var control store.ExecutionControl
		control, err = s.ExecutionControl(ctx)
		view["execution"] = consoleExecutionControl(control)
	}
	if err == nil && readRows && needSpecs {
		err = consoleTaskSpecs(ctx, s, view["tasks"].([]consoleRow))
	}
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

// Board headers do not display the Goal summary.
func consoleBoardGoal(row consoleRow) consoleRow {
	goal := consoleRow{}
	for key, value := range row {
		if key != "summary" {
			goal[key] = value
		}
	}
	return goal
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

// Completion belongs to the full lifecycle snapshot, not the visible history rows.
func consoleProjectHistory(d *consoleProjectData, source string, goals, all []consoleRow) {
	if d.History == nil {
		d.History = map[string]consoleRow{}
	}
	valid := map[string]bool{}
	for _, g := range goals {
		key := source + "/" + g["id"].(string)
		d.History[key] = consoleRow{"goal_status": g["status"], "goal_done": g["done"], "goal_total": g["total"], "completed_at": "", "activity_at": ""}
		valid[key] = true
	}
	for _, task := range all {
		if task["status"] != graph.Done {
			continue
		}
		key := source + "/" + task["goal"].(string)
		g := d.History[key]
		at := consoleDoneTime(task["updated_at"])
		if at.IsZero() {
			valid[key] = false
		} else if at.After(consoleDoneTime(g["activity_at"])) {
			g["activity_at"] = task["updated_at"]
		}
	}
	for key, complete := range valid {
		g := d.History[key]
		if complete && g["goal_status"] == "done" && g["goal_total"].(int) > 0 {
			g["completed_at"] = g["activity_at"]
		}
	}
}

func consoleProjectResults(d *consoleProjectData, source consoleProjectSource, goals, all []consoleRow, search string) {
	consoleProjectHistory(d, source.ID, goals, all)
	tasks := []consoleRow{}
	q := strings.ToLower(search)
	for _, t := range all {
		text := fmt.Sprint(t["project_name"], " ", t["goal"], " ", t["goal_title"], " ", t["id"], " ", t["title"], " ", t["spec"])
		if strings.Contains(strings.ToLower(text), q) {
			tasks = append(tasks, t)
			if t["status"] == graph.Done {
				d.Done = append(d.Done, t)
			}
			d.GoalTasks = append(d.GoalTasks, t)
		}
	}
	board := consoleData{Counts: consoleProjectCounts(), Tasks: []consoleRow{}, GraphTasks: []consoleRow{}}
	open, closed := consoleProjectGoals(goals)
	consoleBoardRows(&board, tasks, open, closed)
	for status, count := range board.Counts {
		d.Counts[status] += count
	}
}

func consoleProjectDonePage(d consoleProjectData, query url.Values) consoleRow {
	view, order, dir := query.Get("view"), query.Get("sort"), query.Get("dir")
	if view == "" {
		view = "goals"
	}
	if order == "" {
		order = "completed"
	}
	if dir == "" {
		dir = "asc"
		if order == "attempt" || order == "completed" {
			dir = "desc"
		}
	}
	rows, options := consoleProjectDoneFilter(d.Done, query["goal"], d.Projects)
	rowOrder, rowDir := order, dir
	if view == "goals" {
		rowOrder, rowDir = "completed", "desc"
	}
	sort.Slice(rows, func(i, j int) bool {
		return consoleProjectDoneLess(rows[i], rows[j], rowOrder, rowDir, false, view == "tasks")
	})
	items := rows
	if view == "goals" {
		items = consoleProjectDoneGroups(rows, d.History)
		sort.Slice(items, func(i, j int) bool { return consoleProjectDoneLess(items[i], items[j], order, dir, true, false) })
	}
	page := 1
	if text := query.Get("page"); text != "" {
		page, _ = strconv.Atoi(text)
	}
	total, start := len(items), len(items)
	if page <= total/50+1 {
		start = min((page-1)*50, total)
	}
	items = items[start:min(start+50, total)]
	rows, groups := []consoleRow{}, []consoleRow{}
	if view == "goals" {
		groups = items
	} else {
		rows = consoleListRows(items)
	}
	return consoleRow{"projects": d.Projects, "execution": d.Execution, "partial": d.Partial, "registry_error": d.RegistryError, "counts": d.Counts, "view": view, "rows": rows, "groups": groups, "total": total, "page": page, "goal_options": options}
}

func consoleProjectDoneFilter(all []consoleRow, selected []string, projects []consoleProjectSource) ([]consoleRow, []consoleRow) {
	rows, options := []consoleRow{}, []consoleRow{}
	byGoal := map[string]consoleRow{}
	prefixes := map[string]string{}
	for _, project := range projects {
		prefixes[project.ID] = project.Prefix
	}
	for _, row := range all {
		key := row["project"].(string) + "/" + row["goal"].(string)
		option := byGoal[key]
		if option == nil {
			prefix := prefixes[row["project"].(string)]
			if prefix == "" {
				prefix = goalDefaultPrefix
			}
			option = consoleRow{"value": key, "label": fmt.Sprintf("%s-%v | %s", prefix, row["goal_seq"], row["goal_title"]), "count": 0}
			byGoal[key] = option
			options = append(options, option)
		}
		option["count"] = option["count"].(int) + 1
		if len(selected) == 0 || slices.Contains(selected, key) {
			rows = append(rows, row)
		}
	}
	return rows, options
}

func consoleProjectDoneGroups(rows []consoleRow, history map[string]consoleRow) []consoleRow {
	groups, byGoal := []consoleRow{}, map[string]consoleRow{}
	for _, row := range rows {
		key := row["project"].(string) + "/" + row["goal"].(string)
		g := byGoal[key]
		if g == nil {
			g = consoleRow{"project": row["project"], "project_name": row["project_name"], "goal": row["goal"], "goal_seq": row["goal_seq"], "goal_title": row["goal_title"], "closed": row["closed"], "count": 0, "attempts": 0, "rows": []consoleRow{}}
			for field, value := range history[key] {
				g[field] = value
			}
			byGoal[key] = g
			groups = append(groups, g)
		}
		g["count"] = g["count"].(int) + 1
		g["attempts"] = g["attempts"].(int) + row["attempt"].(int)
		g["rows"] = append(g["rows"].([]consoleRow), consoleListRow(row))
	}
	return groups
}

func consoleDoneTime(value any) time.Time {
	at, _ := time.Parse(time.RFC3339Nano, value.(string))
	return at
}

func consoleDoneCompare(a, b consoleRow, order string, grouped, flat bool) int {
	result := 0
	switch order {
	case "goal":
		key := "seq"
		if grouped || flat {
			key = "goal_seq"
		}
		result = cmp.Compare(a[key].(int), b[key].(int))
		if flat && result == 0 {
			result = strings.Compare(a["project"].(string), b["project"].(string))
			if result == 0 {
				result = cmp.Compare(a["seq"].(int), b["seq"].(int))
			}
		}
	case "task":
		key := "title"
		if grouped {
			key = "goal_title"
		}
		result = strings.Compare(strings.ToLower(a[key].(string)), strings.ToLower(b[key].(string)))
	case "attempt":
		key := "attempt"
		if grouped {
			key = "attempts"
		}
		result = cmp.Compare(a[key].(int), b[key].(int))
	case "completed":
		key := "updated_at"
		if grouped {
			key = "activity_at"
		}
		result = consoleDoneTime(a[key]).Compare(consoleDoneTime(b[key]))
	}
	return result
}

func consoleProjectDoneLess(a, b consoleRow, order, dir string, grouped, flat bool) bool {
	result := consoleDoneCompare(a, b, order, grouped, flat)
	if result != 0 {
		if dir == "desc" {
			return result > 0
		}
		return result < 0
	}
	if a["project"] != b["project"] {
		return a["project"].(string) < b["project"].(string)
	}
	if a["goal_seq"] != b["goal_seq"] {
		return a["goal_seq"].(int) < b["goal_seq"].(int)
	}
	return !grouped && a["seq"].(int) < b["seq"].(int)
}
