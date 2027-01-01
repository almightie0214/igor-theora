package theora

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (a *consoleAPI) openConversations(ctx context.Context) error {
	opts := conversation.Options{Workspace: a.prepareWorkspace, Report: a.output.report, Home: a.home, Profile: a.profile, Store: a.db, Worker: filepath.Join(filepath.Dir(a.executable), workerName), Delta: a.publishDelta, ProgressChanged: a.progressChanged, CommandOutput: a.publishCommandOutput, JobsChanged: a.publishJobs, TerminalsChanged: a.publishTerminals, PagesChanged: a.publishPages, OwnPort: a.ownPort, FilesChanged: a.publishFiles, GitLine: a.publishGitLine, ReviewChanged: a.publishReview, CanvasChanged: a.publishCanvas, CleanupChanged: a.settingsChanged, MCPConnected: func(s config.MCPServer, status session.MCPStatus) { a.mcpConnected(status.Name, s, status.MCPProbe) }, Listed: a.publishList, AttentionChanged: a.attentionChanged, Digest: a.digest, SchedulesChanged: a.schedulesChanged, NothingToTell: a.nothingToTell, RunFailed: a.runFailed,
		RunTask:  a.startDetached,
		StopTask: a.signalStop,
		Hold:     a.holdInTurn,
		TaskStatus: func(ctx context.Context, id string) (string, error) {
			var args []string
			if id != "" {
				args = []string{id}
			}
			var b bytes.Buffer
			err := status(ctx, args, a.db, &b) // the model reads it
			return b.String(), err
		}}
	var err error
	a.conversations, err = conversation.New(ctx, opts)
	if err != nil {
		return err
	}
	a.loadConversationRoles()
	return nil
}

