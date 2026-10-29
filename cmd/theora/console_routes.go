package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

type consoleRouteAPI func(*http.Request, *store.Store, string) (any, error, int)

type consoleRouteBody struct {
	media  string
	limit  int64
	fields []string
}

// Values are composed before serving and are read-only for the handler's lifetime.
type consoleRoute struct {
	path                             string
	match                            func(string) bool
	method                           string
	shell, detail, fetchSite, target bool
	// Owned executors keep their additional checks ordered before Fetch-Site.
	owned      bool
	errorReply func(http.ResponseWriter, *http.Request, string, int)
	body       consoleRouteBody
	api        consoleRouteAPI
	serve      func(http.ResponseWriter, *http.Request, consoleTarget, *consoleControl)
}

func consoleRoutes() []consoleRoute {
	return consoleJoinRoutes(
		consoleTaskRoutes(), consoleGoalRoutes(), consoleDoneRoutes(), consoleUsageRoutes(), consoleUsageAPIRoutes(), consoleSnapshotRoutes(),
		consoleAssetRoutes(), consoleAssistantRoutes(), consoleCacheRoutes(), consoleCompareRoutes(), consoleDesignRoutes(), consoleDesignStreamRoutes(),
		consoleEventsRoutes(), consoleExecutionRoutes(), consoleStatusRoutes(), consoleLogRoutes(), consoleManifestRoutes(), consoleMCPRoutes(), consoleProjectRoutes(),
		consoleProjectsRoutes(), consoleProviderRoutes(), consolePushRoutes(), consoleRolesRoutes(), consoleQuotaRoutes(), consoleSettingsRoutes(), projectFoldersRoutes(),
	)
}

func consoleJoinRoutes(groups ...[]consoleRoute) []consoleRoute {
	var routes []consoleRoute
	for _, group := range groups {
		routes = append(routes, group...)
	}
	return routes
}

func consoleCheckRoutes(routes []consoleRoute) error {
	seen := map[string]bool{}
	for _, route := range routes {
		if (route.method != http.MethodGet && route.method != http.MethodPost) || (route.path == "") == (route.match == nil) {
			return errors.New("invalid route address or method")
		}
		if route.api == nil && route.serve == nil && !route.shell {
			return errors.New("route has no executor")
		}
		if route.path == "" {
			continue
		}
		if !strings.HasPrefix(route.path, "/") || strings.ContainsAny(route.path, "?#") {
			return errors.New("invalid exact route address")
		}
		key := route.path + " " + route.method
		if seen[key] {
			return fmt.Errorf("duplicate route %s", key)
		}
		seen[key] = true
	}
	return nil
}

func consoleSelectRoutes(routes []consoleRoute, path string) ([]consoleRoute, error) {
	var matches []consoleRoute
	seen := map[string]bool{}
	for _, route := range routes {
		if route.path != path && (route.match == nil || !route.match(path)) {
			continue
		}
		if seen[route.method] {
			return nil, fmt.Errorf("duplicate route %s %s", path, route.method)
		}
		seen[route.method] = true
		matches = append(matches, route)
	}
	return matches, nil
}

func consoleRouteFor(path string) (consoleRoute, bool) {
	routes, err := consoleSelectRoutes(consoleRoutes(), path)
	if err == nil {
		for _, route := range routes {
			if route.method == http.MethodGet {
				return route, true
			}
		}
	}
	return consoleRoute{}, false
}
