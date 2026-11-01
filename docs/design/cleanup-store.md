기준: origin/main `dfc9f2193`. 줄 번호는 이 판본 기준이다(store 파일은 96dc4b6a5와 같다). 정본 결정: B7·B9·B12·B15·B16·B18·B20.

## §0 결과 (Goal b 완료 시 main에서 성립)

- 모델 호출·판정 호출 하나가 `usage` 행 하나다. `theora usage`·콘솔 사용량·사용량 분석·캐시 통계·retro attempts·판정기 월 상한이 모두 `usage` SQL로 계산된다. `runs.*_tokens`·`runs.cache`·`model_usage`·`judge_usage`·홈 `jev_spend`와 그 trigger 3개는 없다.
- 판정기 월 상한은 한 곳(cmd Jev admit)에서 "등록 프로젝트 DB마다 `usage` SUM 한 번"으로 판정한다. 엔진의 별도 상한·홈 원장·파일 잠금·import는 없다.
- 결정·advisor 질문·advisor 요청·사람 질문·답 대기·실패 선택이 각자 표에 있고, store·engine은 이 상태를 events note JSON에서 읽지 않는다. events는 실행 로그다.
- `task_inputs`가 tell·답·redirect의 유일한 정본이다. `operator_message`·`task_chat_answer` note와 `task_inputs_add` trigger는 없다.
- Open = `schema.sql` 적용 + `user_version` 확인(1이 아니면 거부) + `PRAGMA optimize`. 읽기 전용 Open은 `user_version` 확인만 한다.

## §1 SQL

### 1-1. schema.sql에 더하는 문 (b3: usage, b6a/b6b: 도메인 표)

