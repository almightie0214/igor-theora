# Phase 2 2차 (DESIGN §17.1~17.6) 운영 증거

[OPERATOR-BRIEF](../OPERATOR-BRIEF.md)에 따라 운영 세션이 2026-10-06 16:40~21:50 (KST) Windows에서 `theora run`으로 §17.1~17.5를 Goal 다섯 개(+ 사용자 요청 Goal 하나)로 끝까지 가져간 기록이다. 토큰·계정 id는 넣지 않았다.

## 환경

- 저장소 `I:\project\igor-theora`, 통합 브랜치 `core/p2` (upstream `origin/core/p2`, 병합마다 자동 push §16.7-1).
- 역할: implementer·reviewer(·maestro) 모두 Codex `gpt-6.1-sol` effort high. 19:07부터 `service_tier: "priority"`(fast).
- `limits`: `max_parallel_tasks` 4, `max_attempts` 3, `max_fix_rounds` 3, `max_total_tokens` 1,000,000. `max_input_chars`는 18:09에 지웠다 (§17.1).
- 운영 바이너리 교체 4회: 18:09 `f0142aa4`(§17.1), 19:07 `b0506cd6`(+§17.2, fast-tier), 20:11 `0610dd35`(+§17.3, §17.4), 21:37 `14761eab`(+§17.5, 감독 부모). 각 교체 전 그 head에서 `theora gate` exit 0.

## 결과 요약

| Goal | DESIGN | Task | attempt | 비고 |
| --- | --- | --- | --- | --- |
| [`p2-input-cap`](../goals/p2-input-cap.json) | §17.1 | codex-catalog, context-tokens | 1, 1 | context-tokens는 round 3 (복잡도 16, gofmt) |
| [`p2-restart`](../goals/p2-restart.json) | §17.2 | continued-budget, conversation-events, restart-implement, restart-stages | 1, 1, **2**, 1 | restart-implement a1 `budget_exhausted` (아래 "드러난 문제" 1) |
| [`p2-fast-tier`](../goals/p2-fast-tier.json) | §8.2·§8.3 (사용자 요청) | service-tier | 1 | |
| [`p2-ui-writes`](../goals/p2-ui-writes.json) | §17.3 | store-actions, ui-post | 1, 1 | store-actions는 바이너리 교체로 중단 → §17.2로 이어 감 |
| [`p2-compaction`](../goals/p2-compaction.json) | §17.4 | provider-fields, read-tools, compaction-plan, stub-read-output, compaction-run | 1 ×5 | read-tools `needs_input` 1회 (허용 경로 누락, 세션 실수) |
| [`p2-maestro`](../goals/p2-maestro.json) | §17.5 | maestro-store, maestro-role, maestro-engine, maestro-tell, maestro-once-rebuild, maestro-parent | 1 ×6 | maestro-tell round 3 |

Task 20개 전부 `done`. 실패로 끝난 run(모두 같은 attempt 안에서 회복되었거나 attempt 1회 소모): `gate_failed` 5, `review_rejected` 5, `budget_exhausted` 1, `needs_input` 1, `provider_unavailable` 1, `interrupted` 2(운영자 재시작).

최종 `theora gate` (head `14761eab`, `.theora/gate-p2-second-final.log`):

```text
gate exit=0
ok  github.com/almightie0214/igor-theora/cmd/structurecheck   14.312s
ok  github.com/almightie0214/igor-theora/cmd/theora           33.166s
ok  github.com/almightie0214/igor-theora/core/agent           12.864s
ok  github.com/almightie0214/igor-theora/core/claude           0.636s
ok  github.com/almightie0214/igor-theora/core/codex            1.727s
ok  github.com/almightie0214/igor-theora/core/config           0.723s
ok  github.com/almightie0214/igor-theora/core/engine         134.325s
ok  github.com/almightie0214/igor-theora/core/gate            14.332s
ok  github.com/almightie0214/igor-theora/core/gitops          45.859s
ok  github.com/almightie0214/igor-theora/core/graph            0.308s
ok  github.com/almightie0214/igor-theora/core/policy           1.674s
ok  github.com/almightie0214/igor-theora/core/store           12.902s
ok  github.com/almightie0214/igor-theora/internal/structurecheck 0.589s
structurecheck: "hard_findings":0
```

