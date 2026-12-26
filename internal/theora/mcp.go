package theora

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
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

// mcpTest is the last connection to a server, by a test, a login or a conversation, kept in memory only.
// It describes the saved entry only while the entry still has the launch settings it connected with.
type mcpTest struct {
	server config.MCPServer
	probe  session.MCPProbe
}

// mcpGitHub describes the server, not the permissions of a particular repository.
type mcpGitHub struct {
	GitHub   string `json:"github,omitempty"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

func githubSettings(s config.MCPServer) mcpGitHub {
	g := mcpGitHub{GitHub: s.GitHub()}
	if g.GitHub == "" {
		return g
	}
	if s.URL != "" {
		u, _ := url.Parse(s.URL) // GitHub already parsed it.
		g.ReadOnly = strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/readonly")
	} else {
		g.ReadOnly = slices.Contains(s.Command, "--read-only") || slices.Contains(s.Command, "--read-only=true") || s.Env["GITHUB_READ_ONLY"] == "1" || strings.EqualFold(s.Env["GITHUB_READ_ONLY"], "true")
	}
	return g
}

type mcpRow struct {
	Name    string            `json:"name"`
	On      bool              `json:"on"` // The person lets sessions use it.
	Command []string          `json:"command,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Token   string            `json:"token,omitempty"`
	Tools   []string          `json:"tools,omitzero"`
	mcpGitHub
	External bool `json:"external"`
	// State is idle, ok, fail, login, token, logging, in, relogin, or err for an entry that cannot be used.
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	err    error  // what Detail begins with
	// Offers are the tools that the model gets, and Size how many characters tell it of them. Both are left out when not known.
	Available []session.MCPTool `json:"available,omitzero"`
	Offers    []session.MCPTool `json:"offers,omitzero"`
	Size      int               `json:"size,omitempty"`
}

// launch identifies what a test connected to; picking tools or the reader does not change it.
func launch(s config.MCPServer) string {
	data, _ := json.Marshal([]any{s.Command, s.Env, s.URL, s.Token})
	return string(data)
}

type mcpList struct {
	Servers []mcpRow `json:"servers"`
	Error   string   `json:"error,omitempty"`
	err     error
}

func (a *consoleAPI) listMCP(*http.Request) (any, error) { return a.readMCP(), nil }

func (a *consoleAPI) readMCP() mcpList {
	servers, invalid := config.LoadMCP(a.profile)
	on, unread := config.IsTurnedOn(a.home, config.MCPKind)
	wrong := cmp.Or(invalid["mcp.json"], unread)
	list := mcpList{Servers: []mcpRow{}, Error: a.language().Error(wrong), err: wrong}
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
			list.Servers = append(list.Servers, mcpRow{Name: name, On: on(name), State: "err", err: invalid[name], Detail: strings.Replace(a.language().Error(invalid[name]), filepath.Join(dir, "mcp.json"), "mcp.json", 1)})
		}
	}
	return list
}

func (a *consoleAPI) mcpRow(name string, s config.MCPServer) mcpRow {
	row := mcpRow{Name: name, Command: s.Command, URL: s.URL, Tools: s.Tools, mcpGitHub: githubSettings(s), External: throughReader(s), State: "idle"}
	if s.Token != "" {
		row.Token = mask
	}
	row.Env = map[string]string{}
	for k, v := range s.Env {
		if row.Env[k] = v; v != "" {
			row.Env[k] = mask
		}
	}
	test, tested := a.mcpTests[name]
	tested = tested && launch(test.server) == launch(s)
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
		row.err = test.probe.Err
	}
	if tested && test.probe.Err == nil {
		row.Available = test.probe.Tools
		row.Offers = slices.DeleteFunc(slices.Clone(row.Available), func(t session.MCPTool) bool { return !t.Selected(s.Tools) })
		if reflect.DeepEqual(test.server.Tools, s.Tools) && throughReader(test.server) == row.External {
			row.Size = test.probe.Size
		}
	}
	return row
}

