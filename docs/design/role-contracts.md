# 역할마다 필요할 때 불러 쓰는 스킬을 준다 (role-contracts)

역할 계약(`roles/<role>/agent.md`) 옆에 역할별 skill 파일(`roles/<role>/skills/<name>.md`)을 두고, run은 skill 이름과 설명만 instructions에서 보고 본문은 `skill` tool로 필요할 때 불러온다. implementer·reviewer·babysitter에는 저장소 `AGENTS.md`를 instructions 앞에 붙인다. 첫 판으로 briefer의 브리핑 방법과 skill 둘, implementer skill 셋을 넣는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-12)

**사용자 요청.** "role 별로 전문 agent화 시켜서 프로젝트 공통 계약사항(agents.md) 외에 각각의 계약을 할당해주고 싶어. 예를 들어 브리퍼 같은 경우에는 브리핑하는 법에 대한 내용을 더 세세하게 집어넣어주고 싶고, 구현자 같은 경우에는 이런저런 구현에 도움되는 스킬들을 따로 넣어주거나 하고 싶어." 이어서 vercel/eve를 참조하라고 했다.

**eve (`docs/skills.mdx`).** 에이전트마다 매 호출에 들어가는 짧은 `instructions.md`가 있고, `skills/<name>.md`(또는 `skills/<name>/SKILL.md`)는 frontmatter `description`만 system prompt에 이름과 함께 목록으로 나온다. 모델은 지금 할 일이 설명과 맞으면 `eve__skill({name})`로 본문을 불러오고, 본문은 그 호출의 결과가 된다. skill은 지시만 더하고 tool·권한은 더하지 않는다. `deferred: true`는 목록에서도 숨기고 검색으로 찾게 한다. skill은 에이전트별이며 서로 보이지 않는다. eve의 평가는 `load-skill` 동작 기록으로 skill을 불렀는지 확인한다.

**지금의 Theora.**
- 역할별 계약은 **이미 있다.** `prepareSpec`(`core/agent/loop.go:100-140`)은 run마다 `<project.role_contracts>/<role>/agent.md`를 읽고(4,000자 미만·64 KiB 초과는 거부), 역할별 고정 tool 안내(코드 상수: `toolInstructions` `loop.go:466`, `maestroToolInstructions` `maestro.go:19`, `briefToolInstructions` `brief.go:18`, `watchToolInstructions` `watch.go:14`, curator는 `loop.go:131`의 문장)를 붙이고, implementer에만 교훈(`Spec.Lessons`, `core/engine/lessons.go:37` `readLessons` → `stages.go:116`)을 맨 끝에 붙인다. 역할은 implementer·reviewer·maestro·briefer·babysitter·curator 여섯이고(`loop.go:101-105`), 모든 역할 run이 `agentSpecWith`(`core/engine/stages.go:80-90`)로 같은 `RoleContractsDir`를 받는다. 운영 설정 `project.role_contracts`는 `I:\project\igor-theora\roles`(main checkout)다 (`core/config/config.go:29`, `cmd/theora/run.go:197`).
- 계약 크기(rune, main head): implementer 14,340 · reviewer 15,879 · maestro 9,370 · briefer 8,412 · babysitter 8,361 · curator 6,822. 상한 16,000은 DESIGN §12와 테스트(`core/agent/packet_test.go:97-115`, `maestro_test.go:175-181`, `brief_test.go:17-23`)가 지킨다. "Maestro 16,000자 중 15,970"은 2026-10-11 관측이고 그날 9,370으로 줄었다(`17adc187` 등). 지금 한도에 붙은 것은 reviewer다 (`aa0fad40` "Reviewer 계약을 검사 상한 안으로 줄인다", 15,879).
- **`AGENTS.md`는 프롬프트에 없다.** `core/`·`cmd/` 어디에도 읽는 코드가 없고, 모델이 `read_file`로 직접 읽는다. 운영 DB(run id ≥ 2500, 읽기 전용) 실측: implement run 183개 중 72개, review run 89개 중 65개, watch(babysitter) run 113개 중 96개가 `AGENTS.md`를 읽었다. implement run 76개는 `AGENTS.md`가 가리키는 `docs/core/IMPLEMENTER-BRIEF.md`도 읽었다. maestro run은 0개. (`.theora/tmp/design-batch-20261012/role-contracts/agents_reads.py`)
- tool 목록은 역할별 고정(`core/agent/schema.go:10-40` `toolSpecs`, `maestro.go:33` `specTools`)이고, 모든 tool 호출은 `tool_call`·`tool_result` event로 남는다 (`loop.go:362-385`).
- 프롬프트 순서: `instructions`(계약 + tool 안내 + 교훈) → `tools` → items(packet, 대화). instructions는 run 안에서 바뀌지 않아 캐시 접두가 된다. Codex `prompt_cache_key`는 `<goal>/<task>/a<n>/<role>`이다 (`stages.go:88`).
- **briefer 실측.** 브리핑 3건 (`briefings` 1–3). "태스크 상황 브리핑 해줘"(1번)의 답 1,157자는 진행 Task 외에 parent 재시작 횟수·binary revision 불일치·provider 셋의 quota 전부·"지시를 전달하지 않았다"를 넣었다. "Goal과 Task ID, 제목을 기준으로 뭐가 진행 중이고 뭐가 레디/펜딩인지"(2번)는 상태별 묶음으로 잘 답했다. 3번 "남아있는 태스크 있어?"는 266자로 직답했다.
- **implementer 실측 (gate·run 실패).** 실패한 gate 174개의 실패 패키지: `core/engine` 85, `cmd/theora` 36, `core/policy` 16, `cmd/structurecheck` 15. 자주 실패한 테스트: `TestE2ELandFixLimit` 33(부하 flake, Goal `until-progress`), `TestReportOmitsFilesByDefault` 15, `TestPolicyForbiddenIdentifiers` 10, `TestPolicyLineBudget` 3, `TestSchemaMatchesDesign` 2. run 실패 종류: gate `gate_failed` 170, implement `interrupted` 112·`needs_input` 73·`no_progress` 13·`budget_exhausted` 12·`compaction_failed` 7·`provider_unavailable` 7, review `review_rejected` 106, capture `merge_conflict` 8·`empty_candidate` 6, `merged_gate_failed` 8. (`gate_fail.py`)
- designer 역할은 Goal `designer-chat`이 정의한다.

