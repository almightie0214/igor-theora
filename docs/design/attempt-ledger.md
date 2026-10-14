# attempt마다 쓴 모델·라운드·토큰·시간을 한 표로 뽑는다 (attempt-ledger)

run 행이 그 run을 끝낸 모델을 기록하고, `theora retro attempts`가 attempt 하나를 한 행으로 — 구현 모델, 라운드 수, 결과, 리뷰 지적 수, 단계별 토큰, 단계별 시간, Task의 사전 특징 — 뽑아 준다. 모델 라우팅(어느 Task를 어느 모델에 보낼지)을 설계할 때 이 표가 라벨과 특징의 출처다. 라우터 자체는 이 Goal의 범위 밖이다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14).** "jev는 유명한 판단기잖아. 라우팅으로 사용하기 좋은. 우리 구현에 모델 라우터로 사용하기 힘든가?" → 운영 세션 답: 배선은 쉽고 라우팅 근거(라벨)가 없다. 이어서 "리뷰를 3번 하더라도 루나를 사용하는게 sol보다는 훨씬 저렴하잖아. 토큰과 별개로 시간도 측정하면 좋을것 같고" → 측정 결과(아래)를 보고 "라우팅 기능을 시야에 두고 그를 위한 데이터를 뽑을 수 있도록 해야겠어."

**관측 (2026-10-14, `.theora/data/core.sqlite3` 읽기 전용, runs 4,822행).**
- run 행에는 모델이 없다. 모델은 `events`의 `model_request` payload `Model`(요청한 목록 첫 항목)과 `model_response` payload `Provider`·`Model`·`Account`(실제 응답)에만 있다. §17.15 fallback으로 한 run 안에서 모델이 바뀌면 요청 모델과 응답 모델이 다르다 (예: `p2-attempt-continue/engine-test-flakes` a2·a3는 요청 grok-4.7, 응답 gpt-6-luna).
- attempt 하나의 비용·시간을 보려면 runs와 events를 join해 JSON을 파싱해야 한다. 이번 측정은 python 스크립트(scratchpad `m2.py`)로 했고 결과는 다음과 같다 (병합된 attempt 평균, 구현 모델은 요청 모델, 단가는 공개 목록가 USD/M uncached·cached·output: luna 0.10/0.01/0.50, sol 2/0.10/10, astra 10/1/50, grok 4.7 2/0.5/6, opus 5/0.5/25):

  | 구현 모델 | n | 구현 $ | astra 리뷰 $ | wall | 구현 시간 | gate 시간 |
  | --- | --- | --- | --- | --- | --- | --- |
  | gpt-6.1-sol | 319 | 0.93 | 1.56 | 34분 | 13분 | 11분 |
  | grok-4.7 | 17 | 8.14 | 1.60 | 46분 | 33분 | 9분 |
  | claude-opus-5-5 | 11 | 4.32 | 3.06 | 37분 | 23분 | 10분 |
  | gpt-6-luna | 1 | 0.14 | 2.29 | 46분 | 20분 | 21분 |

  sol 라운드별(병합): r1 n=179 구현 $0.63·리뷰 $1.27·wall 16분, r2 n=78 $1.14·$1.73·46분, r3 n=39 $1.31·$1.97·54분, r4 n=17 $1.69·$2.44·89분. r1 통과 179/319 = 56%.
- 읽는 법: 라운드 하나가 astra 리뷰 약 $0.5~0.7과 wall 15~30분을 더하므로 "루나 3라운드"(약 $2.4, 46분)는 "sol 1라운드"(약 $1.9, 16분)보다 싸지 않다. 루나는 2라운드 이내여야 이긴다. 루나 표본은 병합 1건이라 r1 통과율을 모른다. 라우팅을 설계하려면 (a) Task마다 어느 모델이 몇 라운드에 끝났는지의 라벨, (b) 그 Task를 run 전에 알 수 있는 특징, (c) 라운드별 리뷰 비용과 시간이 한 표에 있어야 한다. 지금은 셋 다 events 파싱으로만 나온다.
- 비용은 구독 quota라 달러는 근사다. 사용자 결정: 단가 표는 두지 않고 토큰과 시간을 뽑는다. 달러 환산은 분석 쪽이 한다 (§16.2 "단가는 없다"와 같다).

