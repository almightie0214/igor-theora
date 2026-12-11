package config

import (
	"bytes"
	"encoding/json"
	"errors"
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
	// Login is the console OAuth login of a URL server without a fixed token.
	Login *MCPLogin `json:"-"`
}

var serverName = regexp.MustCompile(`^[a-z0-9-]{1,16}$`)

// ValidateMCP checks one entry the way LoadMCP does.
func ValidateMCP(name string, s MCPServer) error {
	if !serverName.MatchString(name) {
		return errors.New("이름은 소문자·숫자·- 1–16자")
	}
	return s.validate()
}

func (s MCPServer) validate() error {
	if (len(s.Command) > 0) == (s.URL != "") {
		return errors.New("command 또는 url 중 하나만 있어야 함")
	}
	if len(s.Command) > 0 && strings.TrimSpace(s.Command[0]) == "" {
		return errors.New("명령이 비었음")
	}
	if s.URL == "" {
		return nil
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("주소를 읽을 수 없음")
	}
	// A local server such as a desktop app's MCP endpoint has no certificate.
	if host := u.Hostname(); u.Scheme == "http" && host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return errors.New("http 주소는 127.0.0.1 · ::1 · localhost만 됨")
	}
	return nil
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
		return nil, map[string]string{"mcp.json": fileio.JSONLocation(path, data, 0, err) + ": JSON을 읽을 수 없음"}
	}
	var offsets map[string]int64
	for _, name := range slices.Sorted(maps.Keys(file.Servers)) {
		var s MCPServer
		if !serverName.MatchString(name) {
			errs[name] = path + ": 이름은 소문자·숫자·- 1–16자"
		} else if err := decodeServer(file.Servers[name], &s); err != nil {
			if offsets == nil {
				offsets = serverOffsets(data)
			}
			errs[name] = fileio.JSONLocation(path, data, offsets[name], err) + ": " + fieldError(err)
		} else if err := s.validate(); err != nil {
			errs[name] = path + ": " + err.Error()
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

func serverOffsets(data []byte) map[string]int64 {
	offsets := map[string]int64{}
	for key, object := range fileio.JSONMemberOffsets(data) {
		if strings.EqualFold(key, "servers") {
			for server, value := range fileio.JSONMemberOffsets(data[object:]) {
				offsets[server] = object + value
			}
		}
	}
	return offsets
}