func (a *consoleAPI) loadConversationRoles() error {
	a.bindMu.Lock()
	defer a.bindMu.Unlock()
	roles, err := provider.Load(a.home, a.profile, io.Discard, a.providerClient, a.db)
	// Typed nil roles must stay nil interfaces.
	var reader, design session.Provider
	var chat func(config.ChatTarget) (session.Provider, error)
	if err == nil {
		chat = func(t config.ChatTarget) (session.Provider, error) { return roles.Chat(t) }
	}
	if roles.Reader != nil {
		reader = roles.Reader
	}
	if roles.Reviewer != nil {
		design = roles.Reviewer
	}
	checker := judge.Checker{Home: a.home, Roles: roles, Unread: err, Problems: &a.judgeProblems}
	a.conversations.SetProviders(chat, reader, design, checker, err)
	a.rolesUnread.Store(roles.Unread != nil)
	return cmp.Or(err, roles.Unread)
}
func (a *consoleAPI) conversationRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/projects/branch":        a.projectBranch,
		"GET /api/projects/git":           a.projectGit,
		"GET /api/projects/files":         a.projectFiles,
		"GET /api/projects/tree":          a.projectTree,
		"GET /api/projects/changed":       a.projectChanged,
		"GET /api/projects/search":        a.projectSearch,
		"GET /api/conversations/defaults": a.conversationDefaults,
		"GET /api/words": func(r *http.Request) (any, error) {
			q := r.URL.Query()
			return a.db.PastWords(q.Get("conversation"), q.Get("repo"), q.Get("q"))
		},
		"GET /api/conversations":             a.listConversations,
		"PUT /api/conversations/{id}/model":  a.changeModel,
		"GET /api/folders":                   a.folders,
		"POST /api/conversations":            a.createConversation,
		"GET /api/conversations/{id}":        a.visit(a.conversationView),
		"GET /api/conversations/{id}/diff":   a.look(a.conversationDiff),
		"GET /api/conversations/{id}/agents": a.look(a.conversationAgents),
		"GET /api/conversations/{id}/overview": a.look(func(r *http.Request) (any, error) {
			return a.conversations.Overview(r.Context(), r.PathValue("id"))
		}),
		"GET /api/conversations/{id}/first-word": a.look(func(r *http.Request) (any, error) {
			return a.conversations.FirstWord(r.PathValue("id"))
		}),
		"POST /api/conversations/{id}/reveal":   a.revealFile,
		"GET /api/conversations/{id}/file-path": a.look(a.filePath),
		"POST /api/conversations/{id}/file": a.look(func(r *http.Request) (any, error) {
			var b struct{ Path, Text string }
			if err := decode(r, &b, 4<<20); err != nil {
				return nil, err
			}
			err := a.conversations.NewFile(r.PathValue("id"), b.Path, b.Text)
			if errors.Is(err, conversation.ErrFileExists) {
				return nil, &apiError{409, err}
			}
			return okResult(err)
		}),
		"GET /api/conversations/{id}/file": a.look(func(r *http.Request) (any, error) {
			f, err := a.conversations.File(r.PathValue("id"), r.URL.Query().Get("path"))
			return f, clientError(err)
		}),
		"GET /api/conversations/{id}/canvas": a.look(func(r *http.Request) (any, error) {
			frames, err := a.conversations.Canvas(r.PathValue("id"))
			return map[string]any{"frames": frames}, err
		}),
		"GET /api/conversations/{id}/visuals/{event}": a.look(byEvent(a.conversations.Visual)),
		"GET /api/conversations/{id}/steps/{event}":   a.look(byEvent(a.conversations.Step)),
		"POST /api/conversations/{id}/steps/{event}/allow": a.open(byEvent(func(_ context.Context, id string, event int64) (any, error) {
			return okResult(a.conversations.AllowStep(id, event))
		})),
		"POST /api/conversations/{id}/canvas":             a.look(a.putCanvas),
		"PUT /api/conversations/{id}/canvas":              a.look(a.placeFrames),
		"POST /api/conversations/{id}/canvas/save":        a.look(a.saveCanvas),
		"POST /api/conversations/{id}/messages":           a.onlyToWhatIsThere(a.sendWord),
		"PUT /api/conversations/{id}/words":               a.open(a.orderWords),
		"PUT /api/conversations/{id}/words/{seq}":         a.open(a.changeWord),
		"GET /api/conversations/{id}/compactions/{event}": a.look(byEvent(a.conversations.Compacted)),
		"GET /api/conversations/{id}/context":             a.look(a.contextParts),
		"GET /api/conversations/{id}/context/text": a.look(func(r *http.Request) (any, error) {
			q := r.URL.Query()
			text, err := a.conversations.ContextText(r.Context(), r.PathValue("id"), q.Get("kind"), q.Get("name"))
			return map[string]string{"text": text}, err
		}),
		"POST /api/conversations/{id}/compact": a.look(a.compact),
		"POST /api/conversations/{id}/retry":   a.open(onID(a.conversations.Retry)),
		"PUT /api/conversations/{id}/retry":    a.open(onID(a.conversations.Resume)),
		"DELETE /api/conversations/{id}/retry": a.look(onID(a.conversations.StayStopped)),
		"POST /api/conversations/{id}/interrupt": a.look(func(r *http.Request) (any, error) {
			returned, err := a.conversations.Interrupt(r.Context(), r.PathValue("id"))
			return map[string]bool{"returned": returned}, clientError(err)
		}),
		"POST /api/conversations/{id}/asks/{pid}":       a.replyAsk,
		"POST /api/conversations/{id}/asks/{pid}/files": a.attachFile,
		"PUT /api/conversations/{id}/mode":              a.changeMode,
		"PUT /api/conversations/{id}/todos":             a.changeTodos,
		"PUT /api/conversations/{id}/title":             a.look(a.renameConversation),
		"GET /api/conversations/{id}/allowed":           func(r *http.Request) (any, error) { return a.conversations.Allowed(r.PathValue("id")) },
		"DELETE /api/conversations/{id}/allowed/{ask}": func(r *http.Request) (any, error) {
			return okResult(a.conversations.TakeBack(r.PathValue("id"), r.PathValue("ask")))
		},
		"DELETE /api/tasks/{id}/messages/{mid}": a.withdraw,
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
	a.permissionRoutes(mux)
	a.draftRoutes(mux)
	a.findRoutes(mux)
	a.placeRoutes(mux)
	a.commitRoutes(mux)
	a.rewindRoutes(mux)
	a.planRoutes(mux)
	a.sideRoutes(mux)
	a.reviewRoutes(mux)
	mux.HandleFunc("GET /api/conversations/{id}/images/{name}", a.conversationImage)
	mux.HandleFunc("GET /api/conversations/{id}/files/{name}", a.conversationFile)
	mux.HandleFunc("GET /api/conversations/{id}/raw", a.rawFile)
}