```sql
-- b3. 호출 1건 = 1행. NULL = provider가 주지 않음(Known=false) 또는 해당 없음.
CREATE TABLE IF NOT EXISTS usage (
  id INTEGER PRIMARY KEY,
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('response','tried','refresh','judge')),
  run_id INTEGER REFERENCES runs(id),
  owner_run INTEGER REFERENCES runs(id),          -- parent_run을 따라 올라간 root run
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,   -- owner_run의 Task(판정기는 호출자가 준 값)
  stage TEXT NOT NULL,                            -- run_id의 stage, 판정기는 purpose
  provider TEXT, account TEXT, model TEXT, effort TEXT, tier TEXT, status TEXT,
  input INTEGER, cached_input INTEGER, output INTEGER,
  cache_write_5m INTEGER, cache_write_1h INTEGER,
  cache_result TEXT,                              -- Cache.Result(비어 있으면 NULL)
  cache_kept INTEGER NOT NULL DEFAULT 0 CHECK (cache_kept IN (0,1)),
  prev_input INTEGER,                             -- 판정된 응답이고 PrevInputKnown일 때만
  estimated_usd REAL CHECK (estimated_usd >= 0),  -- Jev 판정 행만
  CHECK ((run_id IS NULL) = (owner_run IS NULL)),
  CHECK (kind = 'judge' OR run_id IS NOT NULL));
CREATE INDEX IF NOT EXISTS usage_at ON usage(at);
CREATE INDEX IF NOT EXISTS usage_run ON usage(run_id);
CREATE INDEX IF NOT EXISTS usage_task ON usage(goal_id, task_id);
CREATE INDEX IF NOT EXISTS usage_judge_at ON usage(at) WHERE kind = 'judge';

-- b6a. D 번호 = decisions.id
CREATE TABLE IF NOT EXISTS decisions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id INTEGER NOT NULL REFERENCES runs(id),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  call_id TEXT NOT NULL, situation TEXT NOT NULL, choice TEXT NOT NULL, reason TEXT NOT NULL,
  paths TEXT NOT NULL DEFAULT '[]',
  source_decision INTEGER REFERENCES decisions(id),
  source_input INTEGER REFERENCES task_inputs(id),
  at TEXT NOT NULL,
  UNIQUE (run_id, call_id),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE INDEX IF NOT EXISTS decisions_task ON decisions(goal_id, task_id, id);
CREATE TABLE IF NOT EXISTS advisor_questions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id INTEGER NOT NULL REFERENCES runs(id),     -- 묻는 implement run
  call_id TEXT NOT NULL, question TEXT NOT NULL, context TEXT NOT NULL DEFAULT '',
  source_decision INTEGER REFERENCES decisions(id),
  at TEXT NOT NULL,
  UNIQUE (run_id, call_id));
CREATE TABLE IF NOT EXISTS advisor_requests (       -- advisor 자식 run 1개 = 1행. 결과는 runs.result
  run_id INTEGER PRIMARY KEY REFERENCES runs(id),   -- 부모는 runs.parent_run
  decision_id INTEGER REFERENCES decisions(id),
  question_id INTEGER REFERENCES advisor_questions(id),
  advice_run INTEGER REFERENCES runs(id),           -- 실패 선택: 실패한 실행 root run
  CHECK ((decision_id IS NOT NULL) + (question_id IS NOT NULL) + (advice_run IS NOT NULL) = 1));
CREATE INDEX IF NOT EXISTS advisor_requests_decision ON advisor_requests(decision_id);
CREATE INDEX IF NOT EXISTS advisor_requests_question ON advisor_requests(question_id);
CREATE TABLE IF NOT EXISTS human_questions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  advisor_run INTEGER NOT NULL UNIQUE REFERENCES runs(id),  -- verdict=human인 advisor run
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  summary TEXT NOT NULL, instruction TEXT NOT NULL, reason TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT '',
  at TEXT NOT NULL,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE INDEX IF NOT EXISTS human_questions_task ON human_questions(goal_id, task_id, id);
-- task_inputs (B12): source_event·maestro_run 삭제, source_turn 추가, FK 대상 교체
CREATE TABLE IF NOT EXISTS task_inputs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('tell','advisor_answer','redirect','human_answer')),
  body TEXT NOT NULL, created_at TEXT NOT NULL,
  source_turn INTEGER REFERENCES design_turns(id),      -- 설계 대화가 접수한 답
  source_decision INTEGER REFERENCES decisions(id),
  source_question INTEGER REFERENCES human_questions(id),
  source_run INTEGER REFERENCES runs(id),
  delivered_run INTEGER REFERENCES runs(id),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE INDEX IF NOT EXISTS task_inputs_task ON task_inputs(goal_id, task_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS task_inputs_answer ON task_inputs(source_question) WHERE kind = 'human_answer';
CREATE UNIQUE INDEX IF NOT EXISTS task_inputs_advisor ON task_inputs(source_run) WHERE kind IN ('advisor_answer','redirect');
-- design_turns.task_question_seq: REFERENCES events(seq) → REFERENCES human_questions(id) (열 이름은 유지)

-- b6b
CREATE TABLE IF NOT EXISTS answer_waits (
  question_id INTEGER PRIMARY KEY REFERENCES human_questions(id),
  run_id INTEGER NOT NULL REFERENCES runs(id),        -- 기다리는 run
  started_at TEXT NOT NULL, deadline TEXT NOT NULL CHECK (deadline > started_at),
  ended_at TEXT);                                     -- 그 run에 Task 입력이 전달되면 채움
CREATE TABLE IF NOT EXISTS attempt_advice (
  run_id INTEGER PRIMARY KEY REFERENCES runs(id),     -- 실패한 실행 root run
  definition_hash TEXT NOT NULL,
  command_generation INTEGER NOT NULL CHECK (command_generation >= 0),
  answer_input INTEGER REFERENCES task_inputs(id),    -- 실패 질문에 대한 사람 답
  at TEXT NOT NULL,
  applied_decision INTEGER REFERENCES decisions(id),
  applied_verdict TEXT CHECK (applied_verdict IN ('continue','split')),
  applied_at TEXT,
  CHECK ((applied_decision IS NULL) = (applied_verdict IS NULL) AND (applied_verdict IS NULL) = (applied_at IS NULL)));

-- b1이 마지막 줄로 둔다
PRAGMA user_version = 1;
```

### 1-2. 지우는 표·열·trigger

| 대상 | 현재 위치 | Task |
| --- | --- | --- |
| `model_usage` 표 + `model_usage_add` trigger | schema.sql:72-74, model_usage.go:35-55 | b3 |
| `runs.input_tokens/output_tokens/cached_input_tokens` | schema.sql:46-47 | b5 |
| `runs.cache` + `runs_cache_add` trigger | schema.sql:51, cache_stats.go:105-127 | b5 |
| `judge_usage` 표 | schema.sql:89-95 | b5 |
| `jev_spend` 표·index | schema.sql:96-105 | b5 |
| `task_inputs.source_event`·`maestro_run` | schema.sql:64, 69 | b6a(maestro_run은 b1) |
| `task_inputs_add` trigger | task_input.go:64-82 + task_chat_answer.go:100-109 | b6a |
| `run_control.task_inputs_active`·`attempt_choices_active` | schema.sql:110-111 | c1 (b6a 전, §3) |