## status (21:45 KST)

```text
ID STATUS ATTEMPT STAGE BLOCKED_REASON MERGED_COMMIT
p2-compaction done - - - -
p2-compaction/compaction-plan done 1 - - "e341e7318208d2a4c2241a95a3d1cda600242344"
p2-compaction/compaction-run done 1 - - "0610dd35154bdca67c314297f44211bf6fcb4ed4"
p2-compaction/provider-fields done 1 - - "cfe7ada31783e02b992d038abbbf5c61cf3560c9"
p2-compaction/read-tools done 1 - - "4eab4dbf6dcdbb8ba69314b59f888fdbdc00c1b6"
p2-compaction/stub-read-output done 1 - - "3bd5cb8f4168a7f66c63c1613a30a3d6fb76ce17"
p2-fast-tier done - - - -
p2-fast-tier/service-tier done 1 - - "b0506cd63e5c8b8eccdb1ea165339097413476b0"
p2-input-cap done - - - -
p2-input-cap/codex-catalog done 1 - - "5b37dcdc6720c80dfb1c16ea23f1a77cec82deca"
p2-input-cap/context-tokens done 1 - - "d342935dbbbb84a29a6451507333ad6bb27a9d71"
p2-maestro done - - - -
p2-maestro/maestro-engine done 1 - - "8b9c8202888fdaae0af7758eebba7cd1b61ef28a"
p2-maestro/maestro-once-rebuild done 1 - - "66828bcc18b8d4aeb5bb40061a296586b1b207d0"
p2-maestro/maestro-parent done 1 - - "14761eab4fb2023d100fb793e9ee903cccbc6bdc"
p2-maestro/maestro-role done 1 - - "7460783f92b2b3f50c459395e0702e55c719ece1"
p2-maestro/maestro-store done 1 - - "818c080b3bf6aa350a73732b608e84d42e59445b"
p2-maestro/maestro-tell done 1 - - "fb97ce428932ba8d8e59422d73d6487ae34aa2a4"
p2-restart done - - - -
p2-restart/continued-budget done 1 - - "4a878bba20ca5b92949adddd85ef73e217a9917c"
p2-restart/conversation-events done 1 - - "f0142aa4daa6bfc50deb3ac057e75be868c7ecff"
p2-restart/restart-implement done 2 - - "c3acb4aec9571a72a79aa6eaf2ec1793ba5811a9"
p2-restart/restart-stages done 1 - - "e9ca6075004b4576a939ba88cddab91934084990"
p2-ui-writes done - - - -
p2-ui-writes/store-actions done 1 - - "0663d03b11d9b9d43b64a9c78f5c0812e578234d"
p2-ui-writes/ui-post done 1 - - "a65787543979db6514f7385f21f04a6b2b0fc839"
```

## 사용량 (`theora usage <goal>` 원문)

```text
p2-input-cap   TOTAL  20 runs  2 failed  INPUT 10972578  CACHED 10458368  OUTPUT 23139
p2-restart     TOTAL  34 runs  2 failed  INPUT 38467395  CACHED 36514944  OUTPUT 98423
p2-fast-tier   TOTAL   8 runs  1 failed  INPUT  3765924  CACHED  3578880  OUTPUT  7242
p2-ui-writes   TOTAL  13 runs  0 failed  INPUT 11702557  CACHED 11312000  OUTPUT 29436
p2-compaction  TOTAL  45 runs  4 failed  INPUT 27804982  CACHED 26686336  OUTPUT 82092
p2-maestro     TOTAL  53 runs  4 failed  INPUT 26942961  CACHED 25717504  OUTPUT 161019
```

