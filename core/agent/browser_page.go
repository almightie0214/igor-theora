package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/codex"
)

type browserPage struct {
	session              *browserSession
	mu                   sync.Mutex
	url                  string
	loaded               chan struct{}
	loader, loadedLoader string
	navigated            map[string]bool
	console              browserLog
	network              []browserNetwork
	dropped              int
	frame                string
	document             browserNetwork
}

type browserLog struct {
	lines          []string
	bytes, dropped int
}

func (b *browserLog) append(text string) {
	b.lines = append(b.lines, text)
	b.bytes += len(text) + 1
	for b.bytes > toolOutputLimit {
		n := len(b.lines[0]) + 1
		b.bytes -= n
		b.dropped += n
		b.lines[0] = ""
		b.lines = b.lines[1:]
	}
}

func (b *browserLog) read() string {
	text := fmt.Sprintf("dropped_bytes: %d\n", b.dropped) + strings.Join(b.lines, "\n")
	*b = browserLog{}
	return text
}

type browserNetwork struct {
	ID            string `json:"requestId"`
	Method        string `json:"method"`
	URL           string `json:"url"`
	Status        int    `json:"status"`
	Mime          string `json:"mime"`
	Failure       string `json:"failure,omitempty"`
	frame, loader string
	dirty         bool
}

func newBrowserPage(session *browserSession) *browserPage {
	p := &browserPage{session: session, url: "about:blank"}
	c := session.cdp
	c.mu.Lock()
	defer c.mu.Unlock()
	c.observe = p.event
	for _, event := range c.events {
		p.event(event)
	}
	c.events, c.eventBytes, c.dropped = nil, 0, 0
	return p
}

func (p *browserPage) currentURL() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.url
}

func (p *browserPage) event(e browserEvent) {
	if e.SessionID != p.session.id {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch e.Method {
	case "Page.loadEventFired":
		if p.loaded != nil {
			p.loadedLoader = p.loader
			select {
			case p.loaded <- struct{}{}:
			default:
			}
		}
	case "Page.frameNavigated":
		var data struct {
			Frame struct{ ID, URL, ParentID, LoaderID string }
		}
		if json.Unmarshal(e.Params, &data) == nil && data.Frame.ParentID == "" {
			p.url, p.frame, p.loader = data.Frame.URL, data.Frame.ID, data.Frame.LoaderID
			if p.navigated != nil {
				p.navigated[p.loader] = true
			}
		}
	case "Page.navigatedWithinDocument":
		var data struct{ FrameID, URL string }
		if json.Unmarshal(e.Params, &data) == nil && data.FrameID == p.frame {
			p.url = data.URL
		}
	case "Runtime.consoleAPICalled", "Runtime.exceptionThrown", "Log.entryAdded":
		p.console.append(e.Method + " " + string(e.Params))
	case "Network.requestWillBeSent", "Network.responseReceived", "Network.loadingFailed":
		p.networkEvent(e)
	}
}

func (p *browserPage) networkEvent(e browserEvent) {
	var data struct {
		RequestID, FrameID, LoaderID, ErrorText, Type string
		Request                                       struct{ Method, URL string }
		Response                                      struct {
			URL, MimeType string
			Status        int
		}
	}
	if json.Unmarshal(e.Params, &data) != nil || data.RequestID == "" {
		return
	}
	i := 0
	for i < len(p.network) && p.network[i].ID != data.RequestID {
		i++
	}
	if i == len(p.network) {
		p.network = append(p.network, browserNetwork{ID: data.RequestID})
	}
	n := &p.network[i]
	n.dirty = true
	switch e.Method {
	case "Network.requestWillBeSent":
		n.Method, n.URL, n.frame, n.loader = data.Request.Method, data.Request.URL, data.FrameID, data.LoaderID
		n.Status, n.Mime, n.Failure = 0, "", ""
	case "Network.responseReceived":
		n.URL, n.Status, n.Mime = data.Response.URL, data.Response.Status, data.Response.MimeType
		n.frame, n.loader = data.FrameID, data.LoaderID
		// Navigation status must survive eviction or consumption of the network log.
		if data.Type == "Document" && (p.frame == "" || p.frame == data.FrameID) {
			p.document = *n
		}
	case "Network.loadingFailed":
		n.Failure = data.ErrorText
	}
	p.trimNetwork()
}

func (p *browserPage) trimNetwork() {
	bytes := 0
	for _, entry := range p.network {
		bytes += len(jsonStringNetwork(entry)) + 1
	}
	for bytes > toolOutputLimit && len(p.network) > 0 {
		n := len(jsonStringNetwork(p.network[0])) + 1
		bytes -= n
		if p.network[0].dirty {
			p.dropped += n
		}
		p.network[0] = browserNetwork{}
		p.network = p.network[1:]
	}
}

func jsonStringNetwork(n browserNetwork) string {
	data, _ := json.Marshal(n)
	return string(data)
}

func (p *browserPage) readLog(network bool) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !network {
		return p.console.read()
	}
	out := fmt.Sprintf("dropped_bytes: %d\n", p.dropped)
	p.dropped = 0
	for i := range p.network {
		if p.network[i].dirty {
			out += jsonStringNetwork(p.network[i]) + "\n"
		}
		p.network[i].dirty = false
	}
	return out
}

