package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

func TestAgyUsage(t *testing.T) {
	t.Run("windows", checkAgyUsageWindows)
	t.Run("disabledRefresh", checkAgyDisabledRefresh)
	t.Run("skippedRefreshError", checkAgySkippedRefreshError)
	t.Run("refresh", checkAgyUsageRefresh)
	t.Run("holderRace", checkAgyUsageHolderRace)
	t.Run("quotaSwitch", checkAgyUsageSwitch)
	t.Run("quotaFallback", checkAgyQuotaFallback)
	t.Run("rejected", checkAgyUsageRejected)
	for _, mode := range []string{"exit1", "timeout", "format"} {
		t.Run(mode, func(t *testing.T) { checkAgyUsageOutage(t, mode) })
	}
	t.Run("inactive", checkAgyUsageInactive)
	t.Run("api", checkAgyUsageAPI)
	t.Run("refreshFailure", checkAgyRefreshFailure)
	t.Run("refreshStateRead", checkAgyRefreshStateRead)
	t.Run("refreshStateWrite", checkAgyRefreshStateWrite)
	t.Run("readLanguage", checkAgyReadLanguage)
	for _, config := range []string{"model", "effort"} {
		t.Run("unsupported/"+config, func(t *testing.T) { checkAgyUsageUnsupported(t, config) })
	}
	for _, mode := range []string{"", "rejected", "identity"} {
		t.Run("externalLogin/"+mode, func(t *testing.T) { checkAgyUsageExternalLogin(t, mode) })
	}
	for _, mode := range []string{"rejected", "exit1", "timeout"} {
		t.Run("unverifiedSettlement/"+mode, func(t *testing.T) { checkAgyUsageSettlementFailure(t, mode) })
	}
}