func decode(r *http.Request, v any, maxBytes int64) error {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBytes))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return &apiError{400, lang.Errorf("요청 본문 오류: %w", err)}
	}
	if !errors.Is(d.Decode(new(any)), io.EOF) {
		return &apiError{400, lang.Errorf("JSON 객체 하나가 필요함")}
	}
	return nil
}

// onID serves what is done to one conversation or Task and gives nothing back.
func onID(do func(id string) error) endpoint {
	return func(r *http.Request) (any, error) { return okResult(do(r.PathValue("id"))) }
}
func okResult(err error) (any, error) { return map[string]bool{"ok": true}, clientError(err) }
func clientError(err error) error {
	if err == nil || errors.Is(err, sql.ErrNoRows) || errors.Is(err, os.ErrNotExist) {
		return err
	}
	return &apiError{400, err}
}

type wordBody struct {
	Text     string                 `json:"text"`
	Files    []store.WordFile       `json:"files"` // attached before with attachFile
	Comments []conversation.Comment `json:"comments"`
}

// compact has the notes keep what the person says.
func (a *consoleAPI) compact(r *http.Request) (any, error) {
	var b struct {
		Keep string `json:"keep"`
	}
	if err := decode(r, &b, 1<<16); err != nil {
		return nil, err
	}
	later, err := a.conversations.Compact(r.PathValue("id"), strings.TrimSpace(b.Keep))
	return map[string]bool{"later": later}, clientError(err)
}

func (a *consoleAPI) createConversation(r *http.Request) (any, error) {
	var b struct {
		wordBody
		Project, Task, Mode string
		Planning            bool
		Model               config.ChatTarget
		LeftOut             store.LeftOut `json:"left_out"`
		Apart               *store.Apart  // the worktree it is to have, if not the folder of the project
		Box                 int64         // the number the words were kept under until now, if any
		At                  string        // when the words go, if not now
	}
	if err := decode(r, &b, 4<<20); err != nil {
		return nil, err
	}
	models := []*config.ChatTarget{&b.Model}
	if b.Apart != nil {
		for i := range b.Apart.Models {
			models = append(models, &b.Apart.Models[i])
		}
	}
	for _, m := range models {
		if err := a.checkChatModel(r.Context(), m); err != nil {
			return nil, err
		}
		m.ContextWindow, m.Thresholds = 0, nil
	}
	c, err := a.conversations.Create(r.Context(), store.Beginning{Project: b.Project, Task: b.Task, Mode: b.Mode, Planning: b.Planning, Model: b.Model, LeftOut: b.LeftOut, Apart: b.Apart, Box: b.Box}, b.Comments, b.Text, b.Files, conversation.When{At: b.At})
	if errors.Is(err, os.ErrNotExist) {
		return nil, &apiError{400, err}
	}
	return c, movedError(err)
}

func (a *consoleAPI) sendWord(r *http.Request) (any, error) {
	var b struct {
		wordBody
		conversation.When
		Looking string `json:"looking"` // a file and the lines in sight, or the address of a page
	}
	if err := decode(r, &b, 4<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.Send(r.PathValue("id"), b.Comments, b.Text, b.Looking, b.Files, b.When))
}
func (a *consoleAPI) conversationDiff(r *http.Request) (any, error) {
	q := r.URL.Query()
	id, between, file := r.PathValue("id"), q.Get("range"), q.Get("file")
	switch {
	case q.Has("patch"):
		patch, left, err := a.conversations.Patch(r.Context(), id, between, file)
		return map[string]any{"patch": patch, "left": left}, clientError(err)
	case file != "":
		change, err := a.conversations.FileChange(r.Context(), id, between, file, q.Has("full"))
		return change, clientError(err)
	}
	if between == "work" || between == "staged" {
		files, next, err := a.conversations.Uncommitted(r.Context(), id, between)
		return map[string]any{"files": files, "next": next}, clientError(err)
	}
	files, err := a.conversations.Changes(r.Context(), id, between)
	return map[string]any{"files": files}, clientError(err)
}