**관측할 결과.**
1. 끝난 run 행마다 `model`이 있다: 그 run의 events에서 `Model`이 있는 마지막 `model_response`의 `provider/model` (compaction 응답·fallback 뒤 응답 포함. 열 때문에 engine이 바뀌지 않는다). 응답이 없던 run(prepare·gate·merge 등)과 응답에 모델이 기록되지 않던 옛 run(2026-10-08 11:25 이전 implement 217개)은 빈 문자열. 이전 행은 열 추가와 같은 트랜잭션에서 events로 채운다.
2. `theora retro attempts [--since 7d] [--json]`이 attempt 하나를 한 행으로 낸다. 행에는 Goal·Task·attempt, 구현 run이 쓴 모델 목록, 라운드 수, 결과, 리뷰 지적 수와 거부된 리뷰 수, implement·review·그 밖 run의 토큰(input·cached·output), implement·review·gate 시간과 wall, Task의 spec 글자 수·touches 수·allowed 수·deps 수가 있다.
3. 운영 세션이 `roles.implementer`를 바꿔(§17.46 핫로드) 한동안 다른 모델로 돌린 뒤, 이 표만으로 모델별 r1 통과율·라운드·토큰·시간을 비교할 수 있다. events 파싱 스크립트는 더 필요 없다.

**확인 방법.** 4절 완료 조건. 착륙 뒤 `go run ./cmd/theora retro attempts --since 30d --json`의 행 수가 위 측정의 attempt 수(모델 있는 attempt 415개)와 같은 범위이고, sol 병합 attempt의 wall 평균이 위 표(34분)와 ±2분 안에서 일치한다 (같은 데이터, 같은 정의). 열 추가 직후 `SELECT COUNT(*) FROM runs WHERE stage='implement' AND model=''`가 측정 시점 기준 285 (응답 없음 68 + 모델 없는 옛 응답 217)이고, 그 뒤 새로 끝난 implement run은 응답이 하나라도 있으면 모두 채워진다 — 재시작으로 `interrupted`로 닫힌 run도 포함 (운영 DB에 응답 event가 있는 interrupted implement run 82개가 있다).

## 1. 부족한 것

1-1. `runs`에 모델 열이 없다 (`core/store/schema.sql` runs, `core/store/runs.go:21` `Run`). 응답 모델은 events의 `model_response` payload에만 있다. agent의 `Result.Last`(`core/agent/loop.go:227`)는 일반 응답만 갱신하고 compaction 응답(`core/agent/compaction_run.go:87`)은 갱신하지 않으며, 재시작이 닫는 run(`core/engine/restart.go:54`)은 `Usage{}`로 닫히므로 engine이 모델을 넘기는 방식은 두 경로에서 빈다. run을 닫는 SQL은 `FinishRun`(`runs.go:98`) 하나다.
1-2. attempt 단위 집계 함수와 CLI가 없다. `store.Usage`(§16.2)는 Goal·Task 단위 토큰 합이고 `RetroMetrics`(retro §2)는 기간 지표라 attempt·모델·라운드를 구분하지 않는다.
1-3. Task의 사전 특징(spec 길이·touches·allowed·deps)은 `tasks`·`task_edges`에 있지만 run 결과와 한 표로 나오지 않는다.

## 2. 설계

### 2-1. `runs.model` (`core/store`만)

