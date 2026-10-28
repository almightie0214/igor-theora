package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
)

func TestPushDevices(t *testing.T) {
	home := t.TempDir()
	p := newPushStore(home)
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})
	origin := "https://one.ts.net"
	a, aid := addPushDevice(t, p, origin, "a")
	_, bid := addPushDevice(t, p, origin, "b")
	var code int
	var err error
	if aid == bid {
		t.Fatal("different devices share an id")
	}
	if _, code, err = p.test(context.Background(), origin, aid); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	state, err := p.data()
	if err != nil || state.Positions[aid] != 1 || state.Positions[bid] != 0 {
		t.Fatalf("delivery positions: %+v %v", state.Positions, err)
	}
	again, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a", noPushBaseline)
	if err != nil || code != 200 || again["after"] != a["after"] {
		t.Fatal(again, code, err)
	}
	addPushGeneral(t, p)
	rows, code, err := p.notices(origin, bid, 0)
	if err != nil || code != 200 || rows["through"] != int64(2) || len(rows["notices"].([]consoleRow)) != 1 || rows["notices"].([]consoleRow)[0]["key"] != "general" {
		t.Fatal(rows, code, err)
	}
	checkPushDeviceReopen(t, home, origin, aid, bid)
	checkPushDeviceFailures(t, home, origin)
	t.Run("language", checkPushDeviceLanguage)
	t.Run("unsubscribe joins", func(t *testing.T) { checkPushDeviceJoin(t, origin) })
	t.Run("expired send cannot remove a new subscription", func(t *testing.T) { checkPushExpiredOverlap(t, origin) })
}

func checkPushDeviceLanguage(t *testing.T) {
	home := projectHome(t)
	p := newPushStore(t.TempDir())
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	origin := "https://one.ts.net"
	_, device := addPushDevice(t, p, origin, "language")
	addPushGeneral(t, p)
	var previous []consoleRow
	for _, language := range lang.Languages() {
		if err := lang.Save(home, language.Code); err != nil {
			t.Fatal(err)
		}
		if _, code, err := p.test(t.Context(), origin, device); err != nil || code != 200 {
			t.Fatal(code, err)
		}
		result, code, err := newPushStore(p.home).notices(origin, device, 0)
		if err != nil || code != 200 {
			t.Fatal(code, err)
		}
		rows := result["notices"].([]consoleRow)
		last := rows[len(rows)-1]
		want := lang.Text(language.Code, "테스트 알림입니다")
		if language.Code != "ko" && want == "테스트 알림입니다" {
			t.Fatal("missing test translation", language.Code)
		}
		if last["title"] != "Theora" || last["body"] != want || last["url"] != "/design" {
			t.Fatal(language.Code, last)
		}
		if len(previous) > 0 && !reflect.DeepEqual(previous, rows[:len(previous)]) {
			t.Fatal("language change rewrote journal", rows)
		}
		if rows[0]["body"] != "shared" {
			t.Fatal("user text changed", rows[0])
		}
		previous = rows
	}
}

func noPushBaseline() error { return nil }

func addPushDevice(t *testing.T, p *pushStore, origin, name string) (consoleRow, string) {
	row, code, err := p.subscribe(origin, "https://fcm.googleapis.com/"+name, noPushBaseline)
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	return row, row["device"].(string)
}

func addPushGeneral(t *testing.T, p *pushStore) {
	d, err := p.data()
	if err != nil {
		t.Fatal(err)
	}
	d.Seq++
	d.Journal = append(d.Journal, pushNotice{Seq: d.Seq, Key: "general", Body: "shared", URL: "/design"})
	d.Keys["general"] = true
	if err = p.saveData(d); err != nil {
		t.Fatal(err)
	}
}

func checkPushDeviceReopen(t *testing.T, home, origin, aid, bid string) {
	p := newPushStore(home)
	if _, code, _ := p.notices("https://two.ts.net", bid, 0); code != 404 {
		t.Fatal(code)
	}
	if _, code, _ := p.unsubscribe("https://two.ts.net", bid); code != 404 {
		t.Fatal(code)
	}
	rows, code, err := p.notices(origin, aid, 0)
	if err != nil || code != 200 || len(rows["notices"].([]consoleRow)) != 2 {
		t.Fatal(rows, code, err)
	}
	if _, code, err = p.unsubscribe(origin, aid); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	if _, code, err = p.unsubscribe(origin, aid); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	again, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a", noPushBaseline)
	if err != nil || code != 200 || again["after"] != int64(2) {
		t.Fatal(again, code, err)
	}
	if _, code, err = p.notices(origin, bid, 0); err != nil || code != 200 {
		t.Fatal(code, err)
	}
}

func checkPushDeviceFailures(t *testing.T, home, origin string) {
	p := newPushStore(home)
	t.Run("corrupt", func(t *testing.T) {
		path := filepath.Join(home, "data", "push.json")
		bad := []byte("broken")
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if _, code, _ := p.subscribe(origin, "https://fcm.googleapis.com/c", noPushBaseline); code != 500 {
			t.Fatal(code)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(bad) {
			t.Fatal(string(got), err)
		}
	})
	t.Run("write failure", func(t *testing.T) {
		home := t.TempDir()
		p := newPushStore(home)
		row, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a", noPushBaseline)
		if err != nil || code != 200 {
			t.Fatal(code, err)
		}
		path := filepath.Join(home, "config", "push.json")
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		p.write = func(string, any) error { return errors.New("write failed") }
		if _, code, _ = p.unsubscribe(origin, row["device"].(string)); code != 500 {
			t.Fatal(code)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(before) != string(after) {
			t.Fatal(err)
		}
		blocked := filepath.Join(home, "secret-blocked")
		if err := os.WriteFile(blocked, []byte("block"), 0600); err != nil {
			t.Fatal(err)
		}
		p.write = func(_ string, value any) error { return pushWrite(filepath.Join(blocked, "push.json"), value) }
		if _, code, err = p.unsubscribe(origin, row["device"].(string)); code != 500 || err == nil || strings.Contains(err.Error(), "secret-blocked") {
			t.Fatalf("write failure leaked path: %d %v", code, err)
		}
		after, err = os.ReadFile(path)
		if err != nil || string(before) != string(after) {
			t.Fatalf("failed write changed config: %v", err)
		}
		if _, code, _ = p.test(context.Background(), origin, row["device"].(string)); code != 500 {
			t.Fatal(code)
		}
	})
}
