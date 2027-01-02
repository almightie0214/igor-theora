package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// Plain is a permission card in words that somebody can answer who reads no code. A call that says by itself what it does
// has them at once. Of a command, a change of a file and a tool elsewhere a model writes them while the card is open already.
type Plain struct {
	judge.Explained
	// Undo says whether going back takes it back: all, some or none. Theora knows that and no model is asked. It is empty for
	// what changes nothing. Undoing says what it means here.
	Undo    string `json:"undo,omitempty"`
	Undoing string `json:"undoing,omitempty"`
	Writing bool   `json:"writing,omitzero"` // a model is at it
	Failed  string `json:"failed,omitempty"` // why none wrote it

	late bool // it takes long, so the person is told of the card without the words
}

// noticeWait is how long a notice of a card waits for the plain words.
const noticeWait = 10 * time.Second

const (
	undoAll  = "all"
	undoSome = "some"
	undoNone = "none"
)

// fill adds what only the open card shows, and gives what a model has to explain of it, if it has.
func (l *live) fill(ctx context.Context, p *Pending) *judge.Deed {
	if p.change != nil {
		p.Change = p.change(ctx)
	}
	if len(p.Tasks) > 0 || p.Schedule != nil { // Their cards show all that they begin.
		return nil
	}
	p.Plain = &Plain{}
	p.Ease = l.under.mode == "default" && (p.Action == "shell" || p.Action == "write") && !p.fixed
	deed := l.speak(ctx, p)
	p.Plain.Writing = deed != nil
	if p.Plain.Undo != "" && p.Plain.Undo != undoNone && !p.beyond && l.lostTurn() {
		p.Plain.Undo, p.Plain.Undoing = undoNone, lang.Say("이 턴은 백업하지 못했습니다.")
	}
	return deed
}

// lostTurn tells that the turn at work has no backup, so nothing that it changes in the project comes back.
func (l *live) lostTurn() bool {
	lost, err := l.Store.TurnsWithoutBackup(l.c.ID)
	return err != nil || slices.Contains(lost, l.humanTurn())
}

func (l *live) speak(ctx context.Context, p *Pending) *judge.Deed {
	w := p.Plain
	switch {
	case p.Action == "shell":
		w.Ask = lang.Say("이 명령을 실행해도 될까요?")
		deed := p.shellDeed()
		deed.Scripts = l.scriptsOf(p)
		l.undoOfShell(ctx, p, deed.Scripts)
		return deed
	case p.Action == "write":
		return l.speakOfFile(ctx, p)
	case p.Tool == "network":
		w.elsewhere(lang.Say("명령이 %s에 접속해도 될까요?", p.Target), "")
		return &judge.Deed{Call: map[string]any{"tool": "network", "host": p.Target, "commands": cutText(p.Summary)}}
	case p.Action == "mcp":
		server, tool, _ := strings.Cut(p.Target, "/")
		w.elsewhere(lang.Say("%s에서 ‘%s’ 기능을 실행해도 될까요?", server, tool), "")
		return p.mcpDeed()
	case p.asks != "":
		w.elsewhere(p.asks, p.Summary)
	case p.Action == "read" || p.Action == "web" || p.Action == browserTool || p.Tool == fetchTool:
		p.speakOfReading()
	default:
		w.Ask, w.Does = lang.Say("‘%s’ 작업을 해도 될까요?", p.toolName()), strings.TrimSpace(p.Summary)
		if ask := ownAsks[p.Tool]; ask != nil {
			w.Ask = ask()
		}
		if p.about != "" {
			w.Ask += " · " + p.about
		}
	}
	return nil
}

// elsewhere is for what acts where nothing that happens comes back.
func (w *Plain) elsewhere(ask, does string) {
	w.Ask, w.Does = ask, does
	w.Undo, w.Undoing = undoNone, lang.Say("PC 밖이나 다른 프로그램에서 일어난 일은 Theora가 되돌릴 수 없습니다.")
}