Task별 행은 `.theora/p2-second-usage.txt`. 캐시 적중은 Goal마다 95~96%다.

## 사용 확인

- **live** (`THEORA_LIVE=1 go test ./core/codex -run 'TestLiveCodexAdmission|TestLiveSmoke' -v`, `.theora/live-p2-second.log`): 300K `completed` Usage.Input 321,724 · 600K `completed` 645,124 · 900K `failed` "Your input exceeds the context window of this model…" · `TestLiveSmoke`·`TestLiveSmokeXAI` PASS.
- **감독 부모** (21:37 시작): 부모 pid 52936이 `theora.exe run --child --project …`(pid 53504)를 띄웠고 `run.lock`은 53504. `runs` 정의에 `'maestro'`가 생겼고 행 525개가 그대로다 (재구성 전 DB는 `.theora/backup/`). `status` 끝에 `MAESTRO` 절이 보인다. 닫히지 않은 blocked Task가 없어 Maestro run은 시작되지 않았다.
- **UI** (`theora ui`, 브라우저 `http://127.0.0.1:7470/`): 표 전체, `Run: running 53504`. 브라우저 fetch로 `POST /task/retry`·`/task/answer`(done Task) → 409 `task transition not allowed: done -> ready (…)`, 빈 task → 400, `GET /task/retry` → 405 `Allow: POST`. curl로 `Origin: http://evil.example`·`Origin: null` → 403, Origin 없음 → 409. 첫 화면은 `/status`가 1.1GB DB에서 몇 초 걸려 빈 표로 시작한다 (`.theora/evidence/ui-first-load.jpg`).
- **§17.2 실운영 재개** (19:07 바이너리 교체): `p2-ui-writes/store-actions`의 implement run 416이 `interrupted`로 닫히고 새 run 417이 같은 attempt·round에서 events의 대화 44항목 + `# Restart`로 시작했다. 첫 요청은 캐시가 식어 비캐시 61,933(예산 제외), 둘째 요청부터 61,824/61,985 적중. 이 Task는 그 attempt로 done.

## §17.1 측정 (변경 전후)

implement run만, 운영 바이너리 기간으로 나눴다 (`.theora/p2-second-measure.txt`). "통째 놓침" = Input > 30k이고 CachedInput < 20%인 요청.

| 운영 바이너리 | runs | `budget_exhausted` | run당 비캐시 입력 p50 / 평균 / 최대 | run당 요청 | 통째 놓침 |
| --- | ---: | ---: | --- | ---: | ---: |
| §17.1 이전 (그때까지의 모든 implement run) | 91 | 10 | 79,443 / 772,753 / 4,095,742 | 34.1 | 35 |
| §17.1 상한 (18:09~20:11) | 16 | 0 | 97,108 / 95,969 / 131,081 | 53.2 | 5 |
| §17.4 compaction·병렬 호출 (20:11~) | 7 | 0 | 102,893 / 80,014 / 127,890 | 33.3 | 1 |

이전 기간은 성격이 다른 Goal이 섞여 있어 같은 조건의 비교는 아니다. 그래도 평균과 최대를 끌어올린 꼬리(수백만 토큰 run)가 사라졌고, 그 원인은 아래 1이다. 이후 기간의 통째 놓침은 재시작 뒤 첫 요청(예산 제외)이다. 이 기간에 compaction은 한 번도 실행되지 않았다 (최대 문맥 약 12만 토큰 < 수위 436,000).

## 개입 기록 (KST)

