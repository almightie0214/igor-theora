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
- 설계 리뷰는 `design_review` 단계의 reviewer run이다(`core/engine/design_review.go`). 검토할 초안 revision이 지금 초안과 다르면 검토하지 않는다(`designReviewMismatch`). 지적이면 설계자가 고쳐 다시 리뷰받는다. 같은 판본의 PASS는 등록 때 재사용한다(`reuseDesignReview`).
- 결정 카드(질문 1–4개, 추천 포함)는 답을 원자적으로 저장한다(`core/store/design_choices.go`). 다른 주제는 새 대화로, 다른 프로젝트의 일은 `forward_chat`으로 넘긴다(`designer_forward.go`).
- 진행 표시는 `/api/design/stream/<chat>` SSE이다([[콘솔]]).

## 설계자가 위키를 읽는다

설계자 계약(`roles/designer/agent.md`)은 `docs/wiki/index.md`가 있으면 먼저 읽고 링크를 따라 현재 작업에 관련된 페이지를 읽으라고 한다. 위키가 코드보다 늦을 수 있으므로 서로 다르면 코드가 맞다. 그래서 이 위키의 설명은 코드 경로와 식별자를 명시해 독자가 바로 확인할 수 있게 쓴다 → [[위키-파이프라인]].

## 개인 PC 비서

설계자 역할은 같은 대화에서 개인 PC 비서이기도 하다. PC 파일 도구와 명령 실행은 별도의 행동 판정(판정기)과 승인 카드를 거치며 Task 구현 명령의 정책과 다르다(`core/agent/assistant*.go`, `core/engine/assistant*.go`). 이 판정은 OS sandbox가 아니다([[제품-개요]]).
