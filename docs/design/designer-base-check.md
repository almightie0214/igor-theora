# 설계자는 초안 저장 전에 인용한 파일을 다시 확인한다 (designer-base-check)

설계 대화를 이어 갈 때 엔진은 main에서 바뀐 파일 목록을 보내지 않고 "main이 바뀌었다"는 한 줄만 보낸다. 설계자는 초안을 저장하기 직전에, 이번 턴에 읽지 않은 인용 파일을 다시 읽어 확인한다. 바뀐 파일이 많다는 이유로 대화가 새로 시작되는 일이 없어지고, 그 경우를 검사하던 테스트와 설계자 테스트의 고정 10초 대기도 함께 정리한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-15).** 설계 대화 테스트 `TestDesignerContinueFresh/changes-large`가 gate에서 고정 10초 대기를 넘겨 실패했다(아래 관측). 이를 고치는 과정에서 운영자가 결정했다: "그런데 changed files는 왜 보내는거야? 애초에.", "과한것같은데. 설계는 설계대로 하고, 초안 작성하기 전에 한번 확인하면 되는문제 아닌가?", "초안 작성전에 확인하기로 하면, 저 test도 필요없어지는거잖아."

**관측할 결과.**
- 지금: 이어 가는 턴의 `# Turn` 메시지 `## Base`에 직전 턴 base 이후 main에서 바뀐 파일 **전체 목록**이 들어간다(자르지 않음). 목록이 크면 이 메시지 하나가 context window의 보호 입력 한도를 넘어 대화를 새로 시작한다. 이 경우를 검사하던 `changes-large` 모드는 파일 2,500개를 디스크에 써서, gate 5257·5259·5262·5264(10-15, 동시 gate 5개)에서 고정 10초 대기를 넘겨 실패했다(원문 `designer_test.go:74: designer timed out`, 하위 테스트 69–198 s). 그 뒤 Maestro가 G-171 `designer-fresh-test`를 등록했고 403eeee1로 착륙했다. 지금은 디스크 대신 `designChangeGit` 래퍼가 이름 2,500개를 돌려주며, `TestDesignerContinueChangeLimit`가 작은 목록·큰 목록·오류 세 경우의 목록 동작을 단언한다. 목록을 보내는 동작과 고정 10초 대기는 그대로다.
- 바뀐 뒤:
  - main이 바뀐 턴의 `## Base`는 `main <old 12자>..<new 12자>` 다음에 "main이 바뀌었다. 직전 턴까지 읽은 파일은 지금과 다를 수 있으니, 초안에 인용하기 전에 다시 읽는다." 한 줄이다. 엔진은 이 턴에 `ChangedFiles`를 부르지 않는다. main이 그대로면 지금처럼 `main 그대로 (<12자>)`다.
  - 설계자 계약은 `save_draft` 전에, 이전 턴에 읽고 인용한 파일을 다시 읽으라고 정한다. 이 규칙은 `## Base`가 있는 이어 가는 턴과 `## Base`가 없는 새 `# Chat` 턴 모두에 적용된다. `## Base`는 이어 가는 턴에 main이 움직였다는 안내일 뿐이다.
  - `ChangedFiles` 실패나 목록 크기 때문에 대화가 새로 시작되는 경우가 사라진다. 그 경우를 검사하던 `changes-error`·`changes-large` 모드를 지운다.
  - 설계자 job을 기다리는 테스트 세 곳은 고정 10초 대신 다른 fixture 대기와 같은 `waitProgress`를 쓴다.
- 바뀌지 않는 것: 직전 대화를 이어 가는 규칙(compaction 포함), 새로 시작하는 나머지 이유(run 없음, events 없음, base 없음, 큰 초안·첨부, 이미지 한도), 새로 시작할 때의 `# Chat` packet, 리뷰·등록 흐름.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인: 착륙 뒤 main이 움직인 다음 이어지는 설계 턴 하나의 run에서, 첫 `model_request`의 `# Turn` 메시지에 위 한 줄이 있고 파일 목록이 없는지 본다. 착륙 커밋을 포함하고 `core/engine`을 실제로 실행한 gate 10개의 `go test` 원문에서 `designer timed out`과 `designer did not finish`를 검색해 run ID와 결과를 남긴다(`.theora/evidence/gate-slowdown-20261015/gates.py`는 후보 찾기에만 쓴다).

## 1. 부족한 것

