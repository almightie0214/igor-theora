package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/theora"
)

const releases = "https://github.com/almightie0214/igor-theora/releases/"

// release is what update.json tells beside the setup of a release.
type release struct {
	Version   string `json:"version"`
	ReadsFrom string `json:"reads_from"` // the oldest release whose data it opens
	SHA256    string `json:"sha256"`
}

// update is what the window shows of a newer release. Nothing of it is installed until the person says so.
type update struct {
	Own    string `json:"own"`
	Latest string `json:"latest,omitempty"`
	Newer  bool   `json:"newer,omitzero"`
	Barred bool   `json:"barred,omitzero"` // the newest does not open the data of this one
	Hidden bool   `json:"hidden,omitzero"` // the person wants no banner of this release until the app starts again
	// Step is check, load, ask while the person decides about Work, or start until the setup ends the app.
	Step    string              `json:"step,omitempty"`
	Percent int                 `json:"percent"`
	Work    []conversation.Work `json:"work,omitempty"`
	// Error is why no update came about, and Unchecked why nobody knows of the newest.
	Error     string `json:"error,omitempty"`
	Unchecked string `json:"unchecked,omitempty"`

	newest release
	told   string // the last release that a notice told of
	away   bool   // asked for on a screen outside this window, so nobody may be here to approve or answer
	setup  string // the setup that was downloaded and is what the release says
}

// numbers reads a release like 0.3.1. Its text becomes part of addresses and file names, so nothing else passes.
func numbers(version string) []int {
	if !regexp.MustCompile(`^\d{1,5}(\.\d{1,5}){2}$`).MatchString(version) {
		return nil
	}
	var list []int
	for _, part := range strings.Split(version, ".") {
		n, _ := strconv.Atoi(part)
		list = append(list, n)
	}
	return list
}

func (d *desktop) updateDir() string { return filepath.Join(d.home, "setup", "update") }

// watchUpdates looks for a newer release now and every hour. An app built from source has no release, and looks for no other.
func (d *desktop) watchUpdates() {
	if numbers(theora.Version) == nil || measuring {
		return
	}
	d.update = &update{Own: theora.Version}
	go d.tellScreens()
	d.setupFailed()
	if notice := d.setupMessage("notice.txt"); notice != "" {
		d.addError(notice)
	}
	go func() {
		d.clearSetup()
		hour := time.NewTicker(time.Hour)
		defer hour.Stop()
		for {
			d.post(d.lookForUpdate)
			select {
			case <-hour.C:
			case <-d.app.Context().Done():
				return
			}
		}
	}()
}

// sharedUpdate is what the other screens of a console are to show of an update.
type sharedUpdate struct {
	session *theora.DesktopSession
	state   []byte
}

// shareUpdate has the screens outside this window show what it knows. Only the latest waits to be told.
func (d *desktop) shareUpdate() {
	if d.update == nil || d.session == nil {
		return
	}
	state, _ := json.Marshal(d.update)
	if bytes.Equal(state, d.shared) {
		return
	}
	d.shared = state
	select {
	case <-d.sharing:
	default:
	}
	d.sharing <- sharedUpdate{d.session, state}
}

// shareAgain follows a new connection: the console forgot what it was told when the last one ended.
func (d *desktop) shareAgain() {
	d.shared = nil
	d.shareUpdate()
}

func (d *desktop) tellScreens() {
	for {
		select {
		case s := <-d.sharing:
			if err := s.session.TellUpdate(s.state); err != nil && !d.closing.Load() && !s.session.Closed() {
				d.post(func() {
					d.report(lang.Errorf("업데이트 상태를 폰과 브라우저에 알리지 못했습니다 · %w", err))
				})
			}
		case <-d.app.Context().Done():
			return
		}
	}
}

// clearSetup removes the setup that installed this release. It opened the app and may still be about to end.
func (d *desktop) clearSetup() {
	for left := 60; ; left-- {
		err := fileio.RemoveAll(d.updateDir())
		if err == nil {
			return
		}
		if left == 0 {
			d.post(func() {
				d.report(lang.Errorf("업데이트에 쓴 설치 파일을 지우지 못했습니다 · %w", err))
			})
			return
		}
		select {
		case <-time.After(time.Second):
		case <-d.app.Context().Done():
			return
		}
	}
}

