---
description: 모델 호출·판정 호출 하나가 usage 행 하나인 표의 열 의미, 쓰기 경로, 읽는 곳과 인덱스, 지워진 사용량 저장소, 판정 월 상한의 프로젝트 합산을 설명한다
---

# usage 표: 호출 하나가 행 하나

Goal `cleanup-store`의 정리 b가 만든 구조다(설계 문서 `docs/design/cleanup-store.md`는 저장소에서 지워졌다). 이 페이지는 그 결과로 **현재 코드**에서 사용량이 어디에 쓰이고 어디서 읽히는지를 적는다. 표 선언은 `core/store/schema.sql`의 `usage`, 쓰기·읽기는 `core/store/usage.go`와 아래 파일들이다. 저장 전체 구성은 [[storage-sqlite]], 도메인 상태 표는 [[domain-tables]], 분석 화면의 해석은 [[usage-analysis]]를 본다.

## 결과와 이유

모델 응답 하나, 전환 전에 시도한 요청 하나, 캐시 갱신 요청 하나, 판정 호출 하나가 각각 `usage` 행 하나다. 예전에는 같은 사실이 `runs`의 토큰 열, `runs.cache`, `model_usage`, 프로젝트 `judge_usage`, 홈 `jev_spend`와 events JSON에 나뉘어 있었고 읽는 쪽마다 다시 합산했다. 지금은 `theora usage`·콘솔 사용량·사용량 분석·캐시 통계·회고 attempt 집계·판정기 월 상한이 모두 이 표의 SQL이다. `schema.sql`에는 `runs`의 토큰 열과 `cache` 열, `model_usage`·`judge_usage`·`jev_spend` 표와 그 trigger가 없다.

## 열의 의미

| 열 | 의미 |
| --- | --- |
| `kind` | `response`(본 응답), `tried`(provider 전환 전 시도), `refresh`(캐시 유지 요청), `judge`(판정 호출). CHECK로 닫혀 있다 |
| `run_id`, `owner_run` | 호출한 run과, `parent_run`을 따라 올라간 루트 run. 둘은 함께 NULL이거나 함께 값이 있고, `judge`가 아니면 `run_id`가 필수다 |
| `goal_id`, `task_id` | `owner_run`이 속한 Task. 판정 행은 호출자가 준 값이다 |
| `stage` | `run_id` 자신의 stage(자식 run의 stage가 보존된다). 판정 행은 목적(purpose)이다 |
| `provider`·`account`·`model`·`effort`·`tier`·`status` | 응답이 보고한 값. 비어 있으면 NULL |
| `input`·`cached_input`·`output`·`cache_write_5m`·`cache_write_1h` | provider가 그 수치를 주었을 때만 값이 있고, 주지 않았으면(`Known` false) NULL이다 |
| `cache_result`·`cache_kept`·`prev_input` | 캐시 판정 결과, 이 응답이 유지된 캐시를 읽었는지(0/1), 직전 입력(`PrevInputKnown`일 때만) |
| `estimated_usd` | Jev 판정 행의 추정 비용. 그 밖에는 NULL |

`attempt`·`round`는 열이 아니라 `owner_run`의 `runs` 행에서 얻는다. 응답 JSON의 `Known` 네 상태(없음/false/true/이상)는 저장 단계에서 "값 또는 NULL"로 줄었다. 그래서 분석 쪽의 확인·미제공·자료 이상 구분은 [[usage-analysis]]에 있는 대로 NULL과 음수 같은 값 이상만 본다.

## 쓰기 경로

