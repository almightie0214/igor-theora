package browser

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// pageEvents are what the browser tells of a page. None of them waits for the browser.
var pageEvents = map[string]func(*Page, json.RawMessage){
	"Fetch.requestPaused": event(func(p *Page, e struct {
		Request string `json:"requestId"`
		Frame   string `json:"frameId"`
		What    struct {
			URL string `json:"url"`
		} `json:"request"`
	}) {
		if e.Frame == p.target && p.strays(e.What.URL) {
			p.halted, p.since.elsewhere = true, e.What.URL
			p.send("Fetch.failRequest", map[string]any{"requestId": e.Request, "errorReason": "Aborted"})
			return
		}
		p.send("Fetch.continueRequest", map[string]any{"requestId": e.Request})
	}),
	"Fetch.authRequired": event(func(p *Page, e struct {
		Request   string `json:"requestId"`
		Challenge struct {
			Source string `json:"source"`
		} `json:"authChallenge"`
	}) {
		answer := map[string]any{"response": "CancelAuth"}
		if e.Challenge.Source == "Proxy" {
			answer = map[string]any{"response": "ProvideCredentials", "username": "theora", "password": p.space.password}
		}
		p.send("Fetch.continueWithAuth", map[string]any{"requestId": e.Request, "authChallengeResponse": answer})
	}),
	"Network.requestWillBeSent": event(func(p *Page, e struct {
		Request string `json:"requestId"`
		Frame   string `json:"frameId"`
		Type    string `json:"type"`
		What    struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
	}) {
		if e.Type == "Document" && e.Frame == p.target {
			p.document, p.wanted, p.halted, p.before = e.Request, e.What.URL, false, len(p.faults)
			// The relay hears of what the new document does before this package hears that it is there, so its note goes now.
			p.state.Note = nil
			p.calls[e.Request] = e.What.Method + " " + e.What.URL
		} else if len(p.calls) < 1000 && !strings.HasSuffix(e.What.URL, "/favicon.ico") { // The browser asks for that by itself.
			p.calls[e.Request] = e.What.Method + " " + e.What.URL
		}
	}),
	"Network.responseReceived": event(func(p *Page, e struct {
		Request  string `json:"requestId"`
		Response struct {
			Status int `json:"status"`
		} `json:"response"`
	}) {
		if e.Request == p.document {
			p.status = e.Response.Status
		}
		if call := p.calls[e.Request]; call != "" && e.Response.Status >= 400 {
			p.fault(call+" "+strconv.Itoa(e.Response.Status), "")
		}
		delete(p.calls, e.Request)
	}),
	"Runtime.exceptionThrown": event(func(p *Page, e struct {
		What struct {
			Text  string `json:"text"`
			Error remote `json:"exception"`
			source
		} `json:"exceptionDetails"`
	}) {
		text := e.What.Error.String()
		if text == "" {
			text = e.What.Text
		}
		p.fault(firstLine(text), e.What.source.String())
	}),
	"Runtime.consoleAPICalled": event(func(p *Page, e struct {
		Type string   `json:"type"`
		Args []remote `json:"args"`
		source
	}) {
		if e.Type != "error" {
			return
		}
		words := []string{}
		for _, a := range e.Args {
			words = append(words, a.String())
		}
		p.fault(firstLine(strings.Join(words, " ")), e.source.String())
	}),
	"Network.loadingFailed": event(func(p *Page, e struct {
		Request string `json:"requestId"`
		Why     string `json:"errorText"`
		Ended   bool   `json:"canceled"` // a download, or the page went elsewhere
	}) {
		// That it shows an error instead of the page it does not always tell.
		if e.Request == p.document {
			if !e.Ended && !p.halted {
				p.state.Address, p.state.Failed = p.wanted, p.reason(p.wanted, e.Why)
			}
		} else if call := p.calls[e.Request]; call != "" && !e.Ended {
			p.fault(call+" "+strings.TrimPrefix(e.Why, "net::"), "")
			_, address, _ := strings.Cut(call, " ")
			if place, ok := p.refusal(address).(PlaceError); ok {
				p.blocked(place)
			}
		}
		delete(p.calls, e.Request)
	}),
	"Page.frameStartedLoading": loading(true),
	"Page.frameStoppedLoading": loading(false),
	"Page.frameNavigated": event(func(p *Page, e struct {
		Frame struct {
			ID     string `json:"id"`
			Loader string `json:"loaderId"`
			URL    string `json:"url"`
			Failed string `json:"unreachableUrl"`
		} `json:"frame"`
	}) {
		if e.Frame.ID != p.target {
			return
		}
		p.loader = e.Frame.Loader
		p.faults, p.before = p.faults[p.before:], 0
		if e.Frame.Failed == "" {
			p.state.Address, p.state.Failed = e.Frame.URL, nil
			p.mark()
		}
		go p.moved()
	}),
	"Page.navigatedWithinDocument": event(func(p *Page, e struct {
		Frame string `json:"frameId"`
		URL   string `json:"url"`
	}) {
		if e.Frame == p.target {
			p.state.Address = e.URL
			go p.moved()
			time.AfterFunc(time.Second/2, p.moved) // A page names itself after it moved.
		}
	}),
	"Page.domContentEventFired": event(func(p *Page, _ struct{}) { go p.moved() }),
	"Runtime.bindingCalled": event(func(p *Page, e struct {
		What string `json:"payload"`
	}) {
		if e.What == "title" {
			go p.moved()
		} else if p.used != nil {
			go p.used.field()
		}
	}),
	"Page.screencastFrame": event(func(p *Page, e struct {
		Data []byte `json:"data"`
		Page struct {
			Width  float64 `json:"deviceWidth"`
			Height float64 `json:"deviceHeight"`
			Scale  float64 `json:"pageScaleFactor"`
		} `json:"metadata"`
		Number int `json:"sessionId"`
	}) {
		f := &p.frames
		f.last, f.count, f.unmet = Frame{int(e.Page.Width), int(e.Page.Height), e.Data}, f.count+1, append(f.unmet, e.Number)
		f.scale = e.Page.Scale
		for _, v := range p.views {
			v.next()
		}
	}),
	"Page.javascriptDialogOpening": event(func(p *Page, e struct {
		URL     string `json:"url"` // of the frame that asks
		Message string `json:"message"`
		Type    string `json:"type"`
		Prompt  string `json:"defaultPrompt"`
	}) {
		by, err := url.Parse(e.URL)
		if q := (Question{e.Type, e.Message, e.Prompt, err == nil && Local(by.Hostname())}); !p.answered(q) {
			p.state.Asks = &q
		}
	}),
	"Page.javascriptDialogClosed": event(func(p *Page, e struct {
		Yes bool `json:"result"`
	}) {
		if !e.Yes && (p.state.Asks == nil || p.state.Asks.Kind == "beforeunload") {
			p.state.Loading = false // It stays where it was.
			go p.moved()
		}
		p.state.Asks = nil
	}),
	"Page.fileChooserOpened": event(func(p *Page, _ struct{}) { p.state.Note, p.since.kept = &Note{Why: errChooser}, errChooser }),
	"Page.downloadWillBegin": event(func(p *Page, e struct {
		URL string `json:"url"`
	}) {
		p.state.Note, p.since.kept = &Note{errDownload, e.URL}, errDownload
	}),
	"Inspector.targetCrashed": event(func(p *Page, _ struct{}) {
		p.state.Loading, p.state.Asks, p.state.Failed = false, nil, errDead
		p.down(errDead)
	}),
}

// event reads what the browser tells into e, and gives it to what changes the page.
func event[E any](act func(*Page, E)) func(*Page, json.RawMessage) {
	return func(p *Page, params json.RawMessage) {
		var e E
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.change(func() {
			act(p, e)
			p.state.Faults = len(p.faults)
		})
	}
}

func loading(on bool) func(*Page, json.RawMessage) {
	return event(func(p *Page, e struct {
		Frame string `json:"frameId"`
	}) {
		if e.Frame == p.target {
			if p.state.Loading = on; on {
				p.rise()
			}
			go p.moved()
		}
	})
}

// firstLine is what an error says, without the way to it.
func firstLine(text string) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	return cut(text, 300)
}

// refusal is why the relay did not get to an address the last time, nil if it did.
func (p *Page) refusal(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return ErrAddress
	}
	return p.space.why(net.JoinHostPort(u.Hostname(), strconv.Itoa(Port(u))))
}

// reason tells why the page at an address could not be shown.
func (p *Page) reason(address, why string) error {
	if err := p.refusal(address); err != nil {
		return err
	}
	return lang.Errorf("페이지를 읽지 못했습니다: %w", errors.New(strings.TrimPrefix(why, "net::")))
}
