package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// MCPServer is a credential-file entry, separate from theora.json.
type MCPServer struct {
	Command []string          `json:"command,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Token   string            `json:"token,omitempty"`
	Tools   []string          `json:"tools,omitempty"`
}

func ValidateMCPServer(name string, s MCPServer) error {
	if !regexp.MustCompile(`^[a-z0-9-]{1,16}$`).MatchString(name) {
		return errors.New("MCP server name must be 1–16 lowercase letters, digits or hyphens")
	}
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

// LoadMCP isolates malformed entries without including credential values in errors.
func LoadMCP(path string) (map[string]MCPServer, map[string]string, error) {
	servers, errs := map[string]MCPServer{}, map[string]string{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return servers, errs, nil
	}
	if err != nil {
		return servers, errs, fmt.Errorf("read mcp.json: %w", err)
	}
	var file struct {
		Servers map[string]json.RawMessage `json:"servers"`
	}
	if json.Unmarshal(data, &file) != nil || strings.TrimSpace(string(data)) == "null" {
		return servers, errs, errors.New("invalid mcp.json JSON object")
	}
	for name, raw := range file.Servers {
		var s MCPServer
		if json.Unmarshal(raw, &s) != nil {
			errs[name] = "invalid MCP server fields"
		} else if err := ValidateMCPServer(name, s); err != nil {
			errs[name] = err.Error()
		} else {
			servers[name] = s
		}
	}
	return servers, errs, nil
}
