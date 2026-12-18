package session

import (
	"errors"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
)

// A single durable record replaces the assignment and report schema without
// resetting the provider run, tool history, compaction or project instructions.
type implementation struct {
	Contract string         `json:"contract"`
	Brief    string         `json:"brief"`
	Report   codex.ToolSpec `json:"report"`
}

func (r *replay) beginImplementation() error {
	stage := &implementation{Contract: r.instructions(), Brief: r.Brief}
	for _, t := range r.builtins {
		if t.name == "report" {
			stage.Report = toolSpecs([]tool{t})[0]
		}
	}
	if err := r.applyImplementation(stage); err != nil {
		return err
	}
	item := message("인수 테스트 작성과 검토가 끝났고 테스트는 고정됐다. 이제 현재 조각의 구현 지시를 따른다. 앞선 작성 단계의 지적은 종료됐다. 이미 확인한 코드와 실행 결과를 활용하고 달라진 부분만 다시 확인한다.")
	id := r.log.writeEntry(entry[any]{Source: "harness", Item: item, Implementation: stage})
	r.appendTail(id, item, "")
	return r.log.err
}

func (r *replay) applyImplementation(stage *implementation) error {
	i := slices.IndexFunc(r.head.Tools, func(t codex.ToolSpec) bool { return t.Name == "report" })
	if !r.switchToImplementation || i < 0 || r.briefIndex < 0 || r.briefIndex >= len(r.head.Items) || stage.Report.Name != "report" {
		return errors.New("invalid acceptance to implementation transition")
	}
	r.head.Instructions = stage.Contract
	r.head.Tools[i] = stage.Report
	r.head.Items[r.briefIndex] = message(stage.Brief)
	r.log.lastNotice = 0
	r.idle = 0
	r.switchToImplementation = false
	return nil
}