## 1. 결정

1. **위치는 지금의 `roles/`다.** 역할 계약은 이미 `roles/<role>/agent.md`이고 설정 `project.role_contracts`가 이 디렉터리를 가리킨다. eve의 `instructions.md`에 해당하는 것이 `agent.md`다. 이름을 바꾸지 않는다 (DESIGN·테스트·운영 설정이 이 경로를 쓴다). skill은 `roles/<role>/skills/<name>.md`에 둔다.
2. **상시 계약과 skill을 나누는 기준.** 그 역할의 모든 run에 필요한 규칙은 `agent.md`(16,000자 상한 그대로), 특정 상황(fix round의 gate 실패, store·config 변경, 멈춘 Task 설명 등)에만 필요한 절차는 skill이다. skill은 지시만 더하고 tool·권한·경로를 더하지 않는다.
3. **불러오기는 모델이 정한다.** 목록은 엔진이 기계적으로 만들고(파일 목록), 본문을 언제 불러올지는 모델이 설명을 보고 정한다 (eve와 같다). 엔진 결정은 없다.
4. **기존 계약 문장은 옮기지 않는다.** 지금 계약의 문장은 매 run 적용되는 규칙이라 모델이 고르는 skill로 옮기면 안 불러오는 run이 생긴다. reviewer가 상한에 닿은 문제는 이 Goal이 풀지 않는다 (8절).
5. **`AGENTS.md`는 저장소 역할에만 붙인다.** 기준: run이 worktree에서 저장소 파일을 읽고 그 저장소의 코드·설계를 만들거나 판정하는 역할. 지금은 implementer·reviewer·babysitter이며 run의 40–85%가 이미 직접 읽었다. 이 기준에 드는 새 역할은 `prepareSpec`의 역할 목록 상수(`repositoryRoles`) 하나에 더한다 (Goal `designer-chat`의 designer가 그 예다). maestro는 worktree를 읽지만 운영 판단 역할이고 실측 0회라 넣지 않는다. briefer·curator는 저장소를 읽지 않는다.

## 2. skill 파일

```text
roles/<role>/skills/<name>.md
---
description: <한 줄, 언제 불러오는지>
---
<본문 Markdown>
```

