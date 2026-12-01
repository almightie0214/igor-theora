package main

import (
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codegraph"
)

type goServerResult struct {
	FullReason string
	Targets    map[string]bool
	WebSeeds   map[codegraph.DeclID]bool
}

type routePattern struct {
	path   string
	prefix bool
	global bool
}

type extractedRoute struct {
	patterns      []routePattern
	shell         bool
	hasServeOrAPI bool
	unknown       bool
}

var commonServerEntrypoints = map[string]bool{
	"uicheckCommand":   true,
	"uicheckQuestions": true,
	"uiHandlerRoutes":  true,
	"uiHandler":        true,
	"consoleRoutes":    true,
}

var globalServerRoutes = map[string]bool{
	"/events":               true,
	"/static/lang.js":       true,
	"/assets/":              true,
	"/visual":               true,
	"/manifest.webmanifest": true,
	"/icon-":                true,
}

var headerRuntimeRoutes = map[string]bool{
	"/engine/start": true,
	"/engine/stop":  true,
	"/ui/restart":   true,
	"/ui/stop":      true,
}

var nonScreenCLIPaths = map[string]bool{
	"/usage/":      true,
	"/run":         true,
	"/engine/wake": true,
}

var shellRouteTargets = map[string][]string{
	"/":                   {"board", "graph", "workspace"},
	"/tasks":              {"board", "graph"},
	"/task/":              {"board", "decisions", "graph", "history", "workspace"},
	"/design":             {"workspace"},
	"/design/":            {"workspace"},
	"/goal/":              {"workspace"},
	"/decisions":          {"decisions"},
	"/done":               {"history"},
	"/inbox":              {"inbox"},
	"/projects":           {"projects"},
	"/compare":            {"compare"},
	"/compare/report/":    {"compare"},
	"/usage":              {"usage"},
	"/usage-view":         {"usage"},
	"/settings":           {"settings"},
	"/settings/execution": {"settings"},
	"/settings/mcp":       {"settings"},
	"/settings/accounts":  {"accounts"},
	"/settings/chat":      {"assistant"},
	"/settings/roles":     {"roles-models"},
	"/settings/theme":     {"theme"},
	"/settings/gestures":  {"gestures"},
	"/settings/notify":    {"settings"},
}

func resolveGoServerChanges(root string, goSeeds []codegraph.DeclID, layout targetLayout, candGraph *codegraph.Graph) (goServerResult, error) {
	res := goServerResult{
		Targets:  make(map[string]bool),
		WebSeeds: make(map[codegraph.DeclID]bool),
	}
	parsed, err := parseConsoleAST(root)
	if err != nil {
		return goServerResult{}, err
	}
	if len(parsed.routeGroups) == 0 {
		return res, nil
	}
	groupByDecl := mapRouteGroupDecls(candGraph, parsed.routeGroups)
	reachedGroups, fullReason := walkGoServerReachability(goSeeds, groupByDecl, candGraph)
	if fullReason != "" {
		res.FullReason = fullReason
		return res, nil
	}
	if len(reachedGroups) == 0 {
		return res, nil
	}
	dynPaths, err := scanWebDynamicPaths(root)
	if err != nil {
		return goServerResult{}, err
	}
	groupNames := make([]string, 0, len(reachedGroups))
	for name := range reachedGroups {
		groupNames = append(groupNames, name)
	}
	slices.Sort(groupNames)
	for _, groupName := range groupNames {
		routes := extractGroupRoutes(groupName, parsed.funcs)
		if len(routes) == 0 {
			res.FullReason = "unmapped server route: " + groupName
			return res, nil
		}
		if reason := matchGroupRoutes(groupName, routes, layout, candGraph, dynPaths, &res); reason != "" {
			res.FullReason = reason
			return res, nil
		}
	}
	return res, nil
}

func mapRouteGroupDecls(g *codegraph.Graph, groups map[string]bool) map[codegraph.DeclID]string {
	out := make(map[codegraph.DeclID]string, len(groups))
	for id, d := range g.Decls {
		if d.Language == "go" && strings.HasPrefix(d.File, "cmd/theora/") && d.Kind == codegraph.DeclFunc && d.Receiver == "" && groups[d.Name] {
			out[id] = d.Name
		}
	}
	return out
}