- 열: `model TEXT NOT NULL DEFAULT ''`. 값은 `<provider>/<model>` (예 `codex/gpt-6-luna`), 계정은 넣지 않는다. `schema.sql`의 runs와 `runs_rebuild.go`의 `runsNextSQL`에 같은 열을 둔다 (§5 둘째 예외의 재구성은 이름에 맞춰 복사한다).
- 모델 식 (`FinishRun`과 백필이 같은 SQL 조각을 쓴다. Go 상수 하나):
  ```sql
  COALESCE((SELECT COALESCE(json_extract(payload,'$.Provider'),'') || '/' || json_extract(payload,'$.Model')
            FROM events WHERE run_id = runs.id AND kind = 'model_response'
              AND json_extract(payload,'$.Model') IS NOT NULL AND json_extract(payload,'$.Model') <> ''
            ORDER BY seq DESC LIMIT 1), '')
  ```
  즉 **`Model`이 있는 마지막 `model_response`**다. compaction 응답(§7.5)도 `model_response`이므로 들어가고, fallback(§17.15)으로 모델이 바뀌면 마지막 것이 남는다. 모델을 적지 않던 옛 응답만 있는 run과 응답이 없는 run은 빈 문자열이다. `events_run_kind(run_id, kind)` 인덱스를 타므로 run 하나에 수 ms다 (modernc.org/sqlite는 json1 내장. 완료 조건 테스트가 실제 드라이버로 확인한다).
- `FinishRun`(`runs.go:98`)의 UPDATE에 `model = <위 식>`을 더한다. 시그니처·`store.Usage`·engine 호출자는 바뀌지 않는다. 그래서 재시작이 `Usage{}`로 닫는 run(`restart.go:54`)도 그때까지의 응답으로 채워지고, 설계 run·Goal review·curator 등 어느 경로든 같다.
- `Run`에 `Model string`을 더하고 `scanRun`이 읽는다. `StartRun`의 출력 필드 검사에 `run.Model != ""`를 더한다. `Usage(ctx, goal)` 집계·`UsageRow`는 바꾸지 않는다.
- open 시 여덟째 예외 `addRunModelColumn` — **`rebuildRuns` 앞에** 둔다 (재구성이 먼저 돌면 `runsNextSQL`의 새 열이 빈 값으로 생겨 백필이 건너뛰어진다). 한 연결에서 `BEGIN IMMEDIATE` → `PRAGMA table_info(runs)`에 `model`이 없으면 `ALTER TABLE runs ADD COLUMN model TEXT NOT NULL DEFAULT ''` → `UPDATE runs SET model = <위 식> WHERE status <> 'running'` → `COMMIT`. 열 추가와 백필이 한 트랜잭션이므로 **열이 있다 = 백필이 끝났다**이고, 중간에 죽으면 둘 다 없던 상태로 돌아가 다음 open이 다시 한다 (`model_usage`의 트리거 표시와 같은 성질, `core/store/model_usage.go:63`). `duplicate column name: model`은 다른 프로세스가 같은 트랜잭션으로 먼저 끝낸 것이므로 롤백하고 성공으로 본다 (그 뒤 전환 보충은 그대로 한다). 4,822행·events 199,487행에서 백필은 1초 안이어야 한다 (완료 조건 아님, 3절에서 잰다). `running` 행은 `FinishRun`이 채운다.
- **전환 보충 (매 open).** 열이 이미 있어도 같은 연결에서 `UPDATE runs SET model = <위 식> WHERE model = '' AND status <> 'running' AND finished_at >= strftime('%Y-%m-%dT%H:%M:%SZ','now','-7 days')`를 한 번 실행한다 (`timestamp()`와 같은 형식의 문자열 비교). 이유: 착륙 뒤 §17.10 재빌드 교체가 끝나기 전에 새 바이너리의 CLI·UI가 먼저 `Open`하면 열은 생기지만, 그 뒤에도 **옛 엔진 자식**이 run을 열고(`model` 없는 INSERT, 기본값 `''`) 옛 `FinishRun`으로 닫는다 — 그 행은 백필 대상이 아니었고 새 `FinishRun`도 거치지 않아 비어 남는다. 이 UPDATE는 `runs` 전체를 훑는다 (`runs` 인덱스는 `(goal_id, task_id)`뿐이고 `finished_at` 인덱스는 두지 않는다 — §5의 인덱스 둘을 늘리지 않는다). 비용은 행 수에 비례하며 리뷰어의 메모리 DB 측정으로 5천 행 0.2 ms·5만 행 1.6 ms·50만 행 18 ms (모두 채워진 8일 전 행 기준)다. 상관 부질의는 창 안의 빈 행에서만 돈다. 지금 4,822행에서는 1 ms 수준이고 행 수가 100배가 되어도 open당 수십 ms라 받아들인다. 창 밖(새 `Open` 뒤 7일 넘게 옛 엔진이 산 경우)은 받아들인다 — 재빌드 교체는 보통 몇 시간 안이다. 운영 절차: 착륙 뒤 엔진 교체(`theora status`의 엔진 줄이 `= main`)를 확인한 뒤 측정을 시작한다.
- 받아들이는 것: 한 run 안에서 모델이 바뀌면 마지막 응답의 모델만 남는다 (응답별 모델은 events에 있다). compaction(§17.6-2)은 `model_request`만 바꾸므로 원천은 남는다. 옛 응답(모델 미기록)의 run은 빈 값으로 남고 분석은 그 행을 "모델 모름"으로 둔다 — 요청 모델로 채우지 않는다 (fallback으로 실제 모델이 달랐던 run과 구분할 수 없어서다).

