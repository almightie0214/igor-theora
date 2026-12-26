package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type MCPServer struct {
	External *bool             `json:"external,omitempty"`
	Command  []string          `json:"command,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Token    string            `json:"token,omitempty"`
	Tools    []string          `json:"tools,omitzero"` // nil selects all, including future tools; an empty list selects none.
	// Login is the console OAuth login of a URL server without a fixed token.
	Login *MCPLogin `json:"-"`
}

var (
	serverName = regexp.MustCompile(`^[a-z0-9-]{1,16}$`)
	// variableName is wide enough for what programs call their variables. The first line of a key in lines is none.
	variableName = regexp.MustCompile(`^[\pL_][\pL\pN_.:/@()-]*$`)
)

// ValidateMCP checks one entry the way LoadMCP does.
func ValidateMCP(name string, s MCPServer) error {
	if !serverName.MatchString(name) {
		return lang.Errorf("이름은 소문자·숫자·- 1–16자")
	}
	return s.validate()
}

func (s MCPServer) validate() error {
	if (len(s.Command) > 0) == (s.URL != "") {
		if len(s.Command) > 0 {
			return lang.Errorf("command와 url 중 하나만 있어야 함")
		}
		return lang.Errorf("command 또는 url이 있어야 함")
	}
	if len(s.Command) > 0 && strings.TrimSpace(s.Command[0]) == "" {
		return lang.Errorf("명령이 비었음")
	}
	for name := range s.Env {
		if !variableName.MatchString(name) { // It may be a piece of a key, so the error does not say it.
			return lang.Errorf("환경 변수의 이름이 될 수 없는 것이 있음 · 여러 줄인 값은 따옴표로 묶어야 함")
		}
	}
	if s.URL == "" {
		return nil
	}
	return checkMCPAddress(s.URL)
}

func checkMCPAddress(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return lang.Errorf("주소를 읽을 수 없음")
	}
	// A local server such as a desktop app's MCP endpoint has no certificate.
	if host := u.Hostname(); u.Scheme == "http" && host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return lang.Errorf("http 주소는 127.0.0.1 · ::1 · localhost만 됨")
	}
	return nil
}

// MCPClient carries every request to an MCP server and its authorization server. Plain http
// goes only to an address that is loopback when dialed, so a name or a redirect cannot widen it.
var MCPClient = &http.Client{Transport: mcpTransport{}}

type mcpTransport struct{}

var plainTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = (&net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
			return lang.Errorf("http 주소는 127.0.0.1 · ::1 · localhost만 됨: %s", address)
		}
		return nil
	}}).DialContext
	return t
}()

func (mcpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "http" {
		return plainTransport.RoundTrip(req)
	}
	return http.DefaultTransport.RoundTrip(req)
}

// Decode errors may contain credentials, so report fixed messages instead.
func LoadMCP(profile string) (map[string]MCPServer, map[string]error) {
	dir, err := SecretsDir(profile)
	if err != nil {
		return nil, map[string]error{"mcp.json": lang.Errorf("MCP 설정 위치를 찾을 수 없음")}
	}
	servers, errs := map[string]MCPServer{}, map[string]error{}
	path := filepath.Join(dir, "mcp.json")
	var file *struct {
		Servers map[string]json.RawMessage `json:"servers"`
	}
	data, err := fileio.ReadJSON(path, &file, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		return nil, map[string]error{"mcp.json": lang.Errorf("mcp.json을 읽을 수 없음: %w", err)}
	}
	if err != nil || file == nil {
		return nil, map[string]error{"mcp.json": lang.Errorf("%s: JSON을 읽을 수 없음", fileio.JSONLocation(path, data, err))}
	}
	order := serverOrder(data)
	for _, name := range slices.Sorted(maps.Keys(file.Servers)) {
		var s MCPServer
		var problems lang.List
		if !serverName.MatchString(name) {
			problems = append(problems, lang.Errorf("이름은 소문자·숫자·- 1–16자"))
		}
		// An unknown key still decodes the other keys, so their problems are named too.
		err := decodeServer(file.Servers[name], &s)
		if err != nil {
			problems = append(problems, fieldError(err))
		}
		if _, typed := errors.AsType[*json.UnmarshalTypeError](err); !typed {
			if err := s.validate(); err != nil {
				problems = append(problems, err)
			}
		}
		if len(problems) > 0 {
			errs[name] = lang.Errorf("%s %d번째 항목 · %w", path, order[name], problems)
		} else if s.Login, err = readMCPLogin(profile, name, s); err != nil {
			errs[name] = err
		} else {
			servers[name] = s
		}
	}
	return servers, errs
}

// ErrMCPWithdrawn: the person took away a server that a session has open.
var ErrMCPWithdrawn = lang.Errorf("사람이 이 서버를 끄거나 지우거나 고쳐 더 부를 수 없음")

// CheckMCP tells why a session may not call a server it opened. Whatever the person changed of the entry may be what
// keeps the model from something, so a changed one is as good as gone until a session opens it anew.
func CheckMCP(home, profile, name string, opened MCPServer) error {
	servers, problems := MCPTurnedOn(home, profile)
	if err := cmp.Or(problems["turned-on.json"], problems["mcp.json"], problems[name]); err != nil {
		return err
	}
	now, ok := servers[name]
	now.Login, opened.Login = nil, nil // Its token changes by itself.
	if !ok || !reflect.DeepEqual(now, opened) {
		return ErrMCPWithdrawn
	}
	return nil
}

// Key tells one way to open a server from another: what the person wrote of it, and the login if it still holds.
func (s MCPServer) Key() string {
	data, _ := json.Marshal(s)
	if s.Login != nil && s.Login.LoggedIn() {
		return string(data) + s.Login.ClientID
	}
	return string(data)
}

func decodeServer(raw json.RawMessage, s *MCPServer) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(s)
}

// fieldError names an unknown key but never a value, which may be a credential.
func fieldError(err error) error {
	if key, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return lang.Errorf("알 수 없는 칸 %s", strings.Trim(key, `"`))
	}
	return lang.Errorf("MCP 서버 칸의 형식이 틀림")
}

// serverOrder numbers the server entries as they are written in the file.
func serverOrder(data []byte) map[string]int {
	var order map[string]int
	for key, object := range fileio.JSONMemberOffsets(data) {
		// The last "servers" key wins, as it does when decoding.
		if strings.EqualFold(key, "servers") {
			order = map[string]int{}
			for server := range fileio.JSONMemberOffsets(data[object:]) {
				if order[server] == 0 {
					order[server] = len(order) + 1
				}
			}
		}
	}
	return order
}
