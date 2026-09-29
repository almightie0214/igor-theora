package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// GoalDraft is the common intake seam for the form and a future Design Room.
// RegistrationKey identifies a retry, never authority. Graph/command identities
// and executor contracts are compiled here, while only Flow publishes lifecycle.
type GoalDraft struct {
	Project         flow.ProjectKey
	RegistrationKey string
	Title           string
	Description     string
	Template        string
	Tasks           []GoalDraftTask
}

type GoalDraftTask struct {
	Title   string
	Content string
	// Zero-based positions in this exact draft, not Flow identities.
	Predecessors []int
}

const developmentTaskContentTemplate = `## 목표

[이 작업이 끝나면 달라지는 결과]

## 입력과 제약

- [사용할 자료, 인터페이스와 지켜야 할 제약]
- [관련 계약 변경이 필요하면 AGENTS.md의 공통 판단 원칙에 따라 채택안·이유·변경 계약·유지할 성질·미결 사항을 기재. 해당 없으면 생략]

## 기대 산출물

- [코드, 문서, 설정 또는 다른 산출물]

## 완료 조건

- [관찰 가능한 완료 조건]

## 검증

- 명령 또는 시나리오:
- 통과 증거:

## 범위 밖

- [이번 작업에서 하지 않을 것]`

type AuthoringFieldError struct {
	Field   string
	Message string
}

func authorGoal(c GoalDraft, target, authority string) (flow.PublishCommand, []AuthoringFieldError) {
	errors := validateGoalDraft(c)
	if len(errors) != 0 {
		return flow.PublishCommand{}, errors
	}
	if target == "" {
		return flow.PublishCommand{}, []AuthoringFieldError{{"Template", "개발 작업을 등록하려면 Project의 Git 통합 대상을 설정하세요."}}
	}
	if authority == "" {
		return flow.PublishCommand{}, []AuthoringFieldError{{"Template", "Project execution authority is not configured."}}
	}
	sum := sha256.Sum256([]byte(string(c.Project) + "\x00" + c.RegistrationKey))
	prefix := "intake-" + hex.EncodeToString(sum[:])
	b := flow.GoalBundle{Project: c.Project, ID: flow.GoalID(prefix), Key: flow.GoalKey(prefix), Objective: c.Title, Description: c.Description,
		Graph: flow.GraphRevision{ID: flow.GraphID(prefix + "-tasks"), Revision: 1}}
	for i, task := range c.Tasks {
		id := fmt.Sprintf("%s-task-%d", prefix, i+1)
		b.Tasks = append(b.Tasks, flow.Task{ID: flow.TaskID(id), Key: flow.TaskKey(fmt.Sprintf("T%d", i+1)), Objective: task.Title, Description: task.Content, Workflow: authoringDevelopmentWorkflow(id, target)})
		for _, previous := range task.Predecessors {
			b.Edges = append(b.Edges, flow.TaskEdge{From: flow.TaskID(fmt.Sprintf("%s-task-%d", prefix, previous+1)), To: flow.TaskID(id), Kind: flow.RequiresSuccess})
		}
	}
	for i := range b.Tasks {
		b.Tasks[i].Workflow.Development.ConflictRepair = authorRepairPolicy(b, b.Tasks[i], authority)
	}
	if err := flow.ValidateBundle(c.Project, b); err != nil {
		return flow.PublishCommand{}, []AuthoringFieldError{{"Tasks", "작업 구성을 확인할 수 없습니다. 선행 작업을 다시 확인하세요."}}
	}
	return flow.PublishCommand{Project: c.Project, CommandID: prefix + "-publish", Bundle: b}, nil
}

func validateGoalDraft(c GoalDraft) []AuthoringFieldError {
	var out []AuthoringFieldError
	key, err := hex.DecodeString(c.RegistrationKey)
	if err != nil || len(key) != 32 || c.RegistrationKey != strings.ToLower(c.RegistrationKey) {
		out = append(out, AuthoringFieldError{"RegistrationKey", "등록 준비 정보를 다시 불러오세요."})
	}
	if c.Template != "development" {
		out = append(out, AuthoringFieldError{"Template", "지원하는 작업 방식을 선택하세요."})
	}
	out = append(out, authoringTextError("Title", c.Title, 200, true)...)
	out = append(out, authoringTextError("Description", c.Description, 20000, false)...)
	if len(c.Tasks) < 1 || len(c.Tasks) > 100 {
		return append(out, AuthoringFieldError{"Tasks", "작업은 1개부터 100개까지 등록할 수 있습니다."})
	}
	for i, task := range c.Tasks {
		field := fmt.Sprintf("Tasks.%d", i)
		out = append(out, authoringTextError(field+".Title", task.Title, 200, true)...)
		out = append(out, authoringTextError(field+".Content", task.Content, 20000, true)...)
		if strings.TrimSpace(task.Content) == strings.TrimSpace(developmentTaskContentTemplate) {
			out = append(out, AuthoringFieldError{field + ".Content", "작업 명세 골격의 항목을 채우세요."})
		}
		out = append(out, authoringDependencyErrors(c.Tasks, i)...)
	}
	return out
}

func authoringTextError(field, value string, limit int, required bool) []AuthoringFieldError {
	if !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') || utf8.RuneCountInString(value) > limit {
		return []AuthoringFieldError{{field, fmt.Sprintf("올바른 텍스트를 %d자 이내로 입력하세요.", limit)}}
	}
	if required && strings.TrimSpace(value) == "" {
		return []AuthoringFieldError{{field, "내용을 입력하세요."}}
	}
	return nil
}

func authoringDependencyErrors(tasks []GoalDraftTask, index int) []AuthoringFieldError {
	field := fmt.Sprintf("Tasks.%d.Predecessors", index)
	seen := map[int]bool{}
	for _, previous := range tasks[index].Predecessors {
		if previous < 0 || previous >= len(tasks) || previous == index || seen[previous] {
			return []AuthoringFieldError{{field, "선행 작업은 중복 없이 다른 작업을 선택하세요."}}
		}
		seen[previous] = true
		if authoringReaches(tasks, previous, index, map[int]bool{}) {
			return []AuthoringFieldError{{field, "서로를 기다리는 순환 관계입니다. 선행 작업 선택을 변경하세요."}}
		}
	}
	return nil
}

func authoringReaches(tasks []GoalDraftTask, from, target int, seen map[int]bool) bool {
	if from == target {
		return true
	}
	if from < 0 || from >= len(tasks) || seen[from] {
		return false
	}
	seen[from] = true
	for _, next := range tasks[from].Predecessors {
		if authoringReaches(tasks, next, target, seen) {
			return true
		}
	}
	return false
}