### 2-2. attempt 표 (`core/store/attempt_ledger.go`)

`func (s *Store) AttemptLedger(ctx context.Context, since, until time.Time) ([]AttemptRow, error)`. 대상 = 첫 run의 `started_at`이 `[since, until]`인 (goal_id, task_id, attempt) 조합, 예약 Goal(`reservedGoals`) 제외. 정렬은 첫 run 시작 시각 오름차순.

```go
type AttemptRow struct {
    Goal, Task         string   `json:"goal"`/`json:"task"`
    GoalSeq, TaskSeq   int      `json:"goal_seq"`/`json:"task_seq"`
    Attempt            int      `json:"attempt"`
    Models             []string `json:"models"`    // implement run의 model, 처음 쓴 순서, 중복 제거, 빈 값 제외
    Rounds             int      `json:"rounds"`    // implement run의 최대 round (없으면 0)
    Outcome            string   `json:"outcome"`
    Findings, Rejected int      `json:"findings"`/`json:"rejected"`
    Implement, Review, Other Usage `json:"implement"`/`json:"review"`/`json:"other"` // Model은 비움
    ImplementMin, ReviewMin, GateMin, WallMin float64 `json:"implement_min"`/… // 소수 첫째 자리
    SpecChars, Touches, Allowed, Deps int `json:"spec_chars"`/`json:"touches"`/`json:"allowed"`/`json:"deps"`
    FirstRun, LastRun  time.Time `json:"first_run"`/`json:"last_run"`
}
```

- `Outcome`: 그 attempt에 `stage='merge' AND status='succeeded'`가 있거나, `stage='goal_review' AND status='succeeded'`이고 `result` JSON의 `verdict`가 `pass`인 run이 있으면 `merged` (지적 없는 Goal review는 병합 없이 done, task-to-main §4. `changes_requested`는 `succeeded`로 저장되지만 `needs='fix'`라 병합이 아니다 — 운영 DB에 10건). 아니면 attempt의 마지막 `status='failed'` run의 `failure` (예 `review_rejected`·`gate_failed`·`budget_exhausted`·`needs_input`·`no_progress`). 실패 run도 없으면, Task가 `status IN ('ready','running')`이고 `tasks.attempt`가 이 attempt면 `open` (진행 중 Goal review는 Task `ready`·attempt 0으로 돈다, `core/store/goal_review.go:46`), 그 밖은 `interrupted` (중단만 있던 attempt).
- `Findings` = attempt의 `review` run `result` JSON `findings` 배열 길이의 합 (`core/agent/types.go` `Review`), `Rejected` = `review` run 중 `failure='review_rejected'` 수.
- 토큰: `Implement` = `stage='implement'` 합, `Review` = `stage='review'` 합, `Other` = 같은 (goal, task, attempt) 행의 나머지 stage(prepare·capture·gate·merge·maestro·curate·goal_review) 합 (각 `input_tokens`·`cached_input_tokens`·`output_tokens`). watch run은 예약 Goal `theora-babysitter/babysitter` attempt 0에 저장되고 `watch_of` note로만 원래 run과 이어지므로(`core/engine/watch.go:86`) **들지 않는다** — babysitter는 끄는 중이다 (`babysitter-remove` 초안).
- 시간(분): `ImplementMin`·`ReviewMin`·`GateMin` = 그 stage run들의 `finished_at − started_at` 합 (끝나지 않은 run은 `until`까지). `FirstRun` = attempt 행들의 `MIN(started_at)`, `LastRun` = `MAX(finished_at)` (끝나지 않은 run이 있으면 `until`), `WallMin` = `LastRun − FirstRun`. id 순 마지막 run의 끝이 아니다 (운영 데이터에 368초 차이 나는 attempt가 있다). Maestro run도 attempt 행이라 wall에 든다. 시각은 §5의 초 단위 문자열이라 분 단위 소수 첫째 자리까지만 쓴다.
- 특징: `SpecChars` = `tasks.spec`의 rune 수, `Touches`·`Allowed` = `tasks.touches`·`allowed` JSON 배열 길이, `Deps` = `task_edges`에서 `goal_id=? AND to_task=?`인 행 수 (교차 Goal 포함). Task가 `goal update`(§16.7)로 바뀌었어도 지금 값이다 (받아들인다. 시점별 spec은 저장하지 않는다).
- 쿼리는 runs를 `goal_id, task_id, attempt, id` 순으로 한 번 읽어 Go에서 접는다 (events는 읽지 않는다 — `runs.model`이 있어서다. 그래서 Task `run-model`이 먼저다).

