package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func TestAgySlot(t *testing.T) {
	t.Run("switchAndTerminal", checkAgySwitch)
	t.Run("holderIdentity", checkAgyHolders)
	t.Run("settlement", checkAgySettlement)
	t.Run("identityRace", checkAgyIdentityRace)
	t.Run("writeRace", checkAgyWriteRace)
	t.Run("interruptedSwitch", checkAgyInterrupted)
	t.Run("adding", checkAgyAdding)
	t.Run("pendingAndTerminalRequests", checkAgyPendingRequests)
	t.Run("disconnect", checkAgyDisconnect)
	t.Run("firstAndNonreuse", checkAgyNonreuse)
	t.Run("selectionAndQuota", checkAgySelection)
	t.Run("selectedThenGone", checkAgySelectedGone)
	t.Run("failureCleanup", checkAgyStartFailure)
	t.Run("releaseContention", checkAgyReleaseContention)
	t.Run("releaseRetry", checkAgyReleaseRetry)
	t.Run("opaqueCredential", checkAgyOpaque)
	t.Run("disabledSettlement", checkAgyDisabledComplete)
	t.Run("disabledBlocked", checkAgyDisabledBlocked)
	t.Run("settlementStateWrite", checkAgySettlementStateWrite)
	t.Run("disabledUI", checkAgyDisabledUI)
	t.Run("slotSwitchLog", checkAgySlotSwitchLog)
}

type fakeAgySlot struct {
	slot                              *agySlot
	cred                              *codex.CLISlotCredential
	processes                         bool
	identities, writes, clears, wakes int
	queryErr                          error
	onIdentify                        func(int)
	onRead                            func(int)
	reads                             int
	used                              float64
}

func fakeAgyBoundary(t *testing.T, dir string) *fakeAgySlot {
	t.Helper()
	f := &fakeAgySlot{}
	s := newAgySlot(dir)
	f.slot = s
	s.read = func() (*codex.CLISlotCredential, error) {
		f.reads++
		if f.onRead != nil {
			f.onRead(f.reads)
		}
		if f.cred == nil {
			return nil, nil
		}
		var copy codex.CLISlotCredential
		designOK(t, json.Unmarshal(mustJSON(t, f.cred), &copy))
		return &copy, nil
	}
	s.write = func(c *codex.CLISlotCredential) error { f.writes++; f.cred = c; return nil }
	s.clear = func() error { f.clears++; f.cred = nil; return nil }
	s.running = func() (bool, error) { return f.processes, nil }
	s.alive = func(pid int) bool { return pid == os.Getpid() }
	s.identify = func(context.Context) (string, codex.Quota, error) {
		f.identities++
		email := ""
		if f.cred != nil {
			email = f.cred.User
		}
		if f.onIdentify != nil {
			f.onIdentify(f.identities)
		}
		return email, codex.Quota{Windows: []codex.QuotaWindow{{Label: "1주 · Gemini", UsedPercent: f.used, ResetsAt: time.Now().Add(time.Hour)}}}, f.queryErr
	}
	s.wake = func() { f.wakes++ }
	return f
}

func agyCredential(user, token string) *codex.CLISlotCredential {
	return &codex.CLISlotCredential{Target: agySlotTarget, User: user, Persist: 2, Blob: []byte(token), Attributes: []codex.CLISlotAttribute{{Keyword: "opaque", Flags: 0, Value: []byte{0, 255, 1}}}}
}

func newAgyFixture(t *testing.T) (*fileProvider, *fakeAgySlot) {
	t.Helper()
	testHome(t)
	p := newFileProviderAt("", quietLogger(), time.Now)
	f := fakeAgyBoundary(t, p.dir)
	p.agy = f.slot
	cliRoutePATH(t, true)
	p.useStore(t.Context(), homeQuotaStore(t))
	return p, f
}

func seedAgy(t *testing.T, f *fakeAgySlot, users ...string) {
	t.Helper()
	designOK(t, os.MkdirAll(f.slot.dir, 0700))
	for _, user := range users {
		_, err := f.slot.storeAccount(user, agyCredential(user, "private-"+user))
		designOK(t, err)
	}
	if len(users) > 0 {
		f.cred = agyCredential(users[0], "private-"+users[0])
		designOK(t, f.slot.save(&agySlotState{Active: "agy", Digest: agyDigest(f.cred)}))
	}
}

