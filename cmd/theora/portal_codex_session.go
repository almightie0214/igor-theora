package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

const codexPortalLogin = "https://platform.openai.com/settings/organization/billing/overview"
const codexPortalCredits = codex.CodexPortalBase + "/v1/dashboard/billing/credit_grants"

func readCodexSession(ctx context.Context, profile string) (portal codex.Portal, err error) {
	err = headlessDevTools(ctx, profile, func(ctx context.Context, port, _ string) error {
		target, err := codexPage(ctx, port)
		if err != nil {
			return err
		}
		return withDevTools(ctx, port, target, func(writer io.Writer, reader *bufio.Reader) error {
			if err := writeMaskedText(writer, `{"id":1,"method":"Network.enable"}`); err != nil {
				return err
			}
			portal, err = readCodexRequests(writer, reader)
			return err
		})
	})
	if err != nil {
		return codex.Portal{}, err
	}
	return portal, nil
}

// A page socket must belong to this browser's loopback port, not an address supplied by a site.
func codexPage(ctx context.Context, port string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://127.0.0.1:"+port+"/json/new?about:blank", nil)
	if err != nil {
		return "", errBrowserDebug
	}
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", errBrowserDebug
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, devToolsFrameLimit+1))
	var page struct {
		Address string `json:"webSocketDebuggerUrl"`
	}
	if err != nil || resp.StatusCode != http.StatusOK || len(data) > devToolsFrameLimit || json.Unmarshal(data, &page) != nil {
		return "", errBrowserDebug
	}
	return codexPageTarget(page.Address, port)
}

func codexPageTarget(address, port string) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", errBrowserDebug
	}
	loopback := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"
	if u.Scheme != "ws" || !loopback || u.Port() != port || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/devtools/page/") || !devToolsTarget(u.EscapedPath()) {
		return "", errBrowserDebug
	}
	return u.EscapedPath(), nil
}

type codexRequest struct {
	request, extra, response bool
	invalid                  bool
	auth, org                string
}

type codexNetworkEvent struct {
	ID     int             `json:"id"`
	Error  json.RawMessage `json:"error"`
	Method string          `json:"method"`
	Params struct {
		RequestID string            `json:"requestId"`
		Headers   map[string]string `json:"headers"`
		Redirect  json.RawMessage   `json:"redirectResponse"`
		Request   struct {
			URL, Method string
			Headers     map[string]string
		} `json:"request"`
		Response struct {
			URL    string  `json:"url"`
			Status float64 `json:"status"`
		} `json:"response"`
	} `json:"params"`
}

func readCodexRequests(writer io.Writer, reader *bufio.Reader) (codex.Portal, error) {
	requests := map[string]*codexRequest{}
	for {
		payload, err := readTextFrame(reader)
		if err != nil {
			return codex.Portal{}, errBrowserDebug
		}
		var event codexNetworkEvent
		if json.Unmarshal(payload, &event) != nil || len(event.Error) != 0 {
			return codex.Portal{}, errBrowserDebug
		}
		if event.ID == 1 {
			if err := writeMaskedText(writer, `{"id":2,"method":"Page.navigate","params":{"url":"`+codexPortalLogin+`"}}`); err != nil {
				return codex.Portal{}, err
			}
		}
		if event.Params.RequestID == "" {
			continue
		}
		id := event.Params.RequestID
		seen := requests[id]
		if seen == nil {
			seen = &codexRequest{}
			requests[id] = seen
		}
		seen.observe(event)
		if seen.invalid || !seen.request || !seen.extra || !seen.response {
			continue
		}
		return seen.portal()
	}
}

func (seen *codexRequest) portal() (codex.Portal, error) {
	scheme, key, ok := strings.Cut(seen.auth, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || key == "" || seen.org == "" {
		return codex.Portal{}, errBrowserDebug
	}
	if strings.TrimSpace(seen.org) != seen.org || strings.ContainsAny(seen.org+key, "\t\r\n") || strings.Contains(key, " ") {
		return codex.Portal{}, errBrowserDebug
	}
	return codex.Portal{Org: seen.org, SessionKey: key}, nil
}

// All three events are required so an earlier response cannot bypass extra-header conflicts.
func (seen *codexRequest) observe(event codexNetworkEvent) {
	p := event.Params
	switch event.Method {
	case "Network.requestWillBeSent":
		if seen.request || len(p.Redirect) != 0 || p.Request.URL != codexPortalCredits || p.Request.Method != http.MethodGet {
			seen.invalid = true
		}
		seen.request = true
		seen.headers(p.Request.Headers)
	case "Network.requestWillBeSentExtraInfo":
		seen.extra = true
		seen.headers(p.Headers)
	case "Network.responseReceived":
		if seen.response || p.Response.URL != codexPortalCredits || p.Response.Status < 200 || p.Response.Status >= 300 {
			seen.invalid = true
		}
		seen.response = true
	case "Network.loadingFailed":
		seen.invalid = true
	}
}

func (seen *codexRequest) headers(headers map[string]string) {
	for name, value := range headers {
		var field *string
		switch {
		case strings.EqualFold(name, "Authorization"):
			field = &seen.auth
		case strings.EqualFold(name, "OpenAI-Organization"):
			field = &seen.org
		default:
			continue
		}
		if value == "" || *field != "" && *field != value {
			seen.invalid = true
		}
		*field = value
	}
}