- **모델 호출.** 엔진의 모든 Sink가 `Store.AppendEvent`(`core/store/events.go`)로 모인다. `AppendEvent`는 한 transaction 안에서 events 행을 넣고 `appendEventUsage`(`usage.go`의 `insertEventUsageSQL`)를 이어 실행한다. 이 한 문장이 `model_response` 객체 자체를 본 응답(또는 `Refresh`면 `refresh`) 행으로, 응답 안의 `Tried` 배열 항목마다 `tried` 행으로, `note` payload의 `provider_tried` 배열 항목마다 `tried` 행으로 만든다. 잘못된 JSON이나 객체가 아닌 응답은 행을 만들지 않는다. Sink의 서명은 바뀌지 않았다. `core/agent/cache_observation.go`의 `cacheRecord`에 `Kept`가 더해져 `cache_kept`로 저장된다. 이는 캐시 통계의 "유지로 읽은 토큰"을 읽는 쪽이 플래그 하나로 계산하게 한 것이다.
- **귀속.** `usageOwnerCTE`가 `runs`를 `parent_run`으로 거슬러 올라 루트 run과 그 Task를 구한다. 읽는 쪽이 매번 재귀 CTE로 귀속을 계산하지 않도록 쓰는 시점에 한 번 정한다. run이 없으면 두 run 열이 모두 NULL이다.
- **판정 호출.** `Engine.judgeCall`이 호출마다 `judgeRecord`(`core/engine/judge_usage.go`)에서 `store.JudgeCall`을 만들어 `Store.AddJudgeCall`로 넣는다. admission이 호출을 건너뛰거나 호출이 `ErrJudgeOff`를 돌려주면 행이 없고, 그 밖의 결과는 실패도 한 행이다(`status`가 `failed`). `estimated_usd`는 `settings.IsJev()`일 때만 `settings.Cost(input)`이다.
- **provider 열의 합의.** 판정 행의 `provider`는 `settings.Provider`가 아니라 `settings.ModelID()`의 `:` 앞 접두사에서 얻는다(`config.Judge.ModelID`). 로컬 서버도 `Provider="typesafe"`이고 URL로만 구분되므로, 그대로 쓰면 무료 로컬 호출이 `typesafe`로 집계되어 비용이 붙는다. ModelID는 로컬 서버를 `local`로 바꾼다. 집계는 `provider='typesafe'`인 행만 TypeSafe로 센다. 이 합의는 리뷰에서 깨진 적이 있다([[review-lessons]]의 L18440.0). 여러 사실을 열 하나로 줄이면 쓰는 쪽과 집계하는 쪽이 그 열에 무엇을 쓰는지 함께 정해야 한다.
- `runs.model`은 `FinishRun`이 같은 UPDATE에서 `runModelSQL`로 채운다. `usage`에서 그 run의 `response` 행 가운데 model이 있는 마지막 행의 `provider/model`이다. 요청만으로는 응답한 모델을 알 수 없기 때문이다 (`core/store/runs.go`). `FinishRun`은 더 이상 토큰 인자를 받지 않는다.
- `AppendTaskRequest`의 `model_request` events는 `usage`를 만들지 않는다. 사용량은 응답에서 나온다.

## 읽는 곳과 인덱스

인덱스는 `usage_at`(시각), `usage_run`(run), `usage_task`(Goal·Task), `usage_judge_at`(`kind='judge'`에만 있는 부분 인덱스)다.

| 읽는 곳 | 쿼리 형태 |
| --- | --- |
| `UsageSamples`·`UsageRollups`(`usage_samples.go`, `usage_rollups.go`) | `kind<>'judge'`와 시각 구간, `owner_run`으로 `runs`를 JOIN해 attempt·round를 얻는다. 분석에는 판정 행이 들어가지 않는다 |
| `CacheStats`(`cache_stats.go`) | 최근 7일(`cmd/theora/console_cache.go`)을 `provider,model,cache_result,kind`로 그룹. `Since`는 비용 행 전체의 `MIN(at)`이다 |
| `Store.Usage`(`usage.go`) | 토큰은 `usage`를 Goal 또는 Goal·Task로 그룹(`usageTokensSQL`), run·실패 수는 루트 run(`usageRunsSQL`) |
| `RunTokens`(`usage.go`)와 `consoleTask` | Task의 run별 합 |
| `JudgeTotals`·`JudgeUsageBy`·`JudgeMonthUSD`(`usage.go`) | `kind='judge'` 행. requests는 `COUNT(*)`(호출 수) |
| 설계 턴 토큰(`core/store/design_chats.go`의 `designTurnColumns`) | `run_id=t.run_id` 상관 SUM |
| `AttemptLedger`(`attempt_ledger.go`)·`RetroMetrics`(`retro_metrics.go`) | 전체 run에 걸친 `usageTokensSQL("run_id")` 집계 |

