package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// RewindWish is what a person goes back to: the start of the turn that one of their words began.
type RewindWish struct {
	Seq  int    `json:"seq"`
	What string `json:"what"` // both, talk or files
	Last int    `json:"last"` // the last word of the conversation that the person knows of
	// Again has the assistant answer the word again, with Model if it is given. The word stays.
	Again bool               `json:"again"`
	Model *config.ChatTarget `json:"model"`

	bare bool // only while nothing has come of the word
}

// WentBack names what takes it back: the row of the conversation, and the copy of the files.
type WentBack struct {
	Rewind int64 `json:"rewind,omitzero"`
	Undo   int   `json:"undo,omitzero"`
}

// ErrNewWord says that a word came that the person who goes back has not seen.
var ErrNewWord = lang.Errorf("그 사이 새 말이 들어와 되감지 않았습니다. 다시 확인하세요")

var errNoBackup = lang.Errorf("되감을 부분에 백업이 없는 턴이 있어 파일은 되돌릴 수 없습니다")

// startsTurn refuses a word that began no turn, or that is no longer in the conversation.
func (e *Engine) startsTurn(id string, seq int) error {
	starts, err := e.Store.TurnStarts(id)
	if err == nil && !slices.Contains(starts, seq) {
		err = lang.Errorf("턴을 시작한 말로만 되감을 수 있습니다")
	}
	return err
}

// Rewind puts the files of a project back as they were before a turn, takes the turn and what came after it out of the
// conversation, or does both. What it takes away can be brought back.
func (e *Engine) Rewind(ctx context.Context, id string, w RewindWish) (out WentBack, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return out, err
	}
	last, err := e.Store.LastWord(id)
	if err == nil && last != w.Last {
		err = ErrNewWord
	}
	if err = errors.Join(err, e.startsTurn(id, w.Seq)); err != nil {
		return out, err
	}
	to := goingTo{turn: w.Seq}
	if w.What != "talk" {
		if to.list, err = e.backTo(c, w.Seq); err != nil {
			return out, err
		}
		if w.What == "files" && len(to.list) == 0 {
			return out, lang.Errorf("그 뒤로 바뀐 파일이 없습니다")
		}
	}
	var talk func(Undo, int) error
	if w.What != "files" {
		talk = func(undo Undo, files int) (err error) {
			out.Rewind, err = e.Store.Rewind(id, store.Rewinding{Seq: w.Seq, Again: w.Again, Bare: w.bare, Back: len(to.list) > 0, Files: files, Undo: undo.N, At: undo.At, Box: func(words []store.HumanWord) (store.Draft, error) {
				d := e.boxOf(words)
				return d, attachAgain(c.Dir, d.Files)
			}})
			return err
		}
	}
	undo, err := e.goBack(ctx, c, to, talk)
	out.Undo = undo.N
	if err != nil || !w.Again {
		return out, err
	}
	if w.Model != nil {
		err = e.SetModel(id, *w.Model)
	}
	return out, errors.Join(err, e.Wake(id))
}

// returnWords goes back to before the turn at work, to have its words in the message box again, when nothing has come of
// them. It leaves one with commands that would stop with it.
func (e *Engine) returnWords(ctx context.Context, id string) (returned bool, err error) {
	if !e.silent(id) || slices.ContainsFunc(e.Background(id), func(j Job) bool { return j.EndedAt.IsZero() }) {
		return false, nil
	}
	seq, bare, err := e.Store.LastTurn(id)
	if err != nil || !bare {
		return false, err
	}
	last, err := e.Store.LastWord(id)
	if err != nil {
		return false, err
	}
	_, err = e.Rewind(ctx, id, RewindWish{Seq: seq, What: "talk", Last: last, bare: true})
	if errors.Is(err, store.ErrNotBare) {
		return false, nil // It came in the meantime. The turn has ended all the same.
	}
	return err == nil, err
}

// silent tells that a turn is at work and has said nothing yet. To stop the compaction it begins with is no wish to take
// the words back.
func (e *Engine) silent(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.active[id]
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.preparing && !l.idle && !l.tidying && !l.progress.Compacting && l.pending == nil && len(l.stream) == 0
}

// backTo picks the backups that hold a project as it was at the start of a turn. A Git backup holds every file, so the
// first at or after the turn does: in the turns before it no model changed any. Backups of single files hold only what
// their turn changed, so those before it count too, or all without one. None says that no model changed a file since.
func (e *Engine) backTo(c store.Conversation, seq int) ([]backup, error) {
	list, err := backups(c.Dir)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(b backup) bool { return b.seq < seq })
	whole := slices.IndexFunc(list, func(b backup) bool { return !b.files })
	if whole >= 0 {
		list = list[:whole+1]
	}
	lost, err := e.Store.TurnsWithoutBackup(c.ID)
	if err == nil && slices.ContainsFunc(lost, func(n int) bool { return n >= seq && (whole < 0 || n < list[whole].seq) }) {
		err = errNoBackup
	}
	return list, err
}