- 16:45 §17.1 "구현 전 live 확인"을 scratch probe로 수행 (카탈로그 `gpt-6.1-sol` 272,000/872,000, 919,513 토큰 수용, 약 968K는 HTTP 200 `response.failed` `context_length_exceeded`). DESIGN §17.1·§17.4·카탈로그 `client_version` 반영 → `a1ca8e08`. gate exit 0.
- 17:10 `p2-input-cap` 등록, `theora run` 시작. §17.2~17.5 Goal 초안 커밋 `132011d2`.
- 17:40 context-tokens gate 실패 2회(`dispatch` 복잡도 16, `core/engine/types.go` gofmt) → 이후 Goal 초안에 gofmt·structurecheck 확인 지시 추가 `50983715`.
- 18:00 `p2-input-cap` done → gate exit 0 → `p2-restart` 등록.
- 18:08 restart-implement a1 `budget_exhausted` 분석(아래 1) → run 중지, `max_input_chars` 삭제(백업 `theora.json.bak-pre-17.1`), `f0142aa4` 바이너리로 재시작. 진행 중 attempt 2(3분)는 reset.
- 18:50 사용자 요청으로 fast 등급 실측(`priority` 수용·약 1.7배, `fast` 400) → Goal `p2-fast-tier` 등록 `c4b66b59`.
- 18:56 `p2-restart` done → gate exit 0 → `p2-ui-writes` 등록.
- 19:07 `b0506cd6` 바이너리, `roles.*.service_tier = "priority"`, 재시작 (§17.2 실운영 재개 확인).
- 19:35 `p2-ui-writes` done → gate exit 0 → `p2-compaction` 등록.
- 19:38 read-tools `needs_input` (schema.go의 기본값 문구가 허용 경로 밖) → goal 파일 허용 경로 보완, `goal update`, `task answer` "그렇게 하라…" → `5c715640` 커밋. 같은 실수를 막으려 `p2-maestro`의 maestro-engine에 `cmd/theora/run.go` 허용 경로 추가 `acc759fe`.
- 20:10 `p2-compaction` done → gate exit 0 → 대체된 옛 Goal `p2-first`·`p2-fix-1`·`p2-fix-2`를 `goal close` (Maestro가 이들의 blocked Task에 자동 run을 걸지 않도록) → `0610dd35` 바이너리로 재시작 → `p2-maestro` 등록.
- 21:15 maestro-tell 리뷰가 `compaction_failed`를 tell 실패 상한에 넣게 고침 → DESIGN §17.5 두 목록에 `compaction_failed` 추가 `2adfb0d5` (gate exit 0).
- 21:33 `p2-maestro` done → gate exit 0 → DB 백업 → `14761eab` 바이너리, `roles.maestro`(gpt-6.1-sol high priority) 추가, 감독 부모로 재시작 → UI·live 확인.

## 세션이 내린 결정

- §17 순서를 Goal 단위로 지켰다: Goal의 `deps`는 Goal을 넘지 못하므로 앞 Goal이 전부 done이고 gate exit 0일 때 다음 Goal을 등록했다.
- 카탈로그 `client_version`은 DESIGN에 값이 없어 legacy-core의 `0.159.0`을 썼다.
- 운영 바이너리를 Goal 경계가 아니라 18:09에 바꿨다: 옛 축약이 prefix cache를 깨는 비용이 attempt 하나를 소진시키는 것이 확인되어, 진행 중 attempt 3분을 버리는 편이 쌌다.
- §17.1 뒤 `context_tokens` 오버라이드를 설정에 넣지 않았다 (§17.1이 "변경 뒤 첫 Goal" 측정을 요구한다).
- fast는 역할별 설정 키(`roles.<role>.service_tier`)로 넣었다. engine을 거치지 않는 provider 전역 우회는 택하지 않았다.
- `roles.maestro`에도 `service_tier: "priority"`를 넣었다 (사용자의 "6.1 sol high fast" 요청을 세 역할에 같게 적용).

## 드러난 제품 문제