b1이 Go 문자열 trigger를 schema.sql로 옮길 때 위 trigger 3개도 옮긴다(b2가 Go 설치 코드를 지운 뒤 b3/b5/b6a까지 테스트 DB에 있어야 한다). 각 삭제 Task가 schema.sql에서 지운다.

### 1-3. 쓰기를 멈추는 events note

| note 키 | 쓰는 곳 | 대체 |
| --- | --- | --- |
| `decision` | decisions.go:72 | decisions |
| `advisor_question`·`advisor_call_id` | advisor_flow.go:56 | advisor_questions |
| `advisor_request` | advisor.go:57 | advisor_requests |
| `advisor_result` | advisor.go:238 | runs.result(이미 같은 값) |
| `human_question` | advisor.go:219 | human_questions |
| `operator_message` | task_input.go:44-45 | task_inputs(tell/human_answer) |
| `task_chat_answer` | task_chat_answer.go:47 | task_inputs.source_turn |
| `answer_wait` | task_input_wait.go:92 | answer_waits |
| `attempt_advice`·`attempt_answer` | attempt_advice.go:73, attempt_choice_start.go:71 | attempt_advice(UPDATE) |
| `attempt_applied` | attempt_choice.go:66, attempt_split.go:165 | attempt_advice.applied_* |

`provider_tried` note(response_usage.go:16, chat_checkpoint.go:143)는 로그로 남고 usage 행이 같이 쓰인다. 범위 밖으로 남는 note 상태 읽기: `operator_action` reopen 경계(human_question.go:30-32, runs.go:184-188; c3가 retry를 지울 때 함께 볼 것), assistant·model_cycle·landing_check(d6) note.

## §2 표별 writer·reader

### usage

