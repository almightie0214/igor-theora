package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

type noticeProjectWatch struct {
	source  consoleProjectSource
	store   *store.Store
	version int64
	ready   bool
}

type noticeWatch struct {
	projects map[string]*noticeProjectWatch
	failed   map[string]bool
	stamp    os.FileInfo
	push     *pushStore
	control  *consoleControl
	sends    sync.WaitGroup
}

func (w *noticeWatch) refresh(force bool) error {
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
	for _, source := range consoleProjectSources(w.control.home).Sources {
		key := noticeProjectKey(source.Path)
		paths[key] = true
		if p := w.projects[key]; p != nil {
			p.source = source
		} else {
			w.projects[key] = &noticeProjectWatch{source: source}
		}
	}
	w.control.signals.noticePaths(paths)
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

func (w *noticeWatch) close(p *noticeProjectWatch) error {
	if p.store == nil {
		return nil
	}
	return p.store.Close()
}

func (w *noticeWatch) check(ctx context.Context, paths map[string]bool, all bool) {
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
			if !all && !w.failed[key] {
				continue
			}
			target, err := consoleTargetOpen(w.control.home, p.source)
			if err != nil {
				w.failed[key] = true
				continue
			}
			p.store = target.Store
		}
		w.inspect(ctx, key, p)
	}
}

func (w *noticeWatch) inspect(ctx context.Context, key string, p *noticeProjectWatch) {
	version, err := p.store.DataVersion(ctx)
	if err != nil {
		w.failed[key] = true
		return
	}
	if p.ready && p.version == version && !w.failed[key] {
		return
	}
	w.control.noticeMu.Lock()
	err = noticeRecordProject(ctx, w.push, p.store, p.source)
	w.control.noticeMu.Unlock()
	if err != nil {
		w.failed[key] = true
	} else {
		p.ready, p.version = true, version
		delete(w.failed, key)
	}
}

func (c *consoleControl) watchNotices(ctx context.Context, push *pushStore) error {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	return c.watchNoticeTicks(ctx, push, ticker.C)
}

func (c *consoleControl) watchNoticeTicks(ctx context.Context, push *pushStore, ticks <-chan time.Time) (err error) {
	commits := &noticeCommits{paths: map[string]bool{}, pending: map[string]bool{}, wake: make(chan struct{}, 1)}
	c.signals.mu.Lock()
	c.signals.commits = commits
	c.signals.mu.Unlock()
	defer func() { c.signals.mu.Lock(); c.signals.commits = nil; c.signals.mu.Unlock() }()
	projects, removeProjects, err := c.signals.subscribeChanges(c.home, []string{"projects"})
	if err != nil {
		return err
	}
	defer removeProjects()
	homeChanges, removeHome, err := c.signals.subscribeChanges(c.home, []string{"run.state"})
	if err != nil {
		return err
	}
	defer removeHome()
	w := &noticeWatch{projects: map[string]*noticeProjectWatch{}, failed: map[string]bool{}, push: push, control: c}
	defer func() {
		w.sends.Wait()
		for _, p := range w.projects {
			err = errors.Join(err, w.close(p))
		}
	}()
	err = w.refresh(true)
	all := true
	for {
		w.check(ctx, c.signals.takeCommits(), all)
		w.dispatch(ctx, commits.wake)
		all = false
		select {
		case <-ctx.Done():
			return err
		case <-ticks:
			err = errors.Join(err, w.refresh(false))
			all = true
		case <-projects:
			err = errors.Join(err, w.refresh(true))
			all = true
		case <-homeChanges:
		case <-commits.wake:
		}
	}
}

func (w *noticeWatch) dispatch(ctx context.Context, wake chan struct{}) {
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

func (w *noticeWatch) pushHome(ctx context.Context) {
	row, err := w.control.engineState(ctx, w.control.home)
	if err == nil {
		_ = w.push.recordNotices(pushSystemNotices(row), false)
	}
	cfg, err := config.Load(projectConfigPath(w.control.home))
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
