package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func serveConsole(ctx context.Context, s *store.Store, project, address, wake string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	control := newConsoleControl(ctx, project, wake, newConsoleSignals(ctx))
	return control.serveConsole(ctx, cancel, s, address, wake)
}

func (c *consoleControl) serveConsole(ctx context.Context, cancel context.CancelFunc, s *store.Store, address, wake string) error {
	next, err := serveConsoleControl(ctx, cancel, s, c.home, address, wake, c)
	if err == nil && next != "" {
		_, wait, startErr := c.start(next, []string{"ui"}, c.home, "ui.log")
		if startErr != nil {
			return startErr
		}
		go func() { _ = wait() }()
	}
	return err
}

func serveConsoleControl(ctx context.Context, cancel context.CancelFunc, s *store.Store, project, address, wake string, control *consoleControl) (next string, err error) {
	defer func() { cancel(); control.joinWork() }()
	listener, err := listenConsole(ctx, address)
	if err != nil {
		return "", err
	}
	defer listener.Close()
	closeHub, err := startChangeHub(ctx, project, control.signals)
	if err != nil {
		return "", err
	}
	defer closeHub()
	pidPath := runtimePath(project, "ui.pid")
	if err := writeRuntimeSignal(project, "ui.pid"); err != nil {
		return "", err
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		return "", err
	}
	defer removeUIPID(pidPath, os.Getpid())
	signals := control.signals
	stopWatches, err := signals.watchProjects(ctx, project)
	if err != nil {
		return "", err
	}
	defer stopWatches()
	telegramDone := make(chan struct{})
	go func() { defer close(telegramDone); control.telegram.poll(ctx, s, (clock{}).Wait) }()
	noticesDone := make(chan error, 1)
	go func() { noticesDone <- control.telegram.watch(ctx) }()
	defer func() { cancel(); <-telegramDone; err = errors.Join(err, <-noticesDone) }()
	server := &http.Server{Handler: control.handler(uiHandlerControl(s, project, listener.Addr().String(), wake, signals, control)), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	stopTray, trayDone, exitErr := control.tray(control.trayMenu, control.traySelect)
	if exitErr == nil {
		next, exitErr = consoleUIExit(ctx, control, done, trayDone)
	}
	if next != "" {
		signals.publish(4)
		_ = (clock{}).Wait(ctx, time.Second)
	}
	// Close admission before Shutdown; Close alone does not wait for handlers.
	cancel()
	control.mu.Lock()
	control.closing = true
	control.mu.Unlock()
	if stopTray != nil {
		exitErr = errors.Join(exitErr, stopTray())
	}
	shutdown, stop := context.WithTimeout(context.Background(), control.shutdownWait)
	defer stop()
	err = exitErr
	if shutdownErr := server.Shutdown(shutdown); shutdownErr != nil {
		control.logger.Warn("ui shutdown forced", "error", shutdownErr)
		err = errors.Join(err, server.Close())
	}
	if exitErr == nil {
		if serveErr := <-done; !errors.Is(serveErr, http.ErrServerClosed) {
			err = errors.Join(err, serveErr)
		}
	}
	err = errors.Join(err, control.joinUI(trayDone))
	return next, err
}

func (c *consoleControl) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !c.admitWork() {
			uiRequestError(w, r, lang.Text(lang.Current(), "UI가 종료 중입니다"), http.StatusServiceUnavailable)
			return
		}
		defer c.workWG.Done()
		next.ServeHTTP(w, r)
	})
}

func (c *consoleControl) joinUI(tray <-chan error) error {
	var err error
	if tray != nil {
		for result := range tray {
			err = errors.Join(err, result)
		}
	}
	c.joinWork()
	return err
}

func (c *consoleControl) admitWork() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing || c.ctx.Err() != nil {
		return false
	}
	c.workWG.Add(1)
	return true
}

func (c *consoleControl) joinWork() {
	// Serialize the last admission with Wait, including logins after their HTTP response.
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	c.workWG.Wait()
}

