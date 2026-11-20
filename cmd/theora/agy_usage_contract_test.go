package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestAgyUsage(t *testing.T) {
	t.Run("windows", checkAgyUsageWindows)
	t.Run("refresh", checkAgyUsageRefresh)
	t.Run("holderRace", checkAgyUsageHolderRace)
	t.Run("quotaSwitch", checkAgyUsageSwitch)
	t.Run("rejected", checkAgyUsageRejected)
	for _, mode := range []string{"exit1", "timeout", "format"} {
		t.Run(mode, func(t *testing.T) { checkAgyUsageOutage(t, mode) })
	}
	t.Run("inactive", checkAgyUsageInactive)
	t.Run("api", checkAgyUsageAPI)
}

type agyUsageFixture struct {
	p         *fileProvider
	f         *fakeAgySlot
	calls     int
	remaining int
	mode      string
	now       time.Time
	failTurn  bool
	turns     []string
}

func newAgyUsageFixture(t *testing.T) *agyUsageFixture {
	t.Helper()
	p, slot := newAgyFixture(t)
	f := &agyUsageFixture{p: p, f: slot, remaining: 80, now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	p.now = func() time.Time { return f.now }
	slot.slot.identify = func(ctx context.Context) (string, codex.Quota, error) {
		if f.mode == "timeout" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, time.Unix(0, 0))
			defer cancel()
		}
		return agyStatus(ctx, f.start(t))
	}
	p.cli["agy"].StartAgent = func(ctx context.Context, dir string, argv, env []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		user := slot.cred.User
		f.turns = append(f.turns, user)
		if f.failTurn && user == "a" {
			return nil, nil, nil, errors.New("fake turn failure")
		}
		return agyTurnPeer(t, slot, user, nil)(ctx, dir, argv, env)
	}
	return f
}

func (f *agyUsageFixture) start(t *testing.T) agyStatusStart {
	return func(ctx context.Context, dir string, argv []string) (io.ReadCloser, func() (int, error), error) {
		f.calls++
		if !slices.Equal(argv, []string{"agy", "-p", "/usage", "--log-file", filepath.Join(dir, "agy.log")}) {
			t.Fatal("unexpected usage argv", argv)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 30*time.Second {
			t.Fatal("usage query is not bounded")
		}
		log := "OAuth: authenticated successfully as " + f.f.cred.User + "\n"
		code := 0
		if f.mode == "rejected" {
			log, code = "Print mode: silent auth failed\ninvalid_grant\n", 1
		} else if f.mode == "exit1" {
			code = 1
		}
		designOK(t, os.WriteFile(argv[4], []byte(log), 0600))
		text := fmt.Sprintf("Gemini Models\tWeekly Limit Remaining\t%d%%\t2099-01-01T00:00:00Z\n", f.remaining) +
			"Gemini Models\tFive Hour Limit Remaining\t90%\t2099-01-01T00:00:00Z\n" +
			"Claude and GPT models\tWeekly Limit Remaining\t70%\t2099-01-01T00:00:00Z\n" +
			"Claude and GPT models\tFive Hour Limit Remaining\t60%\t2099-01-01T00:00:00Z\n"
		if f.mode == "format" {
			text = "not a quota table"
		}
		return io.NopCloser(strings.NewReader(text)), func() (int, error) { return code, nil }, nil
	}
}

func (f *agyUsageFixture) refresh(t *testing.T) {
	t.Helper()
	s := &childSignals{ctx: t.Context(), project: f.p.project, store: f.p.store, now: f.p.now, refreshCLI: f.p.refreshAgyQuota, wake: "invalid-test-address"}
	s.query = func(context.Context, string) (codex.Quota, error) {
		t.Fatal("unexpected HTTP account")
		return codex.Quota{}, nil
	}
	s.refresh()
}

func checkAgyUsageWindows(t *testing.T) {
	for _, model := range []string{"claude-opus-5-5", "gpt-oss-120b", "gemini-4-carbon", "GEMINI-4-CARBON"} {
		for _, label := range []string{"1주 · Claude/GPT", "1주 · Gemini", "1주"} {
			want := label == "1주" || (strings.HasSuffix(label, "Gemini") == strings.Contains(strings.ToLower(model), "gemini"))
			if windowApplies(label, model) != want {
				t.Errorf("%s applies to %s: want %v", label, model, want)
			}
		}
	}
}

func checkAgyUsageRefresh(t *testing.T) {
	f := newAgyUsageFixture(t)
	f.f.cred = agyCredential("a", "private-a")
	f.refresh(t)
	account, err := f.f.slot.account("agy")
	designOK(t, err)
	rows := quotaRowsByKey(t, f.p.store)
	if f.calls != 1 || account.Email != "a" || len(rows["agy"].Windows) != 4 || len(f.p.quotas["agy"].Windows) != 4 {
		t.Fatal("first refresh did not adopt and save exactly once")
	}
	f.refresh(t)
	compareEqual(t, f.calls, 2)
	f.f.cred = agyCredential("b", "private-b")
	f.refresh(t)
	rows = quotaRowsByKey(t, f.p.store)
	if f.calls != 3 || len(rows["agy-2"].Windows) != 4 || agyState(t, f.f).Active != "agy-2" {
		t.Fatal("changed slot was queried twice or attributed to old account")
	}
	release := agyAcquire(t, f.f, "agy-2")
	f.f.cred = agyCredential("b", "renewed-b")
	f.refresh(t)
	compareEqual(t, f.calls, 3)
	designOK(t, release())
	compareEqual(t, len(agyState(t, f.f).Holders), 0)
}

func checkAgyUsageHolderRace(t *testing.T) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a")
	lock := f.f.slot.lock
	first := true
	var release func() error
	f.f.slot.lock = func(ctx context.Context, path string) (func() error, error) {
		if first {
			first = false
			release = agyAcquire(t, f.f, "agy")
			f.f.cred = agyCredential("a", "changed-after-holder")
		}
		return lock(ctx, path)
	}
	f.refresh(t)
	compareEqual(t, f.calls, 0)
	compareEqual(t, len(agyState(t, f.f).Holders), 1)
	designOK(t, release())
}

