package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
)

func TestAgyAccountAPI(t *testing.T) {
	t.Run("lifecycle", checkAgyAPILifecycle)
	t.Run("busy", checkAgyAPIBusy)
	t.Run("identityFailure", checkAgyAPIIdentityFailure)
	t.Run("validation", checkAgyAPIValidation)
	t.Run("loginInProgress", checkAgyAPILogin)
	t.Run("providerStateRead", checkAgyAPIProviderStateRead)
	t.Run("language", checkAgyAPILanguage)
}

type agyAPIFixture struct {
	c       *consoleControl
	h       http.Handler
	f       *fakeAgySlot
	wake    chan struct{}
	changed <-chan struct{}
}

func newAgyAPI(t *testing.T) *agyAPIFixture {
	t.Helper()
	testHome(t)
	_, _, c, h := writeConsole(t)
	f := fakeAgyBoundary(t, secretsDir())
	seedAgy(t, f)
	c.agy = f.slot
	wake := make(chan struct{}, 10)
	c.wakeEngine = func(project, _ string) {
		if project != c.home {
			t.Error("wake did not target startup project")
		}
		wake <- struct{}{}
	}
	changed, unsubscribe, err := c.signals.subscribeChanges(c.home, []string{"login"})
	designOK(t, err)
	t.Cleanup(unsubscribe)
	return &agyAPIFixture{c, h, f, wake, changed}
}

func (a *agyAPIFixture) post(t *testing.T, path, body string, status int) consoleRow {
	t.Helper()
	out := consolePost(a.h, path, body)
	if out.Code != status {
		t.Fatalf("%s: status %d, want %d: %s", path, out.Code, status, out.Body)
	}
	for _, secret := range []string{"private-a", "private-b", "updated-a", `"blob"`, `"credential"`} {
		if strings.Contains(out.Body.String(), secret) || strings.Contains(out.Body.String(), base64.StdEncoding.EncodeToString([]byte(secret))) {
			t.Fatal("credential exposed in API response")
		}
	}
	if status == 200 {
		awaitSignal(t, a.wake)
		awaitSignal(t, a.changed)
	} else {
		select {
		case <-a.wake:
			t.Fatal("failed write woke engine")
		default:
		}
		select {
		case <-a.changed:
			t.Fatal("failed write sent login signal")
		default:
		}
	}
	var row consoleRow
	designOK(t, json.Unmarshal(out.Body.Bytes(), &row))
	return row
}

func agyAPIProvider(t *testing.T, slot *agySlot) consoleRow {
	t.Helper()
	rows, err := consoleProviderRowsWithSlot(slot)
	designOK(t, err)
	for _, row := range rows {
		if row["id"] == "agy" {
			return row
		}
	}
	t.Fatal("agy provider missing")
	return nil
}

func checkAgyAPILifecycle(t *testing.T) {
	a := newAgyAPI(t)
	f := a.f
	f.cred = agyCredential("a", "private-a")
	row := a.post(t, "/provider/cli/add", `{"provider":"agy"}`, 200)
	compareEqual(t, row, consoleRow{"command": "agy"})
	saved, err := f.slot.account("agy")
	designOK(t, err)
	if saved.Email != "a" || string(saved.Credential.Blob) != "private-a" || f.cred != nil {
		t.Fatal("add did not preserve a and clear the slot")
	}
	provider := agyAPIProvider(t, f.slot)
	if provider["accounts"] != true || provider["adding"] != true {
		t.Fatal("provider did not expose pending addition", provider)
	}
	row = a.post(t, "/provider/cli/adopt", `{"provider":"agy"}`, 409)
	compareEqual(t, row["error"], "아직 로그인되지 않았다")
	f.cred = agyCredential("b", "private-b")
	row = a.post(t, "/provider/cli/adopt", `{"provider":"agy"}`, 200)
	compareEqual(t, row, consoleRow{"key": "agy-2", "email": "b"})
	saved, err = f.slot.account("agy-2")
	designOK(t, err)
	if saved.Email != "b" || !reflect.DeepEqual(saved.Credential, f.cred) || agyAPIProvider(t, f.slot)["adding"] != false {
		t.Fatal("adopt did not preserve b or release addition")
	}
	a.post(t, "/provider/cli/add", `{"provider":"agy"}`, 200)
	f.cred = agyCredential("a", "updated-a")
	before := agyState(t, f)
	files := []agyAccount{saved}
	first, err := f.slot.account("agy")
	designOK(t, err)
	files = append(files, first)
	a.post(t, "/provider/cli/cancel", `{"provider":"agy"}`, 200)
	before.Adding = false
	compareEqual(t, agyState(t, f), before)
	compareEqual(t, f.cred, agyCredential("a", "updated-a"))
	for i, key := range []string{"agy-2", "agy"} {
		after, err := f.slot.account(key)
		designOK(t, err)
		compareEqual(t, after, files[i])
	}
	row = a.post(t, "/provider/cli/adopt", `{"provider":"agy"}`, 200)
	compareEqual(t, row, consoleRow{"key": "agy", "email": "a"})
	first, err = f.slot.account("agy")
	designOK(t, err)
	compareEqual(t, first.Credential, f.cred)
	compareEqual(t, accountFiles(secretsDir(), "agy"), []string{"agy", "agy-2"})
	checkAgyAPIOrderDisconnect(t, a)
}