func agyState(t *testing.T, f *fakeAgySlot) agySlotState {
	t.Helper()
	state, err := f.slot.snapshot()
	designOK(t, err)
	return state
}

func agyAcquire(t *testing.T, f *fakeAgySlot, key string) func() error {
	t.Helper()
	release, _, err := f.slot.acquire(t.Context(), key)
	designOK(t, err)
	return release
}

func expectAgyBusy(t *testing.T, f *fakeAgySlot, key string) {
	t.Helper()
	release, _, err := f.slot.acquire(t.Context(), key)
	if release != nil || !errors.Is(err, errSlotBusy) {
		t.Fatalf("expected busy for %s: %v", key, err)
	}
}

type agySwitchCase struct {
	name, failure, previous, destination, reason string
	providerFirst                                bool
	fromAccount                                  string
	wantLogs                                     int
}

func checkAgySlotSwitchLog(t *testing.T) {
	for _, tc := range []agySwitchCase{
		{name: "acquireReturn", failure: "acquire", previous: "claudecode", destination: "claudecode", reason: "slot", wantLogs: 2},
		{name: "acquireFromAgy", failure: "acquire", previous: "agy", destination: "claudecode", reason: "slot", wantLogs: 1},
		{name: "acquireNextAccount", failure: "gone", previous: "agy", destination: "agy-2", reason: "slot", wantLogs: 1},
		{name: "prepare", failure: "prepare", previous: "agy", destination: "claudecode", reason: "slot", wantLogs: 1},
		{name: "holderAccount", failure: "holder", previous: "agy", destination: "agy-2", reason: "slot", wantLogs: 1},
		{name: "holderModel", failure: "allHeld", previous: "agy", destination: "claudecode", reason: "slot", wantLogs: 1},
		{name: "orderProviderHeld", failure: "allHeld", previous: "agy", destination: "claudecode", reason: "order", providerFirst: true, wantLogs: 1},
		{name: "orderProviderPrepare", failure: "prepare", previous: "agy", destination: "claudecode", reason: "order", providerFirst: true, wantLogs: 1},
		{name: "orderAccount", failure: "firstHeld", previous: "agy", fromAccount: "agy-2", destination: "agy", reason: "order", wantLogs: 1},
		{name: "sameFallback", failure: "allHeld", previous: "claudecode", destination: "claudecode", wantLogs: 0},
	} {
		t.Run(tc.name, func(t *testing.T) { checkAgySlotSwitchCase(t, tc) })
	}
}

func checkAgySlotSwitchCase(t *testing.T, tc agySwitchCase) {
	p, f := newAgyFixture(t)
	users := []string{"a", "b"}
	if tc.failure == "acquire" {
		users = []string{"a"}
	}
	seedAgy(t, f, users...)
	p.cli["claudecode"].StartAgent = (&routePeer{t: t}).start
	user := "a"
	if tc.destination == "agy-2" {
		user = "b"
	}
	p.cli["agy"].StartAgent = agyTurnPeer(t, f, user, nil)
	configureAgySwitchFailure(t, f, tc.failure)
	account, model := tc.previous, "gemini"
	if tc.previous == "claudecode" {
		model = "sonnet"
	}
	if tc.fromAccount != "" {
		account = tc.fromAccount
	}
	p.state.CacheKeys["slot-log"] = accountCache{Account: account, Model: model, At: p.now()}
	designOK(t, p.saveAccountState())
	port, err := openWakePort("127.0.0.1:0")
	designOK(t, err)
	p.wake = port.listener.Addr().String()
	var wakes atomic.Int32
	go port.serve(func() { wakes.Add(1) })
	defer port.close()
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	req := codex.Request{Provider: "agy", Model: "gemini", Effort: "high", CacheKey: "slot-log", RunID: "slot-log",
		Fallback: []codex.Target{{Provider: "claudecode", Model: "sonnet", Effort: "high"}}}
	if tc.providerFirst {
		req.Provider, req.Model = "claudecode", "sonnet"
		req.Fallback = []codex.Target{{Provider: "agy", Model: "gemini", Effort: "high"}}
	}
	resp, err := p.Complete(t.Context(), req)
	designOK(t, err)
	compareEqual(t, resp.Account, tc.destination)
	compareEqual(t, len(resp.Tried), 0)
	compareEqual(t, p.state.CacheKeys["slot-log"].Account, tc.destination)
	compareEqual(t, readStateFile(t, p.statePath).CacheKeys["slot-log"].Account, tc.destination)
	checkAgySwitchRecords(t, logs.String(), tc)
	assertRouteWakes(t, p.wake, &wakes, int32(tc.wantLogs+1))
}