func checkAgyUsageSwitch(t *testing.T) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a", "b")
	f.remaining, f.failTurn = 0, true
	req := codex.Request{Provider: "agy", Model: "gemini-4-carbon", RunID: "usage"}
	result, err := f.p.Complete(t.Context(), req)
	designOK(t, err)
	if result.Account != "agy-2" || f.f.cred.User != "b" || f.calls != 1 || !slices.Equal(f.turns, []string{"a", "b"}) {
		t.Fatal("depleted Gemini did not switch to b", result.Account, f.calls, f.turns)
	}
	f.failTurn = false
	req.Model = "claude-opus-5-5"
	result, err = f.p.Complete(t.Context(), req)
	designOK(t, err)
	if result.Account != "agy" || f.calls != 1 {
		t.Fatal("Gemini window incorrectly blocked Claude")
	}
	f.failTurn = true
	_, err = f.p.Complete(t.Context(), req)
	if !errors.Is(err, codex.ErrProviderUnavailable) || f.calls != 1 {
		t.Fatal("second failure within one minute queried again", err)
	}
	compareEqual(t, len(agyState(t, f.f).Holders), 0)
}

func checkAgyUsageRejected(t *testing.T) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a", "b")
	f.mode, f.failTurn = "rejected", true
	result, err := f.p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	designOK(t, err)
	state := f.p.state.Accounts["agy"]
	if result.Account != "agy-2" || state.State != "rejected" || state.AuthRevision != agyDigest(agyCredential("a", "private-a")) {
		t.Fatal("explicit rejection did not block stored credential")
	}
	f.p.resetAccountState()
	_, key, _ := f.p.nextAccount("agy", "claude", nil)
	compareEqual(t, key, "agy-2")
	f.mode, f.failTurn = "", false
	f.f.cred = agyCredential("a", "new-private-a")
	observed, err := f.f.slot.adopt(t.Context())
	designOK(t, err)
	compareEqual(t, observed.Key, "agy")
	result, err = f.p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	designOK(t, err)
	if result.Account != "agy" || f.p.state.Accounts["agy"].State == "rejected" {
		t.Fatal("new credential did not release rejection")
	}
}

