package main

import (
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
)

func consoleRefKey(goal, id string) string {
	if strings.Contains(id, "/") {
		return id
	}
	return goal + "/" + id
}

// Display edges only: a reachable cycle keeps every edge.
func consoleLinks(tasks []consoleRow) {
	before := map[string][]string{}
	done := map[string]bool{}
	for _, t := range tasks {
		key := consoleRefKey(t["goal"].(string), t["id"].(string))
		before[key] = []string{}
		done[key] = t["status"] == graph.Done
		for _, id := range t["before"].([]string) {
			before[key] = append(before[key], consoleRefKey(t["goal"].(string), id))
		}
	}
	cycles := consoleCycleRows(before)
	reachable := map[string]map[string]bool{}
	for key := range before {
		reachable[key] = consoleAncestors(key, before)
	}
	for _, t := range tasks {
		goal := t["goal"].(string)
		key := consoleRefKey(goal, t["id"].(string))
		damaged := false
		for ancestor := range reachable[key] {
			damaged = damaged || cycles[ancestor]
		}
		links, deps := []string{}, []string{}
		for _, id := range t["before"].([]string) {
			source := consoleRefKey(goal, id)
			implied := false
			if !damaged {
				for _, other := range before[key] {
					implied = implied || other != source && reachable[other][source]
				}
			}
			if implied {
				continue
			}
			links = append(links, id)
			if !done[source] {
				deps = append(deps, id)
			}
		}
		t["links"], t["deps"] = links, deps
	}
}

func consoleAncestors(key string, before map[string][]string) map[string]bool {
	seen := map[string]bool{}
	pending := []string{key}
	for len(pending) > 0 {
		last := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[last] {
			continue
		}
		seen[last] = true
		pending = append(pending, before[last]...)
	}
	return seen
}

func consoleTaskWaits(tasks []consoleRow, engine consoleRow) {
	waits, _ := engine["touch_waits"].(map[string][]string)
	consoleSwitchWaits(tasks, engine)
	for _, t := range tasks {
		t["waits"] = []string{}
		if engine["state"] == "running" && engine["restarting"] != true {
			key := consoleRefKey(t["goal"].(string), t["id"].(string))
			if ids := waits[key]; len(ids) > 0 {
				t["waits"] = ids
			}
		}
	}
}

func consoleSwitchWaits(tasks []consoleRow, engine consoleRow) {
	held, _ := engine["switch_held"].([]string)
	switchHeld := map[string]bool{}
	for _, key := range held {
		switchHeld[key] = true
	}
	for _, t := range tasks {
		delete(t, "switch_wait")
		if engine["state"] == "running" && engine["restarting"] != true && switchHeld[consoleRefKey(t["goal"].(string), t["id"].(string))] {
			t["switch_wait"] = true
		}
	}
}

func consoleGoalWaitsFor(goals, tasks []consoleRow) {
	byID := map[string]consoleRow{}
	for _, g := range goals {
		byID[g["id"].(string)] = g
	}
	for _, g := range goals {
		g["waits_for"] = []consoleRow{}
		if g["status"] == "done" || g["status"] == "closed" {
			continue
		}
		kinds := map[string]string{}
		for _, t := range tasks {
			if t["goal"] != g["id"] {
				continue
			}
			consoleWaitKinds(kinds, t, byID)
		}
		rows := []consoleRow{}
		for id, kind := range kinds {
			rows = append(rows, consoleRow{"goal": id, "seq": byID[id]["seq"], "kind": kind})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i]["seq"].(int) < rows[j]["seq"].(int) })
		g["waits_for"] = rows
	}
}

func consoleWaitKinds(kinds map[string]string, task consoleRow, goals map[string]consoleRow) {
	for _, field := range []string{"waits", "deps"} {
		if field == "deps" && task["status"] == graph.Done {
			continue
		}
		ids, _ := task[field].([]string)
		for _, id := range ids {
			goal, _, cross := strings.Cut(id, "/")
			if !cross || goal == task["goal"] || goals[goal] == nil {
				continue
			}
			if field == "deps" {
				kinds[goal] = "dep"
			} else if kinds[goal] == "" {
				kinds[goal] = "touches"
			}
		}
	}
}