type agyUsageFixture struct {
	p            *fileProvider
	f            *fakeAgySlot
	calls        int
	remaining    int
	mode         string
	now          time.Time
	failTurn     bool
	turns        []string
	configPeer   bool
	rejectConfig string
	beforeStatus func()
	statusEmail  string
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
		if f.configPeer {
			return agyUsageConfigPeer(t, f.rejectConfig)(ctx, dir, argv, env)
		}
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
		if f.beforeStatus != nil {
			f.beforeStatus()
		}
		email := f.f.cred.User
		if f.statusEmail != "" {
			email = f.statusEmail
		}
		log := "OAuth: authenticated successfully as " + email + "\n"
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

func checkAgySkippedRefreshError(t *testing.T) {
	for _, mode := range []string{"holder", "busy", "gone", "failed", "snapshot"} {
		t.Run(mode, func(t *testing.T) {
			f := newAgyUsageFixture(t)
			seedAgy(t, f.f, "a")
			f.refresh(t)
			f.p.state.AgyRefreshError = "previous refresh error"
			designOK(t, f.p.saveAccountState())
			before := quotaRowsByKey(t, f.p.store)
			queried := f.p.queried["agy"]
			state := agyState(t, f.f)
			want := "previous refresh error"
			switch mode {
			case "holder":
				state.Holders = []agyHolder{{PID: os.Getpid(), ID: "held", Key: "agy"}}
			case "busy":
				state.Adding = true
			case "gone":
				f.f.cred = nil
			case "failed":
				f.f.cred = agyCredential("a", "changed-a")
				f.f.slot.identify = func(context.Context) (string, codex.Quota, error) {
					return "", codex.Quota{}, errors.New("query failure api_key=refresh-secret")
				}
				want = `query failure api_key="[redacted]"`
			case "snapshot":
				want = errSlotIO.Error()
			}
			designOK(t, f.f.slot.save(&state))
			if mode == "snapshot" {
				writeTestFile(t, filepath.Join(f.p.dir, "agy-slot.json"), "not-json")
			}
			f.refresh(t)
			compareEqual(t, f.p.state.AgyRefreshError, want)
			saved, err := readAccountState(f.p.statePath)
			designOK(t, err)
			compareEqual(t, saved.AgyRefreshError, want)
			compareEqual(t, f.p.queried["agy"], queried)
			compareEqual(t, quotaRowsByKey(t, f.p.store), before)
		})
	}
}

func checkAgyRefreshFailure(t *testing.T) {
	for _, initial := range []bool{true, false} {
		for _, mode := range []string{"exit1", "timeout", "format", "changed"} {
			t.Run(fmt.Sprint(initial)+"/"+mode, func(t *testing.T) {
				f := newAgyUsageFixture(t)
				_, _, _, h := writeConsole(t)
				if !initial || mode == "changed" {
					seedAgy(t, f.f, "a", "b")
					f.refresh(t)
				}
				before := quotaRowsByKey(t, f.p.store)
				queried := f.p.queried["agy"]
				slot := agyState(t, f.f)
				f.mode = mode
				if mode == "changed" {
					f.beforeStatus = func() { f.f.cred = agyCredential("b", "external-b") }
				} else {
					f.f.cred = agyCredential("b", "external-b")
				}
				f.refresh(t)
				response := consoleGetRequest(h, "/api/settings")
				var body consoleRow
				designOK(t, json.Unmarshal(response.Body.Bytes(), &body))
				if response.Code != 200 || body["agy_refresh_error"] == "" || body["agy_refresh_error"] == nil {
					t.Fatal("unverified refresh failure was not delivered", response.Body)
				}
				if !reflect.DeepEqual(before, quotaRowsByKey(t, f.p.store)) || f.p.queried["agy"] != queried {
					t.Fatal("refresh failure changed previous account observations")
				}
				compareEqual(t, agyState(t, f.f), slot)
				// A restart and a skipped refresh must not claim recovery.
				f.p.resetAccountState()
				state := agyState(t, f.f)
				state.Holders = []agyHolder{{PID: os.Getpid(), ID: "held", Key: "agy"}}
				designOK(t, f.f.slot.save(&state))
				f.refresh(t)
				if f.p.state.AgyRefreshError == "" {
					t.Fatal("skipped refresh hid the failure")
				}
				designOK(t, f.f.slot.save(&slot))
				f.mode, f.beforeStatus = "", nil
				f.refresh(t)
				response = consoleGetRequest(h, "/api/settings")
				designOK(t, json.Unmarshal(response.Body.Bytes(), &body))
				if response.Code != 200 || body["agy_refresh_error"] != "" {
					t.Fatal("successful observation did not resolve refresh failure", response.Body)
				}
			})
		}
	}
}

func checkAgyRefreshStateRead(t *testing.T) {
	for _, mode := range []string{"missing", "directory", "malformed"} {
		t.Run(mode, func(t *testing.T) {
			testHome(t)
			_, _, _, h := writeConsole(t)
			root, err := engineRoot()
			designOK(t, err)
			path := filepath.Join(root, ".theora", "data", "accounts.state")
			switch mode {
			case "directory":
				designOK(t, os.MkdirAll(path, 0700))
			case "malformed":
				writeTestFile(t, path, "not-json")
			}
			response := consoleGetRequest(h, "/api/settings")
			var body consoleRow
			designOK(t, json.Unmarshal(response.Body.Bytes(), &body))
			if response.Code != 200 || body["roles"] == nil || body["judge"] == nil {
				t.Fatal("refresh observation failure hid independent settings", response.Body)
			}
			want := ""
			if mode != "missing" {
				want = errSlotIO.Error()
				designOK(t, os.Remove(path))
			}
			compareEqual(t, body["agy_refresh_error"], want)
			designOK(t, writeAccountState(path, accountsState{}))
			response = consoleGetRequest(h, "/api/settings")
			designOK(t, json.Unmarshal(response.Body.Bytes(), &body))
			if response.Code != 200 || body["agy_refresh_error"] != "" {
				t.Fatal("read recovery did not clear observation error", response.Body)
			}
		})
	}
}

func checkAgyRefreshStateWrite(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		t.Run(fmt.Sprint(recovery), func(t *testing.T) {
			f := newAgyUsageFixture(t)
			_, _, _, h := writeConsole(t)
			seedAgy(t, f.f, "a", "b")
			f.refresh(t)
			designOK(t, f.p.saveAccountState())
			f.f.cred = agyCredential("b", "external-b")
			f.mode = "exit1"
			if recovery {
				f.refresh(t)
				f.mode = ""
			}
			before := designRead(t, h, "/api/settings")["agy_refresh_error"]
			// Fail only the writer: the console must still read the prior publication.
			path := f.p.statePath
			failed := filepath.Join(t.TempDir(), "state-directory")
			designOK(t, os.Mkdir(failed, 0700))
			f.p.statePath = failed
			f.refresh(t)
			f.p.statePath = path
			compareEqual(t, designRead(t, h, "/api/settings")["agy_refresh_error"], before)
			// No restart or unrelated account write may rescue this publication.
			f.refresh(t)
			after := designRead(t, h, "/api/settings")["agy_refresh_error"]
			if after == before || (recovery && after != "") || (!recovery && after != errAgyStatusUnavailable.Error()) {
				t.Fatal("identical refresh did not retry the failed publication", before, after)
			}
		})
	}
}

