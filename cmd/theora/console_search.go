package main

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"
)

func consoleSearchAPI(r *http.Request, project string) (any, error, int) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid("invalid project query encoding"), 400
	}
	query, err = consoleProjectQuery(query, false)
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	q := query.Get("q")
	if q == "" || !utf8.ValidString(q) || !utf8.ValidString(query.Get("project")) {
		return nil, consoleInvalid("a nonempty UTF-8 search query is required"), 400
	}
	// Internal rows retain the text used for matching; only keys leave this endpoint.
	data, err := consoleReadProjects(r.Context(), project, url.Values{"project": {query.Get("project")}})
	if err == nil {
		err = r.Context().Err()
	}
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	order := map[string]int{}
	for i, source := range data.Projects {
		order[source.ID] = i
	}
	rows := data.GoalTasks
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a["project"] != b["project"] {
			return order[a["project"].(string)] < order[b["project"].(string)]
		}
		return a["seq"].(int) < b["seq"].(int)
	})
	matches := []consoleRow{}
	lower := strings.ToLower(q)
	for _, row := range rows {
		if consoleSearchMatch(row, lower) {
			matches = append(matches, consoleRow{"project": row["project"], "goal": row["goal"], "id": row["id"]})
		}
	}
	return consoleRow{"q": q, "matches": matches, "projects": data.Projects, "partial": data.Partial, "registry_error": data.RegistryError}, nil, 200
}

func consoleSearchMatch(row consoleRow, q string) bool {
	number := row["id"].(string)
	if seq, _ := row["seq"].(int); seq != 0 {
		number = fmt.Sprintf("T-%d", seq)
	}
	text := fmt.Sprint(row["project_name"], " ", row["goal"], " ", row["goal_title"], " ", number, " | ", row["title"], " ", row["id"], " ", row["spec"])
	return strings.Contains(strings.ToLower(text), q)
}
