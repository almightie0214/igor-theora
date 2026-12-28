package taskloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type Task struct {
	Controls    json.RawMessage `json:"controls,omitempty"`
	policy      config.Controls
	prices      config.Prices
	ID          string           `json:"-"`
	Repo        string           `json:"repo"`
	Base        string           `json:"base"`
	Title       string           `json:"title"`
	Outcome     string           `json:"outcome"`
	Criteria    []gate.Criterion `json:"criteria"`
	OutOfScope  []string         `json:"out_of_scope"`
	Constraints []string         `json:"constraints"`
	DenyRead    []string         `json:"deny_read"`
	Exclude     []string         `json:"exclude"`
	Design      []string         `json:"design,omitempty"`
	designFiles []designFile
}

type designFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Registration accepts paths; the stored specification owns their contents.
type savedTask struct {
	*Task
	Prices config.Prices `json:"task_prices"`
	Design []designFile  `json:"design,omitempty"`
}

func (g *Task) StoredSpec() savedTask {
	return savedTask{Task: g, Prices: g.prices, Design: g.designFiles}
}

func (g *Task) restoreSpec(data json.RawMessage) error {
	saved := savedTask{Task: g}
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	g.prices = saved.Prices
	if err := g.policy.Merge(g.Controls); err != nil {
		return err
	}
	g.designFiles = saved.Design
	for _, file := range saved.Design {
		g.Design = append(g.Design, file.Path)
	}
	return nil
}

func Load(path string) (Task, error) {
	var g Task
	if _, err := fileio.ReadJSON(path, &g, true); err != nil {
		return g, err
	}
	if err := g.validate(); err != nil {
		return g, fmt.Errorf("%s: %w", path, err)
	}
	if !filepath.IsAbs(g.Repo) {
		g.Repo = filepath.Join(filepath.Dir(path), g.Repo)
	}
	var err error
	g.Repo, err = filepath.Abs(g.Repo)
	return g, err
}

func (g *Task) SetDefaults(home string) error {
	c, p, err := config.TaskSettings(home)
	if err != nil {
		return err
	}
	g.policy, g.prices = c, p
	return g.SetControls(g.Controls)
}
func (g *Task) SetControls(raw json.RawMessage) error {
	if err := g.policy.Merge(raw); err != nil {
		return err
	}
	g.Controls = json.RawMessage(jsonText(g.policy))
	return nil
}
func Add(ctx context.Context, g *Task, db *store.Store, home string) (msg string, err error) {
	if g.ID == "" {
		if err := g.SetDefaults(home); err != nil {
			return "", err
		}
	} else {
		release, e := db.StartTask(g.ID)
		if e != nil {
			if running, _ := db.Running(g.ID); running {
				return "", lang.Errorf("Task %s 이미 도는 중", g.ID)
			}
			return "", e
		}
		defer func() { err = errors.Join(err, release()) }()
		old, err := db.TaskRun(g.ID)
		if err != nil {
			return "", err
		}
		if old == nil {
			return "", lang.Errorf("없는 Task: %s", g.ID)
		}
		var prev Task
		if err = prev.restoreSpec(old.Spec); err != nil {
			return "", err
		}
		g.Controls, g.prices = prev.Controls, prev.prices
	}
	if err := g.Prepare(ctx, fileio.ReadFile, false); err != nil {
		return "", err
	}
	reg, err := g.ReadRegistration(ctx, 0)
	if err != nil {
		return "", err
	}
	if _, err := reg.GateText(ctx); err != nil {
		return "", err
	}
	note, err := g.EnsureBase(ctx, reg.Commit)
	if err != nil {
		return "", err
	}
	return g.register(db, note)
}

func (g *Task) register(db *store.Store, note string) (msg string, err error) {
	repo := fileio.NormalizedPath(g.Repo)
	if g.ID != "" {
		var changed bool
		changed, err = db.UpdateTask(g.ID, repo, g.Base, g.StoredSpec())
		if changed {
			msg = lang.Say("명세를 바꿈")
		} else {
			msg = lang.Say("변경 없음")
		}
	} else {
		msg = lang.Say("등록함")
		g.ID, err = db.AddTask(repo, g.Base, g.StoredSpec())
	}
	if err != nil || note == "" {
		return msg, err
	}
	return msg + "\n" + note, RecordBasePush(db, g.ID, note)
}