설계 턴 조회는 처음에 전체 `usage`를 run별로 `GROUP BY`한 서브쿼리와 조인했고, 좁은 턴 조건이 그 서브쿼리를 줄여 주지 않아 매번 모든 run의 사용량을 물질화했다. 상관 SUM으로 바꾸어 `usage_run`의 `run_id=?` 탐색을 쓰게 한 것이며, 단건·채팅 경로의 실행 계획이 `SCAN usage`나 물질화를 포함하면 실패하는 검사가 `core/store/contract_design_turns_test.go`에 있다. 전체 집계가 의미인 `AttemptLedger`·`RetroMetrics`는 그대로 전체 그룹 집계를 쓴다. (L18500.0 — [[review-lessons]])

## 지워진 것

`model_usage` 표와 trigger, `StageUsage`·`ModelUsage`·`consoleModelUsage`와 `/api/usage?by=stage|model`, `runs`의 토큰·`cache` 열과 `runs_cache_add` trigger, 프로젝트 `judge_usage`, 홈 `jev_spend`와 그 import·파일 잠금, `Cache.Add` 합산, `UsageSamples`의 `Upper`/`Through`는 없다. 샘플의 토큰 수는 `*int64`(NULL = 미제공)이고 `Known` 4상태 타입은 없다. 콘솔 JS가 부르는 사용량 화면은 `/api/usage?by=goal`뿐이다. 읽을 곳이 없는 `error_code`와 `CacheWriteTotal`은 표에 두지 않았고, "캐시 쓰기"는 5분+1시간이며 둘 중 하나가 NULL이면 NULL이다.

## 판정기 월 상한은 프로젝트 합산

Jev 판정 한 번 전에 `jevCall.admit`(`cmd/theora/jev_spend.go`)이 등록된 프로젝트마다 읽기 전용으로 DB를 열어 `Store.JudgeMonthUSD`(`kind='judge'`이고 이번 UTC 달의 `estimated_usd` 합)를 더한다(`jevMonth`, `projects.json` 기준, 같은 물리 DB는 한 번). 합이 월 상한에 이르면 `ErrJudgeOff`로 호출을 건너뛰고(상한 0 이하는 무제한), 상한의 90%부터는 `sendChangeNotice`로 `jevWarning`을 UI 알림 감시에 보낸다. 감시는 `judgeNotices`가 만든 키 `jev-warning:<YYYY-MM>`으로 푸시 사건 키 집합에 기록한다([[push-notifications]]). 홈에 별도 원장을 두지 않는 이유는 설계가 든 세 가지다: 한 도메인의 표를 여러 파일로 나누지 않는다는 저장 원칙, 기록이 프로젝트 행 한 번뿐이라 홈 쓰기 실패·키 대조·백필이 없어지는 점, 사용량 분석이 이미 등록 프로젝트 DB를 읽기 전용으로 합산한다는 점이다. 감수한 차이는, 달 중간에 등록에서 뺀 프로젝트의 그 달 지출이 합계에서 빠진다는 것과 지난 달 경고를 다시 만들지 않는다는 것이다 (설계 §2, §5). 엔진 쪽에는 별도의 월 상한 판정이 없다. 판정 화면은 `cmd/theora/judge_usage.go`의 `judgeView`가 같은 `jevMonth`로 "PC 이번 달"을 보인다([[judge-service]]).

## 확인하지 못한 것

이 위키 작업은 테스트나 실제 DB 사본의 쿼리 시간을 실행하지 않았다. `usage_at`·`usage_task`·`usage_judge_at`이 각 읽기에서 실제로 선택되는지는 계획 검사가 있는 설계 턴 조회 외에는 확인하지 못했다. 설계가 적은 줄 수 예산은 구현이 더 작게 끝났다는 리뷰 자료의 설명이 있을 뿐 이 위키가 다시 세지 않았다.