### 2-3. CLI (`cmd/theora/main.go`, `cmd/theora/retro.go`)

`theora retro attempts [--since 7d|36h] [--json]`. `retro metrics`와 같은 인자 규칙: `counts["retro attempts"] = {0, 0}`, `flagAllowed`는 `project`·`since`·`json`, `main.go:159`의 인자 검증 분기(`retroDuration`, 설정 로드 전에 exit 2)도 두 명령에 같이 적용한다. `until` = `time.Now()`를 dispatch가 넘긴다. `--json`은 `[]AttemptRow`를 그대로, 아니면 tabwriter 표:

```
NO            attempt  models            rounds  outcome          findings  rejected  impl(unc/cached/out)  review(unc/cached/out)  impl_min  review_min  gate_min  wall_min  spec  touches  allowed  deps
G-154/T-370   1        codex/gpt-6.1-sol  2       merged           3         1         120000/1500000/12000  70000/900000/8000       14.0      1.5         6.2       46.3      3120  21       21       0
```

`NO`는 `G-<goal_seq>/T-<task_seq>`(§17.23), `unc` = input − cached. 모델 목록은 `,`로 잇는다. 행이 없으면 `해당 기간 attempt 없음` 한 줄. 사용 문구(`main.go:112`)에 `retro attempts`를 더한다.

### 2-4. 라우팅과의 관계 (이 Goal이 하지 않는 것의 경계)

- 라벨 만들기는 운영이다: `roles.implementer` 목록의 첫 항목을 바꾸면(콘솔 저장 → §17.46 다음 run부터) 그 뒤 implement run의 `model`이 그 모델이 된다. 같은 기간에 두 모델을 섞어 쓰려면 바꿔 가며 돌린다. Task별 모델 지정·자동 분배·Jev 질문은 이 표를 가지고 다음 설계가 정한다.
- 비교 방법(운영 세션): `retro attempts --json`을 모델별로 묶어 r1 통과율(`rounds=1 AND outcome=merged` 비율), `rounds` 분포, `Implement`·`Review` 토큰, `WallMin`을 본다. 달러는 분석 쪽의 단가 표로 환산한다.
- 라우터가 쓸 사전 특징은 `SpecChars`·`Touches`·`Allowed`·`Deps`·Goal이다. 더 필요한 특징(예 spec의 테스트 이름 수)이 드러나면 이 함수에 열을 더한다.

### 2-5. 바뀌는 문장

- `docs/core/design/05-storage.md`: 3행의 예외 목록에 여덟째(`runs.model` 추가와 같은 트랜잭션의 백필, `rebuildRuns` 앞) 추가, 43~55행 schema 발췌에 `model TEXT NOT NULL DEFAULT ''` 추가, `FinishRun`이 모델을 events에서 정하는 문장.
- `docs/core/design/10-cli.md` 23행 아래에 `theora retro attempts` 한 줄.

