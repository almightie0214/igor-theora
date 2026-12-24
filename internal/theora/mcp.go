package theora

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
)

// mask stands for a saved credential in the console; saving it back keeps the saved value.
const mask = "••••"

// mcpTest is the console's last connection to a server, kept in memory only.
// It describes the saved entry only while the entry still has the tested launch settings.
type mcpTest struct {
	launch string
	probe  session.MCPProbe
}

type mcpRow struct {
	Name     string            `json:"name"`
	On       bool              `json:"on"` // The person lets sessions use it.
	Command  []string          `json:"command,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Token    string            `json:"token,omitempty"`
	Tools    []string          `json:"tools,omitempty"`
	External bool              `json:"external"`
	// State is idle, ok, fail, login, logging, in, relogin, or err for an entry that cannot be used.
	State  string `json:"state"`
	Count  *int   `json:"count,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// launch identifies what a test connected to; picking tools or the reader does not change it.
func launch(s config.MCPServer) string {
	data, _ := json.Marshal([]any{s.Command, s.Env, s.URL, s.Token})
	return string(data)
}

func (a *consoleAPI) listMCP(*http.Request) (any, error) {
	servers, invalid := config.LoadMCP(a.profile)
	on, unread := config.IsTurnedOn(a.home, config.MCPKind)
	list := struct {
		Servers []mcpRow `json:"servers"`
		Error   string   `json:"error,omitempty"`
	}{Servers: []mcpRow{}, Error: a.language().Error(cmp.Or(invalid["mcp.json"], unread))}
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		row := a.mcpRow(name, servers[name])
		row.On = on(name)
		list.Servers = append(list.Servers, row)
	}
	// Rows name the file the way the person knows it; the folder is always the profile's secrets.
	dir, _ := config.SecretsDir(a.profile)
	for _, name := range slices.Sorted(maps.Keys(invalid)) {
		if name != "mcp.json" {
			list.Servers = append(list.Servers, mcpRow{Name: name, On: on(name), State: "err", Detail: strings.Replace(a.language().Error(invalid[name]), filepath.Join(dir, "mcp.json"), "mcp.json", 1)})
		}
	}
	return list, nil
}

func (a *consoleAPI) mcpRow(name string, s config.MCPServer) mcpRow {
	row := mcpRow{Name: name, Command: s.Command, URL: s.URL, Tools: s.Tools, External: s.External == nil || *s.External, State: "idle"}
	if s.Token != "" {
		row.Token = mask
	}
	row.Env = map[string]string{}
	for k := range s.Env {
		row.Env[k] = mask
	}
	test, tested := a.mcpTests[name]
	tested = tested && test.launch == launch(s)
	if s.Login != nil {
		row.State = "in"
	}
	switch {
	case a.mcpLogging[name] != nil:
		row.State = "logging"
	case s.Login != nil && !s.Login.LoggedIn():
		row.State = "relogin"
	case tested:
		row.State, row.Detail = a.probeState(test.probe)
		if row.State == "ok" && s.Login != nil {
			row.State = "in"
		}
	}
	if count := len(s.Tools); count > 0 {
		row.Count = &count
	} else if tested && test.probe.Err == nil {
		count = len(test.probe.Tools)
		row.Count = &count
	}
	return row
}

func (a *consoleAPI) probeState(p session.MCPProbe) (string, string) {
	switch {
	case p.Err == nil:
		return "ok", ""
	case errors.Is(p.Err, config.ErrMCPRelogin):
		return "relogin", ""
	case errors.Is(p.Err, config.ErrMCPLogin):
		return "login", ""
	}
	return "fail", strings.Join(append([]string{a.language().Error(p.Err)}, p.Stderr...), "\n")
}

// mcpEdit is a server from the console form. From names the saved entry it replaces, which stays on or off. A new one is on
// but for Off.
type mcpEdit struct {
	From string `json:"from,omitempty"`
	Off  bool   `json:"off,omitempty"`
	config.MCPServer
}

// readMCPFile keeps entries the console does not touch byte for byte, valid or not.
func (a *consoleAPI) readMCPFile() (string, map[string]json.RawMessage, map[string]json.RawMessage, error) {
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return "", nil, nil, err
	}
	path := filepath.Join(dir, "mcp.json")
	top, servers := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, top, servers, nil
	}
	if err == nil && json.Unmarshal(data, &top) == nil && (top["servers"] == nil || json.Unmarshal(top["servers"], &servers) == nil) {
		return path, top, servers, nil
	}
	return "", nil, nil, &apiError{409, lang.Errorf("mcp.json을 읽을 수 없음: 파일을 고친 뒤 다시 하세요")}
}