func configureAgySwitchFailure(t *testing.T, f *fakeAgySlot, failure string) {
	t.Helper()
	state := agyState(t, f)
	switch failure {
	case "prepare", "acquire":
		state.Adding = failure == "prepare"
		f.cred = agyCredential("a", "new-a")
		f.queryErr = errors.New("slot diagnosis\n api_key=slot-secret " + strings.Repeat("detail ", 50))
	case "gone":
		f.onRead = func(n int) {
			if n == 1 {
				designOK(t, os.Remove(filepath.Join(f.slot.dir, "agy-auth.json")))
			}
		}
	case "holder":
		f.cred = agyCredential("b", "private-b")
		state.Active, state.Digest = "agy-2", agyDigest(f.cred)
		state.Holders = []agyHolder{{PID: os.Getpid(), ID: "held", Key: "agy-2"}}
	case "allHeld":
		state.Holders = []agyHolder{{PID: os.Getpid(), ID: "held", Key: "agy-2"}}
	case "firstHeld":
		state.Holders = []agyHolder{{PID: os.Getpid(), ID: "held", Key: "agy"}}
	}
	designOK(t, f.slot.save(&state))
}

func checkAgySwitchRecords(t *testing.T, text string, tc agySwitchCase) {
	t.Helper()
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if line == "" {
			continue
		}
		var row map[string]any
		designOK(t, json.Unmarshal([]byte(line), &row))
		if row["msg"] == "provider model switch" || row["msg"] == "provider account switch" {
			records = append(records, row)
		}
	}
	compareEqual(t, len(records), tc.wantLogs)
	if tc.wantLogs == 0 {
		return
	}
	last := records[len(records)-1]
	compareEqual(t, last["reason"], tc.reason)
	checkAgySwitchDestination(t, last, tc.destination)
	from := "agy/gemini@agy"
	if last["msg"] == "provider account switch" {
		from = "agy"
		if tc.fromAccount != "" {
			from = tc.fromAccount
		}
	}
	compareEqual(t, last["from"], from)
	if tc.reason == "slot" {
		detail := last["detail"].(string)
		if detail == "" || strings.Contains(detail, "\n") || strings.Contains(text, "slot-secret") || len([]rune(detail)) > 200 {
			t.Fatal("invalid slot diagnostic", text)
		}
	}
	if tc.wantLogs == 2 {
		compareEqual(t, records[0]["reason"], "order")
		compareEqual(t, records[0]["to"], "agy/gemini@agy")
		compareEqual(t, records[0]["from"], "claudecode/sonnet@claudecode")
	}
}

func checkAgySwitchDestination(t *testing.T, row map[string]any, account string) {
	t.Helper()
	want := account
	if row["msg"] == "provider model switch" {
		want = "agy/gemini@" + account
		if account == "claudecode" {
			want = "claudecode/sonnet@claudecode"
		}
	}
	compareEqual(t, row["to"], want)
}

func checkAgySwitch(t *testing.T) {
	_, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	release := agyAcquire(t, f, "agy-2")
	state := agyState(t, f)
	if f.cred.User != "b" || state.Active != "agy-2" || state.Digest != agyDigest(f.cred) || f.identities != 0 {
		t.Fatal("did not switch without identifying a")
	}
	designOK(t, release())
	f.processes = true
	expectAgyBusy(t, f, "agy")
	if !errors.Is(f.slot.add(t.Context()), errSlotBusy) || !errors.Is(f.slot.disconnect(t.Context(), "agy-2"), errSlotBusy) {
		t.Fatal("terminal process did not protect slot")
	}
	if f.cred.User != "b" || f.writes != 1 || f.clears != 0 {
		t.Fatal("terminal credential overwritten")
	}
	designOK(t, agyAcquire(t, f, "agy-2")())
	if f.identities != 0 {
		t.Fatal("same identity queried")
	}
}