func (p *browserPage) evaluate(ctx context.Context, expression string, value any) error {
	var reply struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails json.RawMessage
	}
	if err := p.session.call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true}, &reply); err != nil {
		return err
	}
	if len(reply.ExceptionDetails) > 0 && string(reply.ExceptionDetails) != "null" {
		return fmt.Errorf("JavaScript exception: %s", reply.ExceptionDetails)
	}
	if value == nil {
		return nil
	}
	if len(reply.Result.Value) == 0 {
		reply.Result.Value = json.RawMessage("null")
	}
	return json.Unmarshal(reply.Result.Value, value)
}

func (p *browserPage) open(ctx context.Context, target string) (string, error) {
	loaded := make(chan struct{}, 1)
	p.mu.Lock()
	p.loaded, p.loadedLoader, p.navigated = loaded, "", make(map[string]bool)
	p.mu.Unlock()
	defer func() { p.mu.Lock(); p.loaded, p.navigated = nil, nil; p.mu.Unlock() }()
	var nav struct{ LoaderID, ErrorText string }
	if err := p.session.call(ctx, "Page.navigate", map[string]any{"url": target}, &nav); err != nil {
		return "", err
	}
	if nav.ErrorText != "" {
		return "", errors.New(nav.ErrorText)
	}
	// Same-document navigation has no loader and does not emit a load event.
	if nav.LoaderID != "" {
		if err := p.waitLoaded(ctx, loaded, nav.LoaderID); err != nil {
			return "", err
		}
	}
	return p.describeNavigation(ctx)
}

func (p *browserPage) waitLoaded(ctx context.Context, loaded <-chan struct{}, loader string) error {
	for {
		select {
		case <-loaded:
			p.mu.Lock()
			// Anchor to the requested navigation, but a pre-load replacement
			// completes with the current document rather than the first loader.
			matched := p.navigated[loader] && p.loadedLoader != "" && p.loadedLoader == p.loader
			p.mu.Unlock()
			if matched {
				return nil
			}
		case <-ctx.Done():
			return ctx.Err()
		case <-p.session.cdp.done:
			return errors.New("browser disconnected during navigation")
		}
	}
}

func (p *browserPage) describeNavigation(ctx context.Context) (string, error) {
	var info struct {
		URL    string `json:"url"`
		Title  string `json:"title"`
		Status int    `json:"status"`
	}
	if err := p.evaluate(ctx, "({url:location.href,title:document.title})", &info); err != nil {
		return "", err
	}
	p.mu.Lock()
	p.url = info.URL
	if p.document.frame == p.frame && p.document.loader == p.loader {
		info.Status = p.document.Status
	}
	p.mu.Unlock()
	u, err := url.Parse(info.URL)
	if err != nil || !(u.Scheme == "http" || u.Scheme == "https" || info.URL == "about:blank") {
		resetErr := p.session.call(ctx, "Page.navigate", map[string]any{"url": "about:blank"}, nil)
		p.mu.Lock()
		p.url = "about:blank"
		p.mu.Unlock()
		return "", errors.Join(fmt.Errorf("%w: navigation ended outside http(s) or about:blank", errWebDenied), resetErr)
	}
	data, err := json.Marshal(info)
	return string(data), err
}