- `<name>`은 파일 이름에서 `.md`를 뺀 것이며 `^[a-z][a-z0-9-]{1,39}$`. 하위 디렉터리(eve의 `SKILL.md` 묶음)·부속 파일·`deferred`는 없다.
- 첫 줄이 정확히 `---`, 둘째 줄이 `description: `로 시작하고, 셋째 줄이 `---`다. description은 1–200자, 줄바꿈 없음. 본문은 그 뒤 전부이며 1–16,000자(rune).
- 역할당 20개까지 (이름순으로 앞의 20개만 읽는다).
- **읽기.** `prepareSpec`이 `agent.md`와 같은 때(run 시작, run마다 새로) `<role_contracts>/<role>/skills/*.md`를 이름순으로 읽어 `Spec.Skills`(`[]Skill{Name, Description, Body}`)에 둔다. run 안에서는 이 사본만 쓴다 (도중에 파일이 바뀌어도 그 run의 목록·본문은 같다). `role_contracts`가 비어 있으면(테스트에서 `Instructions`를 직접 주는 경우) 읽지 않는다.
- **실패 처리 (fail-open).** `skills/` 디렉터리가 없으면 skill 없음이며 run은 지금과 바이트 단위로 같다. 형식이 틀린 파일(머리 세 줄, 이름, 길이, 21번째 이후)은 그 파일만 빼고 WARN 한 줄(`role skill skipped`, `role`, `file`, `reason`)을 남긴다. run은 실패하지 않는다. 저장소의 파일은 `TestRoleSkillFilesValid`(9절)가 gate에서 미리 막는다.

## 3. instructions 조립

순서는 다음과 같다. 앞의 것일수록 run 사이에 덜 바뀐다.

1. (1-5의 저장소 역할이고 `Spec.Worktree`에 `AGENTS.md`가 있을 때) 저장소 지시 블록:
   ```text
   # Repository instructions (AGENTS.md)

   This is the repository's AGENTS.md at the start of this run; do not read it again. Parts addressed to human sessions (pull requests, Goal registration, pushing) do not apply to you; your role contract below governs your actions.

   <AGENTS.md 전문>
   ```
   worktree의 파일을 run 시작 때 읽는다 (지금 모델이 `read_file`로 읽는 것과 같은 판본). 16,000자를 넘거나 읽기 오류(없음 제외)면 붙이지 않고 WARN(`repository instructions skipped`, 사유) 한 줄. 지금 1,926자다.
2. `agent.md` 전문 (지금과 같다. 4,000자 하한·64 KiB 상한 검사는 이 파일에만 건다).
3. 역할별 고정 tool 안내 (지금과 같다).
4. skill이 하나 이상이면 skill 블록:
   ```text
   # Skills

   Each skill below is guidance for one situation. When your current step matches a description, call skill with that name; the guidance returns as the tool result. Skills add no tools or permissions, and the role contract above takes precedence.

   - <name>: <description>
   ```
5. implementer의 교훈 (지금과 같다. 맨 끝).

블록 사이는 빈 줄 하나(`\n\n`)다. 같은 역할·같은 파일이면 블록 1–4가 같으므로 캐시 접두가 유지되고, 바뀌는 교훈은 끝에 남는다.

## 4. `skill` tool

- `Spec.Skills`가 비어 있지 않을 때만 그 역할의 tool 목록 **맨 끝**에 더한다: `skill` — "Load one listed skill's guidance by name; the text returns as the tool result.", 인자 `name`(필수, string, `enum` = 이번 run의 skill 이름 목록). 없으면 tool 목록은 지금과 같다.
- 처리: loop가 역할별 terminal 처리(`dispatchTerminal`)보다 먼저 `skill` 호출을 받는다. 인자는 `name` 하나뿐이다 (`parseMaestroArgument(raw, "name")`와 같은 검사). 목록에 있으면 결과는 그 skill 본문 그대로, 없으면 `tool_error: unknown skill "<x>"; available: <이름들>`. run을 끝내지 않는다. 경로를 받지 않으므로 경로 경계·`tool_denied`와 무관하다.
- 같은 skill을 다시 불러도 된다 (checkpoint·축약으로 결과가 지워진 뒤). 같은 호출의 반복은 §7.6 무진전 규칙이 지금처럼 본다.
- 콘솔 로그에는 다른 tool처럼 `skill` 줄과 인자 `{"name":"…"}`로 보인다 (콘솔은 바꾸지 않는다).

## 5. 첫 판 내용

skill 본문은 영어로 쓴다 (기존 계약과 같은 언어). 각 Task의 implementer가 아래 근거 파일을 읽고 쓴다.