func checkAgyHolders(t *testing.T) {
	p, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	first := agyAcquire(t, f, "agy")
	second := agyAcquire(t, f, "agy")
	catalog := agyAcquire(t, f, "")
	if len(agyState(t, f).Holders) != 3 {
		t.Fatal("same identity did not share slot")
	}
	f.cred = agyCredential("b", "external-b")
	expectAgyBusy(t, f, "agy-2")
	expectAgyBusy(t, f, "")
	if agyState(t, f).Active != "agy-2" {
		t.Fatal("external identity not settled")
	}
	if !errors.Is(f.slot.disconnect(t.Context(), "agy"), errSlotBusy) {
		t.Fatal("holder account disconnected")
	}
	req := codex.Request{Provider: "agy", Model: "gemini"}
	_, err := p.Complete(t.Context(), req)
	var rejected *codex.ErrProviderRejected
	if !errors.Is(err, codex.ErrProviderUnavailable) || errors.As(err, &rejected) {
		t.Fatal("slot conflict became authentication rejection", err)
	}
	peer := &routePeer{t: t}
	p.cli["claudecode"].StartAgent = peer.start
	req.Fallback = []codex.Target{{Provider: "claudecode", Model: "sonnet", Effort: "high"}}
	resp, err := p.Complete(t.Context(), req)
	if err != nil || resp.Account != "claudecode" {
		t.Fatal("holder did not route to next provider", err)
	}
	designOK(t, first())
	designOK(t, second())
	if f.wakes != 0 {
		t.Fatal("nonfinal release woke engine")
	}
	designOK(t, catalog())
	if f.wakes != 1 {
		t.Fatal("final release did not wake engine")
	}
	designOK(t, agyAcquire(t, f, "agy-2")())
	state := agyState(t, f)
	state.Holders = []agyHolder{{PID: -1, ID: "dead", Key: "agy-2"}}
	designOK(t, f.slot.save(&state))
	designOK(t, agyAcquire(t, f, "agy")())
}

func checkAgySettlement(t *testing.T) {
	for _, user := range []string{"a", "c"} {
		t.Run(user, func(t *testing.T) {
			_, f := newAgyFixture(t)
			seedAgy(t, f, "a", "b")
			f.cred = agyCredential(user, "updated-token")
			release := agyAcquire(t, f, "agy-2")
			key := "agy"
			if user == "c" {
				key = "agy-3"
			}
			saved, err := f.slot.account(key)
			designOK(t, err)
			if saved.Email != user || string(saved.Credential.Blob) != "updated-token" || f.identities != 1 {
				t.Fatal("changed credential not settled to its identity")
			}
			designOK(t, release())
		})
	}
}

func checkAgyIdentityRace(t *testing.T) {
	for _, continuous := range []bool{false, true} {
		t.Run(fmt.Sprint(continuous), func(t *testing.T) {
			_, f := newAgyFixture(t)
			seedAgy(t, f, "a", "b")
			f.cred = agyCredential("a", "changed-a")
			before, err := fileio.ReadFile(filepath.Join(f.slot.dir, "agy-auth.json"))
			designOK(t, err)
			f.onIdentify = func(n int) {
				if continuous || n == 1 {
					f.cred = agyCredential("b", fmt.Sprint(n))
				}
			}
			release, observed, err := f.slot.acquire(t.Context(), "agy-2")
			if continuous {
				if !errors.Is(err, errSlotChanged) || release != nil || observed != nil || f.identities != 3 || f.writes != 0 {
					t.Fatal("unstable identity accepted", err)
				}
			} else {
				designOK(t, err)
				designOK(t, release())
				saved, err := f.slot.account("agy-2")
				designOK(t, err)
				if saved.Email != "b" || string(saved.Credential.Blob) != "1" || f.identities != 2 {
					t.Fatal("retry did not identify b")
				}
			}
			after, err := fileio.ReadFile(filepath.Join(f.slot.dir, "agy-auth.json"))
			designOK(t, err)
			if string(before) != string(after) {
				t.Fatal("a saved with b identity")
			}
		})
	}
}

func checkAgyWriteRace(t *testing.T) {
	_, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	f.onRead = func(n int) {
		if n == 2 {
			f.cred = agyCredential("c", "external-c")
		}
	}
	release, _, err := f.slot.acquire(t.Context(), "agy-2")
	if release != nil || !errors.Is(err, errSlotChanged) || f.cred.User != "c" || f.writes != 0 {
		t.Fatal("changed slot overwritten", err)
	}
}

