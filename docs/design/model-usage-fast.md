# 모델별 사용량 빠르게 보기 (model-usage-fast)

모델별 사용량을 events 전체 스캔 대신 events 트리거로 미리 합친 `model_usage` 표에서 읽는다.

이 파일이 이 Goal의 설계 정본이다. 같은 관측(0절)의 화면 이동 쪽(2–4절)은 Goal `console-nav-fast`가 맡는다. 절 번호는 두 Goal이 같은 번호를 쓴다.

## 0. 관측 (2026-10-11, 운영 콘솔 127.0.0.1:7470, 엔진 실행 중)

사용자 보고: "설정이나 사용량 페이지로 이동할 때 엄청 느리다." 브라우저 `performance` 항목과 운영 DB 사본(546 MB, `VACUUM INTO`)에서 단계별 시간을 쟀다.

| 항목 | 실측 | 원인 |
| --- | --- | --- |
| 사이드바 이동 | 매번 문서 전체 로드 | `#sidebar nav a`·설정 메뉴가 일반 `<a href>`다. `route`·`screen`이 로드 시점 상수(`console.js` 4–8행)라 화면 안 전환이 없다 |
| `/api/snapshot` | 엔진 실행 중 0.3–0.8 s, 사본 단독 0.11 s | 실측에서 로드마다 2–3개가 **동시에** 나갔다. `refresh()`는 진행 중 요청이 있어도 새 요청을 보내고, 늦게 온 이전 응답의 반영만 `serial`로 막는다 (코드 489–500행). SSE 연결 직후 `changed`가 한 번 오고(`consoleSignals.subscribe`), 엔진 tick 완료 통지(`child_signals.go` `AfterTick`)마다 다시 온다 (실측 1–3 s 간격) |
| `/api/usage?by=model` | 0.8 s(사본), 1.5 s(운영) | `store.ModelUsage`가 매 요청 `events`의 모든 `model_response`·`note` payload를 `json_extract`/`json_each`로 다시 합한다. event가 쌓일수록 느려진다 |
| `/api/usage?by=goal`·`stage` | 0.01–0.2 s | `runs`의 토큰 열 합계. 문제없다 |
| `/api/settings` | 0.24–0.44 s | 매번 `policy.MeasureBudget`(저장소 파일 스캔, 약 0.1 s). 예산은 `병렬 수·코드 예산` 탭에서만 보인다 |
| `/api/settings/models` | 0.7–0.8 s | provider 셋에 모델 목록을 묻는다. 지금도 역할 탭 첫 진입에 한 번이지만, 문서를 다시 로드하면 다시 묻는다 |

같은 원인으로 이미 받은 두 결함(사용자 2026-10-11)도 여기서 닫는다. (1) 사이드바로 화면을 옮기면 사이드바 아래 한도 패널이 접히고 스크롤을 잃는다. 문서 새로고침이 원인이며 2절로 사라진다. (2) Task 로그에서 줄을 펼친 채 두면 다음 갱신 때 로그 스크롤이 맨 위로 튄다 (4절).

## 1. 모델별 사용량 표 (`model_usage`)

```sql
CREATE TABLE IF NOT EXISTS model_usage (
  id TEXT PRIMARY KEY, responses INTEGER NOT NULL, input INTEGER NOT NULL,
  cached INTEGER NOT NULL, output INTEGER NOT NULL);
```