// Fresh has the assistant go on without what was said until now. The screen keeps it, and the person can take this back
// while the assistant has not heard of it. stopped tells how many commands ended with the session.
func (e *Engine) Fresh(ctx context.Context, id string) (event int64, stopped int, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return 0, 0, err
	}
	if e.working(id) || c.Status == "asking" {
		return 0, 0, errAtWork
	}
	jobs := slices.DeleteFunc(e.Background(id), func(j Job) bool { return !j.EndedAt.IsZero() })
	_, err = e.goBack(ctx, c, goingTo{}, func(Undo, int) (err error) {
		event, err = e.Store.Fresh(id)
		return err
	})
	return event, len(jobs), err
}

// UndoRewind takes a Rewind back while the assistant has not heard of it. sure brings the files back also when they
// changed since.
func (e *Engine) UndoRewind(ctx context.Context, id string, event int64, files, sure bool) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	r, err := e.Store.OpenRewind(id)
	if err == nil && (r == nil || r.ID != event || r.Again) {
		err = store.ErrMovedOn
	}
	if err != nil {
		return err
	}
	var to goingTo
	if files && r.Undo != 0 {
		if to, err = e.copyOf(ctx, c, *r, sure); err != nil {
			return err
		}
	}
	var left store.Draft
	_, err = e.goBack(ctx, c, to, func(Undo, int) (err error) {
		left, err = e.Store.UndoRewind(id, event, e.boxOf)
		return err
	})
	if err == nil && len(left.Files) > 0 {
		e.mu.Lock()
		e.dropDraftFiles(filepath.Join(c.Dir, draftFolder), store.HumanWord{Files: left.Files})
		e.mu.Unlock()
	}
	return err
}

// copyOf finds the copy that was made for a Rewind. There is none any more when it was brought back by itself.
func (e *Engine) copyOf(ctx context.Context, c store.Conversation, r store.Rewind, sure bool) (to goingTo, err error) {
	u, kept, err := readCopy(c.Dir, r.Undo)
	if errors.Is(err, fs.ErrNotExist) || err == nil && u.At != r.At {
		return to, nil
	}
	if err != nil {
		return to, err
	}
	if !sure {
		since, err := e.changedSince(ctx, c, kept)
		if err != nil {
			return to, err
		}
		if len(since.Files) > 0 || since.Moved {
			return to, ErrChangedSinceUndo
		}
	}
	list, err := backupsNamed(c.Dir, copyName(u.N))
	return goingTo{list: list, copy: &kept, from: u}, err
}

// boxOf makes one draft of words that were sent.
func (e *Engine) boxOf(words []store.HumanWord) store.Draft {
	d, comments := store.Draft{Files: []store.WordFile{}}, []Comment{}
	var texts []string
	images := 0
	for _, w := range words {
		text := w.Body
		if _, again := e.shown(w.Body, w.Comments); again != nil {
			text, comments = again.Text, append(comments, again.Comments...)
		}
		if strings.TrimSpace(text) != "" {
			texts = append(texts, text)
		}
		for _, name := range w.Images {
			images++
			d.Files = append(d.Files, store.WordFile{Name: e.language().Say("이미지 %d", images) + filepath.Ext(name), Stored: name})
		}
		d.Files = append(d.Files, w.Files...)
	}
	d.Text = strings.Join(texts, "\n\n")
	d.Comments, _ = json.Marshal(comments) // It was read from JSON.
	return d
}