func (p *Pending) speakOfReading() {
	w := p.Plain
	var args struct{ Question, Query string }
	_ = json.Unmarshal([]byte(p.arguments), &args)
	w.Changes = lang.Say("없습니다. 읽기만 합니다.")
	switch p.Tool {
	case "web_search":
		w.Ask, w.Does = lang.Say("웹에서 검색해도 될까요?"), lang.Say("찾는 것: %s", args.Query)
	case "web_read":
		w.Ask, w.Does = lang.Say("%s의 글을 읽어도 될까요?", p.Target), lang.Say("찾는 것: %s", args.Question)
	case browserTool:
		w.Ask, w.Does = lang.Say("브라우저로 %s에 들어가도 될까요?", p.Target), p.does
	case "past":
		w.Ask, w.Does = lang.Say("다른 프로젝트의 지난 대화를 찾아봐도 될까요?"), lang.Say("찾는 것: %s", args.Query)
	case "search":
		w.Ask = lang.Say("‘%s’ 안에서 글을 찾아봐도 될까요?", p.Target)
	case fetchTool:
		w.Ask = lang.Say("원격 저장소의 새 커밋을 읽어 와도 될까요?")
	default:
		w.Ask, w.Does = lang.Say("‘%s’ 파일을 읽어도 될까요?", filepath.Base(p.Target)), p.Target
	}
}

// ownAsks are the questions of the tools that act in Theora itself.
var ownAsks = map[string]func() string{
	"task_run":                   func() string { return lang.Say("멈춘 Task를 다시 실행해도 될까요?") },
	"task_stop":                  func() string { return lang.Say("실행 중인 Task를 멈춰도 될까요?") },
	"task_status":                func() string { return lang.Say("Task가 어디까지 왔는지 봐도 될까요?") },
	"task_record":                func() string { return lang.Say("Task의 기록을 읽어도 될까요?") },
	"tell":                       func() string { return lang.Say("Task에 말을 전해도 될까요?") },
	"todo":                       func() string { return lang.Say("할 일 목록을 바꿔도 될까요?") },
	"conversation_start":         func() string { return lang.Say("새 대화를 시작해 일을 맡겨도 될까요?") },
	"conversation_send":          func() string { return lang.Say("다른 대화에 말을 보내도 될까요?") },
	"conversation_stop":          func() string { return lang.Say("다른 대화가 하던 일을 멈춰도 될까요?") },
	"conversation_reply_pending": func() string { return lang.Say("다른 대화의 확인 카드에 대신 답해도 될까요?") },
	"conversation_set_mode":      func() string { return lang.Say("다른 대화의 권한 모드를 바꿔도 될까요?") },
	"task_finish":                func() string { return lang.Say("Task의 결과를 이대로 처리해도 될까요?") },
	"workspace_archive":          func() string { return lang.Say("대화나 Task를 치워도 될까요?") },
}

func (l *live) speakOfFile(ctx context.Context, p *Pending) *judge.Deed {
	w, name := p.Plain, filepath.Base(p.Target)
	w.Ask = lang.Say("‘%s’ 파일을 고쳐도 될까요?", name)
	_, err := os.Lstat(p.place)
	fresh := p.place != "" && absent(err)
	if fresh {
		w.Ask = lang.Say("‘%s’ 파일을 새로 만들어도 될까요?", name)
	}
	call := map[string]any{"tool": "write", "file": p.Target, "new": fresh}
	if p.Change != nil {
		w.Changes = lang.Say("글 %d줄이 늘고 %d줄이 줄어듭니다.", p.Change.Added, p.Change.Deleted)
		call["change"] = cutText(p.Change.Patch)
	} else {
		call["arguments"] = cutText(p.arguments)
	}
	w.Undo, w.Undoing = undoAll, lang.Say("이 파일을 지금 상태로 되돌릴 수 있습니다.")
	if p.unkept || !keepable(p.place) && !l.turnHolds(ctx, p) {
		w.Undo, w.Undoing = undoNone, lang.Say("고치기 전 내용을 백업하지 못합니다.")
	}
	return &judge.Deed{Call: call}
}

