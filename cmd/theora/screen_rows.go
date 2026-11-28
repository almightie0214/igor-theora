package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

type screenMessage struct {
	event string
	data  any
}

// Each stream owns an unbounded outbox, so a slow writer cannot hold the source reader or another browser.
type screenFeed struct {
	mu       sync.Mutex
	wake     chan struct{}
	messages []screenMessage
	failed   bool
}

func newScreenFeed() *screenFeed { return &screenFeed{wake: make(chan struct{}, 1)} }
func (f *screenFeed) push(messages []screenMessage, failed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages = append(f.messages, messages...)
	f.failed = f.failed || failed
	select {
	case f.wake <- struct{}{}:
	default:
	}
}
func (f *screenFeed) take() ([]screenMessage, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	messages := f.messages
	f.messages = nil
	return messages, f.failed
}

type screenView struct {
	data     consoleRow
	boardDay string
	spend    judgeSpending
	seq      int64
	runs     []store.Run
	events   []store.Event
}

type screenSource struct {
	mu       sync.Mutex
	read     chan struct{}
	source   consoleProjectSource
	registry consoleProjects
	ctx      context.Context
	cancel   context.CancelFunc
	refs     int // owned by consoleSignals.mu
	feeds    map[*screenFeed]bool
	pending  []string
	busy     bool
	closing  bool
	done     chan struct{}
	workWG   sync.WaitGroup
	failed   bool
	last     screenView // owned by read
	repo     string     // owned by read: refreshed only by the post-base repo batch
	metadata gitMetadata
	load     func(context.Context, screenView, []string) (screenView, error)
}

func (s *consoleSignals) screenSource(ctx context.Context, registry consoleProjects, source consoleProjectSource) (*screenSource, error) {
	for {
		s.mu.Lock()
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if err := s.ctx.Err(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if s.screens == nil {
			s.screens = map[string]*screenSource{}
		}
		src := s.screens[source.ID]
		if src == nil {
			readCtx, cancel := context.WithCancel(s.ctx)
			src = &screenSource{source: source, registry: registry, ctx: readCtx, cancel: cancel,
				read: make(chan struct{}, 1), done: make(chan struct{}), feeds: map[*screenFeed]bool{}, metadata: consoleGitMetadata}
			src.load = src.snapshot
			s.screens[source.ID] = src
		}
		if !src.closing {
			src.refs++
			s.mu.Unlock()
			return src, nil
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.ctx.Done():
			return nil, s.ctx.Err()
		case <-src.done:
		}
	}
}

func (s *consoleSignals) screenRemove(sources []*screenSource, feed *screenFeed) {
	closing := []*screenSource{}
	s.mu.Lock()
	for _, src := range sources {
		src.mu.Lock()
		delete(src.feeds, feed)
		src.refs--
		if src.refs == 0 {
			src.closing = true
			src.pending = nil
			src.cancel()
			closing = append(closing, src)
		}
		src.mu.Unlock()
	}
	s.mu.Unlock()
	// Cancel every last reference before joining any one source.
	for _, src := range closing {
		src.workWG.Wait()
		s.mu.Lock()
		if s.screens[src.source.ID] == src {
			delete(s.screens, src.source.ID)
		}
		close(src.done)
		s.mu.Unlock()
	}
}

func (s *consoleSignals) screenChange(id string, tables []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[*screenFeed]bool{}
	if src := s.screens[id]; src != nil {
		src.notice(tables)
		src.mu.Lock()
		for feed := range src.feeds {
			seen[feed] = true
		}
		src.mu.Unlock()
	}
	// A registry change names a source existing streams cannot yet subscribe to, so they still need its table notice.
	if slices.Contains(tables, "projects") {
		for _, src := range s.screens {
			src.mu.Lock()
			for feed := range src.feeds {
				if !seen[feed] {
					feed.push([]screenMessage{{"tables", consoleRow{"project": id, "tables": tables}}}, false)
					seen[feed] = true
				}
			}
			src.mu.Unlock()
		}
	}
}

// A busy read keeps the union of table names and runs once more, rather than concurrent reads or a lost wake.
func (src *screenSource) notice(tables []string) {
	src.mu.Lock()
	defer src.mu.Unlock()
	if src.failed || src.closing || src.ctx.Err() != nil {
		return
	}
	src.pending = append(src.pending, tables...)
	if src.busy {
		return
	}
	src.busy = true
	src.workWG.Add(1)
	go src.work()
}

func (src *screenSource) work() {
	defer src.workWG.Done()
	for {
		src.mu.Lock()
		tables := src.pending
		src.pending = nil
		if len(tables) == 0 || src.failed || src.closing || src.ctx.Err() != nil {
			src.busy = false
			src.mu.Unlock()
			return
		}
		src.mu.Unlock()
		slices.Sort(tables)
		tables = slices.Compact(tables)
		if src.lockRead(src.ctx) == nil {
			_ = src.rebuild(src.ctx, tables, nil)
			<-src.read
		}
	}
}

func (src *screenSource) lockRead(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-src.ctx.Done():
		return src.ctx.Err()
	case src.read <- struct{}{}:
	}
	if err := ctx.Err(); err != nil {
		<-src.read
		return err
	}
	if err := src.ctx.Err(); err != nil {
		<-src.read
		return err
	}
	return nil
}