func throughReader(s config.MCPServer) bool { return s.External == nil || *s.External }

// mcpConnected keeps how a connection to a server went.
func (a *consoleAPI) mcpConnected(name string, s config.MCPServer, p session.MCPProbe) {
	a.mcpMu.Lock()
	before := a.mcpRow(name, s)
	a.mcpTests[name] = mcpTest{s, p}
	changed := !reflect.DeepEqual(before, a.mcpRow(name, s))
	a.mcpMu.Unlock()
	if changed {
		a.settingsChanged()
	}
}

func (a *consoleAPI) probeState(p session.MCPProbe) (string, string) {
	switch {
	case p.Err == nil:
		return "ok", ""
	case errors.Is(p.Err, config.ErrMCPRelogin):
		return "relogin", ""
	case errors.Is(p.Err, config.ErrMCPLogin):
		return "login", ""
	case errors.Is(p.Err, config.ErrMCPToken):
		return "token", ""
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
	if err := a.changeMCP(r.Context(), name, func(s *savedMCP) error {
		if s.Server == nil {
			return &apiError{404, lang.Errorf("서버가 없음 · %s", name)}
		}
		*s = savedMCP{}
		return nil
	}); err != nil {
		return nil, err
	}
	return okResult(nil)
}

// savedMCP is a server as its file has it, valid or not, with none for one that is not there.
type savedMCP struct {
	Server       json.RawMessage
	On, LoggedIn bool
}

// changeMCP puts another server, or none, in the place of a saved one. The login of the one before goes.
func (a *consoleAPI) changeMCP(ctx context.Context, name string, change func(*savedMCP) error) error {
	if err := a.changeMCPFile(name, change); err != nil {
		return err
	}
	a.settingsChanged()
	return clientError(config.RemoveMCPLogin(ctx, a.profile, name))
}

func (a *consoleAPI) changeMCPFile(name string, change func(*savedMCP) error) error {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	path, top, servers, err := a.readMCPFile()
	if err != nil {
		return err
	}
	on, err := config.IsTurnedOn(a.home, config.MCPKind)
	if err != nil {
		return clientError(err)
	}
	loaded, _ := config.LoadMCP(a.profile) // One that cannot be used has no login.
	s := savedMCP{Server: servers[name], On: servers[name] != nil && on(name), LoggedIn: loaded[name].Login != nil}
	if err := change(&s); err != nil {
		return err
	}
	if servers[name] = s.Server; s.Server == nil {
		delete(servers, name)
	}
	if err := writeMCPFile(path, top, servers); err != nil {
		return err
	}
	a.stopMCPLogin(name)
	delete(a.mcpTests, name)
	return clientError(config.SetTurnedOn(a.home, config.MCPKind, name, s.On))
}

type mcpTestResult struct {
	mcpGitHub
	State  string            `json:"state"`
	Tools  []session.MCPTool `json:"tools"`
	Stderr []string          `json:"stderr"`
	Error  string            `json:"error,omitempty"`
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
		a.mcpConnected(e.Name, s, p)
		if p.Err == nil {
			a.conversations.MCPWorks(e.Name)
		}
	}
	res := mcpTestResult{mcpGitHub: githubSettings(s), Tools: p.Tools, Stderr: p.Stderr}
	res.State, _ = a.probeState(p)
	if p.Err != nil {
		res.Error = a.language().Error(p.Err)
	}
	return res, nil
}

func (a *consoleAPI) probeMCP(r *http.Request, name string, s config.MCPServer) (session.MCPProbe, error) {
	if s.URL == "" {
		if err := a.checkCleanup(r); err != nil {
			return session.MCPProbe{}, err
		}
	}
	return a.mcpHost().Probe(r.Context(), name, s)
}

func (a *consoleAPI) mcpHost() session.MCPHost {
	settings, _ := config.ReadSettings(a.home, sandbox.DefaultStall)
	return session.MCPHost{Worker: filepath.Join(filepath.Dir(a.executable), workerName), Home: a.home, Stall: settings.Stall}
}