1-1. **바뀐 파일 전체 목록을 매 턴 보낸다.** `core/engine/designer_continue.go` `designTurnMessage`(97–112행)는 old와 base가 다르면 `e.deps.Git.ChangedFiles(ctx, old, base)`(103행)를 부르고, 오류면 `read changed design files` 오류로 새 packet이 된다(33–35행). 성공하면 목록 전체와 "직전 턴에 읽은 이 파일들의 내용은 지금과 다를 수 있다."(111행)를 쓴다. 그 뒤 `agent.ContinuationFits`(38행, `core/agent/compaction.go` 85–107행)가 이 메시지를 보호 입력으로 세므로, 목록이 크면 예전 대화를 압축해도 들어가지 않아 새로 시작한다. 이 규칙의 정본은 `docs/design/design-chat-flow.md` 64행(7번)과 75행(`## Base`, "목록을 자르지 않는다")이고, 같은 문서 132행의 `turn-continue` 완료 조건이 `ChangedFiles` 오류와 큰 변경 목록으로 새로 시작하는 경우, 그리고 `TestDesignerContinueBase`의 전체 목록 단언을 요구한다. `docs/design/designer-parallel.md` 100행이 새로 시작하는 이유 목록에 "ChangedFiles 오류"를 적는다.

1-2. **설계자 계약에 초안 저장 전 확인이 없다.** `roles/designer/agent.md`는 직접 확인한 사실만 `file:line`으로 인용하라고 하지만(19·34·51행), 이전 턴에 읽은 내용이 main 이동으로 낡았을 수 있다는 점과 저장 전 재확인은 적지 않는다. `## Save the draft, then reply`(98–104행)에도 없다. 계약 본문은 17,983자다. 런타임 상한은 64 KiB지만(`core/agent/loop.go` 117–119행), `core/agent/packet_test.go` `TestRoleContractsLengthAndContent`(153행)는 역할 계약을 18,000자 이하로 제한한다(DESIGN §12, `docs/core/design/12-roles.md` 14행). 그래서 새 문단을 그대로 더하면(18,240자) 이 테스트가 실패한다. 같은 계약의 56행과 78행은 "Task를 구현자 run 하나, 약 300줄 이하로, 자연스러운 동작 경계에서 나눈다"를 두 번 적는다.

1-3. **이 동작을 검사하는 테스트.** `core/engine/designer_continue_test.go`(403eeee1 이후):
- `TestDesignerContinueFresh`(270–301행)의 모드 목록(272행)에 `changes-error`(353–355행: `f.failNext("ChangedFiles", …)`)와 `changes-large`(356–357행: `setDesignChanges(t, f, true)`)가 있다.
- `designChangeGit`(363–371행)는 `Git`을 감싸 `ChangedFiles`가 주어진 이름 목록을 돌려주게 한다. `setDesignChanges`(373–391행)는 빈 commit으로 main을 옮기고 이 래퍼를 꽂는다.
- `TestDesignerContinueChangeLimit`(393–436행)는 small·large·error 세 모드에서 `ChangedFiles` 호출 1회(413행)를 요구한다. small은 전체 목록과 옛 문구가 든 `## Base`로 이어 간다(420–421행, `assertDesignChangedPacket` 438–451행). large와 error는 새로 시작한다(426행).
- `TestDesignerContinueBase`(453행~)는 바뀐 쪽에서 파일 250개를 commit하고, 그 이름 전부와 옛 문구를 단언한다(481–484행).

1-4. **설계자 job 대기가 고정 10초다.** `designer_test.go` `finishDesignerChat`(59–76행. `finishDesigner`로 직접 부르는 테스트 파일 9개, `finishDesignerChat`만 부르는 병렬 테스트 파일까지 10개), `designer_proposals_test.go` 268–279행, `designer_stop_test.go` 349–357행이 `time.After(10 * time.Second)`로 기다린다. fixture의 다른 대기는 `waitProgress`(`fixture_test.go` 509행)를 쓴다. `f.progress`(로그 길이 + provider 요청 수, 538행)가 `waitWindow`(463행, 60초) 동안 변하지 않을 때만 실패하고, 상한은 10분이다(528–529행). 이 기준은 관측 가능한 로그·요청 수의 변화이며 단일 작업 내부의 진행(예: `AddWorktree`, provider 호출 하나, cleanup)은 감지하지 않는다. 그래서 그런 작업 하나가 60초를 넘으면 실패한다. 이 Goal은 다른 fixture 대기와 같은 기준으로 맞추는 것이지, 느린 작업 전부를 보호한다는 보장이 아니다. `backgroundJob.done`은 용량 1로 만든다(`background_jobs.go` 23행).

## 2. 설계