func checkAgyReadLanguage(t *testing.T) {
	for _, language := range lang.Languages() {
		t.Run(language.Code, func(t *testing.T) {
			f := newAgyUsageFixture(t)
			_, _, c, h := writeConsole(t)
			seedAgy(t, f.f, "a")
			f.refresh(t)
			home, err := os.UserHomeDir()
			designOK(t, err)
			designOK(t, lang.Save(home, language.Code))
			text := func(id string) string { return agyLanguageText(t, language.Code, id) }
			f.mode = "timeout"
			f.refresh(t)
			want := text("agy 사용량을 조회할 수 없습니다") + " " + text("조회 시간 초과")
			settings := designRead(t, h, "/api/settings")
			compareEqual(t, strings.Join(strings.Fields(settings["agy_refresh_error"].(string)), " "), want)
			for _, row := range consoleRows(t, h, "/api/quotas") {
				if row["provider"] == "agy" {
					compareEqual(t, row["error"], want)
				}
			}
			f.p.state.Accounts["agy"] = accountState{State: "rejected", Reason: "agy 저장 자격이 거절되었습니다. 추가로 다시 로그인하세요", AuthRevision: agyAccountRevision(f.p.dir, "agy")}
			f.p.saveAccountState()
			for _, path := range []string{"/api/settings", "/api/quotas"} {
				for _, row := range consoleRows(t, h, path) {
					if row["provider"] == "agy" {
						compareEqual(t, row["reason"], text("이 로그인이 더는 유효하지 않습니다. 추가로 다시 로그인하세요"))
					}
				}
			}
			designOK(t, f.p.store.SaveQuotaError(t.Context(), "agy", "fixture detail: "+codex.ErrQuotaFormat.Error(), f.now))
			for _, row := range consoleRows(t, h, "/api/quotas") {
				if row["provider"] == "agy" {
					compareEqual(t, row["error"], "fixture detail: "+text("agy 사용량 응답 형식 오류"))
				}
			}
			checkAgyModelReadLanguage(t, f, c, h, language.Code)
			writeTestFile(t, filepath.Join(f.p.dir, "agy-auth.json"), `{`)
			for _, row := range consoleRows(t, h, "/api/settings") {
				if row["provider"] == "agy" {
					compareEqual(t, row["error"], text("agy 로그인 칸 자료를 읽거나 저장할 수 없습니다"))
				}
			}
		})
	}
}