// setupFailed takes what a setup left when it could not do all.
func (d *desktop) setupFailed() {
	if why := d.setupMessage("failure.txt"); why != "" {
		d.endUpdate(why)
	}
}

func (d *desktop) setupMessage(name string) string {
	path := filepath.Join(d.updateDir(), name)
	why, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err == nil {
		err = os.Remove(path)
	}
	if err != nil {
		why = append(why, ("\n" + err.Error())...)
	}
	return strings.TrimSpace(string(why))
}

func (d *desktop) endUpdate(why string) {
	u := d.update
	u.Step, u.Work, u.Error, u.Hidden = "", nil, why, false
	d.render()
}

func (d *desktop) noUpdate(err error) {
	d.endUpdate(lang.Say("업데이트하지 못했습니다 · %w", err))
}

// updateAsked does what the person chose in the window, or away from it on a phone or in a browser.
func (d *desktop) updateAsked(what string, away bool) {
	u := d.update
	if u == nil || d.closing.Load() {
		return
	}
	switch what {
	case "check":
		d.lookForUpdate()
	case "load":
		d.loadUpdate(away)
	case "start":
		if u.Step == "ask" { // Another screen may have answered first.
			u.away = away
			d.startSetup()
		}
	case "cancel":
		if u.Step == "ask" {
			u.Step, u.Work = "", nil
		}
		d.render()
	case "hide":
		u.Hidden, u.Error = true, ""
		d.render()
	}
}

func (d *desktop) lookForUpdate() {
	u := d.update
	if u.Step != "" {
		return
	}
	u.Step = "check"
	d.render()
	go func() {
		newest, err := newestRelease(d.app.Context())
		d.post(func() {
			if u.Step != "check" {
				return // The person pressed the button meanwhile, which looks for itself.
			}
			u.Step = ""
			if err != nil {
				u.Unchecked = err.Error()
			} else {
				u.know(newest)
				d.tellOfUpdate()
			}
			d.render()
		})
	}()
}

func (u *update) know(newest release) {
	u.Unchecked = ""
	u.Hidden = u.Hidden && newest == u.newest
	u.newest, u.Latest = newest, newest.Version
	u.Newer = slices.Compare(numbers(theora.Version), numbers(newest.Version)) < 0
	u.Barred = slices.Compare(numbers(theora.Version), numbers(newest.ReadsFrom)) < 0
}

// updateNotice is the notice of a newer release. Pressing it opens the window with its banner.
const updateNotice = "update"

// tellOfUpdate tells once of each release that the button installs, unless the person looks at the window and its banner.
func (d *desktop) tellOfUpdate() {
	u := d.update
	if !u.Newer || u.Barred || u.told == u.Latest {
		return
	}
	u.told = u.Latest
	d.notify(theora.Notice{ID: updateNotice, Path: updateNotice, Title: lang.Say("업데이트가 가능합니다")})
}

func download(ctx context.Context, address string) (*http.Response, error) {
	client := codex.NewHTTPClient(time.Minute)
	client.CheckRedirect = nil // GitHub keeps the files elsewhere.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err == nil && resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		err = fmt.Errorf("%s · %s", address, resp.Status)
	}
	return resp, err
}

func newestRelease(ctx context.Context) (r release, err error) {
	resp, err := download(ctx, releases+"latest/download/update.json")
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&r)
	if err == nil && (numbers(r.Version) == nil || numbers(r.ReadsFrom) == nil) {
		err = lang.Errorf("배포 정보를 읽을 수 없습니다 · %q", r)
	}
	return r, err
}