func writeMCPFile(path string, top, servers map[string]json.RawMessage) error {
	var err error
	if top["servers"], err = json.Marshal(servers); err != nil {
		return err
	}
	data, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

// unmasked fills masked values from the saved entry the form came from.
func (a *consoleAPI) unmasked(e mcpEdit) config.MCPServer {
	s := e.MCPServer
	saved, _ := config.LoadMCP(a.profile)
	old, ok := saved[e.From]
	if !ok {
		return s
	}
	if s.Token == mask {
		s.Token = old.Token
	}
	env := maps.Clone(s.Env)
	for k, v := range env {
		if v == mask {
			env[k] = old.Env[k]
		}
	}
	s.Env = env
	if s.URL == old.URL && s.Token == "" {
		s.Login = old.Login
	}
	return s
}

// saveMCP changes mcp.json and stops a login pending for the old entry under the console's MCP lock.
// The login file follows afterwards: its lock may wait for another process, which must not hold up the other MCP requests.
func (a *consoleAPI) saveMCP(r *http.Request) (any, error) {
	var e mcpEdit
	if err := decode(r, &e, 1<<20); err != nil {
		return nil, err
	}
	name := r.PathValue("name")
	s, err := a.saveMCPEntry(name, e)
	if err != nil {
		return nil, err
	}
	// A login belongs to one address; it follows a rename and goes when the address goes.
	if s.Login != nil && e.From != name {
		err = config.MoveMCPLogin(r.Context(), a.profile, e.From, name)
	} else if s.Login == nil {
		err = errors.Join(config.RemoveMCPLogin(r.Context(), a.profile, name), config.RemoveMCPLogin(r.Context(), a.profile, e.From))
	}
	a.settingsChanged()
	return okResult(err)
}

func (a *consoleAPI) saveMCPEntry(name string, e mcpEdit) (config.MCPServer, error) {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	path, top, servers, err := a.readMCPFile()
	if err != nil {
		return config.MCPServer{}, err
	}
	on, err := config.IsTurnedOn(a.home, config.MCPKind)
	if err != nil {
		return config.MCPServer{}, clientError(err)
	}
	if _, taken := servers[name]; taken && e.From != name {
		return config.MCPServer{}, &apiError{409, lang.Errorf("이름이 겹침 · %s", name)}
	}
	if _, saved := servers[e.From]; e.From != "" && !saved {
		return config.MCPServer{}, &apiError{404, lang.Errorf("고칠 서버가 없음 · %s", e.From)}
	}
	s := a.unmasked(e)
	if err := config.ValidateMCP(name, s); err != nil {
		return config.MCPServer{}, &apiError{400, err}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return config.MCPServer{}, err
	}
	delete(servers, e.From)
	servers[name] = data
	if err := writeMCPFile(path, top, servers); err != nil {
		return config.MCPServer{}, err
	}
	// A pending login was started for the old entry, so it stops before it can save.
	a.stopMCPLogin(e.From)
	a.stopMCPLogin(name)
	turn := !e.Off
	if e.From != "" {
		turn = on(e.From)
	}
	if e.From != name {
		delete(a.mcpTests, e.From)
		err = config.SetTurnedOn(a.home, config.MCPKind, e.From, false)
	}
	return s, clientError(errors.Join(err, config.SetTurnedOn(a.home, config.MCPKind, name, turn)))
}

// turnMCP lets sessions use a server, or keeps it with its keys for later. One that sessions have open stops there at once.
func (a *consoleAPI) turnMCP(r *http.Request) (any, error) {
	var body struct {
		On bool `json:"on"`
	}
	if err := decode(r, &body, 1<<10); err != nil {
		return nil, err
	}
	name := r.PathValue("name")
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	if _, _, servers, err := a.readMCPFile(); err != nil {
		return nil, err
	} else if _, ok := servers[name]; !ok {
		return nil, &apiError{404, lang.Errorf("서버가 없음 · %s", name)}
	}
	if err := config.SetTurnedOn(a.home, config.MCPKind, name, body.On); err != nil {
		return nil, clientError(err)
	}
	a.settingsChanged()
	return okResult(nil)
}

func (a *consoleAPI) deleteMCP(r *http.Request) (any, error) {
	name := r.PathValue("name")
	a.mcpMu.Lock()
	path, top, servers, err := a.readMCPFile()
	if _, ok := servers[name]; err == nil && !ok {
		err = &apiError{404, lang.Errorf("서버가 없음 · %s", name)}
	}
	if err == nil {
		delete(servers, name)
		err = writeMCPFile(path, top, servers)
	}
	if err == nil {
		a.stopMCPLogin(name)
		delete(a.mcpTests, name)
		err = clientError(config.SetTurnedOn(a.home, config.MCPKind, name, false))
	}
	a.mcpMu.Unlock()
	if err != nil {
		return nil, err
	}
	a.settingsChanged()
	return okResult(config.RemoveMCPLogin(r.Context(), a.profile, name))
}

type mcpTestResult struct {
	State  string   `json:"state"`
	Tools  []string `json:"tools"`
	Stderr []string `json:"stderr"`
	Error  string   `json:"error,omitempty"`
}

// testMCP connects with the form's settings without saving them.
func (a *consoleAPI) testMCP(r *http.Request) (any, error) {
	var e struct {
		Name string `json:"name"`
		mcpEdit
	}
	if err := decode(r, &e, 1<<20); err != nil {
		return nil, err
	}
	s := a.unmasked(e.mcpEdit)
	// The name is checked when saving; a test only needs a usable server.
	if err := config.ValidateMCP("test", s); err != nil {
		return nil, &apiError{400, err}
	}
	named, probe := config.ValidateMCP(e.Name, s) == nil, "test"
	if named {
		probe = e.Name
	}
	p, err := a.probeMCP(r, probe, s)
	if err != nil {
		return nil, err
	}
	// A test describes a saved row only when it connected with that row's own settings.
	if saved, _ := config.LoadMCP(a.profile); e.From == e.Name && named && launch(saved[e.Name]) == launch(s) {
		a.mcpMu.Lock()
		a.mcpTests[e.Name] = mcpTest{launch(s), p}
		a.mcpMu.Unlock()
		a.settingsChanged()
	}
	res := mcpTestResult{Tools: p.Tools, Stderr: p.Stderr}
	res.State, _ = a.probeState(p)
	if p.Err != nil {
		res.Error = a.language().Error(p.Err)
	}
	return res, nil
}

// probeMCP launches a command server through a host worker, as a conversation does.
// The worker's folder holds the server's stderr log and goes when the test ends.
func (a *consoleAPI) probeMCP(r *http.Request, name string, s config.MCPServer) (session.MCPProbe, error) {
	settings, _ := config.ReadSettings(a.home, sandbox.DefaultStall)
	if s.URL != "" {
		return session.ProbeMCP(r.Context(), name, s, nil, settings.Stall), nil
	}
	if err := a.checkCleanup(r); err != nil {
		return session.MCPProbe{}, err
	}
	state := filepath.Join(a.home, config.MCPTests, rand.Text())
	worker, err := sandbox.StartHost(r.Context(), filepath.Join(filepath.Dir(a.executable), workerName), a.home, state, settings.Stall)
	if err != nil {
		return session.MCPProbe{}, errors.Join(err, fileio.RemoveAll(state))
	}
	p := session.ProbeMCP(r.Context(), name, s, worker, settings.Stall)
	return p, errors.Join(worker.Close(), fileio.RemoveAll(state))
}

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
	saved, invalid := config.LoadMCP(a.profile)
	rows := []mcpImport{}
	for name := range fileio.JSONMemberOffsets(raw) {
		if slices.ContainsFunc(rows, func(r mcpImport) bool { return r.Name == name }) {
			continue
		}
		row := mcpImport{Name: name}
		var problem error
		row.Server, problem = pasted(entries[name])
		_, dup := saved[name]
		if _, broken := invalid[name]; dup || broken {
			problem, row.Taken = lang.Errorf("이름 겹침"), true
		} else if err := config.ValidateMCP(name, row.Server); problem == nil {
			problem = err
		}
		row.Problem = a.language().Error(problem)
		rows = append(rows, row)
	}
	return map[string]any{"servers": rows}, nil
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
	for key, value := range e.Headers {
		token, bearer := strings.CutPrefix(value, "Bearer ")
		if !strings.EqualFold(key, "Authorization") || !bearer {
			return s, lang.Errorf("Authorization: Bearer 외 헤더는 쓸 수 없음")
		}
		s.Token = token
	}
	switch {
	case len(s.Command) == 0 && s.URL == "" && e.Type == "http":
		return s, lang.Errorf("url 없음")
	case len(s.Command) == 0 && s.URL == "":
		return s, lang.Errorf("command 없음")
	}
	return s, nil
}
