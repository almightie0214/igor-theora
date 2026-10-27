package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type telegramProjectWatch struct {
	source      consoleProjectSource
	store       *store.Store
	version     int64
	session     context.Context
	pushVersion int64
	pushReady   bool
}

type telegramWatch struct {
	bot        *telegramBot
	projects   map[string]*telegramProjectWatch
	home       *telegramProjectWatch
	failed     map[string]bool
	stamp      os.FileInfo
	push       *pushStore
	control    *consoleControl
	pushFailed map[string]bool
	sends      sync.WaitGroup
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
			delete(w.pushFailed, key)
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
	for key := range w.pushFailed {
		paths[key] = true
	}
	for key := range paths {
		p := w.projects[key]
		if p == nil {
			continue
		}
		if p.store == nil {
			if !all && !w.pushFailed[key] {
				continue
			}
			target, err := consoleTargetOpen(w.bot.project, p.source)
			if err != nil {
				if w.push != nil {
					w.pushFailed[key] = true
				}
				continue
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
		if w.push != nil {
			w.pushFailed[key] = true
		}
		return
	}
	if w.push != nil && (!p.pushReady || p.pushVersion != version || w.pushFailed[key]) {
		w.control.noticeMu.Lock()
		err := noticeRecordProject(ctx, w.push, p.store, p.source)
		w.control.noticeMu.Unlock()
		if err != nil {
			w.pushFailed[key] = true
		} else {
			p.pushReady, p.pushVersion = true, version
			delete(w.pushFailed, key)
		}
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

func (b *telegramBot) watch(ctx context.Context) error {
	return b.watchWithPush(ctx, nil, nil)
}

func (c *consoleControl) watchNotices(ctx context.Context, p *pushStore) error {
	return c.telegram.watchWithPush(ctx, c, p)
}

func (b *telegramBot) watchWithPush(ctx context.Context, control *consoleControl, push *pushStore) (err error) {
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
	w := &telegramWatch{bot: b, projects: map[string]*telegramProjectWatch{}, failed: map[string]bool{}, push: push, control: control, pushFailed: map[string]bool{}}
	defer func() {
		w.sends.Wait()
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
		w.dispatch(ctx, commits.wake)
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

func (w *telegramWatch) dispatch(ctx context.Context, wake chan struct{}) {
	if w.push == nil {
		return
	}
	w.control.noticeMu.Lock()
	w.pushHome(ctx)
	w.control.noticeMu.Unlock()
	_ = w.push.sendPending(ctx, &w.sends, func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
}

func noticeRecordProject(ctx context.Context, p *pushStore, s *store.Store, source consoleProjectSource) error {
	source.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.ToSlash(source.Path))))
	rows, err := pushProjectNotices(ctx, s, source)
	if err != nil {
		return err
	}
	p.mu.Lock()
	data, err := p.data()
	p.mu.Unlock()
	if err != nil {
		return err
	}
	marker := pushNotice{Project: source.ID, Key: "watch-baseline"}
	baseline := !data.Keys[source.ID+"\x00"+marker.Key]
	if baseline {
		rows = append(rows, marker)
	}
	return p.recordNotices(rows, baseline)
}

func (c *consoleControl) noticeBaseline(ctx context.Context, p *pushStore) error {
	registry := consoleProjectSources(c.home)
	if registry.Error != "" {
		return errors.New("notice source registry unavailable")
	}
	for _, source := range registry.Sources {
		if source.Error != "" {
			return errors.New("notice source unavailable")
		}
		s, err := consoleProjectRead(source.Path)
		if err != nil {
			return err
		}
		err = errors.Join(noticeRecordProject(ctx, p, s, source), s.Close())
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *telegramWatch) pushHome(ctx context.Context) {
	row, err := w.control.engineState(ctx, w.bot.project)
	if err == nil {
		_ = w.push.recordNotices(pushSystemNotices(row), false)
	}
	cfg, err := config.Load(projectConfigPath(w.bot.project))
	if err != nil {
		return
	}
	var sources []pushJudgeSource
	for _, p := range w.projects {
		if p.store == nil {
			return
		}
		sources = append(sources, pushJudgeSource{Path: p.source.Path, Store: p.store})
	}
	rows, err := pushJudgeNotice(ctx, cfg.Judge, sources, w.control.now())
	if err == nil {
		_ = w.push.recordNotices(rows, false)
	}
}
