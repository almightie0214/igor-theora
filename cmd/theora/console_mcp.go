package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleMCPRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/settings/mcp", method: http.MethodGet, shell: true},
		{path: "/api/mcp", method: http.MethodGet, fetchSite: true, api: func(_ *http.Request, _ *store.Store, project string) (any, error, int) {
			value, err := consoleMCP(project)
			return consoleRouteResult(value, err)
		}},
	}
}

func consoleMCPWriteRoutes() []consoleRoute {
	body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
	action := func(c *consoleControl, _ context.Context, path string, data []byte, _ consoleTarget) (consoleRow, int, error) {
		return c.mcpSet(path, data)
	}
	return []consoleRoute{
		consolePostRoute("/mcp/add", true, false, body, action),
		consolePostRoute("/mcp/delete", true, false, body, action),
	}
}

// Invalid servers' secrets are masked even when validation rejects the file, so they never reach public names, commands or errors.
func consoleMCPMask(project string, known map[string]config.MCPServer) func(string) string {
	secrets := []string{}
	add := func(value string) {
		if value != "" {
			secrets = append(secrets, value)
		}
	}
	for _, s := range known {
		add(s.Token)
		for _, value := range s.Env {
			add(value)
		}
	}
	var file struct {
		Servers map[string]json.RawMessage `json:"servers"`
	}
	raw, err := fileio.ReadFile(settingsFileIn("mcp.json"))
	if err != nil || json.Unmarshal(raw, &file) != nil {
		file.Servers = nil
	}
	for _, raw := range file.Servers {
		var entry map[string]json.RawMessage
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		var token string
		if json.Unmarshal(entry["token"], &token) == nil {
			add(token)
		}
		var env map[string]json.RawMessage
		if json.Unmarshal(entry["env"], &env) == nil {
			for _, raw := range env {
				var value string
				if json.Unmarshal(raw, &value) == nil {
					add(value)
				}
			}
		}
	}
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	pairs := []string{}
	for _, secret := range secrets {
		pairs = append(pairs, secret, "[redacted]")
	}
	return strings.NewReplacer(pairs...).Replace
}

func consoleMCP(project string) (consoleRow, error) {
	language := lang.Current()
	servers, invalid, err := config.LoadMCP(settingsFileIn("mcp.json"))
	if err != nil {
		return nil, errors.New(lang.Text(language, "mcp.json을 읽지 못했습니다. 파일을 확인하세요."))
	}
	clean := consoleMCPMask(project, servers)
	var status struct {
		Servers map[string]struct {
			State string `json:"state"`
			Tools int    `json:"tools"`
			Error string `json:"error"`
		} `json:"servers"`
	}
	if raw, err := fileio.ReadFile(filepath.Join(project, ".theora", "data", "mcp-status.json")); err == nil {
		if json.Unmarshal(raw, &status) != nil {
			status.Servers = nil
		}
	}
	names := []string{}
	for name := range servers {
		names = append(names, name)
	}
	for name := range invalid {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := []consoleRow{}
	for _, name := range names {
		s, last := servers[name], status.Servers[name]
		state, reason := "pending", ""
		if last.State == "connected" || last.State == "error" {
			state, reason = last.State, last.Error
		}
		if invalid[name] != "" {
			state, reason = "error", invalid[name]
		}
		command, tools := []string{}, []string{}
		for _, arg := range s.Command {
			command = append(command, clean(arg))
		}
		for _, tool := range s.Tools {
			tools = append(tools, clean(tool))
		}
		kind := "command"
		if s.URL != "" {
			kind = "url"
		}
		rows = append(rows, consoleRow{"name": clean(name), "kind": kind, "command": command, "url": clean(s.URL), "tools": tools, "token_configured": s.Token != "", "env_configured": len(s.Env) > 0, "state": state, "tool_count": last.Tools, "error": clean(reason)})
	}
	return consoleRow{"servers": rows}, nil
}

func consoleMCPInput(data []byte) (string, config.MCPServer, error) {
	language := lang.Current()
	var input struct{ Preset, Name, Command, URL, Token, Tools string }
	if decodeConsole(data, &input) != nil {
		return "", config.MCPServer{}, errors.New(lang.Text(language, "MCP 요청 형식 오류"))
	}
	name, s := input.Name, config.MCPServer{Command: strings.Fields(input.Command), URL: input.URL, Token: input.Token, Tools: strings.Fields(input.Tools)}
	if input.Preset != "" {
		if input.Name != "" || input.Command != "" || input.URL != "" || input.Tools != "" {
			return "", s, errors.New(lang.Text(language, "프리셋과 직접 추가는 함께 쓸 수 없습니다"))
		}
		name = input.Preset
		switch input.Preset {
		case "fetch":
			s.Command, s.Tools = []string{"uvx", "mcp-server-fetch"}, []string{"fetch"}
		case "search":
			s.Command, s.Tools = []string{"uvx", "duckduckgo-mcp-server"}, []string{"search", "fetch_content"}
		case "github":
			s.URL = "https://api.githubcopilot.com/mcp/"
			if strings.TrimSpace(input.Token) == "" {
				return "", s, errors.New(lang.Text(language, "GitHub PAT를 입력하세요"))
			}
		default:
			return "", s, errors.New(lang.Text(language, "알 수 없는 MCP 프리셋"))
		}
	}
	return name, s, config.ValidateMCPServer(name, s)
}

func (c *consoleControl) mcpSet(path string, data []byte) (consoleRow, int, error) {
	language := lang.Current()
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := settingsDir()
	servers, invalid, err := config.LoadMCP(filepath.Join(dir, "mcp.json"))
	if err != nil {
		return nil, 409, errors.New(lang.Text(language, "mcp.json을 고쳐야 합니다"))
	}
	if len(invalid) > 0 {
		names := []string{}
		for name := range invalid {
			names = append(names, name)
		}
		sort.Strings(names)
		return nil, 409, errors.New(lang.Text(language, "mcp.json에 고칠 서버가 있습니다: ") + consoleMCPMask(c.home, servers)(strings.Join(names, ", ")))
	}
	if path == "/mcp/add" {
		name, s, err := consoleMCPInput(data)
		if err != nil {
			return nil, 400, err
		}
		if _, exists := servers[name]; exists {
			return nil, 409, errors.New(lang.Text(language, "같은 이름의 MCP 서버가 있습니다"))
		}
		servers[name] = s
	} else {
		var input struct {
			Name string `json:"name"`
		}
		if decodeConsole(data, &input) != nil || input.Name == "" {
			return nil, 400, errors.New(lang.Text(language, "삭제할 MCP 서버 이름이 필요합니다"))
		}
		delete(servers, input.Name)
	}
	if writeConfigJSON(dir, "mcp.json", map[string]any{"servers": servers}) != nil {
		return nil, 500, errors.New(lang.Text(language, "MCP 설정 저장 실패"))
	}
	return consoleRow{}, 200, nil
}
