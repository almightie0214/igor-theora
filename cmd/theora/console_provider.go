package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleProviderRoutes() []consoleRoute {
	return []consoleRoute{{path: "/settings/accounts", method: http.MethodGet, shell: true}}
}

func consoleProviderWriteRoutes() []consoleRoute {
	action := (*consoleControl).provider
	var routes []consoleRoute
	for _, path := range []string{"/provider/connect", "/provider/disconnect", "/provider/key", "/provider/order", "/provider/portal", "/provider/cli/add", "/provider/cli/adopt", "/provider/cli/cancel"} {
		routes = append(routes, consolePostRoute(path, false, false, consoleRouteBody{media: "application/json", limit: 64 * 1024}, action))
	}
	return routes
}

type consoleLoginError struct {
	Provider string    `json:"provider"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
}

func authPath(provider string) string {
	return filepath.Join(secretsDir(), provider+"-auth.json")
}

func (c *consoleControl) provider(ctx context.Context, path string, data []byte, target consoleTarget) (consoleRow, int, error) {
	if strings.HasPrefix(path, "/provider/cli/") {
		return c.providerCLI(ctx, path, data, target)
	}
	if path == "/provider/portal" {
		return c.portalLogin(ctx, data, target)
	}
	if path == "/provider/key" {
		return c.providerKey(ctx, data, target)
	}
	if path == "/provider/disconnect" {
		return c.disconnect(data, target)
	}
	if path == "/provider/order" {
		return c.order(data, target)
	}
	return c.providerConnect(ctx, data, target)
}

func (c *consoleControl) providerCLI(ctx context.Context, path string, data []byte, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Provider string `json:"provider"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Provider != "agy" || c.agy == nil {
		return nil, 400, errors.New(lang.Text(language, "agy 계정 관리를 지원하지 않습니다"))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing || c.ctx.Err() != nil {
		return nil, 409, errors.New(lang.Text(language, "UI가 종료 중입니다"))
	}
	if c.login {
		return nil, 409, errors.New(lang.Text(language, "로그인이 진행 중이다"))
	}
	row := consoleRow{}
	var err error
	switch path {
	case "/provider/cli/add":
		err = c.agy.add(ctx)
		if errors.Is(err, errSlotBusy) {
			err = &consoleAgyError{err, strings.ReplaceAll(err.Error(), errSlotBusy.Error(), "agy 작업이 끝난 뒤 추가할 수 있다")}
		}
		row["command"] = "agy"
	case "/provider/cli/adopt":
		var observed *agyObservation
		observed, err = c.agy.adopt(ctx)
		if err == nil {
			row["key"], row["email"] = observed.Key, observed.Email
		}
	case "/provider/cli/cancel":
		err = c.agy.cancel(ctx)
	default:
		return nil, 400, errors.New(lang.Text(language, "agy 계정 요청 형식 오류"))
	}
	if err != nil {
		return nil, 409, localizeAgyError(language, err)
	}
	c.signals.change(c.home, []string{"login"})
	c.wakeEngine(c.home, target.Wake)
	return row, 200, nil
}

type consoleAgyError struct {
	cause error
	text  string
}

func (e *consoleAgyError) Error() string { return e.text }
func (e *consoleAgyError) Unwrap() error { return e.cause }

// Translate known diagnostics within wrapped/joined errors without losing their
// additional details or the original error identities.
func localizeAgyError(language string, err error) error {
	return &consoleAgyError{err, localizeAgyText(language, err.Error())}
}

func localizeAgyText(language, text string) string {
	return strings.NewReplacer(
		"agy 저장 자격이 거절되었습니다. 추가로 다시 로그인하세요", lang.Text(language, "이 로그인이 더는 유효하지 않습니다. 추가로 다시 로그인하세요"),
		errAgyAcquire.Error(), lang.Text(language, "agy 로그인 칸을 사용할 수 없습니다"),
		errSlotBusy.Error(), lang.Text(language, "agy 로그인 칸 사용 중"),
		errAccountGone.Error(), lang.Text(language, "agy 계정 없음"),
		errSlotChanged.Error(), lang.Text(language, "agy 로그인 칸이 바뀌는 중"),
		errSlotIO.Error(), lang.Text(language, "agy 로그인 칸 자료를 읽거나 저장할 수 없습니다"),
		errAgyRejected.Error(), lang.Text(language, "agy 저장 자격이 거절되었습니다"),
		errAgyStatusUnavailable.Error(), lang.Text(language, "agy 사용량을 조회할 수 없습니다"),
		"agy 실행 중", lang.Text(language, "agy 실행 중"),
		"agy 계정 추가 중", lang.Text(language, "agy 계정 추가 중"),
		"agy 작업이 끝난 뒤 추가할 수 있다", lang.Text(language, "agy 작업이 끝난 뒤 추가할 수 있다"),
		"아직 로그인되지 않았다", lang.Text(language, "아직 로그인되지 않았다"),
		context.DeadlineExceeded.Error(), lang.Text(language, "조회 시간 초과"),
		context.Canceled.Error(), lang.Text(language, "조회 취소됨"),
		codex.ErrQuotaFormat.Error(), lang.Text(language, "agy 사용량 응답 형식 오류"),
	).Replace(text)
}

func (c *consoleControl) providerConnect(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Provider string `json:"provider"`
		Account  string `json:"account"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	p, ok := codex.ProviderByID(input.Provider)
	if !ok {
		return nil, 400, errors.New("provider must be one of " + strings.Join(accountProviders, ", "))
	}
	if !p.Login {
		return nil, 400, fmt.Errorf(lang.Text(language, "%s은 API 키로 연결한다"), p.Name)
	}
	if input.Account != "" {
		if _, err := subscriptionAccountPath(secretsDir(), input.Provider, input.Account); err != nil {
			return nil, 400, err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing || c.ctx.Err() != nil {
		return nil, 409, errors.New(lang.Text(language, "UI가 종료 중입니다"))
	}
	if c.login {
		return nil, 409, errors.New(lang.Text(language, "로그인이 진행 중이다"))
	}
	c.workWG.Add(1)
	c.login = true
	c.loginSeq++
	seq := c.loginSeq
	c.loginError = nil
	c.signals.change(c.home, []string{"login"})
	urls, done := make(chan string, 1), make(chan error, 1)
	go func() {
		defer c.workWG.Done()
		err := c.loginRun(c.ctx, p.ID, input.Account, c.home, loginURLWriter{urls})
		c.mu.Lock()
		c.login = false
		if err != nil {
			message := strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error())
			c.loginError = &consoleLoginError{Provider: p.ID, Message: message, At: c.now().UTC()}
		}
		c.mu.Unlock()
		if err == nil {
			c.wakeEngine(c.home, target.Wake)
		}
		c.signals.change(c.home, []string{"login"})
		done <- err
	}()
	// Do not hold the mutex across the login wait.
	c.mu.Unlock()
	defer c.mu.Lock()
	select {
	case output := <-urls:
		return loginResultRow(p.ID, output, seq), 200, nil
	case err := <-done:
		// Even a fast completion must return the URL/code already shown.
		select {
		case output := <-urls:
			return loginResultRow(p.ID, output, seq), 200, nil
		default:
			return consoleRow{"seq": seq}, statusForError(err), err
		}
	case <-ctx.Done():
		return nil, 500, ctx.Err()
	}
}

// Access is checked before save, and upstream bodies never reach the UI.
func (c *consoleControl) providerKey(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Provider, Key string
		WorkspaceID   json.RawMessage `json:"workspace_id"`
	}
	if decodeConsole(data, &input) != nil {
		return nil, 400, errors.New(lang.Text(language, "API 키 요청 형식 오류"))
	}
	p, ok := codex.ProviderByID(input.Provider)
	if !ok || !p.Key {
		return nil, 400, errors.New(lang.Text(language, "API 키 요청 형식 오류"))
	}
	if !p.ServiceAccount {
		input.Key = strings.TrimSpace(input.Key)
	}
	if !validProviderKey(p, input.Key) {
		return nil, 400, errors.New(lang.Text(language, "API 키 형식 오류"))
	}
	workspace := ""
	if len(input.WorkspaceID) > 0 {
		if input.Provider != "claude" {
			return nil, 400, fmt.Errorf(lang.Text(language, "%s은 워크스페이스 ID를 쓰지 않는다"), p.Name)
		}
		if err := json.Unmarshal(input.WorkspaceID, &workspace); err != nil {
			return nil, 400, errors.New(lang.Text(language, "워크스페이스 ID 형식 오류"))
		}
		workspace = strings.TrimSpace(workspace)
	}
	if workspace != "" && !regexp.MustCompile(`^wrkspc_[A-Za-z0-9]+$`).MatchString(workspace) {
		return nil, 400, errors.New(lang.Text(language, "워크스페이스 ID 형식 오류: Console의 Workspaces에서 wrkspc_로 시작하는 ID를 복사하세요"))
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if status, err := c.checkProviderKey(ctx, input.Provider, input.Key, workspace); err != nil {
		return nil, status, err
	}
	c.mu.Lock()
	err := addAccount(ctx, input.Provider, c.home, func(_ context.Context, temp string) error {
		fields := map[string]any{"provider": input.Provider, "api_key": input.Key}
		if p.ServiceAccount {
			delete(fields, "api_key")
			fields["service_account"] = json.RawMessage(input.Key)
		}
		if workspace != "" {
			fields["workspace_id"] = workspace
		}
		return writeConfigJSON(filepath.Dir(temp), filepath.Base(temp), fields)
	})
	c.mu.Unlock()
	if err != nil {
		return nil, 500, errors.New(lang.Text(language, "API 키 저장 실패"))
	}
	c.signals.change(c.home, []string{"login"}) // login is the snapshot signal: providers carry connected.
	c.wakeEngine(c.home, target.Wake)
	return consoleRow{}, 200, nil
}

func validProviderKey(provider codex.Provider, key string) bool {
	if provider.ServiceAccount {
		return codex.ValidateServiceAccount([]byte(key)) == nil
	}
	n := utf8.RuneCountInString(key)
	return n >= 20 && n <= 512 && strings.IndexFunc(key, unicode.IsSpace) < 0
}

func (c *consoleControl) checkProviderKey(ctx context.Context, provider, key, workspace string) (int, error) {
	language := lang.Current()
	auth := &codex.Auth{Provider: provider, APIKey: key, WorkspaceID: workspace}
	if p, _ := codex.ProviderByID(provider); p.ServiceAccount {
		auth.APIKey, auth.ServiceAccount = "", json.RawMessage(key)
	}
	err := codex.NewClient(auth, c.providerPreset(provider, auth)).CheckAccess(ctx)
	if err == nil {
		return 200, nil
	}
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &rejected) {
		p, _ := codex.ProviderByID(provider)
		return providerKeyRejection(p.Name, rejected.Status, rejected.Body)
	}
	return 502, errors.New(lang.Text(language, "API 키 연결 실패"))
}

func loginResultRow(provider, output string, seq uint64) consoleRow {
	row := loginURLRow(provider, output)
	row["seq"] = seq
	return row
}

func loginURLRow(provider, output string) consoleRow {
	lines := strings.SplitN(output, "\n", 2)
	result := consoleRow{"url": lines[0]}
	if provider == "xai" && len(lines) == 2 {
		result["code"] = lines[1]
	}
	return result
}

type loginURLWriter struct{ urls chan string }

func (w loginURLWriter) Write(data []byte) (int, error) {
	select {
	case w.urls <- strings.TrimSpace(string(data)):
	default:
	}
	return len(data), nil
}

func statusForError(err error) int {
	if err != nil {
		return 500
	}
	return 200
}
