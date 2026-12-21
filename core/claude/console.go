package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// The Claude Console has no public balance API; these are the endpoints its own pages call with the login cookie.
const ConsoleURL = "https://platform.claude.com"

// OrganizationHeader names, on every API response, the organization the key belongs to.
const OrganizationHeader = "anthropic-organization-id"

// ConsoleCookie is the console login cookie these endpoints accept.
const ConsoleCookie = "sessionKey"

var ErrConsoleSession = errors.New("Claude Console 로그인이 만료되었거나 거부되었습니다 · 콘솔 로그인을 다시 하세요")

var errForbidden = errors.New("forbidden")

type Organization struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// Organizations lists the API organizations a console login can see; chat-only organizations have no API balance.
func Organizations(ctx context.Context, client *http.Client, session string) ([]Organization, error) {
	var all []struct {
		Organization
		Capabilities []string `json:"capabilities"`
	}
	err := consoleGet(ctx, client, session, "/api/organizations", &all)
	if errors.Is(err, errForbidden) {
		return nil, ErrConsoleSession
	}
	if err != nil {
		return nil, err
	}
	var orgs []Organization
	for _, o := range all {
		if o.UUID != "" && slices.Contains(o.Capabilities, "api") {
			orgs = append(orgs, o.Organization)
		}
	}
	return orgs, nil
}

// Credits reads an organization's prepaid credit balance in dollars.
func Credits(ctx context.Context, client *http.Client, session, org string) (string, error) {
	var body struct {
		Amount  *float64 `json:"amount"`
		Balance struct {
			Credits struct {
				Exponent *int `json:"exponent"`
			} `json:"credits"`
		} `json:"balance"`
	}
	err := consoleGet(ctx, client, session, "/api/organizations/"+url.PathEscape(org)+"/prepaid/credits", &body)
	if errors.Is(err, errForbidden) {
		return "", errors.New("이 콘솔 로그인은 조직의 결제 정보를 볼 권한이 없습니다")
	}
	if err != nil {
		return "", err
	}
	exponent := 2
	if e := body.Balance.Credits.Exponent; e != nil {
		exponent = *e
	}
	if body.Amount == nil || exponent < 0 || exponent > 4 {
		return "", errors.New("Claude Console 잔액 응답 형식을 읽을 수 없습니다")
	}
	return "$" + strconv.FormatFloat(*body.Amount/math.Pow10(exponent), 'f', 2, 64), nil
}

func consoleGet(ctx context.Context, client *http.Client, session, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ConsoleURL+path, nil)
	if err != nil {
		return err
	}
	req.AddCookie(&http.Cookie{Name: ConsoleCookie, Value: session})
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Transport errors repeat the request, which carries the cookie.
		return errors.New("Claude Console에 연결할 수 없습니다")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden && bytes.Contains(data, []byte(`"account_session_invalid"`)):
		return ErrConsoleSession
	case resp.StatusCode == http.StatusForbidden:
		return errForbidden
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("Claude Console 조회 거부됨 · HTTP %d", resp.StatusCode)
	case err != nil:
		return errors.New("Claude Console 응답을 읽을 수 없습니다")
	case json.Unmarshal(data, into) != nil:
		return errors.New("Claude Console 응답 형식을 읽을 수 없습니다")
	}
	return nil
}