// turnHolds tells whether the backup of a turn will hold a file that a tool changes.
func (l *live) turnHolds(ctx context.Context, p *Pending) bool {
	if p.beyond {
		return false
	}
	if whole, err := l.wholeCheckout(ctx, l.c.Folder); err != nil || !whole {
		return err == nil && p.agent.ID == ""
	}
	left, _ := l.leftFolders(ctx, nil, nil)
	return snapshot.Covers(left, displayPath(l.c.Folder, p.place))
}

// undoOfShell tells how far going back reaches. A sandbox holds a command to the folders that are backed up, but for those
// that Git ignores, and without one it can change more than it names.
func (l *live) undoOfShell(ctx context.Context, p *Pending, scripts []judge.Script) {
	w := p.Plain
	switch {
	case p.unkept:
		w.Undo, w.Undoing = undoNone, lang.Say("실행하기 전 상태를 백업하지 못했습니다.")
		return
	case p.creates:
		w.Undo, w.Undoing = undoSome, lang.Say("원래 있던 파일은 바뀌지 않습니다. 새로 생긴 파일은 직접 지워야 합니다.")
		return
	case !p.whole:
		w.Undo, w.Undoing = undoSome, lang.Say("명령에 이름이 적힌 파일만 되돌릴 수 있습니다.")
		return
	case p.free:
		w.Undo, w.Undoing = undoSome, lang.Say("이 대화의 폴더와 명령에 적힌 곳에서 바뀐 파일은 되돌릴 수 있습니다. 그 밖에서 바뀐 것은 되돌릴 수 없습니다.")
	default:
		w.Undo, w.Undoing = undoAll, lang.Say("바뀐 파일을 실행하기 전으로 되돌릴 수 있습니다.")
	}
	words := p.Target + "\n" + p.Stdin
	for _, s := range scripts {
		words += "\n" + s.Text
	}
	left, named := l.leftFolders(ctx, p.at.repositories, wordsIn(words))
	switch {
	case len(named) > 0: // That comes first: it is what the person could lose.
		if w.Undo == undoAll {
			w.Undo, w.Undoing = undoSome, lang.Say("다른 곳에서 바뀐 파일은 실행하기 전으로 되돌릴 수 있습니다.")
		}
		w.Undoing = lang.Say("백업하지 않는 폴더(%s)에서 지워지거나 바뀐 것은 되돌리지 못할 수 있습니다.", firstOf(named)) + " " + w.Undoing
	case len(left) > 0:
		w.Undoing += " " + lang.Say("백업하지 않는 폴더(%s)는 빠집니다.", firstOf(left))
	}
}

// wordsIn finds the names in a command or a script.
func wordsIn(text string) map[string]bool {
	words := map[string]bool{}
	for word := range strings.FieldsFuncSeq(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-", r)
	}) {
		words[strings.ToLower(strings.TrimRight(word, "."))] = true
	}
	return words
}

// leftFolders are the folders of the project and of other checkouts that the backup of a command leaves out, and those of them
// that it may be about, as its words name a part of their path. Where these cannot be found the backup fails too.
func (l *live) leftFolders(ctx context.Context, tops []string, words map[string]bool) (left, named []string) {
	if whole, _ := l.wholeCheckout(ctx, l.c.Folder); whole {
		tops = append([]string{folderOf(l.c)}, tops...)
	}
	for _, top := range tops {
		protect, err := l.protectedPaths(top) // No command can change these.
		if err != nil {
			continue
		}
		scope, err := snapshot.ScopeOf(ctx, top, protect...)
		if err != nil {
			continue
		}
		for _, name := range scope.Excludes {
			if slices.Contains(protect, filepath.FromSlash(name)) {
				continue
			}
			shown := displayPath(l.c.Folder, filepath.Join(top, filepath.FromSlash(name)))
			left = append(left, shown)
			if slices.ContainsFunc(strings.Split(strings.ToLower(filepath.ToSlash(name)), "/"), func(part string) bool { return words[part] }) {
				named = append(named, shown)
			}
		}
	}
	return left, named
}

// firstOf names the folders nearest to the top, and counts the others.
func firstOf(names []string) string {
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(strings.Count(a, "/")-strings.Count(b, "/"), strings.Compare(a, b))
	})
	text, more := strings.Join(names[:min(3, len(names))], ", "), len(names)-3
	if more > 0 {
		text = lang.Say("%s 외 %d개", text, more)
	}
	return text
}