**briefer — `agent.md`에 `## How to brief` 절 (상시, 약 2,000자 더해 약 10,400자).** 모든 브리핑이 따르는 형식이다.
- 첫 문장은 질문에 대한 직답이다 (예/아니오, 개수, 상태 한 마디).
- Task는 Goal별로 묶는다. Goal 머리줄은 `<goal-id> (<title>)`. 그 아래 순서: 실행 중 → 사용자 행동 필요 → 멈춤·대기 → ready → 시작 전(pending) 순이다. **사용자 행동 필요**는 Snapshot 받은편지함에 Maestro가 넘긴 줄(`escalate`, `limit=true`)이 있는 Task뿐이다. 그 밖의 blocked Task(`needs_input` 포함)는 엔진이 먼저 Maestro에 맡기므로(`core/engine/maestro.go` `automaticMaestro`) "멈춤·대기 (Maestro 처리 중)"으로 적고 사용자 차례라고 말하지 않는다. 받은편지함의 `answer` 줄은 Maestro가 답한 기록이다. Task 줄은 `<goal>/<task> 「<title>」 — <stage>, attempt <n>/round <n>, <경과>`. 개수가 많으면 묶음마다 개수와 앞의 몇 개만 적고 나머지는 개수로 말한다.
- 엔진 내부(parent 재시작 횟수, binary revision, last_exit)와 provider quota는 질문이 그것을 묻거나, 엔진이 멈췄거나, 한도가 실제로 일을 막고 있을 때만 쓴다 (1번 브리핑 관측).
- `tell`을 요청받지 않은 상태 질문의 답에는 "지시를 전달하지 않았다" 같은 문장을 쓰지 않는다.
- 시각은 기록된 값(UTC `Z`)을 그대로 쓰고 필요하면 packet의 지금 시각 기준 경과를 덧붙인다 (지금 계약과 같다).
- 길이는 1,500자 안팎을 목표로 한다 (Telegram 4,000자에서 잘린다).
- 질문이 `explain-stuck`·`usage-briefing`에 해당하면 그 skill을 먼저 불러온다.

**briefer skill.**
- `explain-stuck` — description: "Use when the user asks why a Task is stuck, slow, failed, blocked, or waiting." 본문: 읽는 순서(`task(ref)`의 Task 상태·attempt·round와 runs 표 → 마지막 실패 run과 그 뒤의 maestro run → `log(ref, 30)` → Snapshot의 받은편지함). 다음에 누가 움직이는지는 실패 종류 하나가 아니라 **Task 상태·round/attempt 한도·Maestro 결과를 함께** 보고 말한다: (a) Task가 running이고 같은 attempt 안의 `gate_failed`·`review_rejected`면 `max_fix_rounds` 안에서 엔진이 다음 fix round를 돈다. (b) 병합 실패는 먼저 같은 attempt의 후속 round다: `merged_gate_failed`는 그 attempt의 일반 round가 `max_fix_rounds` 미만이면 병합 tree gate 출력으로 fix round를 잇고, `merge_conflict`는 충돌 round가 2회(`maxConflictRounds`) 미만이면 충돌 round를 연다 (`core/engine/attempt.go` merge 반복, `merge_gate.go`, `conflict.go`). 그 한도를 다 쓴 경우에만 (c)로 간다. (c) attempt를 끝내는 실패(`empty_candidate`·`no_submit`·`budget_exhausted`·`no_progress`·`compaction_failed`·`tool_denied`·`merge_raced`·`internal_error`, round 한도를 다 쓴 `gate_failed`·`review_rejected`·`merged_gate_failed`·`merge_conflict`)는 `max_attempts` 전이면 엔진이 새 attempt를 열고, 한도면 Task가 blocked가 된다 (`core/graph/transition.go` `failedAttempt`). (d) `interrupted`·`provider_unavailable`·`provider_rejected`는 attempt를 쓰지 않고 엔진이 같은 attempt를 다시 시작하거나 잇는다. (e) blocked Task는 `needs_input`을 포함해 **먼저 Maestro가** 맡는다 (`core/engine/maestro.go` `automaticMaestro`): Maestro가 `answer`·`retry`하면 엔진이 다시 진행하고, `escalate`했거나 Maestro 한도에 닿아 받은편지함에 올라온 것만 사용자 차례다. 0절의 실측 빈도, 기록이 원인을 말하지 않으면 모른다고 말하기, 사람이 할 수 있는 길(❓ 답장, UI)만 안내하기. 근거: DESIGN §4·§7.6·§17.5·§17.13, `core/graph/transition.go`, `core/engine/maestro.go`, `core/briefer/task.go`·`log.go`의 출력 형식. 각 문장은 이 Task의 base 코드에서 확인한 것만 쓴다.
- `usage-briefing` — description: "Use when the user asks about token usage, cost, cache hits, budgets, or provider quota." 본문: `usage` 출력 열의 뜻(input은 cached 포함, 비캐시 = input − cached), run 예산식(§7.6: 비캐시 입력 + 출력), quota 관측 시각과 reset 시각의 구분, 가격 정보 없이 금액으로 말하지 않기, `theora-briefer` Goal은 브리핑 비용 계정이라는 것. 근거: DESIGN §7.6·§17.11-5·§17.13·§17.37·§17.39. 지금 계약의 `usage(goal?)` 단락은 그대로 둔다 (2-4).

