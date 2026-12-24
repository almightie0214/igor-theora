package theora

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type mcpImport struct {
	Name    string           `json:"name"`
	Server  config.MCPServer `json:"server"`
	Problem string           `json:"problem,omitempty"`
	Taken   bool             `json:"taken,omitempty"`
}

// importMCP previews servers pasted in the Claude Desktop, Claude Code or Theora format.
func (a *consoleAPI) importMCP(r *http.Request) (any, error) {
	var body struct {
		Text string `json:"text"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	var top map[string]json.RawMessage
	if json.Unmarshal([]byte(body.Text), &top) != nil {
		return nil, &apiError{400, lang.Errorf("JSON을 읽을 수 없음")}
	}
	entries, raw := top, []byte(body.Text)
	for _, key := range []string{"mcpServers", "servers"} {
		if top[key] != nil {
			entries, raw = nil, top[key]
			if json.Unmarshal(raw, &entries) != nil {
				return nil, &apiError{400, lang.Errorf("JSON을 읽을 수 없음")}
			}
			break
		}
	}
	rows := []mcpImport{}
	for name := range fileio.JSONMemberOffsets(raw) {
		if !slices.ContainsFunc(rows, func(r mcpImport) bool { return r.Name == name }) {
			server, problem := pasted(entries[name])
			rows = append(rows, a.mcpImport(name, server, problem))
		}
	}
	return map[string]any{"servers": rows}, nil
}

// mcpImport is a server that can come in, with what keeps it out.
func (a *consoleAPI) mcpImport(name string, s config.MCPServer, problem error) mcpImport {
	row := mcpImport{Name: name, Server: s}
	saved, invalid := config.LoadMCP(a.profile)
	_, dup := saved[name]
	if _, broken := invalid[name]; dup || broken {
		problem, row.Taken = lang.Errorf("이름 겹침"), true
	} else if err := config.ValidateMCP(name, s); problem == nil {
		problem = err
	}
	row.Problem = a.language().Error(problem)
	return row
}

func pasted(raw json.RawMessage) (config.MCPServer, error) {
	var e struct {
		Type     string            `json:"type"`
		Command  json.RawMessage   `json:"command"`
		Args     []string          `json:"args"`
		Env      map[string]string `json:"env"`
		URL      string            `json:"url"`
		Headers  map[string]string `json:"headers"`
		Token    string            `json:"token"`
		Tools    []string          `json:"tools"`
		External *bool             `json:"external"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return config.MCPServer{}, lang.Errorf("형식이 틀림")
	}
	s := config.MCPServer{Env: e.Env, URL: e.URL, Token: e.Token, Tools: e.Tools, External: e.External}
	var one string
	if json.Unmarshal(e.Command, &one) == nil && one != "" {
		s.Command = []string{one}
	} else {
		json.Unmarshal(e.Command, &s.Command)
	}
	s.Command = append(s.Command, e.Args...)
	if err := bearer(e.Headers, &s); err != nil {
		return s, err
	}
	switch {
	case e.Type == "sse":
		return s, lang.Errorf("SSE 전송은 쓸 수 없음")
	case len(s.Command) == 0 && s.URL == "" && e.Type == "http":
		return s, lang.Errorf("url 없음")
	case len(s.Command) == 0 && s.URL == "":
		return s, lang.Errorf("command 없음")
	}
	return s, nil
}

func bearer(headers map[string]string, s *config.MCPServer) error {
	for key, value := range headers {
		token, ok := strings.CutPrefix(value, "Bearer ")
		if !strings.EqualFold(key, "Authorization") || !ok {
			return lang.Errorf("Authorization: Bearer 외 헤더는 쓸 수 없음")
		}
		s.Token = token
	}
	return nil
}

// mcpTool is another agent tool whose MCP servers can come in. read gives each server with what keeps it out.
type mcpTool struct {
	name, from string
	read       func(a *consoleAPI, ctx context.Context) ([]mcpImport, error)
}

var mcpTools = []mcpTool{{"Claude Code", "~/.claude.json", (*consoleAPI).claudeMCP}, {"Codex", "codex mcp list", (*consoleAPI).codexMCP}}

type mcpSource struct {
	Tool    string      `json:"tool"`
	From    string      `json:"from"`
	Servers []mcpImport `json:"servers"`
	Error   string      `json:"error,omitempty"`
}

// externalMCP lists the servers of the other agent tools on this computer, their keys masked.
func (a *consoleAPI) externalMCP(r *http.Request) (any, error) {
	sources := make([]mcpSource, len(mcpTools))
	var group sync.WaitGroup
	for i, tool := range mcpTools {
		group.Go(func() {
			servers, err := tool.read(a, r.Context())
			for i := range servers {
				s := &servers[i].Server
				s.Env = maps.Clone(s.Env)
				for name := range s.Env {
					s.Env[name] = mask
				}
				if s.Token != "" {
					s.Token = mask
				}
			}
			sources[i] = mcpSource{tool.name, tool.from, append([]mcpImport{}, servers...), a.language().Error(err)}
		})
	}
	group.Wait()
	return sources, nil
}