func checkAgyInterrupted(t *testing.T) {
	for _, failIdentity := range []bool{false, true} {
		t.Run(fmt.Sprint(failIdentity), func(t *testing.T) {
			p, f := newAgyFixture(t)
			seedAgy(t, f, "a", "b")
			// Fail publication after the OS write, leaving the old durable state.
			path := filepath.Join(f.slot.dir, "agy-slot.json")
			f.slot.write = func(c *codex.CLISlotCredential) error {
				f.cred = c
				f.writes++
				designOK(t, os.Rename(path, path+".saved"))
				designOK(t, os.Mkdir(path, 0700))
				return nil
			}
			_, _, err := f.slot.acquire(t.Context(), "agy-2")
			if !errors.Is(err, errSlotIO) || f.cred.User != "b" {
				t.Fatal("did not reach failed publication", err)
			}
			designOK(t, os.Remove(path))
			designOK(t, os.Rename(path+".saved", path))
			f.slot.write = func(c *codex.CLISlotCredential) error { f.cred = c; f.writes++; return nil }
			if failIdentity {
				f.queryErr = errAgyStatusUnavailable
				_, err = p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
				if !errors.Is(err, codex.ErrProviderUnavailable) || f.writes != 1 || f.cred.User != "b" || agyState(t, f).Active != "agy" {
					t.Fatal("failed settlement changed resources", err)
				}
			} else {
				designOK(t, agyAcquire(t, f, "agy")())
				if f.identities != 1 || f.cred.User != "a" || f.writes != 2 {
					t.Fatal("interrupted switch not reconciled")
				}
			}
		})
	}
}