func walkGoServerReachability(goSeeds []codegraph.DeclID, groupByDecl map[codegraph.DeclID]string, g *codegraph.Graph) (map[string]bool, string) {
	visited, queue := initBFS(goSeeds)
	reachedGroups := make(map[string]bool)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if groupName, isGroup := groupByDecl[cur]; isGroup {
			reachedGroups[groupName] = true
			continue
		}
		if isFullServerNode(cur, g) {
			return nil, string(cur)
		}
		for _, edge := range g.Reverse[cur] {
			if edge.From == "" || visited[edge.From] || isIgnoredTestFile(declFile(edge.From, g, nil)) {
				continue
			}
			visited[edge.From] = true
			queue = append(queue, edge.From)
		}
	}
	return reachedGroups, ""
}

func isFullServerNode(id codegraph.DeclID, g *codegraph.Graph) bool {
	d, ok := g.Decls[id]
	if !ok || d.Language != "go" {
		return false
	}
	if d.File != "cmd/theora" && !strings.HasPrefix(d.File, "cmd/theora/") {
		return false
	}
	return d.Kind == codegraph.DeclInit || (d.Receiver == "" && commonServerEntrypoints[d.Name])
}

func matchGroupRoutes(groupName string, routes []extractedRoute, layout targetLayout, g *codegraph.Graph, dynPaths []webDynamicPath, res *goServerResult) string {
	for _, rt := range routes {
		if rt.unknown || len(rt.patterns) == 0 {
			return "unmapped server route: " + groupName
		}
		for _, pat := range rt.patterns {
			if reason := matchSingleRoutePattern(rt, pat, layout, g, dynPaths, res); reason != "" {
				return reason
			}
		}
	}
	return ""
}

func matchSingleRoutePattern(rt extractedRoute, pat routePattern, layout targetLayout, g *codegraph.Graph, dynPaths []webDynamicPath, res *goServerResult) string {
	if pat.global || globalServerRoutes[pat.path] {
		return "global server route: " + pat.path
	}
	matched := false
	if rt.shell {
		matched = addShellRouteTargets(pat.path, layout, res.Targets)
	}
	if !rt.shell || rt.hasServeOrAPI {
		if headerRuntimeRoutes[pat.path] {
			res.Targets["boot"] = true
			matched = true
		}
		if matchStaticStringRefs(pat, g, res.WebSeeds) {
			matched = true
		}
		if matchDynamicWebPaths(pat, dynPaths, g, res.WebSeeds) {
			matched = true
		}
	}
	if matched || nonScreenCLIPaths[pat.path] {
		return ""
	}
	return "unmapped server route: " + pat.path
}

func addShellRouteTargets(routePath string, layout targetLayout, out map[string]bool) bool {
	targets, ok := shellRouteTargets[routePath]
	if !ok {
		return false
	}
	matched := false
	for _, t := range targets {
		if _, valid := layout.EntryFiles[t]; valid {
			out[t] = true
			matched = true
		}
	}
	return matched
}

func matchStaticStringRefs(pat routePattern, g *codegraph.Graph, webSeeds map[codegraph.DeclID]bool) bool {
	matched := false
	for lit, ids := range g.StringRefs {
		nw, _, _ := strings.Cut(lit, "?")
		if !strings.HasPrefix(nw, "/") {
			continue
		}
		hit := nw == pat.path
		if pat.prefix {
			hit = nw == pat.path || strings.HasPrefix(nw, pat.path)
		}
		if !hit {
			continue
		}
		for _, id := range ids {
			file := declFile(id, g, nil)
			if (strings.HasPrefix(file, "web/src/") || strings.HasPrefix(file, "web/e2e/")) && !isIgnoredTestFile(file) {
				webSeeds[id] = true
				matched = true
			}
		}
	}
	return matched
}

func matchDynamicWebPaths(pat routePattern, dynPaths []webDynamicPath, g *codegraph.Graph, webSeeds map[codegraph.DeclID]bool) bool {
	matched := false
	for _, dp := range dynPaths {
		if !dynamicPathMatchesRoute(dp, pat) {
			continue
		}
		for _, id := range g.FileDecls[dp.file] {
			if !isIgnoredTestFile(dp.file) {
				webSeeds[id] = true
				matched = true
			}
		}
	}
	return matched
}