func (src *screenSource) base(ctx context.Context, feed *screenFeed) (consoleRow, error) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	stop := context.AfterFunc(src.ctx, func() { cancel(); close(done) })
	defer func() {
		if !stop() {
			<-done
		}
		cancel()
	}()
	if err := src.lockRead(ctx); err != nil {
		return nil, err
	}
	defer func() { <-src.read }()
	// Refresh for every new connection, including after a disconnected interval.
	if err := src.rebuild(ctx, nil, feed); err != nil {
		return nil, err
	}
	return consoleRow{"project": src.source.ID, "current": src.source.Current, "snapshot": src.last.data, "after": src.last.seq}, nil
}

func (src *screenSource) rebuild(ctx context.Context, tables []string, feed *screenFeed) error {
	src.mu.Lock()
	failed := src.failed
	src.mu.Unlock()
	if failed {
		return errors.New("screen source read failed")
	}
	next, err := src.load(ctx, src.last, tables)
	src.mu.Lock()
	defer src.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if src.ctx.Err() != nil {
		return src.ctx.Err()
	}
	if err != nil {
		src.failed = true
		for feed := range src.feeds {
			feed.push(nil, true)
		}
		return err
	}
	messages := []screenMessage{}
	if src.last.data != nil {
		if delta := screenRows(src.last.data, next.data); len(delta) > 0 {
			delta["source"] = src.source.ID
			messages = append(messages, screenMessage{"rows", delta})
		}
		messages = append(messages, screenLogs(src.source.ID, src.last, next)...)
	}
	if len(tables) > 0 {
		messages = append(messages, screenMessage{"tables", consoleRow{"project": src.source.ID, "tables": tables}})
	}
	for feed := range src.feeds {
		feed.push(messages, false)
	}
	next.events = nil // Only headers, the board, and the cursor survive a send.
	src.last = next
	if feed != nil {
		src.feeds[feed] = true
	}
	return nil
}

