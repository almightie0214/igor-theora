---
description: Goal review·수정 리뷰·수정 구현의 첫 패킷이 Task 색인만 싣는 규칙, 모델 호출 전 압축 가능 크기 검사(context_overflow), 같은 원인으로 연속 실패한 goal_review를 다시 열지 않고 알리는 규칙
---

# Goal review 입력과 재시작

`goal-review` Task(Task가 2개 이상인 Goal의 마지막 Task, [[Attempt-단계와-병합#Goal review]])는 두 가지를 지킨다. 첫째, 첫 요청이 Goal의 Task 수나 Task별 사양·결정량에 비례해 커지지 않고 압축이 성립하는 크기 안에 있다. 둘째, 같은 원인으로 연달아 실패하면 엔진이 즉시 다시 열지 않고 사람에게 넘긴다. 둘 다 운영에서 나온 문제를 고친 규칙이다.

- 한 Goal(react-console, Task 60여 개)의 goal_review가 첫 요청 약 124만 자·94만 토큰을 보내고 `compaction_failed`로 끝났으며, 엔진이 그 실패를 10초 간격으로 5백 번 넘게 되풀이했다.
- 검토자 이력과 결정 전문을 줄인 뒤에도 Task 60여 개 Goal의 패킷은 30만 자대였다. 압축은 첫 패킷을 보호 구간으로 두므로 보호 구간이 창의 약 20%를 넘으면 구조적으로 실패한다. 그래서 agy gemini-4-carbon(약 52만 토큰 창)에서 Goal 수정 리뷰가 도구를 85회 쓴 뒤 `compaction_failed`로 끝났다.

수치는 설계 자료의 측정이며 이 위키를 쓰며 다시 재지 않았다. 사용자가 정한 방향은 Goal 크기를 제한하지 않고 크기와 무관하게 창 안에서 돌게 하는 것이다. 그래서 크기를 줄이는 대신 원문을 패킷에 넣지 않고 도구로 읽게 했다.

## 첫 패킷은 색인이다

`goalReviewPacket`(`core/engine/goal_review.go`)은 Goal 제목·spec·design, `goal-review` Task의 `Allowed paths:` 줄, `# Repository`(main branch와 head), `# Task index`, `# How to inspect`, `# Finish`만 싣는다(구현은 `core/engine/goal_review_index.go`). 병합된 Task마다 한 줄이다.

```
- <task id> <from>..<to> | <제목> | files: <바뀐 파일 수> | decisions: <결정 파일 경로>
```

`decisions:`는 DB에 그 Task의 결정이 있을 때만 붙는다(`goalDecisionTaskSet`이 `Store.DecisionTasks` 한 번으로 Goal의 해당 Task를 모은다). 범위는 Task 하나의 성공한 병합이며 Goal 전체가 하나의 `merge-base..head`가 아니다(`goalReviewMerges`가 `MergeRange`와 `Git.ChangedFiles`로 계산한다).

넣지 않는 것: Task 사양 원문, Task별·Goal 전체 바뀐 파일 목록, 결정 전문·요약, 검토자 대화 이력(`# Advisor history`)이다. Task 단위 리뷰는 여전히 `reviewDecisions`가 결정과 이력을 붙이며 Goal review만 이 함수를 부르지 않는다. 대신 읽는 길이 `# How to inspect`에 있다.

- **diff.** 검토자는 `diff` 도구에 색인의 `from`·`to`(필요하면 `path`)를 넘긴다. 허가 범위는 `reviewAssetSpec`이 `goalMergeRanges`로 `spec.DiffRanges`에 채우며 범위 밖 호출은 기존대로 거부된다(`core/agent/search.go`의 diff 도구).
- **결정.** `.theora/decisions/<goal>/<task>.md`를 `read_file`로 읽는다. Goal review는 이 파일을 다시 게시하지 않는다. 게시는 Task 리뷰의 `publishDecisions`가 했다.
- **사양·바뀐 파일.** `buildGoalReviewIndex`가 `.theora/goal-review/<goal>/index.md` 한 파일로 게시하고 그 경로를 패킷에 준다(`renderGoalReviewIndexFile`: `# Changed files`, Task별 `Range`·`Decisions`·`Spec`·`Files`). 새 DB 표나 schema는 없다. 이 파일은 실행마다 덮어 쓴다. 검토 범위는 `Allowed paths:`와 이 `# Changed files`다([[검토-범위와-minor-지적]]). 역할 지시는 `roles/reviewer/agent.md`의 Goal review 절이다.

게시는 `publishGoalArtifact`(`core/engine/decisions.go`)가 맡는다. `.theora/<kind>/<goal>` 디렉터리의 심볼릭 링크·일반 파일 검증, 임시 파일 작성, `fileio.Rename` 게시를 결정 파일과 한 곳에서 공유한다(`goalArtifactDirectory`). 같은 검증을 두 곳에 두면 갈라지기 때문이다.

패킷 뒤에는 `goalReviewAssets`(`core/engine/asset_review.go`)의 자산 manifest가 붙는다. 이 몫은 Task 수에 비례하지 않는다고 보장하지는 않으며, 아래 크기 검사가 manifest까지 합친 패킷을 잰다.

### 수정 Task에서는 역할별로 다르다

지적이 나오면 같은 `goal-review` Task가 일반 attempt로 고친다(round 1 `# Findings`, `goalFixInput`). 이때 두 역할이 같은 색인을 `# Goal review evidence` 절로 받지만 `# How to inspect`의 diff 안내가 다르다. 구현자에게는 `diff` 도구가 없어서다.

| 역할 | 만드는 곳 | diff 안내 |
|---|---|---|
| 수정 리뷰(reviewer) | `goalFixReview` → `goalFixAssets` | `diff` 도구에 `from`·`to`. 색인 뒤에 완료된 Task의 자산 manifest가 붙고 "현재 수정 Task의 게시 대상이 아니다"라고 표시된다 |
| 수정 구현(implementer) | `goalFixInput` → `goalFixImplementEvidence` | `run` 도구에 `["git","diff","<from>..<to>"]` |

`buildGoalReviewIndex(…, role)`가 `goalInspectDiffGuide(role)`로 갈린다. 구현자 증거는 `a.conversation == nil`인 모든 시작에서 새로 만든다. `capture` 단계 재시작 뒤 `review`가 `goalAssetText`를 검토자용으로 덮어 두었더라도 다음 round의 구현자 첫 패킷에 검토자용 안내가 남지 않게 하기 위해서다.

수정 구현의 재시작 attempt에서는 `# Previous attempt` 절도 첫 패킷에 든다. 이 절은 이전 diff 원문이 아니라 파일 목록과 patch 경로만 싣기 때문에 이전 attempt가 많이 바꿨어도 첫 요청이 커지지 않는다 → [[이전-attempt-인계]].

증거는 첫 패킷(`Spec.Packet`)에만 붙는다. `implementAssetSpec`과 `reviewAssetSpec`은 `Prior == nil`(또는 `conversation == nil`)일 때만 `goalAssetText`를 붙이고, round 메시지(`RoundMessage`)에는 다시 붙이지 않는다. 그래서 round가 늘어도 증거가 대화에 쌓이지 않는다. 테스트는 `reviewAssetSpec`이 `Prior`가 있는 spec의 `RoundMessage`에 증거를 복제하지 않음을 본다.

## 모델을 부르기 전에 압축이 성립하는지 본다

압축은 첫 패킷을 보호하고 `CompactionFits`(low-water 25%, checkpoint 5%, `core/agent/compaction.go`)로 판정한다. 실제 압축(`compactToWindow`, `core/agent/compaction_run.go`)은 고정 프롬프트(instructions·tools)를 창에서 뺀 `itemWindow`로 판정하므로, 첫 패킷만 재면 낙관적이다. 그래서 검사도 같은 계산을 쓴다.

- `agent.InitialRequestFits`(`core/agent/compaction.go`)가 spec의 부작용 없는 사본(`Prior`·`SelectSkills`·`SkillVersions`·`Sink` 제거)으로 `requestFrame`을 만들고 `itemWindow`·`inputChars`·`CompactionFits`를 한 곳에서 계산한다. 같은 계산을 엔진에 복제하지 않는다.
- `checkGoalSpecSize`(`core/engine/goal_review_index.go`)가 호출한다. 창은 그 run이 쓸 사슬(주 대상과 `Fallback`)에서 `agy` 대상을 뺀 뒤 0보다 큰 가장 작은 `ContextTokens`(`specMinContextTokens`), 비율은 `agent.AgentDefaultCharsPerToken`(1.3)이다. 새 상수나 설정 키는 없다. agy 대상에는 Theora 창 판정·compaction을 하지 않으므로 사슬이 모두 `agy`이거나 남은 대상의 창이 미설정(0 이하)이면 검사하지 않는다 → [[CLI-대상의-루프와-작업-폴더#agy에는 창을 맡긴다]]. 반대로 사슬에 API 대상이 하나라도 있으면 첫 대상이 agy인 run도 그 API 대상의 가장 작은 창으로 미리 검사한다. 그 run이 사슬 뒤의 API 대상에 닿을 수 있기 때문이며 의도한 동작이다. `claudecode`는 창을 그대로 센다. `core/engine/contract_goal_review_index_test.go`의 `checkSpecMinContextTokens`가 agy만(0), agy 첫 대상+codex 872000+claude 1M(872000), codex 첫 대상+agy(872000), claudecode 첫 대상(그 창)을 표로 본다.
- 구현자는 `ask_reviewer`·`wait_answer` 도구 스키마가 실제 요청의 `req.Tools`에 들어간다. `runAdvised`가 이 도구를 바인딩하므로 검사도 사본에 같은 바인딩(`bindAdvisors`·`bindProducers`·`bindAnswerWait`)을 해야 고정 프롬프트 차감이 같다. 빠뜨리면 구현자 쪽 창이 과대 계산된다.
- 호출 자리는 둘이다: 최초 Goal review run(`runGoalReview`: 패킷·manifest·reviewer worktree를 만든 뒤 모델 호출 전)과 수정 Task의 `agent()`(`core/engine/stages.go`: 구현·리뷰 모두, `a.task.ID == "goal-review"`이고 `spec.Prior == nil`인 첫 요청일 때만). 일반 Task 패킷으로는 넓히지 않았다.

받아들이지 않으면 모델을 한 번도 부르지 않고 기존 실패 종류 `context_overflow`로 끝낸다. 새 실패 종류나 schema는 없다. 25분 일한 뒤 압축 단계에서 `compaction_failed`로 끝나는 대신 즉시 원인과 보호 글자 수·항목 창 크기를 남긴다. 그 run의 결과 JSON에는 오류 문장이 들어간다(`encodeGoalReviewOutcome`, `stageRecordsError`). Goal 설계 본문이 너무 길어 색인만으로도 넘는 경우가 이 길이며, 이 변경은 Goal design 길이를 제한하지 않는다.

테스트(`core/engine/contract_goal_review_index_test.go`의 `TestGoalReviewIndex`, `contract_goal_assets_test.go`, `contract_goal_review_test.go`)가 본다: Task 80개·큰 결정 기록에서 첫 패킷에 사양 원문·결정 전문·파일 목록이 없고 색인 줄·결정 경로·diff 범위가 있음, 사슬 최소 창 52만에서 상한 초과는 모델 호출 0회 `context_overflow`·상한 안은 실제 압축 생존, 구현자와 검토자의 고정 프롬프트 차감, 색인 범위로 `diff`가 허가되고 범위 밖은 거부됨. 성능 면에서는 패킷 생성에서 Task별 결정 게시와 사양 직렬화가 빠졌고 추가 git 호출이 없다(병합 범위는 이미 계산됨).

## 같은 실패는 다시 열지 않는다

`checkGoalReview`(`core/engine/goal_review.go`)가 마지막 run이 succeeded·running이 아니면 곧바로 `startGoalReview`를 부르던 때가 있었다. 같은 입력이면 같은 실패이므로 시간만 늘리는 backoff는 해결이 아니다. 지금 판정은 이렇다.

1. `RecentGoalReviewRuns`(`core/store/goal_review.go`)로 최근 두 run을 읽는다. 마지막 run이 succeeded(결과 있음)면 적용하고, running이면 기다린다.
2. 두 run이 모두 `failed`이고 실패 종류가 같으며 일시 실패가 아니면 `goalReviewRepeatStopped`가 "같은 실패"인지 본다. 일시 실패(`goalReviewTransientFailure`: `provider_unavailable`·`provider_rejected`·`interrupted`)는 기존 대기·재시작 규칙(인증 대기·backoff)을 그대로 쓴다.
3. 같은 실패의 조건은 세 가지가 모두 같은 것이다: Goal 설계 hash(`store.DesignHash`), Goal head, 실행 선택 세대(`TaskExecution`의 `Generation`). 이 값은 실패한 run의 결과 JSON에 `design_hash`·`head`·`generation`으로 기록된다(`withGoalReviewMeta`, `encodeGoalReviewOutcome`).
4. 같으면 새 run을 열지 않고 `RecordGoalReviewStopNotice`로 알림을 한 번 남긴다. 처음 실패이거나 원인·입력이 다르면 지금처럼 한 번 다시 시작한다.

사용자가 start하면 실행 선택 세대가 바뀌어 다시 시작할 수 있다. 통합 head가 움직이거나 설계 hash가 바뀌어도 풀린다(Goal review 시작 뒤 설계 변경은 `goal update`가 거부하므로 실제로는 start와 head 변화가 길이다, [[Goal-설계-대화#갱신·닫기·되돌림]]).

### 메타 기록은 값이 비어도 남는다

`goalHead` 조회가 실패하면 `meta.Head`가 빈 문자열인 채로 run이 끝나고, 빈 설계의 `DesignHash`도 `''`이다. 그래서 메타가 있는지는 값이 아니라 `generation` 필드의 유무(`*int64`)로 판별하고(`parseGoalReviewMeta`), 기록할 때는 빈 `head`도 항상 쓴다. 이렇게 하지 않으면 head 조회 실패로 끝난 run이 "메타 없음"이 되어 무한히 다시 열렸다. 정지 판정 중 `goalHead`가 실패해도(ctx 취소가 아니면) 경고만 남기고 `Tick`을 실패시키지 않으며, 이미 세대가 같으면 정지를 유지한다. head 조회가 회복되어 다른 head가 나오면 저절로 재개된다. `contract_goal_review_restart_test.go`가 `goal-head-failure-stops-and-recovers`·`stopped-review-survives-later-head-error`를 본다. PASS 완료(`completeGoalReview`)의 `goalHead`는 커밋 기록용이라 오류를 그대로 올린다.

## 사람이 아는 길

새 표·schema·폴링은 없다. 기존 실패 선택 알림 경로(`failure_choice` 이벤트와 `FailureChoiceNotices`)에 선택값 `goal_review_stopped`로 얹는다(`writeFailureChoice`, `core/store/attempt_choice.go`).

- **받은편지함.** `choiceNoticeText`(`cmd/theora/cycle_notice.go`)가 `<Task 제목>: <실패 종류> 반복 — Goal 리뷰를 멈췄다(run <id>), start로 다시 시작` 줄을 만든다. 번역은 `core/lang/<언어>/notice.json`이며 `cmd/theora/cycle_notice_test.go`가 언어마다 있는지 본다. 이 알림은 다른 실패 선택 알림처럼 push 알림 후보에도 오른다(`pushCycleNotices`). 받은편지함·push에는 그 Task가 끝나지 않은 동안만 오른다 → [[실패-선택-알림의-수명]].
- **`theora status`.** `stoppedGoalReviews`(`cmd/theora/output.go`)가 Goal review가 아직 done이 아니고 마지막 run이 알림을 가진 실패 run일 때 사유 칸에 `goal_review stopped: <실패 종류> run <id>`를 보인다. 마지막 run이 바뀌면(재시작) 사라진다.

## 하지 않는 것

- Goal review를 Task 묶음으로 나눠 여러 run으로 돌리는 분할 리뷰는 없다. 색인은 Task 하나당 한 줄이라 Task가 많아도 상한 안이고, 통합 리뷰 대화는 압축이 성립한다. 색인만으로 상한을 넘는 Goal이 생기면 그때 분할을 더하는 것이 설계 판단이다.
- 압축 알고리즘·low-water 값, reviewer·implementer 모델 순서 설정, Goal design 길이는 바꾸지 않았다. 일반 Task attempt의 실패 선택·분할 규칙도 그대로다 → [[Task-생명주기]].
- 착륙 뒤 운영 관찰(정지한 Goal을 start해 agy carbon reviewer에서 압축 실패 없이 병합까지 가는지, 각 run의 첫 요청 크기와 압축 여부)의 결과는 이 위키를 쓴 시점에 읽지 못했다.

관련: [[검토-범위와-minor-지적]](Goal 검토 packet의 범위), [[엔진-스케줄러]](보조 슬롯 `goalReview`), [[에이전트-루프]](packet·compaction).