**`core/engine/designer_continue.go`.** `designTurnMessage`의 `## Base` 블록(100–112행)을 다음으로 바꾼다. `ChangedFiles` 호출과 그 오류 반환을 지운다. 함수 서명과 나머지 절(`## Draft`·`## Goals`·답하지 못한 메시지·첨부)은 그대로다.
```go
	if old == base {
		fmt.Fprintf(&out, "main 그대로 (%.12s)\n", base)
	} else {
		fmt.Fprintf(&out, "main %.12s..%.12s\n", old, base)
		out.WriteString("main이 바뀌었다. 직전 턴까지 읽은 파일은 지금과 다를 수 있으니, 초안에 인용하기 전에 다시 읽는다.\n")
	}
```

**`roles/designer/agent.md`.** 두 곳만 고친다. 결과는 17,906자로 18,000자 이하다.
- 34행의 `Cite directly checked repository facts as file:line.`를 `Cite directly checked repository facts as file:line, and reread any cited in earlier turns before save_draft: main may have moved.`로 바꾼다. 이 문장은 조건이 없으므로 이어 가는 턴과 새 `# Chat` 턴 모두에 적용된다.
- 78행에서 56행과 겹치는 문장 ` Keep each Task small enough for one implementer run, roughly 300 lines or fewer; split at a natural behavior boundary, not just to conceal a size problem.`을 지운다(앞 공백 포함). 같은 규칙이 56행에 남는다. 이 문장을 요구하는 테스트는 없다.

**테스트 (`core/engine/designer_continue_test.go`).**
- `TestDesignerContinueFresh`의 모드 목록에서 `changes-error`와 `changes-large`를 빼고, `adjustDesignFresh`의 두 case를 지운다. 나머지 14개 모드의 단언은 그대로다.
- `designChangeGit`, `setDesignChanges`, `TestDesignerContinueChangeLimit`, `assertDesignChangedPacket`를 지운다. 쓰이지 않게 된 import는 정리한다.
- `TestDesignerContinueBase`의 바뀐 쪽은 파일 250개 대신 `f.emptyCommit()`(`fixture_git_test.go` 79행)으로 main을 옮긴다. 지운 small 모드가 보던 "목록이 작으면 이어 간다"는 이 테스트가 대신 단언한다:
  - 요청이 직전 대화를 이어 간다: 마지막 item이 `# Turn
`으로 시작한다.
  - `"msg":"design turn starts fresh"` WARN이 없다.
  - `## Base`부터 `## Draft` 전까지가 정확히 `main <f.base 12자>..<base 12자>
main이 바뀌었다. 직전 턴까지 읽은 파일은 지금과 다를 수 있으니, 초안에 인용하기 전에 다시 읽는다.
`이다.
  - 옛 문구 `직전 턴에 읽은 이 파일들의 내용은 지금과 다를 수 있다.`가 없다.
  - 설계자 턴 동안 `f.calls("ChangedFiles")`가 늘지 않는다(턴 전에 길이를 읽어 두고 턴 뒤와 비교).
  - 바뀌지 않은 쪽 단언은 그대로다.

**대기 (`designer_test.go`).** 다음 함수를 더하고 세 곳의 고정 10초 `select`를 이것으로 바꾼다.
```go
// Designer jobs report progress through the fixture log and provider requests.
func waitDesigner(t *testing.T, f *fixture, slot *backgroundJob) error {
	if err := waitProgress(func() bool { return len(slot.done) > 0 }, f.progress, func() {}, nil, waitWindow, 10*time.Minute); err != nil {
		t.Fatalf("designer did not finish (%v); logs=%s", err, f.log.String())
	}
	return <-slot.done
}
```
- `finishDesignerChat`: `select` 전체를 `err := waitDesigner(t, f, slot)` 다음 지금의 본문(`slot.done <- err`, `collectBackground`, `delete`, 오류 검사)으로 바꾼다.
- `designer_proposals_test.go` 271–279행: `err := waitDesigner(t, f, job)` 뒤 `err == nil`이면 `t.Fatal("expected database write failure")`, 그다음 `delete(f.e.designers, job.chatID)`. 이 파일의 `time` import는 277행이 유일한 사용처라 함께 지운다.
- `designer_stop_test.go` 349–357행: `slot := f.e.designers[turn.ChatID]`, `err := waitDesigner(t, f, slot)`, `slot.done <- err`, 그다음 지금의 `errors.Is(err, context.Canceled)` 검사. 실패 문구 "cleanup error lost"는 그대로다. 그 앞의 `treeEntered` 대기와 시계 전진 순서는 바꾸지 않는다.