- **필드 검증.** 읽는 곳이 있는 것만 둔다. `error_code`는 뺀다: usage 차원(usage_rollups.go:83-92)·cmd(usage_quota.go:191-205는 At·Account·Model만) 어디서도 읽지 않는다. `attempt`·`round`는 열로 두지 않고 `owner_run` JOIN runs로 얻는다(분석 필터 usage_query.go:141). `CacheWriteTotal`(types.go:88, decode.go:56)은 뺀다(sup#25): "write" = 5m+1h, 둘 중 NULL이면 NULL. `Known` 4상태(usage_samples.go:11-51, usage_rates.go:14-25)는 NULL 하나로 줄인다(B9).
- **더한 열 `cache_kept`.** 캐시 통계 효과 계산이 `ka_kept_tokens`를 읽는다(console_cache.go:79-96, 값은 cache_observation.go:68-70·190-198에서 그 응답의 cached_input). 플래그로 충분하다. `follows` 수(cache_stats.go:121-124)는 JS(42-cache.js:2-9)·효과 계산 어디서도 읽지 않아 두지 않는다. `reinput`은 `SUM(input-cached_input) WHERE cache_result`가 끊김 사유일 때로 계산한다.
- **판정 행 `requests` 없음.** 한 판정 호출(codex/judge.go:66-, batch 합산)이 한 행이다. 화면의 requests(cmd judge_usage.go:48)는 `COUNT(*)`(호출 수)로 바뀐다.
- **쓰기(b3).** (1) 모델 호출: 모든 엔진 Sink(compare.go:112-125, designer_packet.go:328-343, lanes.go:158-161, cache_refresh.go:204, chat_checkpoint.go:147)가 `Store.AppendEvent`(events.go:102)로 모이므로, AppendEvent가 `model_response`(그리고 `"provider_tried"`를 포함한 note)일 때 좁은 struct로 한 번 decode해 같은 transaction에서 응답 1행 + Tried마다 1행을 INSERT한다. owner_run·goal·task는 runs ancestors(runs.go:236-242 형태) 한 SELECT로 정한다. Sink 서명은 바꾸지 않는다. (2) 판정: engine judgeRecord(judge_usage.go:49-61)가 `AddJudgeUsage` 대신 `kind='judge'` 행을 쓴다. provider·model은 `settings.Provider`·`Model`, `estimated_usd`는 `settings.IsJev()`면 `settings.Cost(input)`(config/judge.go:25-43), 아니면 NULL. status는 err면 'failed'.
- **읽기와 index.**

| reader (현재) | 새 쿼리 | index |
| --- | --- | --- |
| `UsageSamples`·`UsageRollups`(usage_samples.go:84-163, usage_rollups.go:95-166) | `WHERE at>=? AND at<? AND kind<>'judge'` + owner_run JOIN; `Upper`/`Through`(usage_samples.go:84,99-104)는 JS·쿼리 파서가 안 써서 삭제 | usage_at |
| `CacheStats`(cache_stats.go:23-68; since를 SQL에 안 넣고 전체 runs JSON) | 7일 `GROUP BY provider,model,cache_result` + `MIN(at)` | usage_at |
| `Store.Usage`(runs.go:256-297, 매번 재귀 CTE) | 토큰은 `usage GROUP BY goal_id[,task_id]`, run·실패 수는 runs root 행 | usage_task |
| `JudgeTotals`·`JudgeUsageBy`(judge_usage.go:62-113, 전체 GROUP BY) | `kind='judge'` 오늘/이번 달/전체, goal·task별 | usage_judge_at, usage_task |
| Jev 월 상한(cmd jev_spend.go:47-118) | 프로젝트 DB마다 `SELECT COALESCE(SUM(estimated_usd),0) FROM usage WHERE kind='judge' AND at>=?` | usage_judge_at |
| 설계 턴 토큰(design_chats.go:512), `AttemptLedger`(attempt_ledger.go:146, 245-279), `FinishRun`의 model(runs.go:147-150, P10) | run_id별 SUM / 마지막 response 행의 provider·model | usage_run |
| cache keep 예산(engine cache_refresh.go:65-67, 83-88, 216-220) | run_id의 마지막 response 뒤 refresh 행 SUM | usage_run |

- **지워지는 reader.** `StageUsage`(console.go:106-122)·`ModelUsage`(model_usage.go:92-111)·`consoleModelUsage`(console_roles.go:103-122)는 port하지 않고 지운다: 콘솔 JS는 `/api/usage?by=goal`만 부른다(33-usage.js:134; cmd #21).

### 판정기 월 상한 (B7) — 프로젝트 합산으로 결정

- 현재: 실서비스 judge(`judgeSnapshot`)는 늘 `JudgeSpend()`를 가져(cmd jev_spend.go:28) 엔진 상한 `judgeMonthlyCap`(engine judge_usage.go:117-146)을 건너뛴다. 즉 엔진 쪽은 테스트 가짜에서만 돈다. 실제 상한은 cmd `admit`(jev_spend.go:47-69)이 홈 DB `jev_spend`로 판정하고, 같은 호출을 프로젝트 `judge_usage`(engine judge_usage.go:59)와 홈(jev_spend.go:71-87)에 두 번 쓰며, 매 호출 admit·record 각각 파일 잠금 + 홈 `store.Open` + 등록 프로젝트 DB 전부 read-only로 열어 judge_usage 전체 import(jev_spend.go:91-183)를 한다.
- 결정: **홈 DB에 usage를 두지 않고 프로젝트 합산.** 근거 ① DESIGN §5(88행) "한 도메인의 표를 여러 파일로 나누지 않는다"·(102행) "홈 Jev 원장을 따로 두지 않는다" ② 기록이 한 번(프로젝트 행)이라 홈 쓰기 실패·key 대조·import 백필이 없다 ③ 사용량 분석이 이미 등록 프로젝트 DB를 read-only로 합산한다(usage_api.go:61-91) ④ 비용: admit 1회 = 등록 프로젝트 수 P만큼 read-only Open(b2 뒤 `user_version` 확인뿐) + partial index SUM 1회. 지금(잠금 + 전체 Open 2회 + 2P회 + 전체 행 읽기)보다 적고, 모델 네트워크 호출 1회에 비해 무시할 수준. record 단계는 없어진다.
- 90% 경고: admit이 계산한 합계로 판정해 push notice 키 `jev-warning:<YYYY-MM>`(기존 키, 중복은 notice 기록이 키로 거른다)로 넘긴다. notice watch(judge_notice.go:18-54)는 DB를 열지 않는다(DESIGN §16 228행). 경고 행 저장소는 없다. 지난 달 경고는 다시 만들지 않는다.
- 감수하는 차이: 달 중간에 projects.json에서 뺀 프로젝트의 그 달 지출은 합계에서 빠진다(지금도 import 대상은 등록 프로젝트뿐 — jev_spend.go:120-150).

### 도메인 표 (B20·B12)

| 표 | writer (옮겨 오는 곳) | reader (옮겨 오는 곳) | 대체 |
| --- | --- | --- | --- |
| decisions | `recordDecision`(decisions.go:44-84; call_id 중복은 UNIQUE + 내용 비교), advisor 실패 선택 `recordAttemptChoice` | `Decisions`·`decisionRows`(decisions.go:108-), `DecisionList`·`DecisionDetail`(decision_view.go:71-161), decision_history.go:52-214, decision_links.go:25-127, engine decisions.go:35-187(`D%d` = id), decision_advisor.go:22-92 | `decision` note, `advisor_enabled` CASE(decisions.go:72-73) |
| advisor_questions | `RecordDecisionQuestion`(advisor_flow.go:17-73) | `AdvisorSources`(advisor_flow.go:75-109), decision_history.go:104-157 | `advisor_question` note |
| advisor_requests | `startAdvisorTx`(advisor.go:31-61), `priorAdvisor`(advisor.go:109-128: 같은 출처면 재사용) | `linkAdvisorResult`(advisor.go:193-), `decisionAdvice`(decision_view.go:223-), attempt_choice_human.go:139-196, attempt_choice_start.go:41-42, task_input_wait.go:20-28, engine advisor_history.go:36-49 | `advisor_request` note + "body가 출처 note와 같아야 함" 검사(advisor.go:63-80) — 출처가 FK라 검사도 body도 없다 |
| human_questions | `linkAdvisorResult`의 human 분기(advisor.go:218-223). summary=need 또는 summary, instruction=recommendation 또는 instruction(human_question.go:84-86) | `HumanQuestions`(human_question.go:44-87), `HasHumanQuestion`·`humanQuestionQuery`(task_input_wait.go:35-50), task_chat.go:75-190, task_chat_answer.go:17-60, design_notices.go:51-93, retro_questions.go:10-41, task_input_delivery.go:20-36, cmd console_inbox.go:196-212·console_task_question.go | `human_question` note, `stored_question`(stored_question.go 전체, S33) |
| task_inputs | `Tell`(task_input.go:19-53)과 `AnswerTaskChat`(task_chat_answer.go:17-60)이 직접 INSERT(열린 질문이 있으면 human_answer + source_question), advisor 답(advisor.go:226-232·245-249; 중복은 `task_inputs_advisor`) | 기존 + `taskChatAnswerExisting`(task_chat_answer.go:61-73)은 source_turn로, attempt_choice_human.go:172-188·decision_links.go:103·decision_history.go:180-214은 source_turn/source_question JOIN으로 | trigger·note 2종. Tell의 `by`는 저장하지 않는다(note 밖 reader 없음, 호출은 tasks.go:184의 "human" 하나) |
| answer_waits | `BeginAnswerWait`(task_input_wait.go:52-96): `INSERT … ON CONFLICT(question_id) DO UPDATE SET run_id, ended_at=NULL`(같은 질문은 첫 기한 유지 = answerWaitPriorSQL 129-134 동작). `AppendTaskRequest`(task_input_delivery.go:85-)가 `ended_at` 채움 | `TaskAnswerWait`(158-168: "뒤에 main model_request가 없을 것" events 스캔 136-143 → `ended_at IS NULL`), `AnswerWaitInput`(170-180) | `answer_wait` note |
| attempt_advice | `recordAttemptAdvice`(attempt_advice.go:44-79), `appendAttemptAdvice`(attempt_choice_start.go:66-78, 갱신은 UPDATE), `writeAttemptContinue`·split(attempt_choice.go:51-71, attempt_split.go:165) | `LatestAttemptAdvice`·`ContinueAttemptAdvice`(attempt_choice_human.go:20-95), `attemptChoiceApplied`(attempt_choice.go:182-243; attempt는 검증용 파생값이라 열 없음), tasks.go:378-385, task_input_wait.go:20-33·120-127, engine attempt_advice_end.go:33-61 | `attempt_advice`·`attempt_answer`·`attempt_applied` note |

- 함께 지우는 것(b6a): `LinkAdvisorInputs`(advisor_flow.go:111-122)와 시작 호출(engine lanes.go:288). 끝난 advisor run 전체를 시작마다 다시 연결하는 backfill이며, 이제 연결은 advisor 종료 transaction 안에서 끝난다.
- 콘솔 받은편지함 N+1(9-2: console_inbox.go:196-212가 Task마다 `HumanQuestions`) → 보드 snapshot당 `human_questions` 조회 1번(현재 실행 범위는 humanExecutionSQL(human_question.go:25-42)을 모든 Task에 한 번 적용).

## §3 Task별 소비 (goals.md 분할 유지, 아래만 고친다)

- **b1** — 표를 더하지 않는다. 마지막 줄 `PRAGMA user_version = 1;`. trigger 3개(1-2)도 옮긴다.
- **b2** — Open: immediate transaction에서 `PRAGMA user_version` 읽기 → 0이고 `sqlite_master`에 표가 없으면 schema.sql 실행, 0이고 표가 있거나 1이 아니면 "g 초기화 필요" 오류, 1이면 schema.sql 실행(IF NOT EXISTS) → commit → `PRAGMA optimize=0x10012`. Go 상수 `schemaVersion = 1`. `retryLocked`(seq.go:77-87) 삭제(immediate + busy_timeout 5000이 잠금 정책, DESIGN §5). 읽기 전용(read.go:32-84)은 `user_version`=1 확인 하나. 값 1인 이유: 지금 어떤 코드도 user_version을 쓰지 않아 기존 DB는 모두 0이다. Goal b의 schema 변경은 g 전이라 모두 1에 포함한다. g 뒤 schema.sql을 바꾸면 두 곳의 숫자를 함께 올린다.
- **b3** — usage 표·쓰기(§2). **고침:** allowed에 `core/store/events.go`가 없다(쓰기 지점) → 추가. cmd #21·S50(죽은 by=stage/model, `StageUsage`, `ModelUsage`, `model_usage` 표·trigger·model_usage.go 전체)을 b4/b5에서 b3로 당긴다 → allowed + `cmd/theora/console_usage.go`, `console_roles.go`, `core/store/console.go`, `core/store/model_usage.go`. 이것으로 b3는 순감이 된다(§4). `cacheRecord`에 `Kept bool` 추가(cache_observation.go:36-43), AppendEvent는 Kept·Result·PrevInput(PrevInputKnown일 때)만 읽는다.
- **b4** — 읽기 port(§2 표). Known 4상태·DST bucket(usage_rollups.go:213-253)·`Upper`/`Through` 삭제. 엔진 `judgeMonthlyCap`·`judgeSpending` 삭제(engine judge_usage.go:22-25, 39-43, 117-146). **고침:** ① cmd Jev admit 교체는 b5로 옮긴다(admit·record·jev_spend 삭제가 한 전환이라 A2상 한 Task). `cmd/theora/jev_spend.go`를 b4 allowed에서 뺀다. ② cache keep 예산(P9)은 b4에서 빼고 c12로 넘긴다: 스냅샷은 여전히 events에서 요청을 재구성하므로(cache_refresh.go:31-50) spent만 SQL로 바꾸면 store 메서드가 늘어 순증이다. c12는 같은 파일의 상한을 다시 쓴다. ③ retro attempts(B18)는 b5에서 runs 토큰 열을 지울 때 AttemptLedger가 run_id별 SUM을 읽게 바뀌는 것으로 끝난다. b4 몫은 없다. ④ `events_kind_at_seq`(schema.sql:184)의 주 reader가 usage_samples였으니 남은 reader를 확인해 없으면 지운다.
- **b5** — runs 토큰 열·`FinishRun`/`AddRunUsage` 토큰 인자·`runs.cache`·judge_usage·jev_spend 삭제, `runModelSQL`을 usage로, `Run.Usage` 삭제(필요한 reader 두 곳만 run_id별 SUM), `Cache.Add` map 삭제(cache_observation.go:150-174; reader는 runs_cache_add뿐), cmd admit → 프로젝트 합산 + 90% 경고(§2), judge_notice 별칭 #5. **고침:** #5는 d5에도 적혀 있다 → b5만 남기고 d5에서 빼거나 d5←b5.
- **b6 → b6a·b6b로 나눈다.** b6a `domain-decisions-questions`: decisions·advisor_questions·advisor_requests·human_questions·task_inputs(B12)·LinkAdvisorInputs·stored_question·받은편지함 N+1. b6b `domain-waits-advice`: answer_waits·attempt_advice(+ engine attempt_advice_end.go, attempt_return.go·attempt_advice.go의 `LatestAttemptAdvice` 호출부를 allowed에). 근거: 파일 20여 개의 얽힌 SQL을 저렴한 implementer 한 Task에 주기 어렵고, `advice_run`을 runs FK로 두어 b6a가 attempt_advice 표 없이 착륙할 수 있다. b6b←b6a(answer_waits → human_questions). c6←b6b, b7←b6b.
- **의존 고침: b6a←c1.** c1이 `task_inputs_active`를 지우기 전에 b6a가 표를 만들면 새 코드가 flag 분기(decisions.go:72-73, advisor_flow.go:83, task_input_wait.go:68, task_chat_answer.go:83·106, human_question.go:59)를 다시 들고 가야 한다. c1은 이미 schema.sql을 고치므로 trigger 본문의 flag CASE(task_input.go:77-79)도 c1이 지운다. Goal 순서상 c1을 Goal b의 b2 뒤에 두거나 Goal c를 b6a 전에 등록한다.
- **b7** — 새 표 단위로 파일을 나눈다(decisions.go, advisor_*.go, human_question.go, answer_wait.go, attempt_advice.go, usage.go). `task_question_seq` 열 이름은 바꾸지 않는다(설계 대화 코드 전역 변경이라 순감 없음).

## §4 줄 수 추정 (prod / test, ±30%)

| Task | prod | test | 비고 |
| --- | --- | --- | --- |
| b1 | ±0 | ±0 | 이동 + PRAGMA 1줄 |
| b2 | −1,480 | −400 | Open 검사 +15 포함 |
| b3 | −80 | +20 | +usage DDL 28·쓰기 ≈85 / −model_usage.go 111·trigger 22·StageUsage 17·by=stage/model ≈35·CacheWriteTotal ≈8 |
| b4 | −450 | −500 | goals.md −700/−900에서 cache keep(c12로)·Jev admit(b5로) 몫을 뺌 |
| b5 | −900 | −850 | jev 원장·import·judge_usage·runs 토큰 경로 |
| b6a | −250 | −150 | 표 DDL +45 / JSON SQL·note decode·body 검사·LinkAdvisorInputs·stored_question |
| b6b | −120 | −80 | 표 DDL +18 / answer_wait·attempt_* note 스캔 |
| b7 | −300 | 0 | 변경 없음 |

순증 위험: ① b3에서 cmd #21·S50을 당겨 오지 않으면 prod ≈+120(goals.md의 +80과 같은 성격). ② cache keep 예산을 b4에 두면 b4 안에서 그 항목만 순증. ③ b6a/b6b에서 "로그용"으로 note를 계속 쓰면서 표도 쓰면 이중 기록 + 순증이다. note 쓰기는 반드시 멈춘다(1-3). ④ b6a의 Tell·AnswerTaskChat 직접 INSERT가 열린 질문 판정(humanQuestionsSQL)을 Go로 다시 짜면 늘어난다. 기존 SQL 조각을 그대로 쓴다.

## §5 열린 질문

사용자 결정이 필요한 항목은 없다. 아래는 Claude가 정한 것이고, 바꾸려면 이 줄만 고친다.

- 판정 화면의 requests는 "판정 호출 수"(`COUNT(*)`)가 된다. batch 요청 수 열을 따로 두지 않는다 — 읽는 곳이 그 숫자 하나뿐이다.
- Jev 상한은 등록 프로젝트 합산이다(§2). 달 중간에 등록을 뺀 프로젝트의 지출은 빠진다.
- 사용량 분석은 지금처럼 판정 행을 넣지 않는다(request_kind 선택지 usage_query.go:136 유지). 넣으면 새 기능이다.
- D 번호와 질문 id는 g 뒤 1부터 다시 센다(P3, 이력 미이전).
- 지난 달 Jev 90% 경고는 받은편지함에 다시 만들지 않는다(현재 달만 판정).