func checkAgyAPIOrderDisconnect(t *testing.T, a *agyAPIFixture) {
	a.post(t, "/provider/order", `{"provider":"agy","accounts":["agy-2","agy"]}`, 200)
	doc, err := loadOrderDoc(secretsDir())
	designOK(t, err)
	compareEqual(t, doc["agy"], []string{"agy-2", "agy"})
	for _, keys := range []string{`["agy"]`, `["agy-2","agy-2"]`, `["agy","agy-3"]`, `["agy","claudecode"]`} {
		a.post(t, "/provider/order", `{"provider":"agy","accounts":`+keys+`}`, 400)
		after, err := loadOrderDoc(secretsDir())
		designOK(t, err)
		compareEqual(t, after, doc)
	}
	a.f.cred = agyCredential("b", "private-b")
	a.post(t, "/provider/cli/adopt", `{"provider":"agy"}`, 200)
	a.post(t, "/provider/disconnect", `{"provider":"agy","account":"agy-2"}`, 200)
	compareEqual(t, accountFiles(secretsDir(), "agy"), []string{"agy"})
	if a.f.cred != nil || agyState(t, a.f).Active != "" {
		t.Fatal("disconnect did not clear active slot")
	}
	doc, err = loadOrderDoc(secretsDir())
	designOK(t, err)
	compareEqual(t, doc["agy"], []string{"agy"})
}

func checkAgyAPIBusy(t *testing.T) {
	for _, mode := range []string{"holder", "externalProcess"} {
		t.Run(mode, func(t *testing.T) {
			a := newAgyAPI(t)
			seedAgy(t, a.f, "a", "b")
			release := agyAcquire(t, a.f, "agy-2")
			if mode == "externalProcess" {
				designOK(t, release())
				a.f.processes = true
			} else {
				defer func() { designOK(t, release()) }()
			}
			before := directorySnapshot(t, secretsDir())
			cred := a.f.cred
			row := a.post(t, "/provider/cli/add", `{"provider":"agy"}`, 409)
			compareEqual(t, row["error"], "agy 작업이 끝난 뒤 추가할 수 있다")
			a.post(t, "/provider/disconnect", `{"provider":"agy","account":"agy-2"}`, 409)
			assertSnapshot(t, secretsDir(), before)
			compareEqual(t, a.f.cred, cred)
		})
	}
}

func checkAgyAPIIdentityFailure(t *testing.T) {
	a := newAgyAPI(t)
	seedAgy(t, a.f, "a", "b")
	a.f.cred = agyCredential("a", "updated-a")
	a.f.queryErr = errAgyStatusUnavailable
	// Create the lock before snapshotting; failed identification must not change data.
	designOK(t, a.f.slot.locked(t.Context(), func(*agySlotState) error { return nil }))
	before := directorySnapshot(t, secretsDir())
	for _, request := range []struct{ path, body string }{
		{"/provider/cli/add", `{"provider":"agy"}`},
		{"/provider/cli/adopt", `{"provider":"agy"}`},
		{"/provider/disconnect", `{"provider":"agy","account":"agy-2"}`},
	} {
		row := a.post(t, request.path, request.body, 409)
		compareEqual(t, row["error"], errAgyStatusUnavailable.Error())
		assertSnapshot(t, secretsDir(), before)
		compareEqual(t, a.f.cred, agyCredential("a", "updated-a"))
	}
}