// takeMCP reads the picked servers again, with their keys, and saves them turned off.
func (a *consoleAPI) takeMCP(r *http.Request) (any, error) {
	var body struct {
		Tool  string   `json:"tool"`
		Names []string `json:"names"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	i := slices.IndexFunc(mcpTools, func(t mcpTool) bool { return t.name == body.Tool })
	if i < 0 {
		return nil, &apiError{404, lang.Errorf("모르는 도구: %s", body.Tool)}
	}
	servers, err := mcpTools[i].read(a, r.Context())
	if err != nil {
		return nil, clientError(err)
	}
	for _, name := range body.Names {
		at := slices.IndexFunc(servers, func(s mcpImport) bool { return s.Name == name })
		if at < 0 {
			return nil, &apiError{404, lang.Errorf("서버가 없음 · %s", name)}
		}
		if problem := servers[at].Problem; problem != "" {
			return nil, &apiError{409, fmt.Errorf("%s: %s", name, problem)}
		}
		if _, err := a.saveMCPEntry(name, mcpEdit{Off: true, MCPServer: servers[at].Server}); err != nil {
			return nil, err
		}
	}
	a.settingsChanged()
	return okResult(nil)
}

// claudeMCP reads the servers that Claude Code uses everywhere, then those it uses in one project.
func (a *consoleAPI) claudeMCP(context.Context) ([]mcpImport, error) {
	type scope struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	var doc struct {
		scope
		Projects map[string]scope `json:"projects"`
	}
	data, err := fileio.ReadFile(filepath.Join(a.profile, ".claude.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, lang.Errorf("파일이 없습니다")
	}
	if err == nil {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil {
		return nil, err
	}
	scopes := []scope{doc.scope}
	for _, path := range slices.Sorted(maps.Keys(doc.Projects)) {
		scopes = append(scopes, doc.Projects[path])
	}
	var rows []mcpImport
	for _, s := range scopes {
		for _, name := range slices.Sorted(maps.Keys(s.Servers)) {
			if !slices.ContainsFunc(rows, func(r mcpImport) bool { return r.Name == name }) {
				server, problem := pasted(s.Servers[name])
				rows = append(rows, a.mcpImport(name, server, problem))
			}
		}
	}
	return rows, nil
}

// codexMCP asks Codex itself, for its settings can come from more than one file.
func (a *consoleAPI) codexMCP(ctx context.Context) ([]mcpImport, error) {
	path, err := exec.LookPath("codex")
	if err != nil {
		return nil, lang.Errorf("codex 명령을 찾지 못했습니다")
	}
	cmd := exec.CommandContext(ctx, path, "mcp", "list", "--json")
	detach(cmd)
	cmd.Env = append(os.Environ(), "CODEX_HOME="+cmp.Or(os.Getenv("CODEX_HOME"), filepath.Join(a.profile, ".codex")))
	var said bytes.Buffer
	cmd.Stderr = &said
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(said.String()))
	}
	var list []struct {
		Name      string          `json:"name"`
		Transport json.RawMessage `json:"transport"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("codex mcp list: %w", err)
	}
	var rows []mcpImport
	for _, s := range list {
		server, problem := codexServer(s.Transport)
		rows = append(rows, a.mcpImport(s.Name, server, problem))
	}
	return rows, nil
}

// codexServer takes over the values that Codex would hand the server from its own environment, which Theora's lacks later.
func codexServer(raw json.RawMessage) (config.MCPServer, error) {
	var t struct {
		Command    string            `json:"command"`
		Args       []string          `json:"args"`
		Env        map[string]string `json:"env"`
		EnvVars    []string          `json:"env_vars"`
		Cwd        string            `json:"cwd"`
		URL        string            `json:"url"`
		TokenVar   string            `json:"bearer_token_env_var"`
		Headers    map[string]string `json:"http_headers"`
		EnvHeaders map[string]string `json:"env_http_headers"`
	}
	if json.Unmarshal(raw, &t) != nil {
		return config.MCPServer{}, lang.Errorf("형식이 틀림")
	}
	s := config.MCPServer{URL: t.URL, Env: t.Env, Token: os.Getenv(t.TokenVar)}
	if t.Command != "" {
		s.Command = append([]string{t.Command}, t.Args...)
	}
	for _, name := range t.EnvVars {
		if value, set := os.LookupEnv(name); set {
			if s.Env == nil {
				s.Env = map[string]string{}
			}
			s.Env[name] = value
		}
	}
	switch {
	case t.Cwd != "":
		return s, lang.Errorf("시작할 폴더를 정한 서버는 쓸 수 없음")
	case t.TokenVar != "" && s.Token == "":
		return s, lang.Errorf("환경 변수 %s이 비어 있음", t.TokenVar)
	case len(t.EnvHeaders) > 0:
		return s, lang.Errorf("Authorization: Bearer 외 헤더는 쓸 수 없음")
	}
	return s, bearer(t.Headers, &s)
}
