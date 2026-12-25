package theora

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type consoleConnection struct{ origin, token, lock string }

func consoleCredentials(home string, port uint16) (consoleConnection, error) {
	data, err := fileio.ReadFile(filepath.Join(home, "config", "console-token"))
	if err != nil {
		return consoleConnection{}, err
	}
	token, err := validateToken(data)
	return consoleConnection{origin: "http://" + consoleAddress(port), token: token, lock: filepath.Join(home, "data", "console.lock")}, err
}

func printLogin(ctx context.Context, home string, out io.Writer) error {
	port, err := readPort(filepath.Join(home, "data", "console.lock"))
	if err != nil {
		return lang.Errorf("이 홈의 콘솔을 먼저 시작하세요 · %w", err)
	}
	c, err := consoleCredentials(home, port)
	if err != nil {
		return err
	}
	pc, err := c.login(ctx)
	if err != nil {
		return err
	}
	phone, err := c.login(ctx)
	if err != nil {
		return err
	}
	return writeLoginAddresses(out, config.Language(home), pc, strings.TrimPrefix(phone, c.origin))
}

func writeLoginAddresses(out io.Writer, l lang.Language, pc, phone string) error {
	_, err := io.WriteString(out, l.Say("%s\n이 PC에 Tailscale이 없으면 폰에서 접속할 수 없습니다. Tailscale Serve 주소 뒤에 다음 경로를 붙이세요.\n%s\n각 주소는 한 번만 쓸 수 있고 이 PC의 셸 권한을 줍니다. 새 주소는 같은 홈에서 theora console link로 받으세요.\n", pc, phone))
	return err
}

func (s *consoleConnection) login(ctx context.Context) (string, error) {
	resp, err := s.request(ctx, "POST", "login")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var path string
	if err = json.NewDecoder(resp.Body).Decode(&path); err != nil {
		return "", err
	}
	if !strings.HasPrefix(path, "/login?code=") {
		return "", lang.Errorf("로그인 주소를 받지 못했습니다")
	}
	return s.origin + path, nil
}

// The event stream can disappear while the server is still running.
// Never send a secret to a stale address on reconnect.
func (s *consoleConnection) alive() (bool, error) {
	release, free, err := fileio.TryLockFile(s.lock)
	if err != nil {
		return false, err
	}
	if free {
		return false, release()
	}
	other, err := readPort(s.lock)
	if err != nil {
		return false, err
	}
	return "http://"+consoleAddress(other) == s.origin, nil
}

func (s *consoleConnection) request(ctx context.Context, method, path string) (*http.Response, error) {
	alive, err := s.alive()
	if err != nil {
		return nil, err
	}
	if !alive {
		return nil, lang.Errorf("콘솔 서버가 종료되었습니다")
	}
	req, err := http.NewRequestWithContext(ctx, method, s.origin+"/api/desktop/"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Origin", s.origin)
	req.Header.Set("Authorization", "Bearer "+s.token)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err == nil && resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, lang.Errorf("콘솔 %s: %s", path, resp.Status)
	}
	return resp, err
}
