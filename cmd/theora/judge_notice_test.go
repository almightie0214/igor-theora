package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestJevNotice(t *testing.T) {
	for _, mode := range []string{"absent", "home journal", "removed journal", "keys only", "journal only", "alias failure", "row failure", "bad month", "bad pair", "broken JSON"} {
		t.Run(mode, func(t *testing.T) { checkJevNoticeTransfer(t, mode) })
	}
	t.Run("PC observation and policy", checkJevNoticePolicy)
	t.Run("last old UI event", checkJevNoticeUI)
}

type jevNoticeCase struct {
	home     string
	at       time.Time
	settings *config.Judge
	paths    []string
	stores   []*store.Store
	push     *pushStore
	control  *consoleControl
}

func newJevNoticeCase(t *testing.T) *jevNoticeCase {
	testHome(t)
	home, err := config.HomeDir()
	designOK(t, err)
	price := 1.0
	f := &jevNoticeCase{home: home, at: time.Date(2026, 7, 1, 0, 30, 0, 0, time.FixedZone("east", 3600)),
		settings: &config.Judge{Provider: "typesafe", Model: "jev-preview", MonthlyUSDCap: 1, USDPerMillionInput: &price}}
	entries := []projectEntry{}
	for _, name := range []string{"alpha", "beta"} {
		root := t.TempDir()
		writeTestFile(t, projectConfigPath(root), `{"project":{"branch":"main"}}`)
		s, err := store.Open(filepath.Join(root, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		t.Cleanup(func() { designOK(t, s.Close()) })
		f.paths, f.stores = append(f.paths, root), append(f.stores, s)
		entries = append(entries, projectEntry{Name: name, Path: root})
	}
	writeConsoleSourceRegistry(t, filepath.Dir(home), entries)
	f.push = newPushStore(home)
	f.control = newConsoleControl(contractContext(t), f.paths[0], "", newConsoleSignals(contractContext(t)))
	f.control.now = func() time.Time { return f.at }
	f.saveSettings(t)
	return f
}

func (f *jevNoticeCase) saveSettings(t *testing.T) {
	writeTestFile(t, filepath.Join(f.home, "config", "theora.json"), string(mustJSON(t, map[string]any{"judge": f.settings})))
}

func (f *jevNoticeCase) audit(t *testing.T, index int, tokens int64) {
	designOK(t, f.stores[index].AddJudgeUsage(contractContext(t), store.JudgeUsage{
		At: f.at, Purpose: "lessons", Model: "typesafe:jev-preview", InputTokens: tokens}))
}

// Fixed journal fixture from 94d7ce729731bb797ece3dbab107f28a19da7934:
// pushJudgeNotice used "judge-90:" + now.UTC().Format("2006-01"); recordNotices paired project + NUL + key.
const oldJevJournal = `{"seq":7,"keys":{"removed-source\u0000judge-90:2026-06":true,"other\u0000turn:1":true},"journal":[{"seq":7,"project":"removed-source","key":"judge-90:2026-06","title":"saved title","body":"saved body","url":"/settings"}],"positions":{}}`

func jevNoticeSeed(t *testing.T, p *pushStore, mode string) pushData {
	var d pushData
	designOK(t, json.Unmarshal([]byte(oldJevJournal), &d))
	switch mode {
	case "home journal":
		delete(d.Keys, "removed-source\x00judge-90:2026-06")
		d.Keys["\x00judge-90:2026-06"] = true
		d.Journal[0].Project = ""
	case "keys only", "bad pair":
		d.Journal = nil
	case "journal only":
		delete(d.Keys, "removed-source\x00judge-90:2026-06")
	case "absent", "row failure":
		delete(d.Keys, "removed-source\x00judge-90:2026-06")
		d.Journal = nil
	case "bad month":
		d.Journal[0].Key = "judge-90:2026-13"
	case "broken JSON":
		writeTestFile(t, filepath.Join(p.home, "data", "push.json"), "broken")
		return d
	}
	if mode == "bad pair" {
		d.Keys["judge-90:2026-06"] = true
	}
	designOK(t, p.saveData(d))
	return d
}

func checkJevNoticeTransfer(t *testing.T, mode string) {
	f := newJevNoticeCase(t)
	origin := "https://one.ts.net"
	_, a := addPushDevice(t, f.push, origin, "a")
	before := jevNoticeSeed(t, f.push, mode)
	if mode == "broken JSON" {
		f.audit(t, 0, 900000)
		if err := f.control.recordJudgeNotices(contractContext(t), f.push); err == nil {
			t.Fatal("corrupt journal was hidden")
		}
		data, err := os.ReadFile(filepath.Join(f.home, "data", "push.json"))
		if err != nil || string(data) != "broken" {
			t.Fatal(string(data), err)
		}
		return
	}
	_, b := addPushDevice(t, f.push, origin, "b")
	before.Positions[a], before.Positions[b] = 6, 7
	designOK(t, f.push.saveData(before))
	configBefore, _, err := f.push.config()
	designOK(t, err)
	designOK(t, consoleInboxWrite(f.paths[0], []string{"judge-90:2026-06"}))
	f.audit(t, 0, 900000)
	failed := mode == "alias failure" || mode == "row failure"
	writeErr := errors.New("journal write failed")
	if failed {
		f.push.write = func(string, any) error { return writeErr }
	}
	err = f.control.recordJudgeNotices(contractContext(t), f.push)
	if mode == "bad month" || mode == "bad pair" {
		if err == nil {
			t.Fatal("invalid old key was accepted")
		}
		if got := pushWatchData(t, f.push); !reflect.DeepEqual(got, before) {
			t.Fatal("invalid state changed", got)
		}
		return
	}
	if failed {
		if !errors.Is(err, writeErr) {
			t.Fatal("write error hidden", err)
		}
		if got := pushWatchData(t, f.push); !reflect.DeepEqual(got, before) {
			t.Fatal("failed write changed state", got)
		}
		f.push = newPushStore(f.home)
		err = f.control.recordJudgeNotices(contractContext(t), f.push)
	}
	designOK(t, err)
	checkJevNoticeTransferResult(t, f, mode, before, configBefore, origin, a, b)
}

func checkJevNoticeTransferResult(t *testing.T, f *jevNoticeCase, mode string, before pushData, cfg pushConfig, origin, a, b string) {
	after := pushWatchData(t, newPushStore(f.home))
	want := before
	want.Keys = map[string]bool{}
	for key, value := range before.Keys {
		want.Keys[key] = value
	}
	want.Keys["\x00jev-warning:2026-06"] = true
	fresh := mode == "absent" || mode == "row failure"
	if fresh {
		want.Seq++
		if after.Seq != want.Seq || len(after.Journal) != 1 || after.Journal[0].Key != "jev-warning:2026-06" || after.Journal[0].Project != "" {
			t.Fatal("new PC event not committed", after)
		}
		want.Journal = after.Journal
	}
	if !reflect.DeepEqual(after, want) {
		t.Fatal("handoff changed original event/positions", after, want)
	}
	checkJevNoticeDevices(t, f, cfg, origin, a, b, fresh, want.Seq)
	// An interruption after the file replacement must not produce another sequence on reopen.
	designOK(t, f.control.recordJudgeNotices(contractContext(t), newPushStore(f.home)))
	if got := pushWatchData(t, f.push); !reflect.DeepEqual(got, after) {
		t.Fatal("reopen duplicated event", got)
	}
}

func checkJevNoticeDevices(t *testing.T, f *jevNoticeCase, cfg pushConfig, origin, a, b string, fresh bool, seq int64) {
	gotConfig, _, err := newPushStore(f.home).config()
	if err != nil || !reflect.DeepEqual(gotConfig, cfg) {
		t.Fatal("subscription moved", gotConfig, err)
	}
	hidden, err := consoleInboxRead(f.paths[0])
	if err != nil || !reflect.DeepEqual(hidden, []string{"judge-90:2026-06"}) {
		t.Fatal("hidden state changed", hidden, err)
	}
	for _, device := range []string{a, b} {
		rows, code, err := f.push.notices(origin, device, 7)
		wantRows := 0
		if fresh {
			wantRows = 1
		}
		if err != nil || code != 200 || len(rows["notices"].([]consoleRow)) != wantRows || rows["through"] != seq {
			t.Fatal(rows, code, err)
		}
	}
}

func checkJevNoticePolicy(t *testing.T) {
	f := newJevNoticeCase(t)
	ctx := contractContext(t)
	f.audit(t, 0, 449999)
	f.audit(t, 1, 450000)
	designOK(t, f.control.recordJudgeNotices(ctx, f.push))
	if got := pushWatchData(t, f.push); got.Seq != 0 {
		t.Fatal("rounded cost warned early", got)
	}
	f.audit(t, 0, 1)
	other := newConsoleControl(ctx, f.paths[1], "", newConsoleSignals(ctx))
	other.now = f.control.now
	start, arrived := make(chan struct{}), make(chan struct{}, 2)
	done := make(chan error, 2)
	for _, c := range []*consoleControl{f.control, other} {
		go func() { arrived <- struct{}{}; <-start; done <- c.recordJudgeNotices(ctx, f.push) }()
	}
	for range 2 {
		<-arrived
	}
	close(start)
	for range 2 {
		designOK(t, <-done)
	}
	before := pushWatchData(t, f.push)
	if before.Seq != 1 || before.Journal[0].Key != "jev-warning:2026-06" {
		t.Fatal("PC sum / concurrent event", before)
	}
	price := 10.0
	f.settings.USDPerMillionInput, f.settings.MonthlyUSDCap = &price, 100
	f.saveSettings(t)
	designOK(t, f.control.recordJudgeNotices(ctx, f.push))
	writeConsoleSourceRegistry(t, filepath.Dir(f.home), nil)
	f.settings.Provider = "codex"
	f.saveSettings(t)
	designOK(t, f.control.recordJudgeNotices(ctx, newPushStore(f.home)))
	if got := pushWatchData(t, f.push); !reflect.DeepEqual(got, before) {
		t.Fatal("price/cap/mode/unregister republished", got)
	}
	// Persisted warnings are delivered even after the UI misses an entire UTC month.
	f.push = newPushStore(t.TempDir())
	rows, err := judgeNotices(ctx, f.home)
	designOK(t, err)
	designOK(t, f.push.recordNotices(rows, false))
	if got := pushWatchData(t, f.push); len(got.Journal) != 1 {
		t.Fatal("unregistered warning lost", got)
	}
	t.Run("next month and lowered cap", func(t *testing.T) { checkJevNoticeNextMonth(t, f, before) })
}

func checkJevNoticeNextMonth(t *testing.T, f *jevNoticeCase, before pushData) {
	f.push = newPushStore(f.home)
	f.at = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	writeConsoleSourceRegistry(t, filepath.Dir(f.home), []projectEntry{{Name: "alpha", Path: f.paths[0]}, {Name: "beta", Path: f.paths[1]}})
	f.audit(t, 1, 1000000)
	for _, mode := range []string{"unlimited", "local", "chat", "below"} {
		f.settings.Provider, f.settings.URL, f.settings.MonthlyUSDCap = "typesafe", "", 0
		switch mode {
		case "local":
			f.settings.URL, f.settings.MonthlyUSDCap = "http://localhost", 1
		case "chat":
			f.settings.Provider, f.settings.MonthlyUSDCap = "codex", 1
		case "below":
			f.settings.MonthlyUSDCap = 100
		}
		f.saveSettings(t)
		designOK(t, f.control.recordJudgeNotices(contractContext(t), f.push))
		if got := pushWatchData(t, f.push); !reflect.DeepEqual(got, before) {
			t.Fatal(mode, got)
		}
	}
	f.settings.MonthlyUSDCap = 1
	f.saveSettings(t)
	designOK(t, f.control.recordJudgeNotices(contractContext(t), f.push))
	after := pushWatchData(t, f.push)
	if after.Seq != 2 || after.Journal[1].Key != "jev-warning:2026-07" {
		t.Fatal("next UTC month lost", after)
	}
}

func checkJevNoticeUI(t *testing.T) {
	testHome(t)
	home, err := config.HomeDir()
	designOK(t, err)
	p := newPushStore(home)
	s, err := store.Open(filepath.Join(home, "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	at := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	entered, ended := make(chan struct{}), make(chan struct{})
	f := newUIShutdown(t, func(f *uiShutdownTest) {
		f.workEnded, f.c.now = ended, func() time.Time { return at }
		f.c.projectAdd = func(ctx context.Context, _ arguments, _ string, _ io.Writer) (int, error) {
			close(entered)
			<-ctx.Done()
			defer close(ended)
			_, err := s.RecordJevSpend(context.WithoutCancel(ctx), []store.JevSpend{{Key: "last", Kind: "usage", Source: "jev", At: at, EstimatedUSD: 5}}, at, 5)
			if err == nil {
				// The outgoing UI writes the fixed old format after cancellation, before join returns.
				err = os.WriteFile(filepath.Join(home, "data", "push.json"), []byte(oldJevJournal), 0600)
			}
			return 1, err
		}
		start := f.c.start
		f.c.start = func(binary string, args []string, dir, log string) (int, func() error, error) {
			pid, wait, err := start(binary, args, dir, log)
			if err != nil {
				return pid, wait, err
			}
			incoming := newConsoleControl(contractContext(t), f.c.home, "", newConsoleSignals(contractContext(t)))
			incoming.now = f.c.now
			return pid, wait, incoming.recordJudgeNotices(contractContext(t), newPushStore(home))
		}
	})
	requestDone := make(chan struct{})
	body := string(mustJSON(t, map[string]string{"name": "new", "path": t.TempDir()}))
	go func() {
		defer close(requestDone)
		resp, err := f.request(t, "POST", "/project/add", body)
		if err == nil {
			resp.Body.Close()
		}
	}()
	awaitSignal(t, entered)
	f.post(t, "/ui/restart", "{}")
	awaitSignal(t, requestDone)
	f.finish(t, nil, true)
	d := pushWatchData(t, p)
	if d.Seq != 7 || len(d.Journal) != 1 || d.Journal[0].Key != "judge-90:2026-06" || !d.Keys["\x00jev-warning:2026-06"] {
		t.Fatal("last outgoing event not handed off", d)
	}
}

func checkPushWatchJev(t *testing.T) {
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	p.home = filepath.Join(w.homeDir, ".theora")
	at := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	w.control.now = func() time.Time { return at }
	var failing bool
	var mu sync.Mutex
	p.write = func(path string, value any) error {
		mu.Lock()
		defer mu.Unlock()
		if d, ok := value.(pushData); ok && d.Keys["\x00jev-warning:2026-06"] && failing {
			return errors.New("journal write failed")
		}
		return pushWrite(path, value)
	}
	cancel, done := w.start()
	defer w.stop(cancel, done)
	w.next()
	designOK(t, w.other.AddJudgeUsage(w.ctx, store.JudgeUsage{At: at, Purpose: "lessons", Model: "typesafe:jev-preview", InputTokens: 120000000}))
	mu.Lock()
	failing = true
	mu.Unlock()
	w.tick()
	if d := pushWatchData(t, p); d.Seq != 0 {
		t.Fatal("failed write advanced", d)
	}
	mu.Lock()
	failing = false
	mu.Unlock()
	w.control.signals.change(w.project, []string{"jev_spend"})
	w.proceed()
	w.next()
	if d := pushWatchData(t, p); d.Seq != 1 || d.Journal[0].Key != "jev-warning:2026-06" {
		t.Fatal("home signal did not retry fixed event", d)
	}
}

func checkPushAPIJev(t *testing.T) {
	f := newJevNoticeCase(t)
	ctx := contractContext(t)
	f.audit(t, 0, 900000)
	_, err := (&jevCall{home: f.home}).observe(ctx, f.settings, f.at, nil)
	designOK(t, err)
	// Let a UTC month pass with the UI stopped before registering the second device.
	f.at = f.at.UTC().AddDate(0, 1, 0)
	f.control.push = f.push
	origin := "https://one.ts.net"
	_, a := addPushDevice(t, f.push, origin, "a")
	h := uiHandlerControl(nil, f.control.home, "127.0.0.1:1234", "", f.control.signals, f.control)
	original, _, err := f.push.config()
	designOK(t, err)
	f.push.write = func(path string, value any) error {
		if d, ok := value.(pushData); ok && d.Keys["\x00jev-warning:2026-06"] {
			return errors.New("write failed")
		}
		return pushWrite(path, value)
	}
	body := `{"endpoint":"https://fcm.googleapis.com/b"}`
	response := pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", body, nil)
	if response.Code != 500 {
		t.Fatal("failed warning baseline registered device", response.Code, response.Body)
	}
	cfg, _, err := f.push.config()
	if err != nil || !reflect.DeepEqual(cfg, original) {
		t.Fatal("failed baseline changed devices", cfg, err)
	}
	f.push.write = pushWrite
	response = pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", body, nil)
	var registered struct {
		Device string `json:"device"`
		After  int64  `json:"after"`
	}
	designOK(t, json.Unmarshal(response.Body.Bytes(), &registered))
	if response.Code != 200 || registered.After != 1 {
		t.Fatal(response.Code, response.Body)
	}
	for _, device := range []string{a, registered.Device} {
		rows, code, err := f.push.notices(origin, device, 0)
		want := 0
		if device == a {
			want = 1
		}
		if err != nil || code != 200 || len(rows["notices"].([]consoleRow)) != want || rows["through"] != int64(1) {
			t.Fatal(device, rows, code, err)
		}
	}
}
