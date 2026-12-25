package config

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// turnedOn names what the person turned on. A model may write in the folders of skills and plugins, so that what lies
// there is not used before the person says so.
type turnedOn struct {
	Skills  []string `json:"skills"`  // Standalone skills.
	Plugins []string `json:"plugins"` // Plugins with all that they bundle.
	MCP     []string `json:"mcp"`     // Servers of mcp.json.
}

func (on *turnedOn) of(kind ItemKind) *[]string {
	switch kind {
	case SkillKind:
		return &on.Skills
	case PluginKind:
		return &on.Plugins
	}
	return &on.MCP
}

// turnedOnMu orders the console's changes to the one file that holds all three lists.
var turnedOnMu sync.Mutex

func turnedOnFile(home string) string { return filepath.Join(home, "config", "turned-on.json") }

// readTurnedOn gives empty lists when nothing was turned on, and also with an error.
func readTurnedOn(home string) (turnedOn, error) {
	empty := turnedOn{Skills: []string{}, Plugins: []string{}, MCP: []string{}}
	on := empty
	_, err := fileio.ReadJSON(turnedOnFile(home), &on, true)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	return on, nil
}

// IsTurnedOn answers for the names of one kind, none of which is on when the lists cannot be read.
func IsTurnedOn(home string, kind ItemKind) (func(name string) bool, error) {
	on, err := readTurnedOn(home)
	return func(name string) bool { return nameIndex(*on.of(kind), name) >= 0 }, err
}

// nameIndex matches the case-insensitive installation name.
func nameIndex(names []string, name string) int {
	return slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// SetTurnedOn changes one switch. When all lists become empty it removes the file.
func SetTurnedOn(home string, kind ItemKind, name string, turn bool) error {
	turnedOnMu.Lock()
	defer turnedOnMu.Unlock()
	lists, err := readTurnedOn(home)
	if err != nil {
		return err
	}
	names := lists.of(kind)
	i := nameIndex(*names, name)
	if (i >= 0) == turn {
		return nil
	}
	if turn {
		*names = append(*names, name)
		slices.Sort(*names)
	} else {
		*names = slices.Delete(*names, i, i+1)
	}
	path := turnedOnFile(home)
	if len(lists.Skills)+len(lists.Plugins)+len(lists.MCP) == 0 {
		return fileio.RemoveAll(path)
	}
	data, err := json.MarshalIndent(lists, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

// MCPTurnedOn gives the servers of mcp.json that sessions may open, and what is wrong with those the person turned on. The
// lists being unreadable is no news where there is no server.
func MCPTurnedOn(home, profile string) (map[string]MCPServer, map[string]error) {
	servers, problems := LoadMCP(profile)
	on, err := readTurnedOn(home)
	if err != nil && len(servers)+len(problems) > 0 {
		return nil, map[string]error{filepath.Base(turnedOnFile(home)): err}
	}
	maps.DeleteFunc(servers, func(name string, _ MCPServer) bool { return nameIndex(on.MCP, name) < 0 })
	maps.DeleteFunc(problems, func(name string, _ error) bool { return name != "mcp.json" && nameIndex(on.MCP, name) < 0 })
	return servers, problems
}