// conversationAgents is the agent graph's data: role models and Tasks from the store,
// background commands from the open session's workers.
func (a *consoleAPI) conversationAgents(r *http.Request) (any, error) {
	id := r.PathValue("id")
	agents, err := a.db.ConversationAgents(id)
	if err != nil {
		return nil, err
	}
	return struct {
		store.ConversationAgents
		Run        string             `json:"run"`
		Background []conversation.Job `json:"background"`
	}{agents, a.conversations.TerminalRun(), a.conversations.Background(id)}, nil
}
func (a *consoleAPI) changeWord(r *http.Request) (any, error) {
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil {
		return nil, &apiError{400, lang.Errorf("잘못된 말 순번")}
	}
	var b struct {
		Delivery  string  `json:"delivery"`
		Rewording bool    `json:"rewording"`
		Was       string  `json:"was"`
		Text      *string `json:"text"`
		At        string  `json:"at"`
	}
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	switch {
	case b.Rewording:
		err = a.conversations.KeepWord(id, seq)
	case b.Text != nil:
		err = a.conversations.LetWordGo(id, seq, b.Was, *b.Text)
	case b.At != "":
		err = a.conversations.SetTime(id, seq, b.At)
	default:
		err = a.conversations.SetDelivery(id, seq, b.Delivery)
	}
	return map[string]bool{"ok": true}, movedError(err)
}

func (a *consoleAPI) orderWords(r *http.Request) (any, error) {
	var b struct {
		Order []int `json:"order"`
	}
	if err := decode(r, &b, 64<<10); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, movedError(a.conversations.OrderWords(r.PathValue("id"), b.Order))
}
func (a *consoleAPI) replyAsk(r *http.Request) (any, error) {
	var ans conversation.Answer
	if err := decode(r, &ans, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.Reply(r.PathValue("id"), r.PathValue("pid"), ans))
}
func (a *consoleAPI) changeMode(r *http.Request) (any, error) {
	var b struct {
		Mode     string
		Planning bool // in the mode that it has
	}
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	var err error
	if b.Planning {
		err = a.conversations.StartPlanning(id)
	} else {
		err = a.conversations.SetMode(id, b.Mode)
	}
	if err != nil {
		return nil, movedError(err)
	}
	a.settingsChanged()
	return okResult(nil)
}
func (a *consoleAPI) conversationDefaults(r *http.Request) (any, error) {
	mode, model, err := a.conversations.Defaults(r.Context(), r.URL.Query().Get("project"))
	if err == nil {
		model, err = a.firstModel(r.Context(), model)
	}
	return map[string]any{"mode": mode, "model": model}, clientError(err)
}

// firstModel is the model that a new conversation begins with: the one used last or, once that is an earlier version, the
// latest of its family. Without one it is the main model of the first company.
func (a *consoleAPI) firstModel(ctx context.Context, last *config.ChatTarget) (*config.ChatTarget, error) {
	c, err := a.readUsedModels(ctx, noLookup)
	if err != nil {
		return nil, err
	}
	auto, err := a.auto(ctx)
	if err != nil {
		return nil, err
	}
	candidates := c.inPlaceOf(last)
	for _, company := range auto.Companies {
		if company.Main.Model != "" {
			t := company.Main
			t.Effort = company.Talk
			candidates = append(candidates, config.ChatTarget{Target: t, Endpoint: company.Endpoint})
		}
	}
	for _, t := range candidates {
		if c.checkChat(&t) == nil {
			return &t, nil
		}
	}
	return nil, nil
}

// inPlaceOf is the model that was used last, if it is still offered, and then the latest of its family.
func (c *usedCatalog) inPlaceOf(last *config.ChatTarget) (candidates []config.ChatTarget) {
	if last == nil {
		return nil
	}
	at := slices.IndexFunc(c.Models, func(m usedModel) bool { return m.Provider == last.Provider && m.Model == last.Model })
	if at < 0 {
		return nil
	}
	was := c.Models[at]
	if was.Used {
		candidates = append(candidates, *last)
	}
	for _, same := range []bool{true, false} { // the connection that was used before the others of the company
		for _, m := range c.Models {
			if (m.Provider == was.Provider) != same || m.Group != was.Group || m.Family != was.Family || !m.Used || m.Older {
				continue
			}
			next := config.ChatTarget{Target: config.Target{Provider: m.Provider, Model: m.Model, Effort: provider.EffortNear(m.Efforts, last.Effort, m.Transport == "cli" || m.Endpoint != "")}, Endpoint: m.Endpoint}
			if m.checkTier(last.ServiceTier) == nil {
				next.ServiceTier = last.ServiceTier
			}
			candidates = append(candidates, next)
		}
	}
	return candidates
}
func (a *consoleAPI) folders(r *http.Request) (any, error) {
	list, err := a.conversations.Folders(r.URL.Query().Get("path"))
	return list, clientError(err)
}
func (a *consoleAPI) changeModel(r *http.Request) (any, error) {
	var b config.ChatTarget
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	if err := a.chosenModel(r.Context(), &b); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, movedError(a.conversations.SetModel(r.PathValue("id"), b))
}

