package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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
	Tools    []string          `json:"tools,omitempty"`
	// Login is the console OAuth login of a URL server without a fixed token.
	Login *MCPLogin `json:"-"`
}

var serverName = regexp.MustCompile(`^[a-z0-9-]{1,16}$`)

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
	if s.URL == "" {
		return nil
	}
	u, err := url.Parse(s.URL)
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
func LoadMCP(profile string) (map[string]MCPServer, map[string]string) {
	dir, err := SecretsDir(profile)
	if err != nil {
		return nil, map[string]string{"mcp.json": "MCP 설정 위치를 찾을 수 없음"}
	}
	servers, errs := map[string]MCPServer{}, map[string]string{}
	path := filepath.Join(dir, "mcp.json")
	var file *struct {
		Servers map[string]json.RawMessage `json:"servers"`
	}
	data, err := fileio.ReadJSON(path, &file, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		return nil, map[string]string{"mcp.json": "mcp.json을 읽을 수 없음: " + err.Error()}
	}
	if err != nil || file == nil {
		return nil, map[string]string{"mcp.json": fileio.JSONLocation(path, data, err) + ": JSON을 읽을 수 없음"}
	}
	order := serverOrder(data)
	for _, name := range slices.Sorted(maps.Keys(file.Servers)) {
		var s MCPServer
		var problems []string
		if !serverName.MatchString(name) {
			problems = append(problems, "이름은 소문자·숫자·- 1–16자")
		}
		// An unknown key still decodes the other keys, so their problems are named too.
		err := decodeServer(file.Servers[name], &s)
		if err != nil {
			problems = append(problems, fieldError(err))
		}
		if _, typed := errors.AsType[*json.UnmarshalTypeError](err); !typed {
			if err := s.validate(); err != nil {
				problems = append(problems, err.Error())
			}
		}
		if len(problems) > 0 {
			errs[name] = fmt.Sprintf("%s %d번째 항목 · %s", path, order[name], strings.Join(problems, " · "))
		} else if s.Login, err = readMCPLogin(profile, name, s); err != nil {
			errs[name] = err.Error()
		} else {
			servers[name] = s
		}
	}
	return servers, errs
}

func decodeServer(raw json.RawMessage, s *MCPServer) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(s)
}

// fieldError names an unknown key but never a value, which may be a credential.
func fieldError(err error) string {
	if key, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return "알 수 없는 칸 " + strings.Trim(key, `"`)
	}
	return "MCP 서버 칸의 형식이 틀림"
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