func checkAgyModelReadLanguage(t *testing.T, f *agyUsageFixture, c *consoleControl, h http.Handler, code string) {
	f.f.cred = nil
	designOK(t, f.f.slot.save(&agySlotState{Adding: true}))
	c.agy = f.f.slot
	c.models = func(context.Context, string, string) (consoleModelList, error) { return consoleModelList{}, nil }
	rows := readCLIConsoleModels(t, h)
	var statuses map[string]consoleModelStatus
	designOK(t, json.Unmarshal(rows["status"], &statuses))
	status := statuses["agy"]
	for _, id := range []string{"agy 로그인 칸을 사용할 수 없습니다", "agy 로그인 칸 사용 중", "agy 계정 추가 중"} {
		if !strings.Contains(status.Error, agyLanguageText(t, code, id)) {
			t.Fatal("model read did not localize slot failure", status)
		}
	}
	f.f.cred = agyCredential("b", "private-b")
	f.f.slot.identify = func(context.Context) (string, codex.Quota, error) {
		return "", codex.Quota{}, fmt.Errorf("fixture detail: %w", errAgyStatusUnavailable)
	}
	rows = readCLIConsoleModels(t, h)
	designOK(t, json.Unmarshal(rows["status"], &statuses))
	status = statuses["agy"]
	for _, want := range []string{agyLanguageText(t, code, "agy 로그인 칸을 사용할 수 없습니다"), "fixture detail: " + agyLanguageText(t, code, "agy 사용량을 조회할 수 없습니다")} {
		if !strings.Contains(status.Error, want) {
			t.Fatal("model read lost localized prefix or external detail", status)
		}
	}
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

func checkAgyUsageExternalLogin(t *testing.T, mode string) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a", "b")
	f.refresh(t)
	before := quotaRowsByKey(t, f.p.store)
	quota := f.p.quotas["agy"]
	queried := f.p.queried["agy"]
	state := f.p.state.Accounts["agy"]
	f.now = f.now.Add(time.Minute)
	f.remaining = 0
	if mode == "identity" {
		f.statusEmail = "b"
	} else {
		f.mode = mode
		f.beforeStatus = func() { f.f.cred = agyCredential("b", "external-private-b") }
	}
	// Both entry points must reject an observation whose source changed after acquire.
	if mode == "rejected" {
		f.failTurn = true
		_, err := f.p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
		if !errors.Is(err, codex.ErrProviderUnavailable) {
			t.Fatal("wrong original turn failure", err)
		}
	} else {
		f.refresh(t)
	}
	if !reflect.DeepEqual(before, quotaRowsByKey(t, f.p.store)) || !sameQuota(quota, f.p.quotas["agy"]) || f.p.state.Accounts["agy"] != state {
		t.Fatal("unverified external login contaminated a's quota or state")
	}
	compareEqual(t, f.p.queried["agy"], queried)
	compareEqual(t, f.calls, 2)
	compareEqual(t, len(agyState(t, f.f).Holders), 0)
	if mode == "identity" {
		return
	}
	// Leave the slot alone; the next refresh settles b and reuses that observation.
	f.beforeStatus, f.mode = nil, ""
	f.refresh(t)
	rows := quotaRowsByKey(t, f.p.store)
	if f.calls != 3 || agyState(t, f.f).Active != "agy-2" || len(rows["agy-2"].Windows) != 4 || !reflect.DeepEqual(rows["agy"], before["agy"]) {
		t.Fatal("next settlement did not publish only b's usage")
	}
}

func checkAgyUsageSettlementFailure(t *testing.T, mode string) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a", "b")
	f.refresh(t)
	designOK(t, f.p.store.SaveQuotaError(t.Context(), "agy", "previous a error", f.now))
	before := quotaRowsByKey(t, f.p.store)
	queried := f.p.queried["agy"]
	quota := f.p.quotas["agy"]
	state := f.p.state.Accounts["agy"]
	slot := agyState(t, f.f)
	f.now = f.now.Add(time.Minute)
	f.f.cred = agyCredential("b", "unverified-private-b")
	f.mode = mode
	f.refresh(t)
	if !reflect.DeepEqual(before, quotaRowsByKey(t, f.p.store)) || !sameQuota(quota, f.p.quotas["agy"]) || f.p.state.Accounts["agy"] != state {
		t.Fatal("failed settlement published an unverified account result")
	}
	compareEqual(t, f.p.queried["agy"], queried)
	compareEqual(t, agyState(t, f.f), slot)
	compareEqual(t, f.calls, 2)
	// Since a was not queried, its next actual failure can recheck immediately.
	f.f.cred = agyCredential("a", "private-a")
	f.mode, f.failTurn = "", true
	_, err := f.p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	if !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatal("wrong original turn failure", err)
	}
	compareEqual(t, f.calls, 3)
	compareEqual(t, quotaRowsByKey(t, f.p.store)["agy"].Error, "")
	compareEqual(t, len(agyState(t, f.f).Holders), 0)
}

