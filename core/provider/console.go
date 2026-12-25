package provider

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// A Claude Console login only reads the API balance of its organizations; it never answers model calls,
// so it stays outside the provider accounts and their order.
type ConsoleLogin struct {
	ID            string                `json:"id"`
	Organizations []claude.Organization `json:"organizations"`
	AddedAt       time.Time             `json:"added_at"`
}

type consoleRecord struct {
	ConsoleLogin
	Session string `json:"session_key"`
}

type consoleDoc struct {
	Logins []consoleRecord `json:"logins"`
}

const consoleFile = "anthropic-console.json"

var ErrConsoleNoAPI = lang.Errorf("이 Claude Console 로그인에는 API 조직이 없습니다")

func readConsole(dir string) ([]consoleRecord, error) {
	var doc consoleDoc
	_, err := fileio.ReadJSON(filepath.Join(dir, consoleFile), &doc, true)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, lang.Errorf("Claude Console 로그인 파일을 읽을 수 없습니다 · %w", err)
	}
	return doc.Logins, nil
}

// ConsoleLogins lists the console logins without their session cookies.
func ConsoleLogins(dir string) ([]ConsoleLogin, error) {
	records, err := readConsole(dir)
	list := []ConsoleLogin{}
	for _, r := range records {
		list = append(list, r.ConsoleLogin)
	}
	return list, err
}

// RegisterConsole keeps a console session after checking which API organizations it sees;
// an earlier login that sees any of them is replaced, since one organization needs one session.
func RegisterConsole(ctx context.Context, dir string, client *http.Client, session string) (ConsoleLogin, error) {
	session = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(session), claude.ConsoleCookie+"="))
	if session == "" {
		return ConsoleLogin{}, ErrEmptyKey
	}
	if client == nil {
		client = codex.NewHTTPClient(60 * time.Second)
	}
	orgs, err := claude.Organizations(ctx, client, session)
	if err != nil {
		return ConsoleLogin{}, err
	}
	if len(orgs) == 0 {
		return ConsoleLogin{}, ErrConsoleNoAPI
	}
	login := ConsoleLogin{ID: strings.ToLower(rand.Text()[:10]), Organizations: orgs, AddedAt: time.Now().UTC()}
	err = editConsole(ctx, dir, func(records []consoleRecord) ([]consoleRecord, error) {
		records = slices.DeleteFunc(records, func(r consoleRecord) bool {
			return slices.ContainsFunc(r.Organizations, func(o claude.Organization) bool {
				return slices.ContainsFunc(orgs, func(n claude.Organization) bool { return n.UUID == o.UUID })
			})
		})
		return append(records, consoleRecord{ConsoleLogin: login, Session: session}), nil
	})
	return login, err
}

func RemoveConsole(ctx context.Context, dir, id string) error {
	return editConsole(ctx, dir, func(records []consoleRecord) ([]consoleRecord, error) {
		i := slices.IndexFunc(records, func(r consoleRecord) bool { return r.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("%w: %s", ErrNoAccount, id)
		}
		return slices.Delete(records, i, i+1), nil
	})
}

func editConsole(ctx context.Context, dir string, edit func([]consoleRecord) ([]consoleRecord, error)) (err error) {
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	release, err := fileio.LockFile(ctx, filepath.Join(dir, "accounts.lock"), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	records, err := readConsole(dir)
	if err != nil {
		return err
	}
	records, err = edit(records)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, consoleFile)
	if len(records) == 0 {
		return os.Remove(path)
	}
	data, err := json.Marshal(consoleDoc{Logins: records})
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, append(data, '\n'), 0600)
}

// shownError is safe to show: it names what failed without carrying a cookie or key.
type shownError struct{ cause error }

func (e *shownError) Error() string { return e.cause.Error() }
func (e *shownError) Unwrap() error { return e.cause }

// Keep the key's organization even if its console session needs to be renewed.
func anthropicQuota(ctx context.Context, c *codex.Client, client *http.Client, records []consoleRecord) (codex.Quota, error) {
	org, err := c.AccountHeader(ctx, claude.OrganizationHeader)
	if err != nil {
		return codex.Quota{}, err
	}
	if org == "" {
		return codex.Quota{}, &shownError{lang.Errorf("API 응답에 조직 ID가 없어 잔액을 조회할 수 없습니다")}
	}
	q := codex.Quota{OrganizationID: org}
	for _, r := range records {
		if !slices.ContainsFunc(r.Organizations, func(o claude.Organization) bool { return o.UUID == org }) {
			continue
		}
		q.Credits, err = claude.Credits(ctx, client, r.Session, org)
		if err != nil {
			if ctx.Err() != nil {
				return codex.Quota{}, ctx.Err()
			}
			return q, &shownError{err}
		}
		return q, nil
	}
	return q, &shownError{lang.Errorf("이 API 키의 조직과 연결된 Claude Console 로그인이 없습니다")}
}