type consoleUIUpdate struct {
	pid   int
	since time.Time
}

func (u *consoleUIUpdate) ready(state consoleRow, now time.Time) bool {
	pid, _ := state["pid"].(int)
	if state["next_ready"] != true {
		*u = consoleUIUpdate{}
		return false
	}
	if u.pid != pid || u.since.IsZero() {
		u.pid, u.since = pid, now
	}
	return now.Sub(u.since) >= 15*time.Second
}

func consoleUIExit(ctx context.Context, c *consoleControl, done <-chan error, tray <-chan error) (string, error) {
	return consoleUIExitWait(ctx, c, done, func(delay time.Duration) (<-chan time.Time, func()) {
		timer := time.NewTimer(delay)
		return timer.C, func() { timer.Stop() }
	}, tray)
}

func consoleUIExitWait(ctx context.Context, c *consoleControl, done <-chan error, after func(time.Duration) (<-chan time.Time, func()), tray <-chan error) (string, error) {
	changes, remove, err := c.signals.subscribeChanges(c.home, []string{"run.state"})
	if err != nil {
		return "", err
	}
	defer remove()
	var alarm <-chan time.Time
	stop := func() {}
	defer func() { stop() }()
	check := func() {
		stop()
		alarm = nil
		row, _, err := c.lifecycle(ctx, "/ui/update", consoleTarget{Path: c.home, Wake: ""})
		if err == nil {
			select {
			case c.exit <- row["next"].(string):
			default:
			}
			return
		}
		c.mu.Lock()
		since := c.uiUpdate.since
		c.mu.Unlock()
		if delay := since.Add(15 * time.Second).Sub(c.now()); !since.IsZero() && delay > 0 {
			alarm, stop = after(delay)
		}
	}
	// Subscribe before the startup read so readiness already present is not lost.
	check()
	for {
		select {
		case err := <-tray:
			return "", errors.Join(errors.New("tray loop exited"), err)
		case err := <-done:
			return "", err
		case <-ctx.Done():
			return "", nil
		case next := <-c.exit:
			return next, nil
		case <-changes:
			check()
		case <-alarm:
			check()
		}
	}
}

func listenConsole(ctx context.Context, address string) (net.Listener, error) {
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		listener, err := net.Listen("tcp", address)
		if err == nil {
			return listener, nil
		}
		if (clock{}).Wait(deadline, 200*time.Millisecond) != nil {
			_, port, _ := net.SplitHostPort(address)
			return nil, fmt.Errorf(lang.Text(lang.Current(), "%s 포트를 쓰는 프로세스를 종료하라: %w"), port, err)
		}
	}
}

func readUIPID(path string) int {
	data, _ := os.ReadFile(path)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid
}

func removeUIPID(path string, pid int) {
	if readUIPID(path) == pid {
		_ = os.Remove(path)
	}
}

type telegramProjectWatch struct {
	source  consoleProjectSource
	store   *store.Store
	version int64
	session context.Context
}

type telegramWatch struct {
	bot      *telegramBot
	projects map[string]*telegramProjectWatch
	home     *telegramProjectWatch
	failed   map[string]bool
	stamp    os.FileInfo
}

func (b *telegramBot) noticeEvent(project, event string) {
	if b.noticeObserved != nil {
		b.noticeObserved(project, event)
	}
}

func (w *telegramWatch) refresh(force bool) error {
	path, err := projectRegistryFile()
	if err != nil {
		return err
	}
	info, _ := os.Stat(path)
	if !force && ((info == nil && w.stamp == nil) || (info != nil && w.stamp != nil && info.ModTime().Equal(w.stamp.ModTime()) && info.Size() == w.stamp.Size())) {
		return nil
	}
	w.stamp = info
	paths := map[string]bool{}
	for index, source := range telegramNoticeSources(w.bot.project) {
		key := noticeProjectKey(source.Path)
		paths[key] = true
		if p := w.projects[key]; p != nil {
			p.source = source
		} else {
			w.projects[key] = &telegramProjectWatch{source: source}
		}
		if index == 0 {
			w.home = w.projects[key]
		}
	}
	w.bot.signals.noticePaths(paths)
	var failure error
	for key, p := range w.projects {
		if !paths[key] {
			failure = errors.Join(failure, w.close(p))
			delete(w.projects, key)
			delete(w.failed, key)
		}
	}
	return failure
}