func checkAgyUsageOutage(t *testing.T, mode string) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a", "b")
	f.refresh(t)
	before := quotaRowsByKey(t, f.p.store)["agy"]
	state := f.p.state.Accounts["agy"]
	f.now = f.now.Add(time.Minute)
	f.mode, f.failTurn = mode, true
	req := codex.Request{Provider: "agy", Model: "gemini"}
	_, err := f.p.Complete(t.Context(), req)
	if !errors.Is(err, codex.ErrProviderUnavailable) || f.p.state.Accounts["agy"] != state || f.calls != 2 {
		t.Fatal("status outage changed account state", err)
	}
	assertQuotaLastGood(t, before, quotaRowsByKey(t, f.p.store)["agy"])
	compareEqual(t, len(agyState(t, f.f).Holders), 0)
	_, err = f.p.Complete(t.Context(), req)
	if !errors.Is(err, codex.ErrProviderUnavailable) || f.calls != 2 {
		t.Fatal("outage was not throttled", err)
	}
	f.now = f.now.Add(time.Minute)
	f.mode = ""
	_, _ = f.p.Complete(t.Context(), req)
	if f.calls != 3 || quotaRowsByKey(t, f.p.store)["agy"].Error != "" || f.p.state.Accounts["agy"] != state {
		t.Fatal("same credential could not recover status query")
	}
	f.failTurn = false
	result, err := f.p.Complete(t.Context(), req)
	designOK(t, err)
	compareEqual(t, result.Account, "agy")
}

func checkAgyUsageInactive(t *testing.T) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a", "b")
	_, err := f.p.quota(t.Context(), "agy-2")
	designOK(t, err)
	if f.calls != 0 || f.f.writes != 0 || agyState(t, f.f).Active != "agy" {
		t.Fatal("inactive account quota query switched the slot")
	}
	// A terminal login is settled to its actual key, never the failed turn's key.
	f.f.cred = agyCredential("b", "changed-b")
	_, err = f.p.quota(t.Context(), "agy")
	designOK(t, err)
	rows := quotaRowsByKey(t, f.p.store)
	if f.calls != 1 || f.f.writes != 0 || len(rows["agy-2"].Windows) != 4 || len(rows["agy"].Windows) != 0 {
		t.Fatal("settlement observation attributed to inactive requested key")
	}
}

func checkAgyUsageAPI(t *testing.T) {
	f := newAgyUsageFixture(t)
	_, _, _, h := writeConsole(t)
	for _, path := range []string{"/api/settings", "/api/quotas"} {
		for _, row := range consoleRows(t, h, path) {
			if row["provider"] == "agy" {
				t.Fatal("empty provider manufactured an account row")
			}
		}
	}
	seedAgy(t, f.f, "a", "b")
	f.refresh(t)
	rejected := accountState{State: "rejected", Reason: "추가로 다시 로그인하세요", AuthRevision: agyAccountRevision(f.p.dir, "agy-2")}
	designOK(t, writeAccountState(f.p.statePath, accountsState{Accounts: map[string]accountState{"agy-2": rejected}}))
	for _, path := range []string{"/api/settings", "/api/quotas"} {
		rows := consoleRows(t, h, path)
		checkAgyUsageAPIRows(t, path, rows)
		data, err := json.Marshal(rows)
		designOK(t, err)
		for _, secret := range []string{"credential", "private-a", base64.StdEncoding.EncodeToString([]byte("private-a")), "auth_revision"} {
			if strings.Contains(string(data), secret) {
				t.Fatal("account API leaked credential material")
			}
		}
	}
	for _, key := range []string{"agy", "agy-2"} {
		_, n, _ := accountNumberFromKey("agy", key)
		designOK(t, os.Remove(filepath.Join(f.p.dir, accountFileName("agy", n, ".json"))))
	}
	for _, row := range consoleRows(t, h, "/api/quotas") {
		if row["provider"] == "agy" {
			t.Fatal("historical quota resurrected a disconnected agy account")
		}
	}
}

func checkAgyUsageAPIRows(t *testing.T, path string, rows []consoleRow) {
	t.Helper()
	var agy []consoleRow
	for _, row := range rows {
		if row["provider"] == "agy" {
			agy = append(agy, row)
		}
	}
	if len(agy) != 2 {
		t.Fatal("missing agy accounts", path)
	}
	for i, row := range agy {
		if row["name"] != []string{"a", "b"}[i] || row["tracked"] != true || row["active"] != (i == 0) {
			t.Fatal("wrong public account metadata", path, row)
		}
	}
	if agy[1]["state"] != "rejected" || agy[1]["reason"] != "추가로 다시 로그인하세요" {
		t.Fatal("rejection missing", path)
	}
	if path == "/api/quotas" {
		windows, ok := agy[0]["windows"].([]any)
		if !ok || len(windows) != 4 || reflect.DeepEqual(agy[0]["observed_at"], "0001-01-01T00:00:00Z") {
			t.Fatal("stored quota missing")
		}
	}
}