func checkAgyAPIValidation(t *testing.T) {
	for _, supported := range []bool{true, false} {
		t.Run(fmt.Sprint(supported), func(t *testing.T) {
			a := newAgyAPI(t)
			if !supported {
				a.c.agy = nil
			}
			compareEqual(t, agyAPIProvider(t, a.c.agy)["accounts"], supported)
			before := directorySnapshot(t, secretsDir())
			for _, path := range []string{"/provider/cli/add", "/provider/cli/adopt", "/provider/cli/cancel"} {
				for _, body := range []string{`{}`, `{"provider":"claudecode"}`, `{"provider":"codex"}`, `{"provider":"agy","blob":"invalid"}`} {
					a.post(t, path, body, 400)
				}
				if !supported {
					a.post(t, path, `{"provider":"agy"}`, 400)
				}
			}
			for _, account := range []string{"../agy", "agy-02", "claudecode"} {
				a.post(t, "/provider/disconnect", `{"provider":"agy","account":"`+account+`"}`, 400)
			}
			assertSnapshot(t, secretsDir(), before)
		})
	}
}

func checkAgyAPIProviderStateRead(t *testing.T) {
	for _, state := range []string{"missing", "malformed", "unreadable"} {
		t.Run(state, func(t *testing.T) {
			a := newAgyAPI(t)
			path := filepath.Join(secretsDir(), "agy-slot.json")
			switch state {
			case "malformed":
				writeTestFile(t, path, `{"adding":`)
			case "unreadable":
				designOK(t, os.Mkdir(path, 0700))
			}
			if state == "missing" {
				row := agyAPIProvider(t, a.c.agy)
				compareEqual(t, row["adding"], false)
				return
			}
			rows, err := consoleProviderRowsWithSlot(a.c.agy)
			if !errors.Is(err, errSlotIO) || rows != nil {
				t.Fatal("unknown slot state was published as a normal provider list", err)
			}
		})
	}
}

func checkAgyAPILanguage(t *testing.T) {
	for _, language := range lang.Languages() {
		t.Run(language.Code, func(t *testing.T) {
			a := newAgyAPI(t)
			home, err := os.UserHomeDir()
			designOK(t, err)
			designOK(t, lang.Save(home, language.Code))
			release := agyAcquire(t, a.f, "agy")
			defer func() { designOK(t, release()) }()
			for _, request := range []struct {
				path, provider, message string
				status                  int
			}{
				{"/provider/cli/add", "codex", "agy 계정 관리를 지원하지 않습니다", 400},
				{"/provider/cli/adopt", "agy", "아직 로그인되지 않았다", 409},
				{"/provider/cli/add", "agy", "agy 작업이 끝난 뒤 추가할 수 있다", 409},
			} {
				row := a.post(t, request.path, `{"provider":"`+request.provider+`"}`, request.status)
				want := request.message
				if language.Code != "ko" {
					want = lang.Table(language.Code)[request.message]
				}
				compareEqual(t, row["error"], want)
			}
		})
	}
}

func checkAgyAPILogin(t *testing.T) {
	a := newAgyAPI(t)
	seedAgy(t, a.f, "a", "b")
	a.c.login = true
	before := directorySnapshot(t, secretsDir())
	for _, request := range []struct{ path, body string }{
		{"/provider/cli/add", `{"provider":"agy"}`},
		{"/provider/cli/adopt", `{"provider":"agy"}`},
		{"/provider/cli/cancel", `{"provider":"agy"}`},
		{"/provider/disconnect", `{"provider":"agy","account":"agy-2"}`},
		{"/provider/order", `{"provider":"agy","accounts":["agy-2","agy"]}`},
	} {
		row := a.post(t, request.path, request.body, 409)
		compareEqual(t, row["error"], "로그인이 진행 중이다")
	}
	assertSnapshot(t, secretsDir(), before)
	compareEqual(t, a.f.cred, agyCredential("a", "private-a"))
}