// maxDeedText is how much of a command, a change or a script a model reads to explain it.
const maxDeedText = 12000

func cutText(text string) string {
	if utf8.RuneCountInString(text) <= maxDeedText {
		return text
	}
	return string([]rune(text)[:maxDeedText]) + "…"
}

func (p *Pending) mcpDeed() *judge.Deed {
	server, tool, _ := strings.Cut(p.Target, "/")
	return &judge.Deed{Call: map[string]any{"tool": "mcp", "service": server, "function": tool, "arguments": cutText(p.arguments)}}
}

func (p *Pending) shellDeed() *judge.Deed {
	call := map[string]any{"tool": "shell", "command": cutText(p.Target), "dir": p.Dir}
	if p.Stdin != "" {
		call["stdin"] = cutText(p.Stdin)
	}
	if p.Scope != "" {
		call["may_write"] = p.Scope
	}
	return &judge.Deed{Call: call}
}

// scriptNames are the files that a command runs rather than works on.
var scriptNames = []string{".py", ".js", ".mjs", ".cjs", ".ts", ".sh", ".bash", ".ps1", ".bat", ".cmd", ".rb", ".pl", ".php", ".lua"}

// scriptsOf reads the scripts that a command names, for what they do is what it does.
func (l *live) scriptsOf(p *Pending) (scripts []judge.Script) {
	for _, path := range l.named(p.Target, p.Dir, true) {
		if len(scripts) == 3 || !slices.Contains(scriptNames, strings.ToLower(filepath.Ext(path))) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
			continue
		}
		if data, err := fileio.ReadFile(path); err == nil && utf8.Valid(data) {
			scripts = append(scripts, judge.Script{Path: path, Text: cutText(string(data))})
		}
	}
	return scripts
}

// explain has a model fill the card in while it waits. The person can answer meanwhile, which ends this.
func (l *live) explain(ctx context.Context, id string, deed judge.Deed) {
	late := time.AfterFunc(noticeWait, func() { l.amend(id, func(w *Plain) { w.late = true }) })
	defer late.Stop()
	words, err := l.recentJudgeWords(ctx, true)
	if err == nil {
		deed.Conversation = words
		deed.Said, err = l.lastSaid(ctx)
	}
	var said judge.Explained
	if err == nil {
		said, err = l.actionJudge(false).Explain(ctx, deed)
	}
	if ctx.Err() != nil {
		return
	}
	l.amend(id, func(w *Plain) {
		if w.Writing = false; err != nil {
			w.Failed = err.Error()
			return
		}
		for _, text := range []*string{&said.Ask, &said.Does, &said.Changes, &said.Loses} {
			*text = store.HideKeys(*text)
		}
		w.Explained = said
	})
}

// amend changes the words of the open card.
func (l *live) amend(id string, change func(*Plain)) {
	l.mu.Lock()
	if l.pending != nil && l.pending.ID == id {
		next := *l.pending // The screen may be reading the other one.
		plain := *next.Plain
		change(&plain)
		next.Plain = &plain
		l.pending = &next
	}
	l.mu.Unlock()
	l.Listed(l.c.ID)
	l.progressChanged()
}

// lastSaid is what the assistant said since the person's last word, right before the call.
func (l *live) lastSaid(ctx context.Context) (string, error) {
	offset, found, err := l.Store.LastSaid(l.c.ID)
	if err != nil || !found {
		return "", err
	}
	item, err := session.ReadItemAt(ctx, filepath.Join(l.c.Dir, "transcript.jsonl"), offset)
	return store.Cut(item.Text, 1000), err
}

// unsaid tells that the plain words are to come yet, so that a notice waits for them.
func (p *Pending) unsaid() bool { return p.Plain != nil && p.Plain.Writing && !p.Plain.late }

// said is how the lists, the notices and the record name the question.
func (p *Pending) said() string {
	if p.Plain == nil || p.Plain.Failed != "" {
		return p.Name
	}
	return p.Plain.Ask
}