1. **§7.5 축약이 요청마다 prefix cache를 통째로 깼다.** restart-implement a1(옛 바이너리, 상한 400,000자): 요청 138회의 비캐시 입력 1,018,794 중 865,814(85%)가 요청 8개에서 나왔다. 그 8개는 직전 요청과 처음 달라진 item이 2~14번째였다 (가장 오래된 `function_call_output`을 `[elided]`로 바꿈) → 캐시 3,456/약 110,000. §17.4의 "축약 요청 캐시 적중 0.952"는 요청 단위 평균이라 이 비용을 가렸다. §17.1의 큰 상한과 §17.4의 append-only 원칙이 해법이며, 그 뒤 implement run에서 `budget_exhausted`는 0이다.
2. **`status`의 `MAESTRO` 절이 재시작한 적 없는 `last_restart`를 `{"at":"0001-01-01T00:00:00Z","reason":""}`로 보인다.** null이어야 한다 (후속 수정 후보).
3. **xai만 쓰는 설정은 `roles.maestro`를 따로 적어야 한다.** maestro 역할의 기본값이 codex라 implementer·reviewer가 xai여도 codex 자격을 요구한다 (§17.5 "기본값은 다른 역할과 같다"를 기본 설정값으로 읽은 구현).
4. **UI 첫 화면이 몇 초 비어 있다.** 1.1GB `core.sqlite3`에서 `/status`가 느리다.
5. 세션의 Goal 작성 실수 1건(read-tools 허용 경로에 `schema.go` 누락)과 implementer의 반복 실수(복잡도·gofmt·금지 import·정책 밖 동시성 원시)는 모두 fix round에서 풀렸다.

## 사용자 몫으로 남은 것

- `core/p2` → `main` PR 병합.
- 감독 부모 코드가 바뀌면 사람이 `theora run`을 재시작한다 (§17.5). 지금 운영 중인 부모는 `3cce5fad`이다 (아래 후속 운영).

## 후속 운영: §17.6과 운영 결함 수정 (2026-10-06 23:45 ~ 10-07 01:45 KST)

PR #490(위 내용과 리뷰 수정, PASS 뒤 사용자 병합 `5691bd45`) 다음에 #491(역할 계약·Goal `p2-second-fix-1`)과 §17.6 설계(`docs/p2-request-refs`)를 core/p2에 합치고 아래 Goal을 돌렸다. 운영 바이너리는 23:45 `71af89c3`, 01:40 `3cce5fad`(감독 부모 포함 재시작). 각 시작 전 DB 백업 `.theora/backup/core.sqlite3.pre-fix1-refs-20261006`(+wal/shm), `.theora/backup/core.sqlite3.pre-compact-20261007`.

| Goal | DESIGN | Task | attempt | 비고 |
| --- | --- | --- | --- | --- |
| [`p2-second-fix-1`](../goals/p2-second-fix-1.json) | §5, §17.5 설정 | maestro-role-default, status-indexes | 1, 1 | run-state-null은 #490 수정(`a1fb5c81`)에 이미 들어 있어 등록 전에 뺐다. status-indexes는 round 2 |
| [`p2-second-fix-2`](../goals/p2-second-fix-2.json) | §11 | config-error-order | 1 | 아래 "드러난 문제" 6 |
| `config-role-order` (Maestro가 등록) | §11 | role-order | 1 | 같은 flake를 events-compact의 질문에서 본 Maestro가 별도로 등록. 고정 순서 회귀 테스트를 더해 병합 (`60c43a6c`) |
| [`p2-request-refs`](../goals/p2-request-refs.json) | §17.6 | request-assemble, run-full-output, request-refs-emit, events-compact | 1 ×4 | events-compact `needs_input` 3회 (아래) |
| [`p2-budget-caps`](../goals/p2-budget-caps.json) | §3.1 | package-cap | 1 | 사용자 결정: 분할 대신 상한 |

최종 `theora gate` (head `3cce5fad`, `.theora/gate-p2-second-close.log`):