// attachAgain copies what was attached to words that were sent to where a draft has it.
func attachAgain(dir string, files []store.WordFile) error {
	for _, f := range files {
		folder := fileFolder
		if strings.HasPrefix(storedMime(f.Stored), "image/") {
			folder = imageFolder
		}
		data, err := readAttached(filepath.Join(dir, folder), f.Stored)
		if err != nil {
			return err
		}
		drafts := filepath.Join(dir, draftFolder)
		if err := os.MkdirAll(drafts, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(drafts, f.Stored), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

// RewindLook is what a person decides on before they go back.
type RewindLook struct {
	Last  int            `json:"last"`
	Files []backFile     `json:"files"`
	Git   snapshot.Moves `json:"git"`
	// Stuck says why the files cannot be put back.
	Stuck string `json:"stuck,omitempty"`
	// What stays as it is: files that a tool wrote and no backup holds, commands and calls that may have changed more than
	// the files, Tasks, and rules in the settings.
	Kept  ran                 `json:"kept"`
	Shell ran                 `json:"shell"`
	MCP   ran                 `json:"mcp"`
	Tasks []store.TaskSummary `json:"tasks"`
	Rules []string            `json:"rules"`
	// What stops: the commands left running, and the turn at work.
	Jobs    []string `json:"jobs"`
	Working bool     `json:"working"`
	// Ask says that something is lost or stays, so that the person is to know before.
	Ask bool `json:"ask"`
}

// backFile is a file that goes back. Other says that no tool of the model wrote it: a person did, or a command.
type backFile struct {
	ChangedFile
	Other bool `json:"other,omitzero"`
}

// ran counts calls and names the first few.
type ran struct {
	Count int      `json:"count"`
	First []string `json:"first"`
}

func (r *ran) add(name string) {
	if r.Count++; len(r.First) < 3 {
		r.First = append(r.First, store.Line(name, 200))
	}
}

// LookBack tells what going back to the start of a turn would change, and what it leaves.
func (e *Engine) LookBack(ctx context.Context, id string, seq int) (look RewindLook, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return look, err
	}
	look = RewindLook{Files: []backFile{}, Kept: ran{First: []string{}}, Shell: ran{First: []string{}}, MCP: ran{First: []string{}}, Tasks: []store.TaskSummary{}, Rules: []string{}, Jobs: []string{}}
	if look.Last, err = e.Store.LastWord(id); err != nil {
		return look, err
	}
	events, err := e.Store.Since(id, seq)
	if err != nil {
		return look, err
	}
	wrote, err := look.done(folderOf(c), events)
	if err != nil {
		return look, err
	}
	if err := e.lookStays(c, events, &look); err != nil {
		return look, err
	}
	for _, j := range e.Background(id) {
		if j.EndedAt.IsZero() {
			look.Jobs = append(look.Jobs, j.Command)
		}
	}
	look.Working = e.working(id)
	if err := e.lookAtFiles(ctx, c, seq, wrote, &look); err != nil {
		return look, err
	}
	look.Ask = len(look.Files)+look.Kept.Count+look.Shell.Count+look.MCP.Count+len(look.Tasks)+len(look.Rules)+len(look.Jobs) > 0 || look.Git.Moved || look.Stuck != ""
	return look, nil
}

// done reads what the calls did, and gives the files that tools wrote.
func (look *RewindLook) done(project string, events []store.Event) (wrote []string, err error) {
	for _, ev := range events {
		if ev.Role != "tool" {
			continue
		}
		var s Step
		if err := json.Unmarshal(ev.Data, &s); err != nil {
			return nil, err
		}
		switch {
		case s.Status == "blocked" || s.onlyRead():
		case s.Kind == "shell":
			look.Shell.add(s.Target)
		case s.Kind == "mcp":
			look.MCP.add(s.Target)
		case s.Kind == "edit":
			for path := range strings.SplitSeq(s.Target, ", ") {
				if !filepath.IsAbs(path) {
					path = filepath.Join(project, path)
				}
				wrote = append(wrote, displayPath(project, path))
			}
		}
	}
	return wrote, nil
}

// onlyRead tells that a command ran because the judge found that it changes nothing, or where it could not.
func (s Step) onlyRead() bool {
	if s.Judge == nil {
		return s.Unjudged
	}
	_, asked := s.Judge.Scores["read_only"]
	return asked && s.Judge.Effect == "allow"
}

func (e *Engine) lookStays(c store.Conversation, events []store.Event, look *RewindLook) error {
	allowed, err := e.Allowed(c.ID)
	if err != nil {
		return err
	}
	for _, a := range allowed {
		if a.Decision == "rule" && len(events) > 0 && a.RecordedAt >= events[0].RecordedAt {
			look.Rules = append(look.Rules, a.Target)
		}
	}
	tasks, err := e.Store.ConversationTasks(c.ID)
	for _, t := range tasks {
		if slices.ContainsFunc(events, func(ev store.Event) bool {
			var data struct{ Task string }
			return ev.Role == "task" && json.Unmarshal(ev.Data, &data) == nil && data.Task == t.ID
		}) {
			look.Tasks = append(look.Tasks, t)
		}
	}
	return err
}

func (e *Engine) lookAtFiles(ctx context.Context, c store.Conversation, seq int, wrote []string, look *RewindLook) error {
	list, err := e.backTo(c, seq)
	if errors.Is(err, errNoBackup) {
		look.Stuck = e.language().Error(err)
		return nil
	}
	if err != nil || len(list) == 0 {
		return err
	}
	d, err := e.goingBack(c, list)
	if err != nil {
		return err
	}
	files, err := d.files(ctx)
	if err != nil {
		return err
	}
	for _, f := range files {
		look.Files = append(look.Files, backFile{f, !slices.Contains(wrote, f.Path)})
	}
	if err := look.keeps(d, wrote); err != nil {
		return err
	}
	slices.SortStableFunc(look.Files, func(a, b backFile) int {
		switch {
		case a.Other == b.Other:
			return 0
		case a.Other:
			return -1
		}
		return 1
	})
	if look.Git, err = e.moves(ctx, c, list); err != nil {
		return err
	}
	if err := e.mayGoBack(c); err != nil && (len(look.Files) > 0 || look.Git.Moved) {
		look.Stuck = e.language().Error(err)
	}
	return nil
}

// keeps names the files that a tool wrote and the backup of a whole project does not hold: what Git ignores, those of other
// repositories, and those outside the project.
func (look *RewindLook) keeps(d *turnChanges, wrote []string) error {
	if !slices.ContainsFunc(d.list, func(b backup) bool { return !b.files }) {
		return nil
	}
	files, err := savedFiles(d.c.Dir, d.list)
	if err != nil {
		return err
	}
	saved := map[string]bool{}
	for path := range files {
		saved[displayPath(d.c.Folder, path)] = true
	}
	slices.Sort(wrote)
	for _, path := range slices.Compact(wrote) {
		if !saved[path] && !snapshot.Covers(d.outside, path) {
			look.Kept.add(path)
		}
	}
	return nil
}

// GoneBack is the row of a person who went back, as the screen shows it.
type GoneBack struct {
	Again bool `json:"again,omitzero"` // to have the word before it answered again
	Words int  `json:"words"`
	Files int  `json:"files"`
	Undo  int  `json:"undo,omitzero"`
	Open  bool `json:"open,omitzero"` // it can be taken back
}

func (e *Engine) wentBack(id string, event store.Event) (*GoneBack, error) {
	var r store.Rewind
	if err := json.Unmarshal(event.Data, &r); err != nil {
		return nil, err
	}
	open, err := e.Store.OpenRewind(id)
	return &GoneBack{r.Again, r.Words, r.Files, r.Undo, !r.Again && open != nil && open.ID == event.ID}, err
}

// Rewound reads what a person went back over.
func (e *Engine) Rewound(ctx context.Context, id string, event int64) ([]Item, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return nil, err
	}
	rows, err := e.Store.Rewound(id, event)
	if err == nil && len(rows) == 0 {
		err = errNoStep
	}
	if err != nil {
		return nil, err
	}
	items := []Item{}
	for _, row := range rows {
		if items, err = e.addRow(ctx, c, items, row); err != nil {
			return nil, err
		}
	}
	return chronological(items), nil
}

// goesBack is where a session goes back to first, when a person went back and the transcript does not say so yet.
func (e *Engine) goesBack(id string) (*session.Rewind, error) {
	r, err := e.Store.OpenRewind(id)
	if err != nil || r == nil {
		return nil, err
	}
	return &session.Rewind{Word: r.Seq, Again: r.Again, Text: r.Text}, nil
}

var (
	errRewindCut = lang.Errorf("되감다가 콘솔이 꺼졌습니다. 말은 그대로이고 파일은 일부만 되돌려졌을 수 있습니다")
	errNotBack   = lang.Errorf("되감기 전에 콘솔이 꺼졌습니다. 말과 파일은 그대로입니다")
)

// leftTurn says why a turn ended that the console left behind. Of one that was putting files back it gives the copy that
// brings them back, and removes one that was not finished.
func (o Options) leftTurn(ctx context.Context, t store.LeftTurn) (string, any) {
	language := config.Language(o.Home)
	if t.Status != "rewinding" {
		return language.Error(errConsoleOff), failureOf(errConsoleOff)
	}
	why := errNotBack
	n, err := nextUndo(t.Dir)
	if err == nil {
		err = dropBackup(ctx, t.Dir, copyName(n))
	}
	undos, readErr := readUndos(t.Dir)
	if err = errors.Join(err, readErr); err != nil {
		o.Report(lang.Textf("되감다가 멈춘 대화의 사본을 정리하지 못함"), err)
	}
	f := failure{Kind: "rewind"}
	if len(undos) > 0 {
		made, madeErr := time.Parse(time.RFC3339, undos[0].At)
		began, beganErr := time.Parse(time.RFC3339, t.At)
		if errors.Join(madeErr, beganErr) == nil && !made.Before(began.Truncate(time.Second)) {
			why, f.Undo = errRewindCut, undos[0].N // The files are touched only after the copy is whole.
		}
	}
	return language.Error(why), f
}