## 3. 착륙 뒤 확인

| 확인 | 기대 |
| --- | --- |
| open 뒤 `SELECT COUNT(*) FROM runs WHERE stage='implement' AND model=''` | 측정 시점 기준 285 (응답 없음 68 + 모델 없는 옛 응답 217). `Model` 있는 응답이 하나라도 있는 run은 모두 채워짐 |
| 첫 open의 백필 시간 (4,822 run·199,487 event) | 1초 안 |
| 엔진 교체 뒤, 새 바이너리의 `Open`(보충) 직후에 `SELECT COUNT(*) FROM runs r WHERE r.model='' AND r.stage IN ('implement','review') AND r.status<>'running' AND r.finished_at > <착륙 시각> AND r.finished_at >= strftime('%Y-%m-%dT%H:%M:%SZ','now','-7 days') AND EXISTS(SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='model_response' AND json_extract(e.payload,'$.Model')<>'')` | 0 (보충 창과 같은 7일 조건. 옛 엔진이 닫은 run도 보충됨. 첫 응답 전에 중단·provider 오류로 끝난 run은 빈 값이 맞으므로 세지 않는다 — 운영 DB에 10-09 이후 그런 implement 34건·review 8건) |
| `retro attempts --since 30d --json` sol 병합 attempt의 `wall_min` 평균 | 34 ± 2 |
| `retro attempts` 실행 시간 (4,800 run) | 1초 안 |
| 운영 세션이 implementer를 바꿔 10 attempt 이상 돌린 뒤 모델별 r1 통과율 표 | events 파싱 없이 표만으로 나옴 |

## 4. Task

1. **`run-model` — run 행이 마지막 응답의 모델을 기록한다**
   2-1. 완료 조건:
   - `TestRunFinishStoresModel` (`core/store/runs_test.go`): (a) `model_response` 둘(`{"Provider":"codex","Model":"gpt-6.1-sol"}` 뒤 `{"Provider":"codex","Model":"gpt-6-luna"}`)을 `AppendEvent`한 run을 `FinishRun` → `Runs`의 `Run.Model`이 `codex/gpt-6-luna`. (b) 응답이 없는 run → 빈 문자열. (c) 마지막 응답에 `Model`이 없고 앞 응답에 있으면 앞 응답의 값. (d) `FinishRun(…, "interrupted", Interrupted, "", Usage{}, …)`(재시작 경로)도 (a)와 같이 채운다. (e) `StartRun`에 `Model`이 있으면 거부.
   - `TestOpenAddsRunModelColumn` (`core/store/store_test.go`): `model` 열 없이 만든 DB(끝난 run 3행: 응답 둘인 run, 모델 없는 옛 응답만 있는 run, 응답 없는 run, 그리고 `running` run 1행에 응답 하나)를 `Open` → 열이 있고 값이 `codex/gpt-6-luna`·빈·빈이며 `running` 행은 빈 값이고 그 뒤 `FinishRun`이 채운다. 두 번째 `Open`은 값을 바꾸지 않는다. (f) 열이 있는 DB에 옛 바이너리처럼 `model` 없이 INSERT·종료한 run(응답 하나, `finished_at` 지금−1시간)과 같은 꼴의 8일 전 run을 넣고 `Open` → 1시간 전 run만 채워진다. 옛 CHECK 정의(재구성이 필요한 DB)에서도 백필 값이 재구성 뒤 남는다 (`runs_rebuild_test.go`에 열 단언 추가). `addRunModelColumn`은 트랜잭션 몸체를 함수 값으로 받아, UPDATE가 오류를 내는 주입에서 열이 남지 않음을 단언한다.
   - `TestE2ERecordsLastResponseModel` (`core/engine/usage_test.go`, `TestE2ERecordsCachedInputTokens` 옆): fixture의 `testProvider.Complete`(`core/engine/fixture_test.go:100`)가 돌려주는 응답에 `Provider: "codex", Model: req.Model`을 적도록 바꾼 뒤 (운영의 `fileProvider`는 이미 응답에 provider·모델·계정을 적는다), implement run의 `Model`이 `codex/implementer`, review run이 `codex/reviewer`, prepare run이 빈 문자열이다. 응답 payload 전체를 비교하던 기존 테스트가 있으면 그 기대값만 고친다 (`store.Usage`는 바뀌지 않으므로 `Usage` 비교 테스트는 그대로다).
   - engine production 코드는 바뀌지 않는다. `go vet`·기존 테스트 통과. gate exit 0.
   - 문서: `docs/core/design/05-storage.md` 3행(여덟째 예외)·43~55행.
   deps: 없음.
   touches: `core/store/schema.sql`, `core/store/store.go`, `core/store/runs.go`, `core/store/runs_rebuild.go`, `core/store/runs_test.go`, `core/store/store_test.go`, `core/store/runs_rebuild_test.go`, `core/engine/usage_test.go`, `core/engine/fixture_test.go`, `docs/core/design/05-storage.md`.
   변경 허용 경로: touches와 같음 (`core/engine/**`는 테스트 파일 둘만).

   brief — 왜: attempt의 비용·시간을 모델별로 보려면 events JSON을 파싱해야 하고, fallback·compaction·재시작 경로에서 engine이 넘기는 값은 빈다. 무엇을: `runs.model` 열, `FinishRun`이 events의 마지막 모델 있는 응답으로 채우는 SQL 조각, open 시 열 추가와 백필을 한 트랜잭션으로, 매 open의 7일 창 전환 보충, `Run.Model`. 어떻게: §5 첫째·일곱째 예외의 `PRAGMA table_info` → `ALTER TABLE` 방식에 `BEGIN IMMEDIATE`를 두르고 `rebuildRuns` 앞에 둔다. engine은 건드리지 않는다.

