package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type portalLoginState struct {
	Pending bool   `json:"pending"`
	Error   string `json:"error"`
}

var errPortalBusy = portalMessage("포털 로그인이 진행 중이다")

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
	language := lang.Current()
	var input struct{ Provider, Key string }
	if decodeConsole(data, &input) != nil {
		return nil, 400, errors.New(lang.Text(language, "포털 로그인 요청 형식 오류"))
	}
	session, ok := portalSessionPath(settingsDir(), input.Provider, input.Key)
	if !ok {
		return nil, 400, errInvalidAccount
	}
	release, err := lockPortalSession(ctx, session)
	if errors.Is(err, errPortalBusy) {
		return nil, 409, errors.New(lang.Text(language, "이미 로그인 창이 열려 있습니다"))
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
	if current, ok := portalSessionPath(settingsDir(), input.Provider, input.Key); !ok || current != session {
		return nil, 400, errInvalidAccount
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing || c.ctx.Err() != nil {
		return nil, 409, errors.New(lang.Text(language, "UI가 종료 중입니다"))
	}
	if c.portalLogins == nil {
		c.portalLogins = map[string]portalLoginState{}
	}
	c.portalLogins[input.Key] = portalLoginState{Pending: true}
	c.workWG.Add(1)
	c.signals.change(c.home, []string{"login"})
	admitted = true
	go c.runPortalLogin(input.Provider, input.Key, session, target, release)
	return consoleRow{}, 202, nil
}

func (c *consoleControl) runPortalLogin(provider, key, session string, target consoleTarget, release func() error) {
	language := lang.Current()
	defer c.workWG.Done()
	err := c.savePortalLogin(provider, key, session)
	if err == nil {
		// Reuse the manual query path; a stopped engine is not a login failure.
		_, code, queryErr := c.lifecycle(c.ctx, "/quota/refresh", target)
		if queryErr != nil && code != 409 {
			err = errors.New(lang.Text(language, "잔액 조회를 요청하지 못함"))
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

func (c *consoleControl) savePortalLogin(provider, key, session string) error {
	language := lang.Current()
	spec := portalProviders[provider]
	base := c.portalBase
	if base == "" {
		base = spec.base
	}
	profile := portalProfilePath(session)
	if os.MkdirAll(profile, 0700) != nil {
		return errBrowserProfile
	}
	if err := c.openLogin(c.ctx, profile, spec.login); err != nil {
		return portalBrowserError(err)
	}
	portal, err := c.readPortalLogin(provider, profile, spec.host)
	if err != nil {
		return portalBrowserError(err)
	}
	if err := spec.org(c, key, &portal, base); err != nil {
		if provider == "claude" && errors.Is(err, codex.ErrPortalLogin) {
			return errors.New(lang.Text(language, "Claude 키 조직에 로그인되지 않았습니다"))
		}
		if provider == "hive" && errors.Is(err, codex.ErrPortalLogin) {
			return errors.New(lang.Text(language, "Hive에 로그인되지 않았습니다"))
		}
		name, _ := codex.ProviderByID(provider)
		return fmt.Errorf(lang.Text(language, "%s 포털에 연결하지 못함"), name.Name)
	}
	if c.ctx.Err() != nil || writeConfigJSON(filepath.Dir(session), filepath.Base(session), &portal) != nil {
		return errPortalSessionWrite
	}
	return nil
}

func (c *consoleControl) readPortalLogin(provider, profile, host string) (codex.Portal, error) {
	if provider == "codex" {
		return c.readCodexSession(c.ctx, profile)
	}
	cookies, err := c.readCookies(c.ctx, profile)
	return codex.Portal{Cookies: portalCookies(cookies, host)}, err
}

func (c *consoleControl) hivePortalOrg(_ string, portal *codex.Portal, base string) error {
	return portal.HiveOrg(c.ctx, c.portalClient, base, c.now())
}

func (c *consoleControl) claudePortalOrg(key string, portal *codex.Portal, base string) error {
	org, err := c.portalKeyOrg("claude", key)
	if err != nil {
		return err
	}
	portal.Org = org
	_, err = portal.ClaudeBalance(c.ctx, c.portalClient, base, c.now())
	return err
}

func (c *consoleControl) codexPortalOrg(key string, portal *codex.Portal, base string) error {
	org, err := c.portalKeyOrg("codex", key)
	if err != nil {
		return err
	}
	if portal.Org != org {
		return codex.ErrPortalLogin
	}
	_, err = portal.CodexBalance(c.ctx, c.portalClient, base, c.now())
	return err
}

func (c *consoleControl) portalKeyOrg(provider, key string) (string, error) {
	_, n, _ := accountNumberFromKey(provider, key)
	auth, err := codex.LoadAuth(filepath.Join(settingsDir(), accountFileName(provider, n, ".json")))
	if err != nil {
		return "", err
	}
	opts := c.providerPreset(provider, auth)
	opts.NoRefresh, opts.Now = true, c.now
	return codex.NewClient(auth, opts).Organization(c.ctx)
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

func portalCookies(cookies []cdpCookie, host string) []codex.PortalCookie {
	var result []codex.PortalCookie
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
