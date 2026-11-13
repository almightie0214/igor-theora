---
description: Goal 카드 입력과 등록·갱신·닫기, 설계 대화·초안·독립 설계 검토·등록 흐름, 비교 Goal과 되돌림 Goal
---

# Goal 설계 대화와 등록

Goal은 사용자가 정한 결과이고 로컬 Goal 카드가 정본이다. GitHub issue는 사본이다. 카드의 검증은 `core/graph/spec.go`의 `ParseGoalSpec`이 하고([[Task-생명주기]]), 저장은 `core/store`의 `AddGoal`(한 트랜잭션)이 한다([[저장소-Store]]).

## 등록 경로 두 개

1. **설계 대화(기본).** 콘솔에서 프로젝트를 고르고 설계자(`designer`)와 대화한다. 설계자가 `save_draft`로 설계 Markdown과 Goal 카드를 저장한다(revision 증가). 독립 검토자가 제안된 판본을 설계 리뷰하고, PASS 뒤에 사람이 등록을 요청한 경우에만 등록한다. 설계 검토 PASS만으로는 등록하거나 실행하지 않는다. 같은 id 등록은 기존 Goal 갱신이다.
2. **CLI JSON.** `theora goal add <goal.json>`이 같은 카드 형식을 직접 등록한다. 대화의 독립 설계 검토는 거치지 않지만 구현 뒤 gate·독립 검토는 같다(`README.md`).

Goal 카드 필드는 `id`, `title`, `spec`, `summary`, `defect_of`, `related_goals`, `design`, `tasks`이다. Task 필드는 `id`, `title`, `spec`, `deps`, `touches`(1–50), `allowed`(touches를 포함해야 함), `brief`, `checks`(argv 8개 이하)다. 모르는 키와 중복 키는 거부한다. `design`은 크기 상한이 없다 — `applyDesign`(`core/graph/spec.go`)은 문자열로 읽기만 하고 길이로 거부하지 않는다. 콘솔 `/goal/add`의 요청 본문은 16 MiB까지 받는다(`consoleGoalAddWriteRoutes`, `cmd/theora/console_goal_write.go`). HTTP 경계의 본문 상한은 남겨 무한 본문은 읽지 않는다. 모델 입력 예산은 카드 상한이 아니라 각 packet이 따로 정한다(설계 대화의 `designTextBudget` 등). id·title·spec·touches 같은 다른 필드의 길이 상한은 그대로다. 설계(`design`)는 Goal 카드의 열이며 저장소에 발행하지 않는다 — 그래서 사서 packet이 Goal 설계 전문을 카드에서 읽는다([[위키-파이프라인]]).

## 등록 전 gate 실행 파일 확인