```text
gate_exit=0
ok  github.com/almightie0214/igor-theora/cmd/structurecheck   19.399s
ok  github.com/almightie0214/igor-theora/cmd/theora           40.597s
ok  github.com/almightie0214/igor-theora/core/agent           22.665s
ok  github.com/almightie0214/igor-theora/core/claude           0.677s
ok  github.com/almightie0214/igor-theora/core/codex            1.872s
ok  github.com/almightie0214/igor-theora/core/config           0.928s
ok  github.com/almightie0214/igor-theora/core/engine         129.669s
ok  github.com/almightie0214/igor-theora/core/gate            14.476s
ok  github.com/almightie0214/igor-theora/core/gitops          38.219s
ok  github.com/almightie0214/igor-theora/core/graph            0.276s
ok  github.com/almightie0214/igor-theora/core/policy           1.755s
ok  github.com/almightie0214/igor-theora/core/store           12.610s
ok  github.com/almightie0214/igor-theora/internal/structurecheck 0.719s
"hard_findings":0,"blocking_findings":0
```

production logical lines (3cce5fad): cmd/theora 1,551 / 1,700, core/engine 2,990 / 3,500, core/agent 2,904 / 3,500, core 합계 10,741 / 15,000.

### status (01:45 KST, 이번 Goal만)

```text
p2-budget-caps done - - - -
p2-budget-caps/package-cap done 1 - - "3cce5fadf8a1564a2ab12c74687be335f4c6ea3a"
p2-request-refs done - - - -
p2-request-refs/events-compact done 1 - - "e7dd4cbfdfccbb55561e566147887be6ce56c49a"
p2-request-refs/request-assemble done 1 - - "f9b86d5021d6b6aab0589f2a739fbde8261f1094"
p2-request-refs/request-refs-emit done 1 - - "494ff470e19a184779c08e957abbae439305588d"
p2-request-refs/run-full-output done 1 - - "8dba918bfa108cf2e69aad7265298568c3384925"
p2-second-fix-1 done - - - -
p2-second-fix-1/maestro-role-default done 1 - - "eea1f41f0e3735d5e6ae23edec04991d0f425e4f"
p2-second-fix-1/status-indexes done 1 - - "9c8d136c9d9e9fec5e5ab9cf85bd24d3b9d45d81"
p2-second-fix-2 done - - - -
p2-second-fix-2/config-error-order done 1 - - "a088b9b125934047a4f5d7099c7eb27b161b1081"
config-role-order done - - - -
config-role-order/role-order done 1 - - "60c43a6c9341049dd5ce199371d86791d819bed3"
MAESTRO
binary_revision: "3cce5fadf8a1564a2ab12c74687be335f4c6ea3a"
parent: {"restarts":0,"last_exit":0,"binary_revision":"3cce5fadf8a1564a2ab12c74687be335f4c6ea3a"}
```

`run.state`의 `last_restart`는 재시작 전 `null`이다 (위 "드러난 문제" 2 해결 확인).

### 사용량

```text
p2-second-fix-1 TOTAL 17 runs 1 failed  INPUT  1067289 CACHED   931584 OUTPUT  10323
p2-second-fix-2 TOTAL  9 runs 0 failed  INPUT   339921 CACHED   267648 OUTPUT   4141
p2-request-refs TOTAL 56 runs 6 failed  INPUT 16655886 CACHED 15716352 OUTPUT 148627
p2-budget-caps  TOTAL  7 runs 0 failed  INPUT   224524 CACHED   188288 OUTPUT   2340
config-role-order TOTAL 6 runs 0 failed INPUT  321140 CACHED   245376 OUTPUT   5192
```

### `theora events compact` (§17.6-2)

run을 멈추고(`run.lock` 없음) 백업 뒤 01:38에 실행 (`.theora/events-compact-20261007.log`, stderr 0줄):

```text
changed runs: 203, skipped runs: 417, failed runs: 0, file bytes: 1161003008 -> 81813504
```

1.16 GB → 81.8 MB (7.0%), 1분 47초. 다시 실행하면 `changed runs: 0, skipped runs: 620, failed runs: 0`. 변환 뒤 `theora usage`·`theora log`(restart-implement 1,268줄)가 그대로 읽히고, `theora status`는 0.35초다 (§17.5 운영 때 2.99초. status-indexes 인덱스와 DB 크기 둘 다의 효과).