// chosenModel checks a model that a person picked for a conversation, and leaves out what only a role has.
func (a *consoleAPI) chosenModel(ctx context.Context, t *config.ChatTarget) error {
	t.ContextWindow, t.Thresholds = 0, nil
	return a.checkChatModel(ctx, t)
}

func (a *consoleAPI) changeTodos(r *http.Request) (any, error) {
	var b struct{ Items []store.Todo }
	if err := decode(r, &b, 4<<20); err != nil {
		return nil, err
	}
	if b.Items == nil {
		return nil, &apiError{400, lang.Errorf("items 배열이 필요함")}
	}
	return okResult(a.db.SetTodos(r.PathValue("id"), b.Items, true))
}
func (a *consoleAPI) withdraw(r *http.Request) (any, error) {
	n, err := cursor(r.PathValue("mid"))
	if err != nil {
		return nil, err
	}
	return okResult(a.db.Withdraw(r.PathValue("id"), n))
}
func (a *consoleAPI) conversationView(r *http.Request) (any, error) {
	q := r.URL.Query()
	var before int64
	limit := 50
	var err error
	if q.Has("before") {
		before, err = cursor(q.Get("before"))
		if err != nil {
			return nil, err
		}
	}
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			return nil, &apiError{400, lang.Errorf("limit은 1~200 사이여야 함")}
		}
	}
	view, err := a.conversations.View(r.Context(), r.PathValue("id"), before, limit)
	return struct {
		conversation.View
		CanReveal bool `json:"can_reveal"`
	}{view, r.Host == a.addr}, err
}
func (a *consoleAPI) conversationImage(w http.ResponseWriter, r *http.Request) {
	img, err := a.conversations.Image(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		a.respond(w, nil, err)
		return
	}
	attached(w, img.Mime, img.Data)
}

// conversationFile serves a file a person attached: a PDF as it came, text as UTF-8.
func (a *consoleAPI) conversationFile(w http.ResponseWriter, r *http.Request) {
	mime, data, err := a.conversations.AttachedFile(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		a.respond(w, nil, err)
		return
	}
	attached(w, mime, data)
}

// attached writes an attachment under the type it was stored as, never one the browser guesses.
// What a stored name holds never changes, so a browser that has it does not read it again.
func attached(w http.ResponseWriter, mime string, data []byte) {
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// putCanvas places a drawing from the chat, named by its event id, on the canvas; the same title replaces that frame.
func (a *consoleAPI) putCanvas(r *http.Request) (any, error) {
	var b struct{ Visual int64 }
	if err := decode(r, &b, 1<<10); err != nil {
		return nil, err
	}
	return okResult(a.conversations.PutVisual(r.Context(), r.PathValue("id"), b.Visual))
}

// placeFrames moves frames of the canvas, or gives them another size.
func (a *consoleAPI) placeFrames(r *http.Request) (any, error) {
	var b struct{ Places map[string]conversation.Place }
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.PlaceFrames(r.PathValue("id"), b.Places))
}

// byEvent serves a reader of something a conversation keeps under an event id.
func byEvent[T any](read func(context.Context, string, int64) (T, error)) endpoint {
	return func(r *http.Request) (any, error) {
		event, err := strconv.ParseInt(r.PathValue("event"), 10, 64)
		if err != nil {
			return nil, &apiError{400, lang.Errorf("기록 번호가 숫자가 아님")}
		}
		return read(r.Context(), r.PathValue("id"), event)
	}
}

// saveCanvas copies frames into a folder of the project the person chose. Files already
// there are reported and kept unless the person chose to overwrite them.
func (a *consoleAPI) saveCanvas(r *http.Request) (any, error) {
	var b struct {
		Folder    string
		Names     []string
		Overwrite bool
	}
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	out, err := a.conversations.SaveCanvas(r.PathValue("id"), b.Folder, b.Names, b.Overwrite)
	return out, clientError(err)
}
