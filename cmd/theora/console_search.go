package main

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"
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
	// Match internal text, then send only the list projection used by the board.
	data, err := consoleReadProjects(r.Context(), project, url.Values{"project": {query.Get("project")}}, true, consoleProjectTasks)
	if err == nil {
		err = r.Context().Err()
	}
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	order, prefixes := map[string]int{}, map[string]string{}
	for i, source := range data.Projects {
		order[source.ID] = i
		prefixes[source.ID] = source.Prefix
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
	matchedGoals := map[string]bool{}
	lower := consoleSearchLower(q)
	for _, row := range rows {
		if consoleSearchMatch(row, prefixes[row["project"].(string)], lower) {
			matches = append(matches, consoleListRow(row))
			matchedGoals[row["project"].(string)+"/"+row["goal"].(string)] = true
		}
	}
	goals := []consoleRow{}
	for _, goal := range data.Goals {
		if matchedGoals[goal["project"].(string)+"/"+goal["id"].(string)] {
			goals = append(goals, consoleBoardGoal(goal))
		}
	}
	return consoleRow{"q": q, "matches": matches, "goals": goals, "projects": data.Projects, "partial": data.Partial, "registry_error": data.RegistryError}, nil, 200
}

func consoleSearchMatch(row consoleRow, prefix, q string) bool {
	if q == "" {
		return true
	}
	number, _ := row["id"].(string)
	taskNum := ""
	if seq, _ := row["seq"].(int); seq > 0 {
		taskNum = fmt.Sprintf("T-%d", seq)
		number = taskNum
	}
	refs := consoleSearchRefs(row["goal_seq"], taskNum, prefix)
	text := fmt.Sprint(row["project_name"], " ", row["goal"], " ", row["goal_title"], " ", refs, " ", number, " | ", row["title"], " ", row["id"], " ", row["spec"])
	return strings.Contains(consoleSearchLower(text), q)
}

func consoleSearchRefs(rawGoalSeq any, taskNum, prefix string) string {
	goalSeq, _ := rawGoalSeq.(int)
	if goalSeq <= 0 {
		return ""
	}
	canonical := fmt.Sprintf("G-%d", goalSeq)
	refs := []string{canonical}
	if taskNum != "" {
		refs = append(refs, canonical+"/"+taskNum)
	}
	if prefix != "" && !strings.EqualFold(prefix, goalDefaultPrefix) {
		prefixed := fmt.Sprintf("%s-%d", prefix, goalSeq)
		refs = append(refs, prefixed)
		if taskNum != "" {
			refs = append(refs, prefixed+"/"+taskNum)
		}
	}
	return strings.Join(refs, " ")
}

// JavaScript uses Unicode default casing, including SpecialCasing's expansion and final sigma.
func consoleSearchLower(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	cased := false
	for i, r := range text {
		switch {
		case r == 'İ':
			out.WriteString("i\u0307")
		case r == 'Σ' && cased && !consoleSearchNextCased(text[i+utf8.RuneLen(r):]):
			out.WriteRune('ς')
		default:
			out.WriteRune(unicode.ToLower(r))
		}
		if !consoleSearchIgnorable(r) {
			cased = consoleSearchCased(r)
		}
	}
	return out.String()
}

func consoleSearchCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Uppercase, r) || unicode.Is(unicode.Other_Lowercase, r)
}

func consoleSearchNextCased(text string) bool {
	for _, r := range text {
		if !consoleSearchIgnorable(r) {
			return consoleSearchCased(r)
		}
	}
	return false
}

func consoleSearchIgnorable(r rune) bool {
	// Case_Ignorable is Mn/Me/Cf/Lm/Sk plus Word_Break MidLetter/MidNumLet/Single_Quote.
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) ||
		unicode.Is(unicode.Lm, r) || unicode.Is(unicode.Sk, r) {
		return true
	}
	switch r {
	case '\'', '.', ':', '·', '\u0387', '\u055f', '\u05f4', '\u2018', '\u2019',
		'\u2024', '\u2027', '\ufe13', '\ufe52', '\ufe55', '\uff07', '\uff0e', '\uff1a':
		return true
	}
	return false
}