func (g *Task) Prepare(ctx context.Context, read func(string) ([]byte, error), newRepo bool) error {
	if err := g.validate(); err != nil {
		return err
	}
	var err error
	g.Repo, err = filepath.Abs(g.Repo)
	if err != nil {
		return err
	}
	if newRepo {
		_, err = userGit(ctx, g.Repo, nil, nil, "check-ref-format", "--branch", g.Base)
	} else {
		_, err = g.checkBase(ctx)
	}
	if err != nil {
		return err
	}
	var files []designFile
	for _, name := range g.Design {
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(g.Repo, path)
		}
		data, err := read(path)
		if err != nil {
			return lang.Errorf("설계서 %q: %w", name, err)
		}
		if !utf8.Valid(data) {
			return lang.Errorf("설계서 %q: UTF-8 텍스트가 아님", name)
		}
		files = append(files, designFile{Path: name, Content: string(data)})
	}
	g.designFiles = files
	return nil
}

func (g *Task) checkBase(ctx context.Context) (string, error) {
	commit, err := validateBase(ctx, *g)
	if err != nil {
		return "", err
	}
	return commit, refuseLFS(ctx, g.Repo, commit)
}

// Again reads a specification that was stored, to register it once more, and checks that a Task can still begin from its
// branch.
func Again(ctx context.Context, stored json.RawMessage) (*Task, string, error) {
	g := &Task{}
	if err := g.restoreSpec(stored); err != nil {
		return nil, "", err
	}
	commit, err := g.checkBase(ctx)
	return g, commit, err
}

func (g Task) validate() error {
	if strings.TrimSpace(g.Title) == "" || strings.ContainsAny(g.Title, "\r\n\u0085\u2028\u2029") || utf8.RuneCountInString(g.Title) > 80 {
		return lang.Errorf("title에 80자 이내의 한 줄 제목이 필요함")
	}
	if strings.TrimSpace(g.Repo) == "" || strings.TrimSpace(g.Base) == "" || strings.TrimSpace(g.Outcome) == "" {
		return lang.Errorf("Task requires nonempty repo, base and outcome")
	}
	if len(g.Criteria) == 0 {
		return lang.Errorf("Task requires at least one criterion")
	}
	for _, c := range g.Criteria {
		if strings.TrimSpace(c.Text) == "" || (c.Verify != "auto" && c.Verify != "review") {
			return lang.Errorf("each criterion needs text and verify (auto or review)")
		}
	}
	return g.validatePaths()
}
func (g Task) validatePaths() error {
	for _, ex := range g.Exclude {
		if !filepath.IsLocal(ex) || filepath.Clean(ex) == "." {
			return lang.Errorf("제외할 수 없는 경로 %q", ex)
		}
	}
	for _, p := range g.DenyRead {
		if !filepath.IsAbs(p) {
			return lang.Errorf("deny_read path must be absolute: %q", p)
		}
	}
	return nil
}
func (g Task) brief() string {
	return g.briefIn(lang.Current())
}

func (g Task) briefIn(l lang.Language) string {
	return g.designBrief(l) + l.Say("# Task\n") + jsonText(map[string]any{"title": g.Title, "outcome": g.Outcome, "criteria": g.Criteria, "out_of_scope": g.OutOfScope, "constraints": g.Constraints})
}

func (g Task) designBrief(l lang.Language) string {
	if len(g.designFiles) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(l.Say("# Task 설계서\n등록할 때 고정한 아래 본문을 기준으로 작업하고 판정한다.\n"))
	for _, file := range g.designFiles {
		fmt.Fprintf(&b, "\n## %s\n%s\n", file.Path, file.Content)
	}
	b.WriteByte('\n')
	return b.String()
}

// All model-facing facts are structs or collections of JSON primitives.
func jsonText(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
