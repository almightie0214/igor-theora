---
description: Goal review 패킷을 reviewer 컨텍스트의 절반 안에 두는 규칙(검토자 이력 제외·결정 예산·크기 검사)과 같은 원인으로 연속 실패한 goal_review를 다시 열지 않고 사람에게 알리는 규칙
---

# Goal review 입력과 재시작

`goal-review` Task(Task가 2개 이상인 Goal의 마지막 Task, [[Attempt-단계와-병합#Goal review]])는 두 가지를 지킨다. 첫째, 첫 요청이 Goal의 Task 수나 Task별 대화량에 비례해 커지지 않는다. 둘째, 같은 원인으로 연달아 실패하면 엔진이 즉시 다시 열지 않고 사람에게 넘긴다. 둘 다 운영에서 나온 문제를 고친 규칙이다. 한 Goal(react-console, Task 60여 개)의 goal_review가 첫 요청 약 124만 자·94만 토큰을 보내고 `compaction_failed`로 끝났으며, 엔진이 그 실패를 10초 간격으로 5백 번 넘게 되풀이해 운영자가 stop으로 멈췄다. 아래 수치는 설계 자료의 측정이며 이 위키를 쓰며 다시 재지 않았다.

## 패킷에 넣는 것과 넣지 않는 것

Goal review의 대상은 병합된 결과와 Task 사이의 정합이다. 각 Task의 독립 리뷰가 Task 안의 검토자 대화를 이미 판단했으므로 Goal review 패킷에는 그 이력을 쌓지 않는다.

- **검토자 대화 이력은 없다.** Task 단위 리뷰는 `reviewDecisions`(`core/engine/decisions.go`)가 결정 기록 뒤에 `advisorHistory`(`core/engine/advisor_history.go`)의 `# Advisor history`와 Task 입력 이력을 붙인다. Goal review는 이 함수를 부르지 않는다. `goalReviewAssetFiles`(`core/engine/goal_assets.go`)가 병합된 Task마다 `Store.Decisions`로 결정만 읽는다. Task 단위 리뷰(`stages.go`·`advisor.go`의 `reviewDecisions` 호출)의 내용은 그대로이고, `core/engine/contract_goal_assets_test.go`가 Task 리뷰 패킷에는 이력·Task 입력·결정 이유 전문이 남음을 본다.
- **결정은 요약 한 줄이다.** `# Decisions: <task>` 절에 `- D<seq> | 상황: … | 선택: …`만 싣고 이유는 싣지 않는다(`formatGoalTaskDecisions`). 모든 Task의 합계에는 예산이 있다(아래).
- **결정 파일을 다시 게시하지 않는다.** Goal review는 `publishDecisions`의 파일 게시 부수 효과를 완료된 Task마다 다시 일으키지 않는다. 테스트가 t2의 결정 파일을 지운 채 Goal review를 돌려 다시 생기지 않음을 확인한다. 생략된 결정은 이미 게시된 `.theora/decisions/<goal>/<task>.md`를 `read_file`로 읽는다.
- **나머지 구성.** Goal 설계·Task 병합 목록·`# Files now`·자산 manifest는 그대로다(`goalReviewPacket`, `goalReviewAssets`). 자산 manifest는 결정 절 뒤에 붙는다.

## 크기 상한은 reviewer 컨텍스트에 비례한다

상수는 `core/engine/goal_assets.go`에 있고 근거는 주석에 있다. 설정 값이 아니라 코드 상수다.

| 상한 | 값 | 이유 |
|---|---|---|
| 패킷 전체(`goalReviewPacketLimit`) | reviewer `ContextTokens`의 1/2를 rune 수로 | 한국어와 코드가 섞인 글은 토큰당 약 1.3 rune이라 지침·도구 정의와 도구 읽기 여유를 남긴다 |
| 결정 합계(`goalDecisionsBudget`) | `ContextTokens`의 1/10 rune(패킷 예산의 20%) | 결정이 Task 병합 목록·파일 목록을 밀어내지 않게 한다 |

`ContextTokens`는 `reviewerContextTokens`가 `attemptRole`로 고른 reviewer 모델 값이며 0 이하(미설정)면 두 상한이 모두 꺼진다.

결정이 예산을 넘으면 `renderGoalDecisions`가 줄인다. Task별 몫은 `allocateGoalDecisionShares`가 작은 Task부터 공평하게 나눠 주고(작은 Task는 전부 싣고 남는 몫을 큰 Task가 나눠 쓴다), 몫을 넘는 Task는 `trimGoalTaskDecisions`가 앞에서부터 줄을 채운 뒤 `... N건 생략 (D3..D9; 전체 결정은 read_file로 <파일> 조회)` 안내를 남긴다. 몫이 안내 한 줄도 담지 못하면 그 Task는 절을 빼고, 맨 끝 `# Decisions (생략)` 한 줄이 생략한 Task·결정 수와 결정 디렉터리(`.theora/decisions/<goal>/`)를 알린다.

패킷과 자산 글을 모두 만든 뒤 reviewer worktree를 만들거나 모델을 부르기 전에 `checkGoalReviewPacketSize`가 rune 수를 센다. 한도를 넘으면 모델을 한 번도 부르지 않고 기존 실패 종류 `context_overflow`로 run을 끝낸다. 새 실패 종류나 schema는 없다. 그 run의 결과 JSON에는 오류 문장이 들어간다(`encodeGoalReviewOutcome`). 설계 본문이 너무 길어 Goal 자체가 한도를 넘는 경우가 이 길이다. 테스트는 reviewer 컨텍스트 4000에서 모델 호출 0회와 실패 종류를 보고, 창을 늘려 다시 start하면 판정까지 가는 것도 본다.

## 수정 Task의 `# Goal review evidence`

지적이 나오면 같은 `goal-review` Task가 일반 attempt로 고친다. 그 attempt의 리뷰는 `goalFixReview`가 `goalFixAssets`로 같은 자료를 다시 모아 `# Goal review evidence` 절로 붙인다. `goalFixAssets`도 `goalReviewAssetFiles`를 쓰므로 검토자 이력이 없고 같은 결정 예산을 받는다. 수정 Task 자신의 manifest는 따로 들어가고 완료된 Task의 자료는 "현재 수정 Task의 게시 대상이 아니다"라고 표시된다. 이 경로에는 위 `checkGoalReviewPacketSize`가 없다. 크기 확인은 최초 Goal review run(`runGoalReview`)에만 있다.

## 같은 실패는 다시 열지 않는다

예전에는 `checkGoalReview`(`core/engine/goal_review.go`)가 마지막 run이 succeeded·running이 아니면 곧바로 `startGoalReview`를 불렀다. 같은 입력이면 같은 실패이므로 시간만 늘리는 backoff는 해결이 아니다. 지금 판정은 이렇다.

1. `RecentGoalReviewRuns`(`core/store/goal_review.go`)로 최근 두 run을 읽는다. 마지막 run이 succeeded(결과 있음)면 적용하고, running이면 기다린다.
2. 두 run이 모두 `failed`이고 실패 종류가 같으며 일시 실패가 아니면 `goalReviewRepeatStopped`가 "같은 실패"인지 본다. 일시 실패(`goalReviewTransientFailure`: `provider_unavailable`·`provider_rejected`·`interrupted`)는 기존 대기·재시작 규칙(인증 대기·backoff)을 그대로 쓴다.
3. 같은 실패의 조건은 세 가지가 모두 같은 것이다: Goal 설계 hash(`store.DesignHash`), Goal head, 실행 선택 세대(`TaskExecution`의 `Generation`). 이 값은 실패한 run의 결과 JSON에 `design_hash`·`head`·`generation`으로 기록된다(`withGoalReviewMeta`, `encodeGoalReviewOutcome`).
4. 같으면 새 run을 열지 않고 `RecordGoalReviewStopNotice`로 알림을 한 번 남긴다. 처음 실패이거나 원인·입력이 다르면 지금처럼 한 번 다시 시작한다.

사용자가 start하면 실행 선택 세대가 바뀌어 다시 시작할 수 있다. 통합 head가 움직이거나 설계 hash가 바뀌어도 풀린다(Goal review 시작 뒤 설계 변경은 `goal update`가 거부하므로 실제로는 start와 head 변화가 길이다, [[Goal-설계-대화#갱신·닫기·되돌림]]).

### 메타 기록은 값이 비어도 남는다

`goalHead` 조회가 실패하면 `meta.Head`가 빈 문자열인 채로 run이 끝나고, 빈 설계의 `DesignHash`도 `''`이다. 그래서 메타가 있는지는 값이 아니라 `generation` 필드의 유무(`*int64`)로 판별하고(`parseGoalReviewMeta`), 기록할 때는 빈 `head`도 항상 쓴다. 이렇게 하지 않으면 head 조회 실패로 끝난 run이 "메타 없음"이 되어 무한히 다시 열렸다. 정지 판정 중 `goalHead`가 실패해도(ctx 취소가 아니면) 경고만 남기고 `Tick`을 실패시키지 않으며, 이미 세대가 같으면 정지를 유지한다. head 조회가 회복되어 다른 head가 나오면 저절로 재개된다. 같은 변경으로 `contract_goal_review_restart_test.go`에 `goal-head-failure-stops-and-recovers`·`stopped-review-survives-later-head-error`가 들어갔다. PASS 완료(`completeGoalReview`)의 `goalHead`는 커밋 기록용이라 오류를 그대로 올린다.

## 사람이 아는 길

새 표·schema·폴링은 없다. 기존 실패 선택 알림 경로(`failure_choice` 이벤트와 `FailureChoiceNotices`)에 선택값 `goal_review_stopped`로 얹는다(`writeFailureChoice`, `core/store/attempt_choice.go`).

- **받은편지함.** `choiceNoticeText`(`cmd/theora/cycle_notice.go`)가 `<Task 제목>: <실패 종류> 반복 — Goal 리뷰를 멈췄다(run <id>), start로 다시 시작` 줄을 만든다. 번역은 `core/lang/<언어>/notice.json`이며 `cmd/theora/cycle_notice_test.go`가 언어마다 있는지 본다. 이 알림은 다른 실패 선택 알림처럼 push 알림 후보에도 오른다(`pushCycleNotices`).
- **`theora status`.** `stoppedGoalReviews`(`cmd/theora/output.go`)가 Goal review가 아직 done이 아니고 마지막 run이 알림을 가진 실패 run일 때 사유 칸에 `goal_review stopped: <실패 종류> run <id>`를 보인다. 마지막 run이 바뀌면(재시작) 사라진다.

## 하지 않는 것

reviewer 모델 선택·컨텍스트 한도 설정·compaction 알고리즘은 바꾸지 않았다. 일반 Task attempt의 실패 선택·분할 규칙도 그대로다 → [[Task-생명주기]]. 운영 DB의 기존 run 정리도 이 변경의 범위가 아니다. 착륙 뒤 운영 관찰(정지해 둔 Goal을 새 바이너리에서 start해 한 번의 run으로 판정까지 가는지, 첫 요청 입력 토큰)의 결과는 이 위키를 쓴 시점에 읽지 못했다.

관련: [[검토-범위와-minor-지적]](Goal 검토 packet의 범위), [[엔진-스케줄러]](보조 슬롯 `goalReview`), [[에이전트-루프]](packet·compaction).