func (w *telegramWatch) close(p *telegramProjectWatch) error {
	if p.store == nil {
		return nil
	}
	err := p.store.Close()
	w.bot.noticeEvent(p.source.Path, "close")
	return err
}

func (w *telegramWatch) check(ctx context.Context, paths map[string]bool, all bool) {
	if all {
		for key := range w.projects {
			paths[key] = true
		}
	}
	for key := range w.failed {
		paths[key] = true
	}
	for key := range paths {
		p := w.projects[key]
		if p == nil {
			continue
		}
		if p.store == nil {
			if !all {
				continue
			}
			target, err := consoleTargetOpen(w.bot.project, p.source)
			if err != nil {
				continue // Opening failures are retried by the safety tick.
			}
			p.store = target.Store
		}
		w.inspect(ctx, key, p)
	}
}

func (w *telegramWatch) inspect(ctx context.Context, key string, p *telegramProjectWatch) {
	b := w.bot
	_, session, _ := b.sendSession()
	b.noticeEvent(p.source.Path, "version")
	version, err := p.store.DataVersion(ctx)
	if err != nil {
		w.failed[key] = true
		return
	}
	if p.session == session && p.version == version && !w.failed[key] {
		return
	}
	b.noticeEvent(p.source.Path, "check")
	chatErr := b.openHandoverChats(ctx, p.store, p.source.Path)
	more, sendErr := b.notifyProject(ctx, p.store, p.source)
	_, current, _ := b.sendSession()
	p.version, p.session = version, session
	delete(w.failed, key)
	if chatErr != nil || sendErr != nil || !more || current != session {
		w.failed[key] = true
	}
}

func (b *telegramBot) watch(ctx context.Context) (err error) {
	ticks := b.noticeTicks
	if ticks == nil {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		ticks = ticker.C
	}
	commits := &noticeCommits{paths: map[string]bool{}, pending: map[string]bool{}, wake: make(chan struct{}, 1)}
	b.signals.mu.Lock()
	b.signals.commits = commits
	b.signals.mu.Unlock()
	defer func() { b.signals.mu.Lock(); b.signals.commits = nil; b.signals.mu.Unlock() }()
	projects, removeProjects, err := b.signals.subscribeChanges(b.project, []string{"projects"})
	if err != nil {
		return err
	}
	defer removeProjects()
	homeChanges, removeHome, err := b.signals.subscribeChanges(b.project, []string{"run.state"})
	if err != nil {
		return err
	}
	defer removeHome()
	w := &telegramWatch{bot: b, projects: map[string]*telegramProjectWatch{}, failed: map[string]bool{}}
	defer func() {
		for _, p := range w.projects {
			err = errors.Join(err, w.close(p))
		}
	}()
	err = w.refresh(true)
	all, homeDue := true, true
	var watched context.Context
	for {
		b.mu.Lock()
		changed, session := b.changed, b.session
		b.mu.Unlock()
		if watched != session {
			all, homeDue, watched = true, true, session
		}
		w.check(ctx, b.signals.takeCommits(), all)
		if homeDue && w.home != nil && w.home.store != nil {
			_, _ = b.notifyHome(ctx, w.home.store)
		}
		b.noticeEvent("", "idle")
		all, homeDue = false, false
		select {
		case <-ctx.Done():
			return err
		case <-ticks:
			err = errors.Join(err, w.refresh(false))
			all, homeDue = true, true
		case <-projects:
			err = errors.Join(err, w.refresh(true))
			all = true
		case <-changed:
			all, homeDue = true, true
		case <-homeChanges:
			homeDue = true
		case <-commits.wake:
		}
	}
}