2. **`attempt-table` — `theora retro attempts`가 attempt 하나를 한 행으로 낸다**
   2-2·2-3. 완료 조건:
   - `TestAttemptLedgerRows` (`core/store/attempt_ledger_test.go`, store fixture): (a) implement r1(model A)·review 거부(findings 2)·implement r2(model B)·review 통과·gate·merge 성공인 attempt → `Models=[A,B]`, `Rounds=2`, `Outcome=merged`, `Findings=2`, `Rejected=1`, `Implement`·`Review`·`Other` 토큰이 stage별 합, `ImplementMin`·`ReviewMin`·`GateMin`·`WallMin`이 정의대로(초 단위 시각으로 분 소수 첫째 자리). (b) 마지막 run이 `failure=budget_exhausted`인 attempt → `Outcome=budget_exhausted`. (c) 실패 없이 running Task의 현재 attempt → `open`이고 끝나지 않은 run의 시간은 `until`까지. (d) `verdict=pass`인 goal_review 성공만 있는 attempt → `merged`; `verdict=changes_requested, needs=fix`인 goal_review 성공만 있고 Task가 `ready`·attempt 0이면 `open`. (g) `WallMin`은 id 순 마지막 run이 아니라 `MAX(finished_at)` 기준 (먼저 끝난 큰 id run과 늦게 끝난 작은 id run으로 확인). (h) 예약 Goal의 watch run은 어느 attempt에도 들지 않는다. (e) `since` 전에 시작한 attempt는 빠지고, 예약 Goal은 빠진다. (f) `SpecChars`·`Touches`·`Allowed`·`Deps`가 tasks·task_edges(교차 Goal dep 포함) 값이다.
   - `TestRetroAttemptsCommand` (`cmd/theora/retro_test.go`): `--json`이 `[]AttemptRow`로 왕복하고, 표 출력에 머리글과 `G-<n>/T-<n>` 행이 있고, 행이 없으면 `해당 기간 attempt 없음`, 잘못된 `--since`는 설정 파일이 없어도 exit 2(인자 검증 단계), `--all`은 거부.
   - `docs/core/design/10-cli.md` 23행 아래 한 줄. gate exit 0.
   deps: `run-model`.
   touches: `core/store/attempt_ledger.go`, `core/store/attempt_ledger_test.go`, `cmd/theora/main.go`, `cmd/theora/retro.go`, `cmd/theora/retro_test.go`, `docs/core/design/10-cli.md`.
   변경 허용 경로: touches와 같음 (`cmd/theora/main.go`는 사용 문구·`counts`·`flagAllowed`·`main.go:159`의 `--since` 검증·dispatch의 `retro attempts` 분기만).

   brief — 왜: 라우팅 설계에 필요한 라벨(모델·라운드·결과·리뷰 지적)과 비용(토큰·시간), 사전 특징(spec·touches·allowed·deps)이 한 표로 나오지 않는다. 무엇을: `AttemptLedger` 집계 함수와 `theora retro attempts [--since] [--json]`. 어떻게: runs를 attempt 순으로 한 번 읽어 Go에서 접고, `retro metrics`의 인자·출력 규칙을 그대로 따른다.