// loadUpdate looks for the newest again, since a release may have come after the window told of one.
func (d *desktop) loadUpdate(away bool) {
	u := d.update
	if u.Step != "" && u.Step != "check" {
		return
	}
	again := u.Error != ""
	u.away = away
	u.Step, u.Percent, u.Error = "load", 0, ""
	d.render()
	go func() {
		newest, err := newestRelease(d.app.Context())
		d.post(func() {
			if err != nil {
				d.noUpdate(err)
				return
			}
			u.know(newest)
			// A setup that could not do all may have left this release, and doing it again mends it.
			if u.Barred || !u.Newer && !(again && u.Latest == u.Own) {
				d.endUpdate("")
				return
			}
			d.fetchUpdate(newest)
		})
	}()
}

// fetchUpdate downloads the setup while everything goes on, and then sees whether something would be cut.
func (d *desktop) fetchUpdate(newest release) {
	u := d.update
	go func() {
		path, err := d.fetchSetup(newest)
		d.post(func() {
			if err != nil {
				d.noUpdate(err)
				return
			}
			u.setup = path
			d.askToUpdate()
		})
	}()
}

func sumOf(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	return fmt.Sprintf("%x", sum.Sum(nil)), err
}

// fetchSetup downloads the setup of a release, unless it is there from before.
func (d *desktop) fetchSetup(r release) (string, error) {
	name := "Theora-" + r.Version + "-x64.exe"
	path := filepath.Join(d.updateDir(), name)
	if got, err := sumOf(path); err == nil && got == r.SHA256 {
		return path, nil
	}
	if err := os.MkdirAll(d.updateDir(), 0o700); err != nil {
		return "", err
	}
	resp, err := download(d.app.Context(), releases+"download/v"+r.Version+"/"+name)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	part, err := os.Create(path + ".part")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(io.MultiWriter(part, &loaded{d: d, all: resp.ContentLength}), resp.Body)
	if err = errors.Join(err, part.Close()); err != nil {
		return "", err
	}
	got, err := sumOf(part.Name())
	if err != nil {
		return "", err
	}
	if got != r.SHA256 {
		return "", lang.Errorf("받은 설치 파일이 배포한 것과 다릅니다 · SHA-256 %s", got)
	}
	return path, fileio.Rename(part.Name(), path)
}

// loaded tells the window how much of the setup is here.
type loaded struct {
	d         *desktop
	all, here int64
	told      int
}

func (l *loaded) Write(p []byte) (int, error) {
	l.here += int64(len(p))
	if l.all <= 0 {
		return len(p), nil // The server did not tell how much there is.
	}
	if percent := int(l.here * 100 / l.all); percent != l.told {
		l.told = percent
		l.d.post(func() {
			l.d.update.Percent = percent
			l.d.render()
		})
	}
	return len(p), nil
}

// askToUpdate goes on by itself only when nothing is at work.
func (d *desktop) askToUpdate() {
	session := d.session
	if session == nil {
		d.noUpdate(lang.Errorf("콘솔 연결이 끊겼습니다"))
		return
	}
	go func() {
		work, err := session.AtWork()
		d.post(func() {
			if err != nil {
				d.noUpdate(err)
			} else if len(work) == 0 {
				d.startSetup()
			} else {
				d.update.Step, d.update.Work = "ask", work
				if !d.update.away {
					d.open()
				}
				d.render()
			}
		})
	}()
}

// startSetup hands over to the setup, which ends this app as any setup does and opens the new one. It shows a window only
// when it takes long or needs an approval. With nobody here to approve it, it tells so instead and leaves the app running.
func (d *desktop) startSetup() {
	u := d.update
	if u.setup == "" {
		return
	}
	u.Step, u.Work = "start", nil
	d.render()
	args := "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /UPDATE=1 /PROFILE=0 /LANG=" + string(lang.Current())
	if u.away {
		args += " /APPROVE=0"
	}
	if err := theora.StartSetup(u.setup, args); err != nil {
		d.noUpdate(err)
		return
	}
	time.AfterFunc(time.Minute, func() {
		d.post(func() {
			if u.Step == "start" && !d.closing.Load() {
				d.noUpdate(lang.Errorf("설치 프로그램이 1분 동안 앱을 끝내지 않았습니다"))
			}
		})
	})
}