새 Goal을 등록하는 네 진입점은 저장 전에 `engine.CheckGateRunnable`([[Gate와-검사#등록 때 실행 파일 확인]])을 부른다. 찾지 못한 실행 파일이 있으면(`ErrGateUnrunnable`) 아무것도 저장하지 않고 등록 표식도 자동 시작도 생기지 않는다.

| 진입점 | 호출 위치 | 거부 방식 |
| --- | --- | --- |
| `theora goal add` | `cmd/theora/tasks.go`의 `addGoalFromGit`, `ParseGoalSpec` 성공 뒤 `AddGoal` 전 | exit 2 |
| 콘솔 `/goal/add` | `cmd/theora/console_goal_write.go`의 `registerGoalCard` → `goal` | 400 |
| 설계 대화(검토 PASS 뒤 엔진) | `core/engine/design_review.go`의 `registerDesignReview`, `designPassAnswer` 뒤 `BeginDesignReviewRegistration` 전, `e.deps.ProjectPath` 기준 | 답은 남기고 turn Notice에 "Goal을 등록하지 못했습니다: …" |
| 설계 화면·받은편지함 등록 버튼 `/design/register` | `cmd/theora/console_design.go`의 `designRegister`, 입력 검사 뒤 `RegisterReadyDesign` 전 | 400 |

- 설계 대화의 같은 호출이 Goal 갱신 등록도 덮는다. 버튼 쪽은 등록 준비 상태 초안을 그대로 둔다 — gate를 고친 뒤 같은 버튼으로 다시 등록할 수 있다.
- 이 검사 밖에 두는 것: `compare add`, `goal revert`, CLI `goal update`. revert는 이미 등록됐던 카드이고, compare는 별도 흐름이며, update는 기존 Goal의 부분 갱신이기 때문이다(`docs/core/DESIGN.md` §10 `goal add` 아래 설명).
- 테스트 자리: `cmd/theora/goal_gate_test.go`(CLI·콘솔), `cmd/theora/console_design_contract_test.go`(등록 버튼), `core/engine/draft_register_test.go`(설계 대화).

## 갱신·닫기·되돌림

- `goal update <patch.json>`은 바꿀 부분만 받는다(`ParseGoalPatch`). done Task 변경, Goal review 시작 뒤 설계 변경, cycle을 거부한다(`core/store/goal_update.go`).
- `goal close`는 미완료 Task를 닫는다(blocked `closed:`). running Task가 있으면 거부하며 done은 그대로 둔다. `task reopen`으로 닫힘을 취소한다.
- `goal revert`는 병합된 Goal을 되돌리는 Goal(Task의 `reverts` 열)을 등록한다. 되돌림 Task는 대상 범위를 되돌린 commit으로 시작한다(`cmd/theora/goal_revert.go`, `core/engine/goal_revert.go`).
- `compare add`는 비교 Goal을 등록한다. 같은 Task를 서로 다른 모델·계약(arm)으로 돌려 grader가 채점한다. 비교 Task는 `Compare` 메타(`compareMeta`: 원본, pair, base, arm, 역할 셋)를 갖고 touches 겹침으로 막히지 않으며 분할하지 않는다(`core/engine/compare.go`, `grade.go`, `cmd/theora/compare.go`).
- 카드의 `defect_of`는 이 Goal이 고치는 결함의 원 Goal이고 `related_goals`는 함께 읽을 문맥일 뿐 실행 선행이 아니다.

## 설계 대화의 실행

- 대화·턴·초안·첨부는 `design_*` 표에 있다. 입력은 send·queue·steer이고 `request_id`로 멱등이다. steer는 도구 경계에서만 반영되고 stop은 provider 요청만 취소한다.
- 설계자 run은 슬롯 밖 예약 Task(`theora-designer`/`designer`)이며 대화당 job 하나다(`core/engine/designer.go`의 `startDesigner`, `designers`). 슬롯 한도를 쓰지 않으므로 Task 병렬 한도와 무관하게 대화가 진행된다. 대화를 이어 갈 때는 이전 run의 대화를 이어 붙인다(`designer_continue.go`). 문맥이 커지면 checkpoint로 압축한다(`chat_checkpoint.go`).
- 설계 리뷰는 `design_review` 단계의 reviewer run이다(`core/engine/design_review.go`). 검토할 초안 revision이 지금 초안과 다르면 검토하지 않는다(`designReviewMismatch`). 지적이면 설계자가 고쳐 다시 리뷰받는다. 같은 판본의 PASS는 등록 때 재사용한다(`reuseDesignReview`). 검토 턴은 설계자 대화를 이어 쓰지 않으므로 그 동안에도 설계자 대화의 캐시 유지 갱신이 계속 돈다(`runDesignWork`가 review 턴에서 `stopChatCache`를 부르지 않는다) → [[캐시-유지-갱신]].
- 결정 카드(질문 1–4개, 추천 포함)는 답을 원자적으로 저장한다(`core/store/design_choices.go`). 다른 주제는 새 대화로, 다른 프로젝트의 일은 `forward_chat`으로 넘긴다(`designer_forward.go`).
- 진행 표시는 `/api/design/stream/<chat>` SSE이다([[콘솔]]).

## 설계자가 위키를 읽는다

설계자 계약(`roles/designer/agent.md`)은 `docs/wiki/index.md`가 있으면 먼저 읽고 링크를 따라 현재 작업에 관련된 페이지를 읽으라고 한다. 위키가 코드보다 늦을 수 있으므로 서로 다르면 코드가 맞다. 그래서 이 위키의 설명은 코드 경로와 식별자를 명시해 독자가 바로 확인할 수 있게 쓴다 → [[위키-파이프라인]].

## 개인 PC 비서

설계자 역할은 같은 대화에서 개인 PC 비서이기도 하다. PC 파일 도구와 명령 실행은 별도의 행동 판정(판정기)과 승인 카드를 거치며 Task 구현 명령의 정책과 다르다(`core/agent/assistant*.go`, `core/engine/assistant*.go`). 이 판정은 OS sandbox가 아니다([[제품-개요]]).

### 오염된 대화의 메모리 쓰기

대화가 외부 자료를 읽어 오염(`assistantTainted`)되면 허용된 행동도 행동 판정(`assistantJudge`)으로 간다. 메모리 폴더 쓰기는 예외다(`core/agent/assistant_run.go`의 `assistantJudgment`).

- `write_file`·`edit_file`은 **저장될 완성 내용**(`edit_file`이면 고친 뒤 파일 전체)을 `assistantMemoryCheck`가 잰다. 도구 결과 판정과 같은 `detectInjection`(`InjectionPattern` → `Spec.Detect` → `DetectThreshold`)을 쓴다. 패턴에 걸리거나 점수가 문턱 이상이면, 또는 `Spec.Detect`가 없거나 오류이거나 내용이 `toolOutputLimit`(64 KiB)을 넘으면 승인 카드(`ask`)가 뜬다. 아니면 카드 없이 `allow`이고 실행 직전 `AssistantUnchanged`가 대상이 그대로인지 다시 확인한다. 조각이 무해해도 완성본이 지시가 되는 경우를 막으려고 조각이 아니라 완성본을 잰다.
- 패턴이 먼저이고 걸리면 판정 모델을 부르지 않는다. 판정마다 note `assistant_memory_check`(`path`, `tool`, `by`=`pattern`·`judge`·`none`, `score`, `error`, `ask`)가 남는다.
- `delete_file`은 잴 글이 없고 행동 판정의 `destructive`가 요청에 없는 삭제를 최종 차단하므로 그대로 `ask`다(`assistantDecision`). 오염되지 않은 run과 메모리 밖 경로는 바뀌지 않는다.
- 이유: 승인이 지키려던 것은 외부 글에 심긴 지시가 메모리에 남아 다음 대화에서 믿는 글로 읽히는 일이다. 이 위협을 재는 판정이 이미 있어, 사람 승인 대신 그 판정이 막는다. 행동 판정의 `off_request`로 보내지 않은 이유는 메모리 쓰기가 대개 요청이 시킨 일이 아니라서 최종 차단으로 이어지기 때문이다.

### 답변은 호출 결과 뒤에 혼자

- `reply`가 같은 응답에서 다른 호출 뒤에 오면 `designerCall`이 run을 끝내지 않고 `tool_error: reply는 다른 호출과 한 응답에 보낼 수 없다. 호출 결과를 읽고 reply만 보낸다`를 돌려준다(`core/agent/designer.go`, 앞선 호출 수는 `loop.responseCalls`, `core/agent/loop.go`의 `calls`). 앞선 호출은 모두 실행되고 결과가 모델에게 간다. 그래서 저장되는 답은 항상 그 턴의 쓰기 승인·거부·오류 결과를 본 뒤에 쓴 글이다. 실패 종류를 가려 거부하는 대신 "답이 결과보다 먼저 쓰인다"는 원인을 없애는 규칙이다. `reply`가 맨 앞이고 다른 호출이 뒤에 오는 응답은 `reply`가 먼저 끝나 뒤 호출이 버려진다(`dropCalls`).
- 받지 않을 답이 화면에 흐르지 않게 한다. `designStream`은 한 응답 시도에서 `reply`가 아닌 호출의 인자 조각을 본 뒤에는 reply 후보를 만들지 않고(`previewKind`의 `otherCall`), `executeChatCall`은 `reply`가 아닌 호출을 실행하기 전에 `l.stream.close(false)`로 이미 나간 reply 후보를 reset한다(`core/agent/design_stream.go`, `core/agent/designer.go`). 승인을 기다리는 동안 화면에는 작업 줄과 승인 카드만 있다. 스트림이 앞선 호출의 조각을 보지 못한 응답이어도 후보는 호출 실행 전 reset으로 사라지므로 승인 대기 중에는 화면에 남지 않는다.
- 선택지는 가능하면 결정 카드로 묻도록 `roles/designer/skills/grill.md`와 `roles/designer/agent.md`("Save the draft, then reply")에 지침이 있다. 선택지 없는 동의 질문("초안 만들까요?")은 카드 없이 묻는 기존 규칙 그대로다 → [[역할-계약]].
- 콘솔의 처리된 승인 줄은 `종류 · 대상 · 결정`(예: `고치기 · MEMORY.md · 이번 승인`)으로 그린다. 파일은 경로의 마지막 이름, 명령은 argv 앞 두 토큰, MCP는 tool 이름이 대상이고 `data-user`로 감싼다(`cmd/theora/console/views.js.d/08-assistant-turn.js`의 `assistantTurn`). 화면 규칙은 `docs/core/ui-design-standard.md`의 대화 턴 절이다 → [[콘솔]].

이 절의 동작은 코드와 지침 문서를 읽어 확인했다. 실제 대화에서 승인 카드 없이 쓰이는지 같은 운영 관찰은 이 위키가 확인한 사실이 아니다.