### 개입 기록 (KST)

- 22:40 #491 병합(`1631c7b3`), `docs/p2-request-refs` 병합(`6ba8accb`, gate exit 0) → 사용자가 리뷰 수정과 PASS 뒤 #490 병합.
- 23:45 `p2-second-fix-1`에서 이미 고쳐진 run-state-null 제거(`71af89c3`, gate exit 0) → DB 백업 → 바이너리 `71af89c3` → `p2-second-fix-1`·`p2-request-refs` 등록, `theora run` 시작.
- 00:31 events-compact `needs_input`: cmd/theora 1,493/1,500·core/engine 2,995/3,000이라 새 명령을 넣을 수 없다 → Maestro가 "DESIGN §3 변경은 권한 밖"으로 `escalate`.
- 00:38 gate가 core/p2 head에서 `TestServiceTierConfig/implementer/xai/priority`로 실패 (아래 6) → Goal `p2-second-fix-2` 등록 (`a1359701`).
- 00:41 events-compact 답: cmd/theora 상한 1,700, 변환은 core/agent, 순회는 core/store, engine에는 얇은 수출 함수 (`task answer` + `goal update`). `goal update`는 touches 변경을 거부해 touches를 등록본대로 되돌렸다 (`4efacce5`).
- 00:44~ 다른 세션의 DESIGN·TASKS 미커밋 수정으로 main checkout이 더러워 config-error-order 병합이 `main_checkout_dirty` 대기 → 사용자가 정리한 뒤 병합.
- 00:52·01:11 events-compact가 같은 flake로 gate 실패 뒤 `needs_input` 2회 → Maestro가 답 (첫 번째에 `config-role-order` Goal을 별도로 등록). flake 수정이 base에 들어온 뒤 통과.
- 01:15 사용자 결정 "base를 억지로 줄이거나 나누기보다 상한을 올린다" → Goal `p2-budget-caps`(core/<pkg> 3,500) 등록 (`0b01fc70`).
- 01:36 모든 Task done → run 정지 → DB 백업 → `3cce5fad` 바이너리 → `events compact` → gate exit 0 → `theora run` 재시작 (부모·자식 `3cce5fad`).

### 세션이 내린 결정

- events-compact: cmd/theora 상한을 §17.5 전례대로 Task 안에서 올렸다 (1,500 → 1,700). core/<pkg>는 사용자 결정으로 별도 Goal에서 3,000 → 3,500.
- flake는 events-compact에 허용 경로를 넓히지 않고 별도 Goal로 고쳤다 (Maestro도 같은 판단으로 별도 Goal을 등록해 둘 다 병합됐다. 결과는 같은 고정 순서다).

### 드러난 제품 문제 (이어서)

6. **역할 검증 순서가 비결정적이었다.** maestro-role-default가 `roles.maestro`에 implementer 값을 물려주자, `validateRoles`의 map 순회 때문에 implementer와 maestro 중 어느 오류가 먼저 나올지 바뀌어 `TestServiceTierConfig`가 약 1/6로 실패했다. 이 Task의 gate는 통과했고, 병합 뒤 다른 Task들의 gate를 확률적으로 깼다. 고정 순서로 고쳤다.
7. **Maestro가 운영 세션이 이미 등록한 수정 Goal과 같은 Goal을 다시 등록했다.** 등록 전에 열린 Goal·최근 병합을 보지 않는다. 결과는 무해했지만 중복 비용(6 runs, 비캐시 입력 75,764)이 났다.
8. **코드 예산이 꽉 찬 상태가 Task 중간에 드러난다.** Goal spec을 쓸 때 대상 패키지의 남은 줄 수를 보지 않으면 implementer가 `needs_input`으로 멈춘다. 패키지 구조의 전제 설계는 사용자 결정으로 뒤로 미뤘다.