func checkAgyUsageUnsupported(t *testing.T, config string) {
	f := newAgyUsageFixture(t)
	seedAgy(t, f.f, "a")
	f.refresh(t) // Healthy quota must not conceal the model/effort denial.
	f.configPeer, f.rejectConfig = true, config
	alternate := codex.Target{Provider: "agy", Model: "good", Effort: "high"}
	if config == "effort" {
		alternate.Model, alternate.Effort = "bad", "low"
	}
	req := codex.Request{Provider: "agy", Model: "bad", Effort: "high", Fallback: []codex.Target{alternate}}
	for _, starts := range []int{2, 3} {
		result, err := f.p.Complete(t.Context(), req)
		designOK(t, err)
		compareEqual(t, result.Model, alternate.Model)
		compareEqual(t, result.Effort, alternate.Effort)
		compareEqual(t, result.Account, "agy")
		compareEqual(t, len(f.turns), starts)
		compareEqual(t, f.calls, 1)
	}
	f.p.resetAccountState()
	req.Fallback = nil
	until := f.now.Add(time.Hour)
	f.now = until.Add(-time.Nanosecond)
	_, err := f.p.Complete(t.Context(), req)
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &exhausted) || !exhausted.Until.Equal(until) || len(f.turns) != 3 {
		t.Fatal("target cooldown did not survive restart or ended early", err)
	}
	for _, text := range []string{"agy/bad", `effort "high"`, "fixture config rejected", "correct model/effort"} {
		if !strings.Contains(err.Error(), text) {
			t.Fatalf("missing final diagnostic %q: %v", text, err)
		}
	}
	f.now, f.rejectConfig = until, ""
	result, err := f.p.Complete(t.Context(), req)
	designOK(t, err)
	compareEqual(t, result.Model, "bad")
	compareEqual(t, result.Effort, "high")
	compareEqual(t, len(f.turns), 4)
	compareEqual(t, f.calls, 1)
}

func agyUsageConfigPeer(t *testing.T, deny string) codex.StartAgent {
	return func(_ context.Context, _ string, argv, _ []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		if !slices.Equal(argv, []string{"agy", "acp", "--disable-telemetry"}) {
			t.Fatal("unexpected turn argv", argv)
		}
		in, stdin := io.Pipe()
		stdout, out := io.Pipe()
		done := make(chan error, 1)
		go func() {
			defer out.Close()
			done <- agyUsageConfigReply(json.NewDecoder(in), json.NewEncoder(out), deny)
		}()
		return stdin, stdout, func() error {
			in.Close()
			out.Close()
			err := <-done
			if err != nil {
				t.Errorf("fake agy config: %v", err)
			}
			return nil
		}, nil
	}
}

func agyUsageConfigReply(in *json.Decoder, out *json.Encoder, deny string) error {
	denial := map[string][2]string{"model": {"model", "bad"}, "effort": {"thought_level", "high"}}[deny]
	model := ""
	for {
		var call struct {
			ID     json.RawMessage                  `json:"id"`
			Method string                           `json:"method"`
			Params struct{ ConfigID, Value string } `json:"params"`
		}
		if err := in.Decode(&call); err != nil {
			return err
		}
		result := consoleRow{}
		switch call.Method {
		case "initialize":
			result["protocolVersion"] = 1
		case "session/new", "session/load":
			result["sessionId"] = "usage-config"
		case "session/set_config_option":
			if call.Params.ConfigID == "model" {
				model = call.Params.Value
			}
			if model == "bad" && call.Params.ConfigID == denial[0] && call.Params.Value == denial[1] {
				return out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "error": consoleRow{"code": -32602, "message": "fixture config rejected"}})
			}
			result["configOptions"] = []consoleRow{{"id": "model", "currentValue": model}, {"id": "thought_level", "currentValue": "high"}}
		case "session/prompt":
			return out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "result": consoleRow{"stopReason": "end_turn"}})
		default:
			return fmt.Errorf("unexpected method %s", call.Method)
		}
		if err := out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "result": result}); err != nil {
			return err
		}
	}
}