**implementer skill.**
- `gate-failure` — description: "Use in a fix round whose Round message contains gate output." 본문: `theora.gate.json`의 명령 순서(affected → build → vet → test `{affected}` → structurecheck)와 첫 실패 명령 찾기, `--- FAIL:`·`FAIL\t<pkg>`·`[build failed]`·`panic: test timed out` 읽기, 실패 테스트만 `go test ./<pkg> -run '^TestX$' -count=1`로 재현, 바꾸지 않은 패키지의 실패는 재현해 보고 재현되지 않으면 flake 근거를 submit notes에 적고 무관한 테스트를 고치지 않기, `TestPolicyForbiddenIdentifiers`(이름 바꾸기, 테스트 이름 포함), structurecheck hard(자연스러운 경계에서 나누기), `TestPolicyLineBudget`·§3.1 상한(`theora.budget.json`을 측정값으로 올리기), `cmd/affected`가 비-Go 파일을 문자열 경로로 언급한 테스트 패키지를 고르는 규칙. 근거: 0절 실측, DESIGN §3·§6, `cmd/affected/packages.go`.
- `store-and-config` — description: "Use when the Task adds or changes a SQLite table, column, trigger, or a config key." 본문: store는 `core/store/schema.sql`과 DESIGN §5 schema 블록(`TestSchemaMatchesDesign`이 파싱)을 같은 Task에서 바꾸기, migration 예외 목록(§5 첫 문단), `sqlite_tables` 상한, 운영 DB를 열지 않는 테스트. config는 `core/config/config.go` 구조체·검증·`Default`와 DESIGN §11 JSON 블록(`TestConfigDefaultsMatchDesign`이 파싱)을 같은 Task에서 바꾸기, `SaveRoles`·dirty 키 규칙, 설정 반영 시점(§17.46: 다음 run부터). 근거: DESIGN §5·§11·§17.46, OPERATOR-BRIEF 2절의 "DESIGN을 먼저 고치는 경우".
- `engine-tests` — description: "Use when writing or fixing tests in core/engine." 본문: Goal `fake-git-tests` 착륙 뒤의 규칙(§3.3)대로 `newFixture`(가짜 Git)와 `newGitFixture`(실제, 흐름 경계와 git 결과 자체만)를 고르는 법, 가짜에 결과 종류를 더하면 계약 테스트도 더하기, `TestRealGitFixtureCount` 상한, scripted provider와 `testClock`, `until`로 기다리기(`time.Sleep` 금지), `t.Parallel`, 실패 메시지 `engine condition timed out`의 `tasks=`·`logs=` 읽기. 근거: 그때 main의 `core/engine/fixture_test.go`·`fake_git_test.go`, `docs/design/fake-git-tests.md`. 이 skill은 `fake-git-tests`가 착륙한 뒤 쓴다.

**designer.** 이 Goal은 틀만 준다: 역할 이름이 `prepareSpec`의 목록에 있고 `roles/designer/agent.md`가 있으면 `roles/designer/skills/`는 코드 변경 없이 동작한다. 역할 추가·계약·skill 내용은 Goal `designer-chat`이 정한다.

## 6. 기록과 측정

- **기록은 지금 event로 충분하다.** skill 호출은 `tool_call`(payload `name: "skill"`, `arguments: {"name": "<skill>"}`)과 `tool_result`(본문)로 남고, 그 run에 어떤 목록이 주어졌는지는 첫 `model_request`의 instructions에 남는다. §17.35-1이 교훈에 note를 따로 쓰지 않은 것과 같은 이유로 새 표·note를 만들지 않는다.
- **측정 질의** (운영 DB 읽기 전용):
  ```sql
  SELECT r.stage, json_extract(json_extract(e.payload,'$.arguments'),'$.name') AS skill,
         COUNT(DISTINCT r.id) AS runs
  FROM events e JOIN runs r ON r.id = e.run_id
  WHERE e.kind = 'tool_call' AND json_extract(e.payload,'$.name') = 'skill'
  GROUP BY 1, 2;
  ```