func (src *screenSource) snapshot(ctx context.Context, last screenView, tables []string) (view screenView, err error) {
	s, err := src.registry.open(src.source.ID)
	if err != nil {
		return view, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	repoChanged := false
	if slices.Contains(tables, "repo") {
		repo, err := consoleRepoURLFromGit(ctx, src.source.Path, src.source.Branch, src.metadata)
		if err != nil {
			return view, err
		}
		repoChanged = src.repo != repo
		src.repo = repo
	}
	// Observe the cursor before the board: a concurrent write may repeat, but must not be skipped.
	view.seq = last.seq
	if last.data == nil {
		view.seq, err = s.ScreenLastSeq(ctx)
	} else {
		view.events, err = s.ScreenEvents(ctx, last.seq)
		for _, event := range view.events {
			view.seq = event.Seq
		}
	}
	if err != nil {
		return view, err
	}
	view.runs, err = screenReadRuns(ctx, s, last, view.events, tables)
	if err != nil {
		return view, err
	}
	now := time.Now()
	reuse, spend, err := screenReuseBoard(ctx, s, src.source.Path, last, view.events, tables, now, repoChanged)
	if err != nil {
		return view, err
	}
	view.data, view.boardDay, view.spend = last.data, last.boardDay, spend
	if !reuse {
		// Measure before building: crossing midnight only causes an extra rebuild, never reuse of a stale board.
		view.boardDay = now.UTC().Format("2006-01-02")
		view.data, err = src.boardSnapshot(ctx, s)
	}
	return view, err
}

func screenReuseBoard(ctx context.Context, s *store.Store, project string, last screenView, events []store.Event, tables []string, now time.Time, repoChanged bool) (bool, judgeSpending, error) {
	reuse := !repoChanged && screenBoardUnchanged(last, events, tables, now)
	if reuse && !slices.Contains(tables, "usage") && !slices.Contains(tables, "usage.pc") {
		return true, last.spend, nil
	}
	// Read before the board, including when it will be rebuilt: a concurrent commit may repeat, never disappear.
	spend, err := judgeSpend(ctx, s, projectJudge(project), now)
	return reuse && spend == last.spend, spend, err
}

func screenBoardUnchanged(last screenView, events []store.Event, tables []string, now time.Time) bool {
	if last.data == nil || len(tables) == 0 || last.boardDay != now.UTC().Format("2006-01-02") {
		return false
	}
	for _, table := range tables {
		if table != "events" && table != "usage" && table != "usage.pc" && table != "repo" {
			return false
		}
	}
	// Board event readers (issue-close, failure-choice and assistant notices) select notes only.
	for _, event := range events {
		if event.Kind == "note" {
			return false
		}
	}
	return true
}

func (src *screenSource) boardSnapshot(ctx context.Context, s *store.Store) (consoleRow, error) {
	for attempt := 0; attempt < 3; attempt++ {
		data, err := consoleSnapshotRepo(ctx, s, src.source.Path, src.repo)
		if errors.Is(err, store.ErrExecutionGeneration) {
			continue
		}
		if err != nil {
			return nil, err
		}
		data = consoleSnapshotList(data)
		data.Project["id"], data.Project["name"] = src.source.ID, src.source.Name
		for _, rows := range [][]consoleRow{data.Goals, data.Tasks, data.GraphTasks, data.Inbox} {
			for _, row := range rows {
				row["project"], row["project_name"] = src.source.ID, src.source.Name
			}
		}
		return consoleRow{"providers": data.Providers, "project": data.Project, "engine": data.Engine, "execution": data.Execution, "counts": data.Counts, "goals": data.Goals, "finished": data.Finished, "tasks": data.Tasks, "graph_tasks": data.GraphTasks, "inbox": data.Inbox, "judge": data.Judge, "design_unread": data.DesignUnread, "design_choices": data.DesignChoices}, nil
	}
	return nil, store.ErrExecutionGeneration
}

func screenReadRuns(ctx context.Context, s *store.Store, last screenView, events []store.Event, tables []string) ([]store.Run, error) {
	if last.data == nil || len(tables) == 0 {
		return s.ScreenRuns(ctx, nil, 0)
	}
	changed := slices.Contains(tables, "runs")
	if !changed && len(events) == 0 {
		return last.runs, nil
	}
	ids := []int64{}
	for _, event := range events {
		ids = append(ids, event.RunID)
	}
	var after int64
	for _, run := range last.runs {
		after = max(after, run.ID)
		if changed && run.Status == "running" {
			ids = append(ids, run.ID)
		}
	}
	runs, err := s.ScreenRuns(ctx, ids, after)
	if err != nil {
		return nil, err
	}
	return screenMergeRuns(last.runs, runs), nil
}

func screenMergeRuns(old, next []store.Run) []store.Run {
	byID := map[int64]store.Run{}
	for _, run := range old {
		byID[run.ID] = run
	}
	for _, run := range next {
		byID[run.ID] = run
	}
	runs := make([]store.Run, 0, len(byID))
	for _, run := range byID {
		runs = append(runs, run)
	}
	slices.SortFunc(runs, func(a, b store.Run) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return runs
}

func screenRows(old, next consoleRow) consoleRow {
	delta, removed := consoleRow{}, consoleRow{}
	for key, value := range next {
		if reflect.DeepEqual(old[key], value) {
			continue
		}
		if slices.Contains([]string{"goals", "tasks", "graph_tasks"}, key) {
			changed, gone := screenRowDiff(old[key], value)
			if len(changed) > 0 {
				delta[key] = changed
			}
			if len(gone) > 0 {
				removed[key] = gone
			}
		} else {
			delta[key] = value
		}
	}
	if len(removed) > 0 {
		delta["removed"] = removed
	}
	return delta
}

func screenRowDiff(old, next any) ([]consoleRow, []consoleRow) {
	before := map[string]consoleRow{}
	if rows, ok := old.([]consoleRow); ok {
		for _, row := range rows {
			before[screenRowKey(row)] = row
		}
	}
	changed, gone := []consoleRow{}, []consoleRow{}
	for _, row := range next.([]consoleRow) {
		key := screenRowKey(row)
		if !reflect.DeepEqual(before[key], row) {
			changed = append(changed, row)
		}
		delete(before, key)
	}
	for _, row := range before {
		gone = append(gone, consoleRow{"goal": row["goal"], "id": row["id"]})
	}
	slices.SortFunc(gone, func(a, b consoleRow) int { return strings.Compare(screenRowKey(a), screenRowKey(b)) })
	return changed, gone
}
func screenRowKey(row consoleRow) string {
	goal, _ := row["goal"].(string)
	return goal + "/" + row["id"].(string)
}

func screenLogs(project string, old, next screenView) []screenMessage {
	changed := map[int64]bool{}
	before := map[int64]store.Run{}
	for _, run := range old.runs {
		before[run.ID] = run
	}
	for _, run := range next.runs {
		if !reflect.DeepEqual(before[run.ID], run) {
			changed[run.ID] = true
		}
	}
	events := map[int64][]store.Event{}
	for _, event := range next.events {
		events[event.RunID] = append(events[event.RunID], event)
		changed[event.RunID] = true
	}
	if len(changed) == 0 {
		return nil
	}
	tasks := map[string][]store.TaskLogRun{}
	wanted := map[string]bool{}
	keys := []string{}
	for _, run := range next.runs {
		key := screenLogKey(run)
		if key == "" {
			continue
		}
		if _, ok := tasks[key]; !ok {
			keys = append(keys, key)
		}
		tasks[key] = append(tasks[key], store.TaskLogRun{Run: run, Events: events[run.ID]})
		wanted[key] = wanted[key] || changed[run.ID]
	}
	messages := []screenMessage{}
	for _, key := range keys {
		if !wanted[key] {
			continue
		}
		entries := tasks[key]
		rows := []consoleRow{}
		for _, row := range consoleOrderedLogRows(entries, time.Now()) {
			if screenLogChanged(row, changed) {
				rows = append(rows, row)
			}
		}
		if len(rows) > 0 {
			messages = append(messages, screenLogMessage(project, key, entries[0].Run, rows, next.seq))
		}
	}
	return messages
}

func screenLogKey(run store.Run) string {
	if run.Stage == "design" || run.Stage == "design_review" {
		return "design"
	}
	if store.ReservedGoal(run.GoalID) {
		return ""
	}
	return run.GoalID + "/" + run.TaskID
}

func screenLogMessage(project, key string, run store.Run, rows []consoleRow, after int64) screenMessage {
	if key == "design" {
		return screenMessage{"log", consoleRow{"project": project, "design": true, "runs": rows, "after": after}}
	}
	return screenMessage{"log", consoleRow{"project": project, "goal": run.GoalID, "task": run.TaskID, "runs": rows, "after": after}}
}
func screenLogChanged(row consoleRow, changed map[int64]bool) bool {
	if changed[row["run"].(int64)] {
		return true
	}
	for _, gate := range row["gates"].([]consoleRow) {
		if screenLogChanged(gate, changed) {
			return true
		}
	}
	return false
}

func screenText(messages []screenMessage) (string, error) {
	text := ""
	for _, message := range messages {
		data, err := json.Marshal(message.data)
		if err != nil {
			return "", err
		}
		text += "event: " + message.event + "\ndata: " + string(data) + "\n\n"
	}
	return text, nil
}
