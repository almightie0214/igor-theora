package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type judgeAuthWire struct {
	sent, final  chan string
	release      chan struct{}
	exchanges    chan struct{}
	tokenRefused bool
	success      bool
	reported     bool
}

func (s *judgeAuthWire) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		s.exchanges <- struct{}{}
		if s.tokenRefused {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		return
	}
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.sent <- key
	if key == "new-access" {
		s.final <- key
		select {
		case <-s.release:
		case <-r.Context().Done():
			return
		}
	}
	if key == "later-access" || key == "new-access" && s.success {
		usage := ""
		if s.reported {
			usage = `,"usage":{"input_tokens":7,"output_tokens":4}`
		}
		fmt.Fprintf(w, "event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"{\\\"q\\\":0.6}\"}]}}\n\nevent: response.completed\ndata: {\"response\":{\"status\":\"completed\"%s}}\n\n", usage)
		return
	}
	w.WriteHeader(401)
	fmt.Fprint(w, `{"error":{"message":"model unauthorized"}}`)
}

func newJudgeAuth(t *testing.T, expired, tokenRefused bool) (liveJudge, *judgeAuthWire) {
	s := &judgeAuthWire{sent: make(chan string, 8), final: make(chan string, 1), release: make(chan struct{}), exchanges: make(chan struct{}, 4), tokenRefused: tokenRefused}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	p := newAccountProvider(t, "codex", server.URL)
	expires := p.now().Add(time.Hour)
	if expired {
		expires = p.now().Add(-time.Minute)
	}
	file := p.files["codex"]
	writeProviderLogin(t, file.path, "codex", "old", expires, p.now().Add(time.Second))
	_, err := p.loadClient("codex", file)
	designOK(t, err)
	switchClient(p, "codex", server.URL, nil)
	return liveJudge{dir: p.dir, settings: &config.Judge{Provider: "codex", Model: "cheap"}, provider: p}, s
}

type judgeAuthCase struct {
	name                        string
	expired, late, tokenRefused bool
	success                     bool
	reported                    bool
}

func caseChatJudgeCredentials(t *testing.T) {
	for _, row := range []judgeAuthCase{
		{name: "expires", expired: true}, {name: "first 401"}, {name: "new login in flight", late: true}, {name: "token refused", expired: true, tokenRefused: true},
		{name: "refresh success", success: true, reported: true}, {name: "refresh success without usage", success: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			j, wire := newJudgeAuth(t, row.expired, row.tokenRefused)
			wire.success, wire.reported = row.success, row.reported
			frozen, _ := j.Snapshot()
			admitted := j.Revision()
			ctx, cancel := context.WithCancel(contractContext(t))
			result := make(chan struct {
				usage []codex.RequestUsage
				err   error
			}, 1)
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				_, usage, err := frozen.Nouls(ctx, "s", []codex.JudgeQuestion{{ID: "q"}})
				result <- struct {
					usage []codex.RequestUsage
					err   error
				}{usage, err}
			}()
			t.Cleanup(func() { cancel(); awaitSignal(t, finished) })
			release := sync.OnceFunc(func() { close(wire.release) })
			t.Cleanup(release)
			if !row.tokenRefused {
				select {
				case <-wire.final:
				case <-ctx.Done():
					t.Fatal("refreshed request did not arrive")
				}
				if row.late {
					file := j.provider.files["codex"]
					writeProviderLogin(t, file.path, "codex", "later", j.provider.now().Add(time.Hour), j.provider.now().Add(2*time.Second))
					designOK(t, file.auth.Reload())
				}
				release()
			}
			var got struct {
				usage []codex.RequestUsage
				err   error
			}
			select {
			case got = <-result:
			case <-ctx.Done():
				t.Fatal("judge did not finish")
			}
			checkJudgeAuthUsage(t, wire, got.usage, got.err, row)
			if !row.success {
				checkJudgeAuthError(t, j, wire, got.err, admitted, row)
			}
			if row.late {
				answers, _, err := j.Nouls(ctx, "s", []codex.JudgeQuestion{{ID: "q"}})
				if err != nil || answers["q"] != .6 {
					t.Fatal("new login unusable", answers, err)
				}
			}
		})
	}
}

func checkJudgeAuthUsage(t *testing.T, wire *judgeAuthWire, usage []codex.RequestUsage, err error, row judgeAuthCase) {
	t.Helper()
	if !row.success {
		if len(usage) != 0 {
			t.Fatal("response-less failure recorded usage", usage)
		}
		return
	}
	want := codex.Usage{}
	if row.reported {
		want = codex.Usage{Input: 7, Output: 4, Known: codex.UsageKnown{Input: true, Output: true}}
	}
	if err != nil || !reflect.DeepEqual(usage, []codex.RequestUsage{{Model: "cheap", Usage: want}}) || len(wire.sent) != 2 || len(wire.exchanges) != 1 {
		t.Fatal("refresh response facts", usage, err, len(wire.sent), len(wire.exchanges))
	}
}

func checkJudgeAuthError(t *testing.T, j liveJudge, wire *judgeAuthWire, err error, admitted string, row judgeAuthCase) {
	var rejected *codex.ErrProviderRejected
	var keyed interface{ KeyRevision() string }
	wantStatus := 401
	if row.tokenRefused {
		wantStatus = 400
	}
	if !errors.As(err, &rejected) || rejected.Status != wantStatus || !errors.As(err, &keyed) {
		t.Fatal("missing credential rejection identity", err)
	}
	if row.tokenRefused {
		if keyed.KeyRevision() != admitted || len(wire.sent) != 0 {
			t.Fatal("token endpoint lost the exchanged credential revision", err)
		}
		return
	}
	want := judgeIdentity(j.settings, keyRevision("\x00new-access\x00new-refresh"))
	if keyed.KeyRevision() != want || keyed.KeyRevision() == admitted || (keyed.KeyRevision() == j.Revision()) == row.late {
		t.Fatal("401 did not identify its actual sender", err)
	}
	if len(wire.sent) != 2-boolCount(row.expired) || len(wire.exchanges) != 1 {
		t.Fatal("unexpected refresh/model requests", len(wire.sent), len(wire.exchanges))
	}
}