- **운영 세션이 잴 것** (Task 3 착륙 뒤 implement run 30개, 브리핑 10건 뒤): skill별 불러온 비율(해당 상황인 run 중: `gate-failure`는 Round 메시지에 gate 출력이 있던 run, `store-and-config`는 diff에 `schema.sql`·`config.go`가 있는 run), 불러온 run과 안 불러온 run의 다음 gate 통과율, `TestSchemaMatchesDesign`·`TestConfigDefaultsMatchDesign` 실패 수, `AGENTS.md`·`IMPLEMENTER-BRIEF.md` `read_file` 수(붙인 뒤 `AGENTS.md`는 0에 가까워야 한다), 브리핑 답의 길이. 해당 상황에서 한 번도 불리지 않은 skill은 description을 고치거나 상시 계약으로 옮길지 정한다. 수치는 이 절에 적는다.

## 7. DESIGN 반영

- §7.2 루프 의사코드의 `instructions=role agent.md + tool 설명` → `instructions=§7.7 순서`.
- §7.3 tool 표에 `skill` 행: 역할 = skill이 있는 역할, 인자 `name`(목록의 enum), 동작 = 이번 run에 읽은 본문을 그대로 반환, 모르는 이름은 tool 오류.
- §7.7 첫 항목을 3절의 다섯 블록 순서로 바꾼다 (AGENTS.md 블록·skill 블록·실패 처리 포함).
- §12에 항목 하나: `roles/<role>/skills/<name>.md`의 형식·상한(2절), 상시 계약과 skill의 기준(1-2), skill은 tool·권한을 더하지 않는다는 것. 마지막 항목 "여섯 파일 모두 4,000자 이상 16,000자 이하"는 `agent.md`에만 해당한다고 적는다.
- §17.13 "역할 계약 `roles/briefer/agent.md`" 문장 뒤에 브리핑 형식(5절 요지)과 skill 둘의 이름.
- 새 §17.x 절은 만들지 않는다 (근거와 측정은 이 설계 파일).

## 8. 하지 않는 것

- 기존 계약 문장을 skill로 옮기기. reviewer(15,879자)의 Goal review 절(1,269자)처럼 run 종류마다 반드시 필요한 문장은 모델이 고르는 skill이 아니라 엔진이 아는 run 종류로 packet에 넣는 쪽이 맞다. 필요해지면 따로 설계한다.
- `agent.md` 상한(16,000자) 변경, `instructions.md`로 이름 바꾸기, 디렉터리형 skill·부속 파일·`deferred`·skill 검색 tool.
- 대상 프로젝트 저장소에 두는 프로젝트별 skill(예: 저장소 루트 `theora.skills/`). 지금 대상은 Theora 하나이고 `roles/`가 곧 이 저장소다. 두 번째 프로젝트를 돌릴 때 `theora.gate.json`처럼 대상 저장소 쪽 위치를 더한다.
- skill 사용을 위한 새 표·note·콘솔 화면. 6절의 질의로 잰다.
- 엔진이 상황을 보고 skill을 골라 넣기 (Jev·규칙 기반 자동 주입). 6절 측정에서 "불러야 할 때 안 부른다"가 확인되면 그때 정한다.
- maestro·briefer·curator에 `AGENTS.md` 붙이기, `AGENTS.md`·`IMPLEMENTER-BRIEF.md` 내용 정리 (사람 세션용 문서다. 측정 뒤 따로).