func (p *browserPage) action(ctx context.Context, spec Spec, a browserArgs) (string, batchStats, error) {
	var out string
	var err error
	switch a.Action {
	case "open":
		out, err = p.open(ctx, a.URL)
	case "click", "type":
		err = p.element(ctx, a)
		out = "ok"
	case "key":
		err = p.key(ctx, a.Key)
		out = "ok"
	case "eval":
		var value json.RawMessage
		err = p.evaluate(ctx, a.Expression, &value)
		out = string(value)
	case "text":
		selector := a.Selector
		if selector == "" {
			selector = "body"
		}
		err = p.evaluate(ctx, "(() => { const e=document.querySelector("+jsonString(selector)+"); if(!e) throw Error('element not found'); return e.innerText; })()", &out)
	case "console", "network":
		out = p.readLog(a.Action == "network")
	case "screenshot":
		return p.screenshot(ctx, spec, a)
	}
	return out, batchStats{}, err
}

func (p *browserPage) element(ctx context.Context, a browserArgs) error {
	var point *struct{ X, Y float64 }
	expression := "(() => { const e=document.querySelector(" + jsonString(a.Selector) + "); if(!e) throw Error('element not found'); e.scrollIntoView({block:'center',inline:'center'}); e.focus(); const r=e.getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}; })()"
	if err := p.evaluate(ctx, expression, &point); err != nil {
		return err
	}
	if point == nil {
		return errors.New("element not found")
	}
	if a.Action == "type" {
		return p.session.call(ctx, "Input.insertText", map[string]any{"text": a.Text}, nil)
	}
	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		if err := p.session.call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": kind, "x": point.X, "y": point.Y, "button": "left", "clickCount": 1}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (p *browserPage) key(ctx context.Context, key string) error {
	codes := map[string]int{"Enter": 13, "Tab": 9, "Escape": 27, "Backspace": 8, "ArrowUp": 38, "ArrowDown": 40, "ArrowLeft": 37, "ArrowRight": 39}
	for _, kind := range []string{"keyDown", "keyUp"} {
		params := map[string]any{"type": kind, "key": key, "windowsVirtualKeyCode": codes[key]}
		if key == "Enter" && kind == "keyDown" {
			params["text"] = "\r"
		}
		if err := p.session.call(ctx, "Input.dispatchKeyEvent", params, nil); err != nil {
			return err
		}
	}
	return nil
}

func (p *browserPage) screenshot(ctx context.Context, spec Spec, a browserArgs) (string, batchStats, error) {
	if a.Width != 0 || a.Height != 0 {
		width, height := a.Width, a.Height
		if width == 0 {
			width = 1440
		}
		if height == 0 {
			height = 900
		}
		if err := p.session.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}, nil); err != nil {
			return "", batchStats{}, err
		}
	}
	params := map[string]any{"format": "png", "captureBeyondViewport": a.Full}
	if a.Full {
		var metrics struct {
			CSSContentSize struct{ X, Y, Width, Height float64 }
		}
		if err := p.session.call(ctx, "Page.getLayoutMetrics", nil, &metrics); err != nil {
			return "", batchStats{}, err
		}
		size := metrics.CSSContentSize
		params["clip"] = map[string]any{"x": size.X, "y": size.Y, "width": size.Width, "height": size.Height, "scale": 1}
	}
	var result struct{ Data string }
	if err := p.session.call(ctx, "Page.captureScreenshot", params, &result); err != nil {
		return "", batchStats{}, err
	}
	data, err := base64.StdEncoding.DecodeString(result.Data)
	if err != nil {
		return "", batchStats{}, err
	}
	image := codex.Image{Mime: "image/png", Data: data}
	name, checked, err := spec.Look(ctx, LookRequest{Image: &image})
	if err != nil {
		return "", batchStats{}, err
	}
	return name, batchStats{look: &codex.Item{Kind: "message", Role: "user", Text: lookHead + name, Images: []codex.Image{checked}}}, nil
}
