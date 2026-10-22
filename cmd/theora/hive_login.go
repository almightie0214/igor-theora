package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type portalLoginState struct {
	Pending bool   `json:"pending"`
	Error   string `json:"error"`
}

var errPortalBusy = errors.New("포털 로그인이 진행 중이다")

func lockPortalSession(ctx context.Context, session string) (func() error, error) {
	wait, cancel := context.WithTimeout(ctx, portalLockWait)
	defer cancel()
	release, err := codex.LockFile(wait, portalLockPath(session))
	if err != nil {
		if wait.Err() != nil && ctx.Err() == nil {
			return nil, errPortalBusy
		}
		return nil, errPortalSessionWrite
	}
	return release, nil
}

func portalProfilePath(session string) string {
	return strings.TrimSuffix(session, ".portal.json") + ".browser"
}

func (c *consoleControl) portalLogin(ctx context.Context, data []byte, target consoleTarget) (row consoleRow, code int, err error) {
	var input struct{ Provider, Key string }
	if decodeConsole(data, &input) != nil {
		return nil, 400, errors.New("포털 로그인 요청 형식 오류")
	}
	session, ok := portalSessionPath(settingsDir(c.home), input.Provider, input.Key)
	if !ok {
		return nil, 400, errInvalidAccount
	}
	release, err := lockPortalSession(ctx, session)
	if errors.Is(err, errPortalBusy) {
		return nil, 409, errors.New("이미 로그인 창이 열려 있습니다")
	}
	if err != nil {
		return nil, 500, err
	}
	// Only an admitted job takes ownership; all refusals release the same lock.
	admitted := false
	defer func() {
		if !admitted && release() != nil {
			code, err = 500, errPortalSessionWrite
		}
	}()
	_, n, _ := accountNumberFromKey("hive", input.Key)
	auth, loadErr := codex.LoadAuth(filepath.Join(filepath.Dir(session), accountFileName("hive", n, ".json")))
	if loadErr != nil || auth.Provider != "hive" || !auth.IsAPIKey() {
		return nil, 400, errInvalidAccount
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.portalClosing || c.ctx.Err() != nil {
		return nil, 409, errors.New("UI가 종료 중입니다")
	}
	if c.portalLogins == nil {
		c.portalLogins = map[string]portalLoginState{}
	}
	c.portalLogins[input.Key] = portalLoginState{Pending: true}
	c.portalWG.Add(1)
	c.signals.change(c.home, []string{"login"})
	admitted = true
	go c.runPortalLogin(input.Key, session, target, release)
	return consoleRow{}, 202, nil
}

func (c *consoleControl) runPortalLogin(key, session string, target consoleTarget, release func() error) {
	defer c.portalWG.Done()
	err := c.savePortalLogin(session)
	if err == nil {
		// Reuse the manual query path; a stopped engine is not a login failure.
		_, code, queryErr := c.lifecycle(c.ctx, "/quota/refresh", target)
		if queryErr != nil && code != 409 {
			err = errors.New("Hive 잔액 조회를 요청하지 못함")
		}
	}
	c.mu.Lock()
	if release() != nil && err == nil {
		err = errPortalSessionWrite
	}
	state := portalLoginState{}
	if err != nil {
		state.Error = err.Error()
	}
	c.portalLogins[key] = state
	c.signals.change(c.home, []string{"login"})
	c.mu.Unlock()
	c.wakeEngine(c.home, target.Wake)
}

func (c *consoleControl) savePortalLogin(session string) error {
	profile := portalProfilePath(session)
	if os.MkdirAll(profile, 0700) != nil {
		return errBrowserProfile
	}
	if err := c.openLogin(c.ctx, profile, "https://portal.thehive.ai/"); err != nil {
		return portalBrowserError(err)
	}
	cookies, err := c.readCookies(c.ctx, profile)
	if err != nil {
		return portalBrowserError(err)
	}
	portal := codex.HivePortal{Cookies: portalCookies(cookies)}
	if err := portal.FindOrg(c.ctx, c.portalClient, c.portalBase, c.now()); err != nil {
		if errors.Is(err, codex.ErrPortalLogin) {
			return errors.New("Hive에 로그인되지 않았습니다")
		}
		return errors.New("Hive 포털에 연결하지 못함")
	}
	if c.ctx.Err() != nil || writeConfigJSON(filepath.Dir(session), filepath.Base(session), &portal) != nil {
		return errPortalSessionWrite
	}
	return nil
}

// Only known fixed browser errors may cross the UI boundary (§13).
func portalBrowserError(err error) error {
	for _, safe := range []error{errBrowserMissing, errBrowserNotStarted, errLoginTimeout, errBrowserPlatform, errBrowserProfile, errBrowserDebug} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	return errBrowserNotStarted
}

func portalCookies(cookies []cdpCookie) []codex.PortalCookie {
	var result []codex.PortalCookie
	const host = "portal-customer-api.thehive.ai"
	for _, cookie := range cookies {
		domain := strings.ToLower(cookie.Domain)
		domainCookie := strings.HasPrefix(domain, ".")
		domain = strings.TrimPrefix(domain, ".")
		matches := domain == host || domainCookie && strings.HasSuffix(host, "."+domain)
		if !matches {
			continue
		}
		next := codex.PortalCookie{Name: cookie.Name, Value: cookie.Value, Path: cookie.Path}
		if cookie.Expires > 0 {
			next.Expires = time.Unix(int64(cookie.Expires), 0)
		}
		result = append(result, next)
	}
	return result
}

func (c *consoleControl) joinPortalLogins() {
	// Serialize the last admission with Wait: an HTTP handler may still be exiting.
	c.mu.Lock()
	c.portalClosing = true
	c.mu.Unlock()
	c.portalWG.Wait()
}