## 9. Task (Goal `role-contracts`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`skill-tool` — 역할 skill 목록과 `skill` tool, implementer·reviewer·babysitter의 AGENTS.md** (약 130줄 + 테스트) — 2·3·4·7절(§7.2·§7.3·§7.7·§12). 완료 조건 테스트(새 `core/agent/skills_test.go`): `TestSkillsListedAndLoaded`(임시 `role_contracts`에 implementer `agent.md`와 skill 둘 → 첫 요청 instructions가 `agent.md + "\n\n" + toolInstructions + "\n\n" + skill 블록 + "\n\n" + 교훈` 순서이고 목록이 이름순, tools 맨 끝이 `enum` 두 이름의 `skill`; scripted `skill` 호출의 `function_call_output`이 본문 그대로이고 run은 계속된다; 모르는 이름은 `tool_error: unknown skill`; 인자 `path` 같은 다른 키는 tool 오류; 첫 run 뒤 파일을 바꾸면 다음 run이 새 본문, 같은 run 안에서는 처음 읽은 본문), `TestSkillFilesInvalidSkipped`(머리 세 줄이 틀림·description 없음·201자·줄바꿈·이름 `Bad_Name`·본문 16,001자·21번째 파일은 빠지고 나머지는 목록에 있으며 run은 성공), `TestNoSkillsKeepsRequest`(`skills/`가 없으면 instructions와 tools가 지금 값과 같다 — briefer·maestro·babysitter·curator·reviewer·implementer 각각), `TestRepositoryInstructionsPrepended`(worktree에 `AGENTS.md`가 있으면 `repositoryRoles`(implementer·reviewer·babysitter)의 instructions가 3-1의 머리와 본문으로 시작하고 maestro·briefer·curator는 아니다; 16,001자면 붙이지 않는다), `TestRoleSkillFilesValid`(저장소 `roles/<role>/skills/*.md`(여섯 역할 이름을 문자열로 나열)가 모두 2절 형식이고 역할당 20개 이하 — 이 Task에서는 파일이 없어 통과), 기존 `TestBrieferContract`·`TestMaestroRoleContract`·`TestBabysitterEndsWithOkOrNudge`·`TestLessonsAppendedToImplementerInstructions`·`TestRoleContractReadForEachRun` 통과. `TestAffectedSelectsAgentForSkillFiles`(`skills_test.go`에: 저장소 루트(`../..`)에서 `go run ./cmd/affected`를 `os/exec`로 실행하고 stdin에 `roles/briefer/skills/x.md`·`roles/implementer/skills/y.md` 두 줄을 넣어 출력 줄에 `./core/agent`가 있다 — implementer의 `run` tool은 파이프·stdin을 쓸 수 없으므로 이 테스트를 `go test ./core/agent -run 'Skill' -count=1`로 돌려 확인한다. 실패하면 `TestRoleSkillFilesValid`의 경로 문자열을 고친다). 변경 허용 경로: `core/agent/loop.go`, `core/agent/types.go`, `core/agent/maestro.go`, 새 `core/agent/skills.go`, 새 `core/agent/skills_test.go`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `theora.budget.json`. touches: `core/agent/loop.go`, `core/agent/types.go`, `core/agent/maestro.go`, `core/agent/skills.go`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`. deps: 없음.
   brief — 왜: 역할 계약은 모든 run에 들어가 16,000자 안에서만 늘 수 있고(reviewer 15,879), 상황별 절차를 더할 곳이 없으며, run의 40–85%가 `AGENTS.md`를 tool로 따로 읽는다. 무엇을: `roles/<role>/skills/*.md`를 run 시작 때 읽어 이름·설명을 instructions에 나열하고 `skill` tool로 본문을 돌려주며, 세 역할에는 `AGENTS.md`를 앞에 붙인다. 어떻게: `prepareSpec`이 파일을 읽어 `Spec.Skills`에 두고, `specTools`가 skill이 있을 때만 tool을 더하고, loop가 terminal 처리 전에 `skill` 호출을 받는다. 형식이 틀린 파일은 WARN 뒤 건너뛴다.