- `id`·`responses`·`input`·`cached`·`output`의 뜻은 지금 `ModelUsage` 쿼리의 `targets`와 같다 (`기록 전` 포함, §17.11-5·§17.15-5). 화면과 `/api/usage?by=model` 응답은 바뀌지 않는다.
- 갱신: `events`의 `AFTER INSERT` 트리거 하나(`model_usage_add`, `WHEN NEW.kind IN ('model_response','note')`)가 새 행의 payload 하나로 같은 세 갈래(응답 본문 · 그 event의 `Tried` · note의 `provider_tried`)를 만들어 `INSERT … SELECT … WHERE true ON CONFLICT(id) DO UPDATE SET responses=responses+excluded.responses, …`로 더한다. 트리거라서 `AppendEvent`와 `actions.go`의 직접 INSERT를 모두 잡고, event와 같은 트랜잭션이다. SQLite 트리거 본문에는 `WITH`를 쓸 수 없으니 갈래는 `FROM (… UNION ALL …)` 부분 질의로 쓴다. 트리거(`model_usage.go`)와 백필(지금의 전체 집계 쿼리, `model_usage.go`)의 식이 같은지는 `TestStoreModelUsageTable`이 지킨다. 운영 세션이 modernc SQLite에서 이 형태(트리거 본문의 `json_each` 부분 질의 + `WHERE true` + `ON CONFLICT`)가 `TestStoreModelUsage`의 표본과 같은 결과를 내는 것을 확인했다 (2026-10-11).
- 표는 `schema.sql`에 둔다. 트리거는 `schema.sql`에 두지 않고, `Open`이 schema 적용 뒤 `ensureModelUsage`(`model_usage.go`) 한 번으로 만든다: `BEGIN IMMEDIATE` 트랜잭션 안에서 트리거 `model_usage_add`가 `sqlite_master`에 있으면 아무것도 하지 않고, 없으면 `DELETE FROM model_usage` → 지금의 전체 집계 쿼리로 `INSERT INTO model_usage SELECT …` → `CREATE TRIGGER`를 하고 commit한다. **트리거가 곧 백필 완료 표시다.** 백필 중 중단되면 트리거도 함께 되돌려져 다음 `Open`이 처음부터 다시 하고, UI와 엔진이 동시에 열면 쓰기 잠금으로 한쪽만 채우며 그동안 event INSERT는 잠금을 기다린다. SQLite의 DDL은 트랜잭션 안에서 함께 되돌려진다.
- `ModelUsage`는 `SELECT id,responses,input,cached,output FROM model_usage ORDER BY id`가 된다.
- `events` payload를 바꾸는 곳은 `ReplaceRequestPayloads`(`model_request`만)뿐이라 표를 다시 맞출 일이 없다.
- 문서: DESIGN §5 schema 블록(`05-storage.md`, `TestSchemaMatchesDesign`)에 표를, 같은 파일 3행의 migration 예외 목록에 "`model_usage_add` 트리거가 없으면 한 트랜잭션에서 표를 다시 채우고 트리거를 만든다"를 더하고, §17.11-5의 "모델별은 `store.ModelUsage`로 …" 문장에 "`model_usage` 표(events 트리거로 누적)"를 더한다. §3.1 `sqlite_tables` 상한 9 → 10.

## 5. Task (Goal `model-usage-fast`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`model-usage-table` — 모델별 사용량을 미리 합친 표에서 읽기** (약 80줄) — 1절. 완료 조건 테스트: `TestStoreModelUsageTable`(`model_response`·`Tried`·note `provider_tried`·`Tried` null·`기록 전` event를 `AppendEvent`와 Task action note 경로로 넣은 뒤 `ModelUsage`가 전체 집계 쿼리 결과와 같다), `TestStoreModelUsageBackfill`(트리거 없이 표만 있고 일부만 채운 DB — 중단된 백필 — 를 `Open`하면 표가 전체 집계와 같고, 두 번째 `Open`은 값을 두 배로 만들지 않으며, 같은 파일을 두 goroutine이 동시에 `Open`해도 같다), 기존 `TestStoreModelUsage*`·`TestConsoleUsageByModel` 통과, `TestSchemaMatchesDesign`. 변경 허용 경로: `core/store/schema.sql`·`store.go`·`model_usage.go`, 그 테스트, `docs/core/design/05-storage.md`, `docs/core/design/17-11-console.md`(§17.11-5 문장만), `theora.budget.json`. touches: `core/store/schema.sql`, `core/store/store.go`, `core/store/model_usage.go`, `docs/core/design/05-storage.md`, `docs/core/design/17-11-console.md`.
   brief — 왜: 모델별 탭이 열 때마다 events 전체 JSON을 다시 읽어 1.5 s 걸리고 event가 쌓일수록 느려진다. 무엇을: 모델별 합계를 `model_usage` 표에 누적하고 화면은 그 표를 읽는다. 어떻게: events INSERT 트리거로 같은 트랜잭션에서 더하고, 표가 처음 생길 때 한 번 전체를 다시 합친다.

이 Goal은 다른 Goal에 의존하지 않는다.
