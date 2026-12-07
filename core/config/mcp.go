package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type MCPServer struct {
	External *bool             `json:"external,omitempty"`
	Command  []string          `json:"command,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Token    string            `json:"token,omitempty"`
	Tools    []string          `json:"tools,omitempty"`
}

var serverName = regexp.MustCompile(`^[a-z0-9-]{1,16}$`)

func (s MCPServer) validate() error {
	if (len(s.Command) > 0) == (s.URL != "") {
		return errors.New("MCP server requires exactly one command or https URL")
	}
	if len(s.Command) > 0 && strings.TrimSpace(s.Command[0]) == "" {
		return errors.New("MCP command executable must not be empty")
	}
	if s.URL != "" {
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return errors.New("MCP URL must be an absolute https URL without user credentials")
		}
	}
	return nil
}

// Decode errors may contain credentials, so report fixed messages instead.
func LoadMCP(profile string) (map[string]MCPServer, map[string]string) {
	dir, err := SecretsDir(profile)
	if err != nil {
		return nil, map[string]string{"mcp.json": "cannot locate MCP settings"}
	}
	servers, errs := map[string]MCPServer{}, map[string]string{}
	data, err := fileio.ReadFile(filepath.Join(dir, "mcp.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, map[string]string{"mcp.json": "cannot read mcp.json: " + err.Error()}
	}
	var file *struct {
		Servers map[string]json.RawMessage `json:"servers"`
	}
	if json.Unmarshal(data, &file) != nil || file == nil {
		return nil, map[string]string{"mcp.json": "invalid mcp.json JSON object"}
	}
	for i, name := range slices.Sorted(maps.Keys(file.Servers)) {
		var s MCPServer
		if !serverName.MatchString(name) {
			errs[fmt.Sprintf("invalid server %d", i+1)] = "MCP server name must be 1–16 lowercase letters, digits or hyphens"
		} else if json.Unmarshal(file.Servers[name], &s) != nil {
			errs[name] = "invalid MCP server fields"
		} else if err := s.validate(); err != nil {
			errs[name] = err.Error()
		} else {
			servers[name] = s
		}
	}
	return servers, errs
}