## 5. 하지 않는 것

- 단가 표·달러 환산 (§16.2의 결정 유지. 분석 스크립트가 한다).
- 응답별 모델 토큰 분해 (events에 있다). engine이 모델을 넘기는 경로·`store.Usage` 확장 (events가 원천이라 필요 없다).
- watch run의 attempt 귀속 (babysitter 제거 중).
- 모델 미기록 옛 응답의 추정 채움.
- 새 `Open` 뒤 7일 넘게 산 옛 엔진이 닫은 run의 보충.
- Task별 모델 지정, 자동 라우팅, Jev 질문 — 이 표로 라벨을 모은 뒤 별도 설계.
- 콘솔 화면 (CLI `--json`으로 충분. 필요하면 콘솔 Goal에서).
- 과거 `goal update`로 바뀐 spec의 시점별 보존.

## 변경 (model-compare)

`AttemptRow`와 `retro attempts` 표에 `source`·`arm` 열을 더한다. 값은 `tasks.compare` JSON의 원 Task(`<goal>/<task>`)와 arm 이름이며, 보통 Task는 둘 다 빈 문자열이다. 비교 attempt의 마지막 `review` run이 `succeeded`이면 기존 merge 판정보다 먼저 outcome을 `passed`로 한다. 비교 attempt는 리뷰 PASS에서 병합 없이 끝나므로 `merged`와 구분한다. 그 밖의 결과·집계·기간 선택 규칙은 그대로다 (model-compare §2-5).

## 변경 (compare-console)

행 하나는 attempt 안의 실행 하나다. run을 id 순으로 보고 prepare마다 새 실행을 시작한다. run이 모두 interrupted인 실행은 다음 prepare 실행과 합쳐 첫 prepare의 시간도 포함한다. succeeded·failed run이 있으면 implement가 없어도 별도 행으로 남는다(prepare internal_error 뒤 retry 포함). prepare 없는 answer·provider 재개는 같은 실행이다.

`AttemptRow` JSON에 `execution`(attempt 안에서 1부터), `questions`(실행의 failure needs_input run 수), `finished`를 더한다. 현재 Task attempt의 마지막 실행이고 Task status가 running·ready·pending이면 finished false, 나머지(앞 attempt·앞 실행 및 done·blocked 마지막 실행)는 true다. open도 현재 attempt 마지막 실행에만 적용한다. 진행 중 수정 round의 outcome review_rejected는 유지하되 finished false로 구별한다. blocked needs_input은 true, answer 뒤 이어지는 동안 false, PASS 뒤 true이며 questions는 남는다.

outcome·rounds·토큰·시간·findings·models는 그 실행의 run만 집계한다. wall은 실행의 MIN(started_at)→MAX(finished_at)(열린 run은 until)이다. 기간은 실행 첫 시작으로 고른다. `retro attempts` 표에 `exec`·`finished` 열을 더하며 JSON에는 세 필드 모두 있다. 콘솔 보고서는 finished 행만 arm별 모수로 세고 쌍 칸에는 현재 attempt 마지막 실행을 표시한다 ([compare-console §2-3](compare-console.md#2-3-보고서-집계-cmdtheoraconsole_comparego)).