func checkAgyAdding(t *testing.T) {
	p, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	for _, key := range []string{"agy", "agy-2"} {
		p.saveQuota(t.Context(), key, codex.Quota{Windows: []codex.QuotaWindow{{Label: "1주 · Gemini", UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}})
	}
	designOK(t, f.slot.add(t.Context()))
	expectAgyBusy(t, f, "agy")
	expectAgyBusy(t, f, "agy-2")
	if _, err := f.slot.adopt(t.Context()); err == nil {
		t.Fatal("empty login adopted")
	}
	f.cred = agyCredential("d", "private-d")
	p.cli["agy"].StartAgent = agyTurnPeer(t, f, "d", nil)
	resp, err := p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	designOK(t, err)
	if resp.Account != "agy-3" || agyState(t, f).Adding || f.identities != 1 {
		t.Fatal("new login did not unblock before quota selection", resp.Account)
	}
	designOK(t, f.slot.add(t.Context()))
	f.cred = agyCredential("a", "new-a")
	observed, err := f.slot.adopt(t.Context())
	designOK(t, err)
	if observed.Key != "agy" || observed.Email != "a" || agyState(t, f).Adding {
		t.Fatal("adopt did not retain same email key")
	}
	designOK(t, f.slot.add(t.Context()))
	before := agyState(t, f)
	designOK(t, f.slot.cancel(t.Context()))
	after := agyState(t, f)
	before.Adding = false
	if !reflect.DeepEqual(before, after) {
		t.Fatal("cancel changed more than adding")
	}
}

func checkAgyDisconnect(t *testing.T) {
	for _, mode := range []string{"same", "external", "failed"} {
		t.Run(mode, func(t *testing.T) {
			_, f := newAgyFixture(t)
			seedAgy(t, f, "a", "b")
			before, err := fileio.ReadFile(filepath.Join(f.slot.dir, "agy-auth.json"))
			designOK(t, err)
			if mode != "same" {
				f.cred = agyCredential("c", "private-c")
			}
			if mode == "failed" {
				f.queryErr = errAgyStatusUnavailable
			}
			err = f.slot.disconnect(t.Context(), "agy")
			if mode == "failed" {
				if !errors.Is(err, errAgyStatusUnavailable) {
					t.Fatal(err)
				}
				after, readErr := fileio.ReadFile(filepath.Join(f.slot.dir, "agy-auth.json"))
				designOK(t, readErr)
				if string(before) != string(after) || f.cred.User != "c" || f.clears != 0 {
					t.Fatal("failed settlement deleted credential")
				}
				return
			}
			designOK(t, err)
			if _, err := f.slot.account("agy"); !errors.Is(err, errAccountGone) {
				t.Fatal("account file not removed")
			}
			if mode == "same" {
				compareEqual(t, f.cred, (*codex.CLISlotCredential)(nil))
				compareEqual(t, agyState(t, f).Active, "")
			} else {
				compareEqual(t, f.cred, agyCredential("c", "private-c"))
				compareEqual(t, agyState(t, f).Active, "agy-3")
				compareEqual(t, f.clears, 0)
			}
		})
	}
}

func checkAgyNonreuse(t *testing.T) {
	p, f := newAgyFixture(t)
	f.cred = agyCredential("a", "first-a")
	p.cli["agy"].StartAgent = agyTurnPeer(t, f, "a", nil)
	resp, err := p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	designOK(t, err)
	if resp.Account != "agy" || f.identities != 1 {
		t.Fatal("first account did not retain agy key")
	}
	designOK(t, f.slot.disconnect(t.Context(), "agy"))
	_, err = p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	if !errors.Is(err, codex.ErrProviderUnavailable) || !strings.Contains(err.Error(), "agy 계정 없음") {
		t.Fatal("deleted default key resurrected", err)
	}
	f.cred = agyCredential("b", "later-b")
	observed, err := f.slot.adopt(t.Context())
	designOK(t, err)
	if observed.Key != "agy-2" {
		t.Fatal("account number reused", observed.Key)
	}
}

func checkAgySelection(t *testing.T) {
	p, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	ui := newFileProviderAt("", quietLogger(), time.Now)
	other := fakeAgyBoundary(t, p.dir)
	ui.agy = other.slot
	other.cred, other.used = agyCredential("a", "renewed-a"), 100
	_, err := ui.agy.adopt(t.Context())
	designOK(t, err)
	// Distinct in-memory caches; only the durable state and quota store are shared.
	if len(p.quotas["agy"].Windows) != 0 {
		t.Fatal("engine cache unexpectedly shared")
	}
	f.cred = other.cred
	p.cli["agy"].StartAgent = agyTurnPeer(t, f, "b", nil)
	resp, err := p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	designOK(t, err)
	if resp.Account != "agy-2" || f.identities != 0 {
		t.Fatal("UI quota not reloaded before selection", resp.Account)
	}
	designOK(t, writeOrderDoc(p.dir, accountOrderDoc{"agy": {"agy-2", "agy"}}))
	file, key, _ := p.nextAccount("agy", "gemini", nil)
	if file == nil || key != "agy-2" {
		t.Fatal("saved order ignored")
	}
}

func checkAgySelectedGone(t *testing.T) {
	p, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	p.cli["agy"].StartAgent = agyTurnPeer(t, f, "b", nil)
	// The selected account is disconnected just as acquire takes its first slot read.
	f.onRead = func(n int) {
		if n == 1 {
			designOK(t, os.Remove(filepath.Join(p.dir, "agy-auth.json")))
		}
	}
	resp, err := p.Complete(t.Context(), codex.Request{Provider: "agy", Model: "gemini"})
	designOK(t, err)
	if resp.Account != "agy-2" || len(resp.Tried) != 0 {
		t.Fatal("execution attributed to disconnected key", resp.Account, len(resp.Tried))
	}
}

func checkAgyPendingRequests(t *testing.T) {
	p, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	f.processes = true
	p.cli["agy"].StartAgent = agyTurnPeer(t, f, "a", nil)
	req := codex.Request{Provider: "agy", Model: "gemini"}
	resp, err := p.Complete(t.Context(), req)
	designOK(t, err)
	if resp.Account != "agy" {
		t.Fatal("same account did not execute beside terminal agy")
	}
	p.saveQuota(t.Context(), "agy", codex.Quota{Windows: []codex.QuotaWindow{{Label: "1주 · Gemini", UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}})
	_, err = p.Complete(t.Context(), req)
	if !errors.Is(err, codex.ErrProviderUnavailable) || f.writes != 0 || f.cred.User != "a" {
		t.Fatal("terminal agy did not protect account switch", err)
	}
	f.processes = false
	p.saveQuota(t.Context(), "agy", codex.Quota{Windows: []codex.QuotaWindow{{Label: "1주 · Gemini", UsedPercent: 0, ResetsAt: time.Now().Add(time.Hour)}}})
	designOK(t, f.slot.add(t.Context()))
	_, err = p.Complete(t.Context(), req)
	if !errors.Is(err, codex.ErrProviderUnavailable) || !strings.Contains(err.Error(), "agy 계정 추가 중") {
		t.Fatal("pending addition not shown as temporary wait", err)
	}
	f.cred = agyCredential("d", "new-d")
	// New clients share the launcher configured before the first launch.
	p.agyClients = nil
	p.cli["agy"].StartAgent = agyTurnPeer(t, f, "a", nil)
	resp, err = p.Complete(t.Context(), req)
	designOK(t, err)
	if resp.Account != "agy" || agyState(t, f).Adding || len(accountFiles(p.dir, "agy")) != 3 {
		t.Fatal("new login did not release addition")
	}
}

func checkAgyStartFailure(t *testing.T) {
	_, f := newAgyFixture(t)
	seedAgy(t, f, "a")
	start := f.slot.start("agy", func(context.Context, string, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		return nil, nil, nil, errors.New("start failed")
	})
	_, _, stop, err := start(t.Context(), "", []string{"agy", "acp"}, nil)
	if err == nil || stop != nil || len(agyState(t, f).Holders) != 0 || f.wakes != 1 {
		t.Fatal("failed start retained holder", err)
	}
}

// Observe the cleanup context at the file-lock boundary while settlement owns
// the real lock. Signals, not elapsed time, order collection and settlement.
func checkAgyReleaseContention(t *testing.T) {
	_, f := newAgyFixture(t)
	seedAgy(t, f, "a", "b")
	stopped := make(chan struct{})
	wakes := make(chan struct{}, 4)
	f.slot.wake = func() { wakes <- struct{}{} }
	start := f.slot.start("agy", func(context.Context, string, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		return nil, nil, func() error { close(stopped); return nil }, nil
	})
	request, cancelRequest := context.WithCancel(contractContext(t))
	defer cancelRequest()
	_, _, stop, err := start(request, "", []string{"agy", "acp"}, nil)
	designOK(t, err)
	f.cred = agyCredential("a", "renewed-a")
	lockCalls := make(chan context.Context, 4)
	lock := f.slot.lock
	f.slot.lock = func(ctx context.Context, path string) (func() error, error) {
		lockCalls <- ctx
		return lock(ctx, path)
	}
	identifying, finishIdentity := make(chan struct{}), make(chan struct{})
	f.slot.identify = func(context.Context) (string, codex.Quota, error) {
		close(identifying)
		<-finishIdentity
		return "a", codex.Quota{}, nil
	}
	settled, released := make(chan error, 1), make(chan error, 1)
	// Always unblock and join both owners before the fixture closes its store.
	defer func() {
		close(finishIdentity)
		designOK(t, awaitSignal(t, settled))
		designOK(t, awaitSignal(t, released))
		compareEqual(t, len(agyState(t, f).Holders), 0)
		compareEqual(t, len(wakes), 2) // adoption and the last execution release
		designOK(t, agyAcquire(t, f, "agy-2")())
	}()
	ctx := contractContext(t)
	go func() { _, err := f.slot.adopt(ctx); settled <- err }()
	go func() {
		select {
		case <-identifying:
		case <-finishIdentity: // also collect the child when the test fails early
		}
		cancelRequest()
		released <- stop()
	}()
	awaitSignal(t, stopped)
	awaitSignal(t, lockCalls) // settlement acquired first
	cleanup := awaitSignal(t, lockCalls)
	if _, bounded := cleanup.Deadline(); bounded {
		t.Error("cleanup can abandon a holder before settlement releases its lock")
	}
	if cleanup.Done() != nil || cleanup.Err() != nil {
		t.Error("cleanup lock acquisition can be canceled before settlement ends")
	}
	select {
	case err := <-released:
		released <- err // cleanup still joins the failed release
		t.Errorf("release abandoned its holder while settlement held the lock: %v", err)
	default:
	}
}

func checkAgyReleaseRetry(t *testing.T) {
	for _, stage := range []string{"read", "save"} {
		t.Run(stage, func(t *testing.T) {
			_, f := newAgyFixture(t)
			seedAgy(t, f, "a", "b")
			release := agyAcquire(t, f, "agy")
			path := filepath.Join(f.slot.dir, "agy-slot.json")
			breakState := func() {
				designOK(t, os.Rename(path, path+".saved"))
				designOK(t, os.Mkdir(path, 0700))
			}
			alive := f.slot.alive
			if stage == "read" {
				breakState()
			} else {
				// snapshot has read the state before checking its holder PID.
				f.slot.alive = func(pid int) bool { breakState(); return alive(pid) }
			}
			if err := release(); !errors.Is(err, errSlotIO) {
				t.Errorf("expected failed cleanup, got %v", err)
			}
			f.slot.alive = alive
			designOK(t, os.Remove(path))
			designOK(t, os.Rename(path+".saved", path))
			compareEqual(t, len(agyState(t, f).Holders), 1)
			compareEqual(t, f.wakes, 0)
			designOK(t, release())
			designOK(t, release()) // successful cleanup is idempotent
			compareEqual(t, len(agyState(t, f).Holders), 0)
			compareEqual(t, f.wakes, 1)
			designOK(t, agyAcquire(t, f, "agy-2")())
		})
	}
}

func checkAgyOpaque(t *testing.T) {
	_, f := newAgyFixture(t)
	raw := "NEVER-LOG-THIS-CREDENTIAL"
	f.cred = agyCredential("a", raw)
	observed, err := f.slot.adopt(t.Context())
	designOK(t, err)
	saved, err := f.slot.account(observed.Key)
	designOK(t, err)
	if !reflect.DeepEqual(saved.Credential, f.cred) {
		t.Fatal("opaque fields not preserved")
	}
	for _, name := range []string{"agy-auth.json", "agy-slot.json"} {
		data, err := fileio.ReadFile(filepath.Join(f.slot.dir, name))
		designOK(t, err)
		if strings.Contains(string(data), raw) {
			t.Fatal("raw blob persisted")
		}
	}
	data, err := fileio.ReadFile(filepath.Join(f.slot.dir, "agy-auth.json"))
	designOK(t, err)
	var value map[string]json.RawMessage
	designOK(t, json.Unmarshal(data, &value))
	var credential map[string]json.RawMessage
	designOK(t, json.Unmarshal(value["credential"], &credential))
	var decoded []byte
	designOK(t, json.Unmarshal(credential["blob"], &decoded))
	if string(decoded) != raw {
		t.Fatal("base64 blob not reversible")
	}
	f.slot.read = func() (*codex.CLISlotCredential, error) { return nil, errors.New(raw) }
	_, err = f.slot.adopt(t.Context())
	if err == nil || strings.Contains(err.Error(), raw) {
		t.Fatal("credential read error leaked raw bytes")
	}
}

func agyTurnPeer(t *testing.T, f *fakeAgySlot, user string, during func()) codex.StartAgent {
	t.Helper()
	return func(_ context.Context, _ string, argv, _ []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		if !slices.Equal(argv, []string{"agy", "acp", "--disable-telemetry"}) || f.cred == nil || f.cred.User != user {
			t.Error("wrong process account or argv")
		}
		state := agyState(t, f)
		if len(state.Holders) == 0 {
			t.Error("process started without holder")
		}
		for _, holder := range state.Holders {
			if holder.Key != state.Active {
				t.Error("process attributed to a different slot account")
			}
		}
		if during != nil {
			during()
		}
		in, stdin := io.Pipe()
		stdout, out := io.Pipe()
		done := make(chan error, 1)
		go func() { defer out.Close(); done <- agyTurnReply(json.NewDecoder(in), json.NewEncoder(out)) }()
		return stdin, stdout, func() error {
			in.Close()
			out.Close()
			err := <-done
			if err != nil {
				t.Errorf("fake agy: %v", err)
			}
			return nil
		}, nil
	}
}

func agyTurnReply(in *json.Decoder, out *json.Encoder) error {
	for _, step := range []struct{ method, result string }{
		{"initialize", `{"protocolVersion":1}`},
		{"session/new", `{"sessionId":"slot-turn","configOptions":[{"id":"model","currentValue":"gemini"}]}`},
		{"session/set_config_option", `{"configOptions":[{"id":"model","currentValue":"gemini"}]}`},
		{"session/prompt", `{"stopReason":"end_turn"}`},
	} {
		var call struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := in.Decode(&call); err != nil {
			return err
		}
		if call.Method != step.method {
			return fmt.Errorf("expected %s, got %s", step.method, call.Method)
		}
		if err := out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "result": json.RawMessage(step.result)}); err != nil {
			return err
		}
	}
	return nil
}
