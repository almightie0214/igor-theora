package bridge

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

type loginFixture struct {
	begins  int
	cancels int
}

func (f *loginFixture) Begin(context.Context, studio.AccountID, uint64) (studio.OAuthLogin, error) {
	f.begins++
	return studio.OAuthLogin{ID: "attempt", URL: "https://auth.openai.com/oauth/authorize?state=private"}, nil
}
func (*loginFixture) Status(id string) studio.OAuthAttemptStatus {
	return studio.OAuthAttemptStatus{ID: id, State: "waiting"}
}
func (f *loginFixture) Cancel(id string) studio.OAuthAttemptStatus {
	f.cancels++
	return studio.OAuthAttemptStatus{ID: id, State: "cancelled"}
}
func (*loginFixture) Close() {}

func TestOperatorCommandSecurity(t *testing.T) {
	f := &loginFixture{}
	h, token, err := newOperatorCommands(nil, f, "http://127.0.0.1:8000")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	call := func(body, auth, origin, query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8000/operator/accounts"+query, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+auth)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	begin := `{"RequestID":"one","Action":"begin","Account":"account-1","Revision":1}`
	t.Run("unauthorized", func(t *testing.T) {
		for _, args := range [][3]string{{"wrong", "http://127.0.0.1:8000", ""}, {token, "https://evil.example", ""}, {token, "http://127.0.0.1:8000", "?token=secret"}} {
			if w := call(begin, args[0], args[1], args[2]); w.Code < 400 {
				t.Fatal(w)
			}
		}
		if f.begins != 0 {
			t.Fatal("unauthorized side effect")
		}
	})
	w := call(begin, token, "http://127.0.0.1:8000", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "https://auth.openai.com/oauth/authorize") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w)
	}
	if w = call(begin, token, "http://127.0.0.1:8000", ""); w.Code != 409 || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w)
	}
	if f.begins != 1 {
		t.Fatal("repeated login")
	}
	for _, action := range []string{"status", "cancel"} {
		w = call(`{"RequestID":"foreign-`+action+`","Action":"`+action+`","Attempt":"foreign"}`, token, "http://127.0.0.1:8000", "")
		if w.Code != 404 {
			t.Fatal(w)
		}
	}
	w = call(`{"RequestID":"status","Action":"status","Attempt":"attempt"}`, token, "http://127.0.0.1:8000", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w)
	}
	w = call(`{"RequestID":"cancel","Action":"cancel","Attempt":"attempt"}`, token, "http://127.0.0.1:8000", "")
	if w.Code != 200 || f.cancels != 1 {
		t.Fatal(w)
	}
	h.Close()
	if w = call(begin, token, "http://127.0.0.1:8000", ""); w.Code < 400 {
		t.Fatal("closed session accepted")
	}
}