2. **`briefer-skills` — 브리핑 형식과 briefer skill 둘** (계약 약 2,000자 + skill 2개) — 5절 briefer, 7절 §17.13. 완료 조건 테스트: `TestBrieferContract`(instructions = `agent.md` + `briefToolInstructions` + skill 블록이고 블록에 `explain-stuck`·`usage-briefing`이 있으며 tools 맨 끝이 `skill`. 계약은 4,000–16,000자), `TestRoleContractsLengthAndContent`에 briefer 항목(`## How to brief`, `explain-stuck`, `usage-briefing`, `1,500`), `TestBrieferSkillsContent`(`brief_test.go`에: `explain-stuck` 본문에서 `needs_input`이 나오는 문단에 `Maestro`가 있고, `empty_candidate`가 나오는 문단에 `new attempt`와 `max_attempts`가 있으며, `merged_gate_failed`가 나오는 문단에 `same attempt`와 `max_fix_rounds`가, `merge_conflict`가 나오는 문단에 `conflict round`가 있고, `escalate`가 있다. `agent.md`의 `## How to brief` 절에 `Maestro`·`escalate`·`limit=true`가 있고 그 절의 `needs_input`이 나오는 문장에 `Maestro`가 있다. `usage-briefing`에 `cached`·`max_total_tokens`가 있다), `TestRoleSkillFilesValid` 통과. 변경 허용 경로: `roles/briefer/agent.md`, 새 `roles/briefer/skills/explain-stuck.md`, 새 `roles/briefer/skills/usage-briefing.md`, `core/agent/brief_test.go`, `core/agent/packet_test.go`, `docs/core/design/17-13-briefing.md`. touches: `roles/briefer/agent.md`, `roles/briefer/skills/explain-stuck.md`, `roles/briefer/skills/usage-briefing.md`, `docs/core/design/17-13-briefing.md`. deps: `skill-tool`.
   brief — 왜: 브리핑 답이 묻지 않은 엔진 내부·quota까지 늘어놓고(1번 브리핑), 멈춘 Task·사용량 질문에 필요한 실패 종류·예산식이 계약에 없다. 무엇을: 계약에 상시 브리핑 형식 절을 더하고, 멈춤 설명과 사용량 설명을 skill로 둔다. 어떻게: 5절 목록대로 쓰고, 실패 종류·출력 형식은 DESIGN과 `core/briefer`에서 확인한 것만 적는다.

3. **`implementer-skills` — implementer skill `gate-failure`·`store-and-config`** (skill 2개) — 5절 implementer. 완료 조건 테스트(새 `core/agent/implementer_skills_test.go`): `TestImplementerSkillsContent`(`gate-failure`에 `theora.gate.json`·`--- FAIL`·`-count=1`·`TestPolicyForbiddenIdentifiers`·`structurecheck`·`theora.budget.json`, `store-and-config`에 `schema.sql`·`TestSchemaMatchesDesign`·`TestConfigDefaultsMatchDesign`·`sqlite_tables`·`§17.46`이 있다), `TestRoleSkillFilesValid` 통과. 변경 허용 경로: 새 `roles/implementer/skills/gate-failure.md`, 새 `roles/implementer/skills/store-and-config.md`, 새 `core/agent/implementer_skills_test.go`. touches: `roles/implementer/skills/gate-failure.md`, `roles/implementer/skills/store-and-config.md`. deps: `skill-tool`.
   brief — 왜: gate 실패의 원인 찾기와 schema·config 변경의 같은 Task 규칙은 해당 run에만 필요해서 상시 계약에 넣기엔 크다. 무엇을: 두 상황의 절차를 skill로 쓴다. 어떻게: 0절 실측과 DESIGN §3·§5·§6·§11·§17.46, `cmd/affected/packages.go`에서 확인한 사실만 적고 명령은 run_allow 안의 것만 쓴다.

4. **`engine-tests-skill` — implementer skill `engine-tests`** (skill 1개) — 5절 implementer. 완료 조건 테스트: `TestImplementerSkillsContent`에 `engine-tests` 항목(`newFixture`, `newGitFixture`, `fake_git_contract_test.go`, `until`, `time.Sleep`)을 더하고 통과, `TestRoleSkillFilesValid` 통과. 본문의 함수·파일 이름은 이 Task의 base에 실제로 있는 것만 쓴다 (`until-progress`가 착륙해 있으면 `waitProgress`와 실패 문구도). 변경 허용 경로: 새 `roles/implementer/skills/engine-tests.md`, `core/agent/implementer_skills_test.go`. touches: `roles/implementer/skills/engine-tests.md`. deps: `implementer-skills`, `fake-git-tests/fake-convert`.
   brief — 왜: `core/engine` 테스트가 gate 실패의 절반이고 fixture 규칙이 `fake-git-tests`로 바뀐다. 무엇을: 그 규칙대로 engine 테스트를 쓰고 읽는 절차를 skill로 둔다. 어떻게: 착륙한 `fixture_test.go`·`fake_git_test.go`와 `docs/design/fake-git-tests.md`를 읽고 그대로 적는다.

Task가 넷이므로 엔진이 등록 때 마지막 `goal-review`를 덧붙인다.

이 Goal의 다른 Goal 의존: `engine-tests-skill`만 `fake-git-tests/fake-convert`(G-116)에 의존한다. 나머지 셋은 다른 Goal에 의존하지 않는다. Goal `designer-chat`이 `designer` 역할을 더하면 skill은 코드 변경 없이 그 역할에도 쓰인다.
