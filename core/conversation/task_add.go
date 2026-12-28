package conversation

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

type taskArgs struct {
	taskloop.Task
	Words []int `json:"human_words"`
}

// Registration is one Task of a card that asks to register it.
type Registration struct {
	Spec         *taskloop.Task     `json:"spec"`
	Words        []int              `json:"human_words,omitempty"`
	ContractName string             `json:"contract_name,omitempty"`
	ContractText string             `json:"contract_text,omitempty"`
	GateText     string             `json:"gate_text,omitempty"`
	RepoInit     *taskloop.RepoInit `json:"repo_init,omitempty"`
	BasePush     *taskloop.BasePush `json:"base_push,omitempty"`
	Refused      string             `json:"refused,omitempty"` // refused in the person's language
	refused      error              // why it cannot be registered, while others of the card can
	leftOut      bool               // by the person
	contractID   string
	commit       string
	pushNote     string
}

func decodeOnly(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func (l *live) taskTool() session.HarnessTool {
	str := map[string]string{"type": "string"}
	criterion := object(map[string]any{"text": str, "verify": map[string]any{"type": "string", "enum": []string{"auto", "review"}}}, "text", "verify")
	props := map[string]any{"title": map[string]any{"type": "string", "maxLength": 80, "description": lang.Say("한 줄 제목")}, "outcome": str,
		"base":     map[string]any{"type": "string", "description": lang.Say("브랜치. Git 저장소가 아니면 만들 브랜치 이름(보통 main)이다.")},
		"criteria": array(criterion), "human_words": array(map[string]string{"type": "integer"})}
	props["repo"] = map[string]string{"type": "string", "description": lang.Say("Task를 등록할 프로젝트의 폴더. 생략하면 대화의 프로젝트 폴더다. 그 폴더가 속한 git 저장소에 등록한다. 상대 경로는 프로젝트 폴더 기준이다.")}
	for _, k := range []string{"out_of_scope", "constraints", "deny_read", "design"} {
		props[k] = array(str)
	}
	props["exclude"] = map[string]any{"type": "array", "items": str, "description": lang.Say("작업 폴더 맨 위부터의 경로. `.gitignore`가 무시하는 경로는 이미 빠지므로 적지 않는다.")}
	return harness("task_add", lang.Say("확인한 명세와 사람 원문으로 Task를 등록하고 실행한다. 서로 기다리지 않아도 되는 일이 여럿이면 한 번에 모두 준다. 사람이 카드 한 장에서 저마다 확인한다. 모두 바로 시작하고 순서는 정할 수 없다."),
		map[string]any{"tasks": array(object(props, "title", "outcome", "base", "criteria", "out_of_scope"))}, []string{"tasks"}, l.addTasks)
}

// permitTasks has the person look at every Task before it begins, whatever the conversation is let do.
func (l *live) permitTasks(ctx context.Context, p Pending, raw json.RawMessage) (string, error) {
	l.approvedTasks = nil
	var args struct {
		Tasks []taskArgs `json:"tasks"`
	}
	if err := decodeOnly(raw, &args); err != nil {
		return "error: " + err.Error(), nil
	}
	p.Tasks = l.previewTasks(ctx, args.Tasks)
	for i := range p.Tasks {
		r := &p.Tasks[i]
		if r.refused == nil && r.RepoInit == nil {
			r.BasePush, r.refused = r.Spec.PreviewBase(ctx, r.commit)
		}
		if r.refused == nil {
			p.Words = append(p.Words, r.Words...)
		}
	}
	if err := nothingToAdd(p.Tasks); err != nil {
		return "error: " + err.Error(), nil
	}
	slices.Sort(p.Words)
	p.Words = slices.Compact(p.Words)
	if out, err := l.permitCall(ctx, p); out != "" || err != nil {
		return out, err
	}
	for i := range p.Tasks {
		r := &p.Tasks[i]
		if r.refused == nil && !r.leftOut {
			r.refused = l.confirmTask(ctx, *r)
			if r.refused == nil && r.BasePush != nil {
				r.pushNote, r.refused = r.Spec.EnsureBase(ctx, r.commit)
			}
		}
	}
	if err := nothingToAdd(p.Tasks); err != nil {
		return "error: " + err.Error(), nil
	}
	l.approvedTasks = p.Tasks
	return "", nil
}

// nothingToAdd is why none of the Tasks can be registered, or nil if one can.
func nothingToAdd(tasks []Registration) error {
	var all []error
	for _, r := range tasks {
		switch {
		case r.refused != nil:
			all = append(all, r.named(r.refused, len(tasks) > 1))
		case !r.leftOut:
			return nil
		}
	}
	if len(all) == 0 {
		return lang.Errorf("tasks에 Task를 하나 이상 적어야 함")
	}
	return errors.Join(all...)
}

// named says which Task of several it is that went wrong.
func (r Registration) named(err error, several bool) error {
	if several {
		return lang.Errorf("%s: %w", r.Spec.Title, err)
	}
	return err
}

// previewTasks gets each Task ready for the person to look at. A model looks through the specifications, several at once:
// the person waits for all of them.
func (l *live) previewTasks(ctx context.Context, args []taskArgs) []Registration {
	tasks := make([]Registration, len(args))
	making := map[string]bool{} // the folders that become a repository
	for i := range args {
		r := &tasks[i]
		r.Spec = &args[i].Task
		if r.refused = l.prepareTask(ctx, r); r.refused != nil || r.RepoInit == nil {
			continue
		}
		if making[r.Spec.Repo] {
			r.refused = lang.Errorf("아직 Git 저장소가 아닌 폴더에는 Task를 한 번에 하나만 등록할 수 있음. 앞의 것을 등록한 뒤 다시 등록")
		}
		making[r.Spec.Repo] = true
	}
	var reviews sync.WaitGroup
	atOnce := make(chan struct{}, 4)
	for i := range tasks {
		if tasks[i].refused != nil {
			continue
		}
		reviews.Go(func() {
			atOnce <- struct{}{}
			defer func() { <-atOnce }()
			tasks[i].refused = l.reviewDesign(ctx, strconv.Itoa(i), &args[i])
			tasks[i].Words = args[i].Words
		})
	}
	reviews.Wait()
	return tasks
}

func (l *live) prepareTask(ctx context.Context, r *Registration) error {
	a := r.Spec
	if a.Controls != nil {
		return lang.Errorf("Task 통제 설정은 사용자만 지정할 수 있습니다")
	}
	if err := a.SetDefaults(l.Home); err != nil {
		return err
	}
	path := cmp.Or(a.Repo, l.c.Project)
	if !filepath.IsAbs(path) {
		path = filepath.Join(l.c.Project, path)
	}
	root, branch, err := l.resolveProject(ctx, path)
	if err != nil {
		return err
	}
	a.Repo = root
	for i, path := range a.DenyRead {
		if !filepath.IsAbs(path) {
			a.DenyRead[i] = filepath.Join(root, path)
		}
	}
	if branch == "" {
		protected, err := l.protectedPaths(root)
		if err != nil {
			return err
		}
		if len(protected) != 0 {
			return lang.Errorf("프로젝트 안에 보호 경로가 있어 저장소를 만들 수 없음 (예: %s)", protected[0])
		}
		r.RepoInit, err = a.PlanRepoInit(ctx)
		if err != nil {
			return err
		}
	}
	if err := a.Prepare(ctx, func(path string) ([]byte, error) { return l.readDesign(ctx, path) }, r.RepoInit != nil); err != nil {
		return err
	}
	return r.load(ctx)
}

// load reads the contract and the checks that hold for the Task.
func (r *Registration) load(ctx context.Context) error {
	a := r.Spec
	missing := lang.Errorf("base %s에 프로젝트 계약(AGENTS.md 또는 CLAUDE.md)이 없음. 사람과 계약(언어, 구조, 빌드·검사 명령, 코드 스타일, 관례)을 정해 AGENTS.md로 base에 커밋한 뒤 다시 등록", a.Base)
	if r.RepoInit != nil {
		missing = lang.Errorf("폴더 루트에 프로젝트 계약(AGENTS.md 또는 CLAUDE.md)이 없음. 사람과 계약(언어, 구조, 빌드·검사 명령, 코드 스타일, 관례)을 정해 AGENTS.md로 폴더 루트에 작성한 뒤 다시 등록")
		var err error
		r.ContractName, r.ContractText, r.contractID, err = localContract(a.Repo)
		if err != nil {
			return err
		}
		if r.ContractName != "" {
			r.GateText, err = a.ReadFolderGate()
			return err
		}
	} else {
		reg, err := a.ReadRegistration(ctx, contractLimit+1, contractNames...)
		if err != nil {
			return err
		}
		if reg.ContractName != "" {
			r.commit = reg.Commit
			r.ContractName, r.contractID = reg.ContractName, reg.Contract.ID
			r.ContractText, err = readContractPreview(bytes.NewReader(reg.Contract.Data))
			if err != nil {
				return err
			}
			r.GateText, err = reg.GateText(ctx)
			return err
		}
	}
	return missing
}

func (r Registration) confirmDefinition(text string, err error) error {
	if err != nil {
		return lang.Errorf("승인 대기 중 바뀐 검사 정의를 읽지 못함. 확인한 뒤 다시 등록: %w", err)
	}
	if text != r.GateText {
		return lang.Errorf("승인 대기 중 검사 정의가 바뀜. 확인한 뒤 다시 등록")
	}
	return nil
}

// confirmTask sees that what the person allowed still holds, and makes the repository if the Task needs one.
func (l *live) confirmTask(ctx context.Context, r Registration) error {
	a := r.Spec
	if r.RepoInit != nil {
		name, _, id, err := localContract(a.Repo)
		if err != nil {
			return err
		}
		if name != r.ContractName || id != r.contractID {
			return lang.Errorf("승인 대기 중 폴더의 프로젝트 계약이 바뀜. 확인한 뒤 다시 등록")
		}
		if err := r.confirmDefinition(a.ReadFolderGate()); err != nil {
			return err
		}
		if a.Repo == l.c.Folder {
			if err := l.backupTurn(ctx); err != nil {
				return err
			}
		}
		l.projects.Lock()
		defer l.projects.Unlock()
		if err := l.stillLet(); err != nil {
			return err
		}
		if err := r.RepoInit.Create(ctx); err != nil {
			return err
		}
		reg, err := a.ReadRegistration(ctx, 0, r.ContractName)
		if err != nil {
			return err
		}
		if reg.ContractName == "" {
			return lang.Errorf("첫 커밋에 프로젝트 계약 파일이 없음 (%s). Git 제외 규칙을 확인하고 계약을 커밋한 뒤 다시 등록", r.ContractName)
		}
		_, err = reg.GateText(ctx)
		return err
	}
	reg, err := a.ReadRegistration(ctx, 0, contractNames...)
	if err != nil {
		return err
	}
	if reg.ContractName != r.ContractName || reg.Contract.ID != r.contractID {
		return lang.Errorf("승인 대기 중 base의 프로젝트 계약이 바뀜. 확인한 뒤 다시 등록")
	}
	return r.confirmDefinition(reg.GateText(ctx))
}

// approveTasks takes what the person set and left out on the card.
func (p *Pending) approveTasks(a Answer) error {
	if len(p.Tasks) == 0 {
		return nil
	}
	left := false
	for i, r := range p.Tasks {
		left = left || r.refused == nil && !slices.Contains(a.Skip, i)
	}
	if !left {
		return lang.Errorf("등록할 Task를 하나 이상 고르세요")
	}
	for i := range p.Tasks {
		r := &p.Tasks[i]
		r.leftOut = slices.Contains(a.Skip, i)
		if a.Controls != nil && r.refused == nil {
			if err := r.Spec.SetControls(a.Controls); err != nil {
				return err
			}
		}
	}
	return nil
}

// addTasks registers what the person allowed. What goes wrong with one leaves the others.
func (l *live) addTasks(ctx context.Context, _ json.RawMessage) (string, error) {
	tasks := l.approvedTasks
	l.approvedTasks = nil
	if len(tasks) == 0 {
		return "", lang.Errorf("승인된 Task가 없음")
	}
	var lines []string
	var failed []error
	added := false
	for _, r := range tasks {
		if r.leftOut {
			lines = append(lines, lang.Say("%s: 사람이 카드에서 빼서 등록하지 않음", r.Spec.Title))
			continue
		}
		id, err := "", r.refused
		if err == nil {
			id, err = l.addTask(ctx, r)
		}
		if err != nil {
			if r.pushNote != "" {
				err = errors.Join(err, errors.New(r.pushNote))
			}
			err = r.named(err, len(tasks) > 1)
			failed, lines = append(failed, err), append(lines, err.Error())
			continue
		}
		added, lines = true, append(lines, lang.Say("%s 등록, 실행 시작 · %s", id, r.Spec.Title))
		if r.pushNote != "" {
			lines = append(lines, r.pushNote)
		}
	}
	if !added {
		return "", errors.Join(failed...)
	}
	return strings.Join(lines, "\n"), nil
}

func (l *live) addTask(ctx context.Context, r Registration) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := l.Store.AddConversationTask(l.c.ID, r.Spec.Repo, r.Spec.Base, r.Spec.StoredSpec(), r.Words)
	if err != nil {
		return "", err
	}
	if err := taskloop.RecordBasePush(l.Store, id, r.pushNote); err != nil {
		return "", err
	}
	if err := l.RunTask(ctx, id); err != nil {
		return "", lang.Errorf("%s 등록, 실행 실패: %w", id, err)
	}
	return id, nil
}
