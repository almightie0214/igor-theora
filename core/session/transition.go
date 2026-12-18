package session

import "github.com/almightie0214/igor-theora/core/codex"

// Preserve the complete acceptance prefix, including the original assignment.
func (r *replay) beginImplementation() error {
	item := message("인수 테스트가 고정됐다. 앞선 작성 단계의 지적은 종료됐다. 이미 확인한 코드와 실행 결과를 활용하고 달라진 부분만 다시 확인한다.\n\n" + r.Brief)
	id := r.log.writeEntry(entry[any]{Source: "harness", Item: item, Implementation: true})
	r.startImplementation(id, item)
	r.appendTail(id, item, "")
	return r.log.err
}

func (r *replay) startImplementation(id int, item codex.Item) {
	r.implementationStart, r.Brief = id, item.Text
	r.log.lastNotice = 0
	r.idle = 0
	r.switchToImplementation = false
}
