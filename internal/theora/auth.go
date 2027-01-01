package theora

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

const loginCookie = "theora_console"

// loginHelp tells why the browser is not signed in, and what the person can do about it.
func (a *consoleAPI) loginHelp(r *http.Request) error {
	why := lang.Errorf("이 브라우저에 로그인 정보가 없습니다.")
	if r.URL.Path == "/login" {
		why = lang.Errorf("이미 사용했거나 더는 쓸 수 없는 로그인 주소입니다.")
	} else if _, err := r.Cookie(loginCookie); err == nil {
		why = lang.Errorf("이 브라우저의 로그인 정보가 이 콘솔과 맞지 않습니다.")
	}
	if a.inApp {
		return lang.Errorf("%w PC에서는 알림 영역의 Theora 메뉴에서 ‘브라우저로 열기’를 선택하세요. 폰에서는 PC 앱의 설정 → 앱과 상태 → ‘폰에서 접속’의 QR 코드를 다시 열어 스캔하세요.", why)
	}
	return lang.Errorf("%w 개발용 터미널에서 같은 홈으로 theora console link를 실행하세요. PC에서는 새 주소를 열고, 폰에서는 Tailscale Serve 주소 뒤에 새 폰용 경로를 붙이세요.", why)
}

func consoleToken(home string) (string, error) {
	dir := filepath.Join(home, "config")
	path := filepath.Join(dir, "console-token")
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
		var secret [32]byte
		rand.Read(secret[:])
		token := hex.EncodeToString(secret[:])
		created, writeErr := fileio.WriteNewFile(path, []byte(token), 0600)
		if writeErr != nil {
			return "", writeErr
		}
		if created {
			return token, nil
		}
		data, err = fileio.ReadFile(path)
	}
	if err != nil {
		return "", err
	}
	return validateToken(data)
}

func validateToken(data []byte) (string, error) {
	if decoded, err := hex.DecodeString(string(data)); err != nil || len(decoded) != 32 {
		return "", lang.Errorf("콘솔 토큰 파일에 32바이트의 16진수가 필요합니다")
	}
	return string(data), nil
}

// Tailscale Serve terminates HTTPS before forwarding to the loopback listener.
func consoleOrigin(r *http.Request) string {
	if r.TLS != nil || tailHost.MatchString(r.Host) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// allowed refuses what another site asks for. A SameSite on the login cookie would do so too, but Safari leaves such a
// cookie out of what a tab asks for once Safari was closed and brought the tab back.
func (a *consoleAPI) allowed(r *http.Request) bool {
	if _, funnel := r.Header["Tailscale-Funnel-Request"]; funnel || r.Host != a.addr && !tailHost.MatchString(r.Host) {
		return false
	}
	if origin := r.Header.Values("Origin"); len(origin) > 0 {
		return len(origin) == 1 && origin[0] == consoleOrigin(r)
	}
	site := strings.Join(r.Header.Values("Sec-Fetch-Site"), ",")
	if r.Method != http.MethodGet || site == "same-origin" {
		return site == "same-origin"
	}
	// The person typed the address or came from another app, or it is no browser.
	if site == "" || site == "none" {
		return true
	}
	// A link on another site may bring the person to a page of the console, but not into a frame.
	return !strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
}

// The stable secret never travels in a URL. Codes live only in this server.
type loginCodes struct {
	mu      sync.Mutex
	pending map[string]struct{}
}

func (c *loginCodes) issue() string {
	code := rand.Text()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = make(map[string]struct{})
	}
	c.pending[code] = struct{}{}
	return "/login?code=" + code
}

func (c *loginCodes) consume(code string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.pending[code]
	delete(c.pending, code)
	return ok
}

func (a *consoleAPI) requireLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	help := a.loginHelp(r)
	if strings.HasPrefix(r.URL.Path, "/api/") {
		a.respond(w, nil, &apiError{401, help})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	if r.Method == http.MethodGet && r.URL.Path != "/login" && !strings.Contains(r.URL.Path, ".") {
		loginPage(w, help)
		return
	}
	io.WriteString(w, `<!doctype html><html lang="`+string(lang.Current())+`"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`+lang.Say("콘솔 연결")+`</title><main><h1>`+lang.Say("연결")+`</h1><p>`+help.Error()+`</p></main></html>`)
}

func (a *consoleAPI) serveSignedIn(w http.ResponseWriter, r *http.Request, identity string, next http.Handler) {
	if expected := r.Header.Get("Theora-Console"); expected != "" && expected != identity {
		w.Header().Set("Cache-Control", "no-store")
		a.respond(w, nil, &apiError{401, lang.Errorf("다른 콘솔에 연결되었습니다. 원래 콘솔에 연결한 뒤 다시 확인하세요.")})
		return
	}
	w.Header().Set("Theora-Console", identity)
	a.touch(r)
	next.ServeHTTP(w, r)
}

func (a *consoleAPI) authorize(token string, next http.Handler) http.Handler {
	// This public identifier keeps a page from saving its drafts into another console at the same address.
	// It never grants access; the browser must still send the login cookie.
	sum := sha256.Sum256([]byte("theora-console-id:" + token))
	identity := hex.EncodeToString(sum[:16])
	matches := func(value string) bool { return subtle.ConstantTimeCompare([]byte(value), []byte(token)) == 1 }
	signedIn := func(r *http.Request) bool {
		c, err := r.Cookie(loginCookie)
		return err == nil && matches(c.Value)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.allowed(r) {
			a.respond(w, nil, &apiError{403, lang.Errorf("허용되지 않은 요청 출처")})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/desktop/") {
			secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if r.Host != a.addr || !ok || !matches(secret) {
				a.respond(w, nil, &apiError{403, lang.Errorf("앱 인증이 필요합니다")})
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == mcpCallback && r.Method == http.MethodGet {
			// The redirect comes from the authorization server's site; mcpCallbackPage checks its state.
			next.ServeHTTP(w, r)
			return
		} else if r.URL.Path == "/login" && r.Method == http.MethodGet {
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Cache-Control", "no-store")
			fresh := a.codes.consume(r.URL.Query().Get("code"))
			if fresh {
				http.SetCookie(w, &http.Cookie{Name: loginCookie, Value: token, Path: "/", HttpOnly: true,
					Secure: strings.HasPrefix(consoleOrigin(r), "https://"), Expires: time.Now().AddDate(1, 0, 0)})
			}
			// A browser that is signed in may open a used address again.
			if fresh || signedIn(r) {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
		} else if signedIn(r) {
			a.serveSignedIn(w, r, identity, next)
			return
		}
		a.requireLogin(w, r)
	})
}