**문서.**
- `docs/design/design-chat-flow.md` 64행(7번)을 "base가 바뀌었는지는 `P.BaseCommit`과 이번 base를 비교해 정한다. P.BaseCommit이 비었으면 새 packet이다."로 바꾼다.
- 같은 문서 75행의 `## Base` 설명을 "같으면 `main 그대로 (<12자>)`. 다르면 `main <old 12자>..<new 12자>`와 `main이 바뀌었다. 직전 턴까지 읽은 파일은 지금과 다를 수 있으니, 초안에 인용하기 전에 다시 읽는다.` 한 줄이다. 바뀐 파일 목록은 보내지 않는다. 설계자가 초안 저장 전에 인용 파일을 다시 읽는다([designer-base-check](designer-base-check.md))."로 바꾼다.
- 같은 문서 132행 `turn-continue`의 완료 조건에서 `TestDesignerContinueFresh`의 "ChangedFiles 오류"와 "큰 … 변경 목록"을 지우고(큰 초안·첨부는 남는다), `TestDesignerContinueBase`를 "(base 같음 → `main 그대로`, 다름 → `main <old>..<new>`와 새 한 줄 문구, 바뀐 파일 이름 없음, 그 턴 동안 `ChangedFiles` 호출 0)"으로 바꾼다.
- `docs/design/designer-parallel.md` 100행의 새로 시작하는 이유 목록에서 "ChangedFiles 오류"를 지운다.

**바꾸지 않는 것.** compaction과 `ContinuationFits`, 새로 시작하는 나머지 이유와 `# Chat` packet, `fake_git_test.go`, `waitProgress`·`waitWindow`, 다른 역할 계약, gate 설정.

## 3. Task

1. **`base-check` — 바뀐 파일 목록 대신 한 줄과 저장 전 재확인으로 바꾸고 설계자 대기를 진전 기반으로 한다** — 이 Goal 2절, DESIGN §3(예산·규칙)·§12(역할 계약)·§17.4(compaction). 부족한 것: 1-1, 1-2, 1-3, 1-4. 완료 조건:
   - `TestDesignerContinueBase`가 2절의 단언으로 통과한다: 이어 가기, fresh WARN 없음, `## Base` 원문 일치, 옛 문구 없음, 턴 동안 `ChangedFiles` 호출 0.
   - `designer_continue_test.go`에 `designChangeGit`·`setDesignChanges`·`TestDesignerContinueChangeLimit`·`assertDesignChangedPacket`가 없다.
   - `TestDesignerContinueFresh`의 남은 14개 모드가 지금 단언 그대로 통과하고, 모드 목록에 `changes-error`·`changes-large`가 없다.
   - `core/engine/designer_continue.go`에 `ChangedFiles` 호출과 문구 `직전 턴에 읽은 이 파일들의 내용은 지금과 다를 수 있다`가 없다. `roles/designer/agent.md`에 `and reread any cited in earlier turns before save_draft: main may have moved.`가 있고 `conceal a size problem`이 없다(리뷰어가 diff로 확인).
   - `designer_test.go`·`designer_proposals_test.go`·`designer_stop_test.go`에 `time.After(10 * time.Second)`가 없고, 기존 `finishDesigner`·`finishDesignerChat` 호출 테스트와 `TestDesignProposalResultWriteFailure`, `designer_stop_test.go`의 cleanup 테스트가 단언을 바꾸지 않고 통과한다.
   - `core/agent/packet_test.go`의 `TestRoleContractsLengthAndContent`(18,000자 이하)와 `TestRoleCodeBudgetAuthority` 등 계약 규칙 테스트가 그대로 통과한다. 구현자는 실행한 `go test ./core/engine -run 'Design' -count=1`과 `go test ./core/agent -count=1` 원문을 보고에 남긴다.
   - 변경 허용 경로: `core/engine/designer_continue.go`, `core/engine/designer_continue_test.go`, `core/engine/designer_test.go`, `core/engine/designer_proposals_test.go`, `core/engine/designer_stop_test.go`, `roles/designer/agent.md`, `docs/design/design-chat-flow.md`, `docs/design/designer-parallel.md`. touches: 같은 여덟 경로.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §3·§12·§17.4를 읽는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

Task가 하나라 goal-review는 붙지 않는다.

## 4. 이 Goal 밖

- `previous turn has no run`으로 새로 시작한 6회(design run 38회 중, 등록·리뷰 턴 다음)를 직전 설계자 run에서 이어 가는 일은 백로그에 따로 있다.
- 같은 gate 5259의 `TestCaptureRejectsLeftConflictMarkers/moved_path`(1회)는 원문을 더 모은 뒤 따로 본다.
