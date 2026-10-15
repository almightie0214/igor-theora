# 설계와 브리핑을 결과 기준으로 한다 (outcome-first)

설계자는 사용자를 grill해 "무엇이 어떻게 되어야 하는가"를 확정한 뒤에만 초안을 쓰고, 초안은 결과 → 부족한 것 → 묶은 Task 순서이며, 브리핑과 Goal 리뷰는 그 결과 기준으로 남은 것을 말한다.

## 0. 결과

**사용자 요청 (2026-10-13).** "'A와 같은 기능을 만들자!' 보다 'B 같은 결과가 되게끔 하고싶다.'와 같이 원하는 결과를 확정하고 설계에 나아가는 것", "브리핑에서도 'B가 되려면 무엇이 부족하다.'와 같이 goal의 지향점으로부터 무엇이 안 되고 있는지", "task는 부족한 것들을 나열한 후에 적절한 사이즈가 되도록 묶거나 나눠야지", "설계 채팅에서 유저가 원하는 기능을 말했을 때 '무엇이 어떻게 되어야 하는가'를 제대로 설명할 수 있을 때까지 설계자가 유저를 grilling".

**결정 (사용자, 2026-10-13).**
1. Goal 제목은 "무엇을 무엇으로 한다"처럼 간결하게 쓴다. 결과 문장과 확인 방법은 제목이 아니라 내용에 쓴다.
2. Task는 부족한 것 하나가 아니다. 부족한 것을 모두 나열한 뒤 적절한 크기로 묶거나 나눈다.
3. `grill`은 사용자에게 질문을 계속 던져 그 Goal의 지향점을 정확히 파악하는 skill이다. 설계자가 충분하다고 판단하면 "초안으로 작성할까요?"라고 묻고, 사용자가 동의하면 grilling이 끝난다.
4. 지금의 `grill`(초안 자체 점검)은 `sketch-review`로 이름을 바꾼다.
5. `brainstorm`은 없앤다.

**결과.**
- 설계 채팅에서 사용자가 기능을 말하면, 설계자는 초안 대신 지향점을 묻는 질문을 먼저 한다. 사용자가 "초안으로 작성할까요?"에 동의하기 전에는 `save_draft`를 하지 않는다.
- 저장된 초안은 `## 0. 결과`(결과 문장·확인 방법) → `## 1. 부족한 것` → 설계 → 하지 않는 것 → Task 순서이고, Task마다 맡는 부족한 것 번호가 있으며, 모든 부족한 것이 어느 Task나 하지 않는 것에 들어 있다. 카드의 `summary`가 결과 문장이다.
- Telegram 브리핑은 진행 중 Goal마다 결과(summary)와 그 결과까지 남은 것을 먼저 말하고, 단계(stage)는 막힌 이유를 설명할 때만 쓴다.
- Goal 리뷰는 설계 §0의 결과와 확인 방법이 main에서 성립하는지를 판정하고, 성립하지 않는 부분을 blocking finding으로 낸다.

**확인 방법.**
1. 계약·skill 테스트: designer 계약에 grilling 게이트("초안으로 작성할까요?")·새 초안 형식·제목 형식이 있고, skill은 `grill`·`sketch-review` 둘뿐이며 `brainstorm`이 없다.
2. 브리핑 packet 테스트: 진행 중 Goal의 id·제목·summary가 `# Goal outcomes`에 있고 done·closed Goal과 빈 summary는 없다.
3. 착륙 뒤 운영 확인: 설계 채팅에 "X 기능 만들어줘"를 보내면 첫 답이 질문이고 초안이 저장되지 않는다. Telegram "지금 어때?"의 답이 Goal별 결과와 남은 것으로 시작한다.

## 1. 부족한 것

1-1. **초안 전 게이트가 없다.** `brainstorm`은 "요구가 충분히 명확해지면 초안"이며 사용자 동의를 요구하지 않는다 (`roles/designer/skills/brainstorm.md:13`). 계약은 skill 선택을 모델에 맡긴다 (`roles/designer/agent.md:54`).
1-2. **`grill`이 사용자가 아니라 초안을 공격한다.** `roles/designer/skills/grill.md:2-4` ("a draft exists … attack the draft"). 이름의 출처는 legacy `goal draft`의 Challenge 단계다 (`docs/design/designer-chat.md:30`).
1-3. **제목 규칙이 결과 문장이다.** `roles/designer/agent.md:15`("short Korean result sentence as the title"), `:36`("The Goal title is the Korean result sentence"), 정본 `docs/design/designer-chat.md` 4절 3항.
1-4. **초안 형식에 결과·확인 방법과 부족한 것 목록이 없다.** 형식은 제목 → 한 줄 요약 → `## 0. 관측` → 설계 → 하지 않는 것 → Task이다 (`roles/designer/agent.md:17-24`). Task 단락에 맡은 부족분이 없다 (`:26-30`). 카드 `summary`의 내용 규칙이 없다 (`:36`; 형식만 `core/graph/spec.go:127` 한 줄 ≤ 200자).
1-5. **브리핑 packet에 Goal의 결과가 없다.** Snapshot의 Goal 줄은 `id status - - - -`뿐이다 (`core/briefer/packet.go:63`). 제목도 없어서 계약의 `<goal-id> (<title>)` 머리는 `task(ref)`를 따로 불러야 한다 (`roles/briefer/agent.md:17`).
1-6. **브리핑 순서가 단계 기준이다.** "running → user action needed → stopped/waiting → ready → not started" (`roles/briefer/agent.md:17`).
1-7. **Goal 리뷰 기준이 "purpose/design" 대조다.** 결과·확인 방법이 성립하는지 묻지 않는다 (`roles/reviewer/agent.md:23`). reviewer 계약은 15,996자로 상한 16,000자(`core/agent/packet_test.go:111`)까지 4자 남았다.
1-8. **옛 정의가 테스트와 문서에 박혀 있다.** `core/agent/packet_test.go:102`(designer 단어 `brainstorm`·`grill`·`## 0. 관측`), `core/agent/skills_test.go:323-330`(두 skill의 description·단어), `core/engine/designer_test.go:533`(instructions에 `brainstorm:`·`grill:`), `docs/design/designer-chat.md` 4절 3항, `AGENTS.md`의 설계 문장(형식 언급 없음).

## 2. 설계 채팅의 grilling

1. **게이트 (`agent.md` 상시 규칙).** 새 대화이거나 저장된 초안이 없으면, 설계자는 `grill`을 불러 사용자에게 묻는다. 설계자가 결과 문장과 확인 방법을 말할 수 있다고 판단하면 그 둘을 `reply`에 보이고 "초안으로 작성할까요?"로 끝낸다. 다음 사용자 메시지가 동의일 때만 초안을 쓰고 `save_draft`한다. 동의가 아니면 계속 grill한다. 사용자가 결과 문장을 보기 전에 "초안 써줘"라고 해도 바로 쓰지 않고, 그때까지 파악한 결과 문장과 확인 방법을 보이고 "초안으로 작성할까요?"를 묻는다.
2. **결과가 바뀌는 수정.** 초안이 있는 대화에서 사용자 요청이 §0 결과를 바꾸면, 바뀐 결과 문장을 보이고 같은 질문("초안을 고칠까요?")에 동의를 받은 뒤 저장한다. 결과를 바꾸지 않는 수정(경로·테스트·Task 묶음)은 지금처럼 바로 고친다.
3. **`skills/grill.md` (새로 씀).** description: "Use until the person agrees to drafting; keep asking what must happen, for whom, and how it will be checked." 본문:
   - 한 번에 질문 하나. 이미 답한 것은 다시 묻지 않는다.
   - 사용자가 기능·수단을 말하면 "그게 되면 무엇이 달라지나"로 결과에 되돌린다.
   - 모호한 답에는 구체적인 장면을 묻는다 (누가, 어디서, 무엇이 보이거나 남아야 하나).
   - 확인 방법(관측할 수 있는 판정)과 실패·경계·하지 않을 것을 묻는다.
   - 사용자가 방향을 정하지 못하면 선택지 2–3개를 장단점·비용과 함께 내고 권고 하나를 붙인다 (brainstorm에서 남기는 유일한 부분).
   - 저장소 근거로 답할 수 있는 것은 묻지 않고 읽어서 확인한다.
   - 끝: 결과 문장과 확인 방법을 보이고 "초안으로 작성할까요?".
4. **`skills/sketch-review.md`.** 지금 `grill.md`의 본문 그대로, 이름·제목만 바꾸고 예산 문구 하나를 고친다: "touches, tests and any needed budget file"(`grill.md:12`)은 계약(`agent.md:41`)·DESIGN §3.1과 어긋나므로 "touches and tests; never `theora.budget.json` (a global rule raised by the engine after Maestro approval)"로 바꾼다. 체크리스트에 두 줄을 더한다: 모든 `## 1. 부족한 것` 항목이 Task나 하지 않는 것에 들어 있는가, 각 Task의 완료 조건 테스트가 맡은 부족분이 채워졌음을 판정하는가. description은 지금 문장 그대로다.
5. **`skills/brainstorm.md` 삭제.**

## 3. 초안 형식과 카드

1. **제목.** `# <무엇을 무엇으로 한다> (<id>)`. 간결한 한국어 동사구, 40자 이하. Task 제목도 같은 형식이다.
2. **순서.**
   1. 제목 줄, 한 문장 요약.
   2. `## 0. 결과`: 요청 원문, 사용자 결정, 결과(관측할 수 있는 상태), 확인 방법(테스트·운영 확인). 각 확인의 리뷰 전 필수·착륙 뒤 운영 관찰 구분, 담당·환경·관찰 결과·남길 근거 및 실행 불가 항목의 사용자 결정은 [check-evidence §2](check-evidence.md#2-설계에서-확인의-경계를-정한다)를 따른다.
   3. `## 1. 부족한 것`: 지금 상태에서 결과까지 빠지거나 깨진 것, 번호 `1-n`, 각 항목에 직접 확인한 `파일:행`. 재사용할 기존 동작도 여기 적는다 (지금의 `## 0. 관측` 내용이 여기로 온다).
   4. 번호 붙인 설계 절, `하지 않는 것`, `## N. Task`.
3. **Task 묶기.** 부족한 것을 모두 나열한 뒤, 한 implementer run(약 300줄 이하) 크기로 묶거나 나눈다. 같은 파일·같은 동작 경계의 부족분은 묶고, 큰 부족분은 동작 경계에서 나눈다. Task 단락에 `부족한 것: 1-2, 1-5`를 적는다. 모든 부족한 것은 Task 하나 이상이나 하지 않는 것에 들어간다. Task에는 해당 구현자가 리뷰 전에 충족할 완료 조건을 두고 사후 관찰과 섞지 않으며, 확인 시점·담당·환경·근거의 세부 규칙은 [check-evidence §2](check-evidence.md#2-설계에서-확인의-경계를-정한다)를 따른다.
4. **카드.** `summary` = §0의 결과를 한 줄(≤ 200자)로. `title` = 설계 제목. 엔진·스키마는 바꾸지 않는다 (`summary`는 이미 있는 선택 필드다).
5. **운영 세션의 설계.** `AGENTS.md`의 설계 문장에 "형식은 designer 계약과 같다(결과 → 부족한 것 → Task)"를 더한다. Claude Code 운영 세션이 쓰는 설계도 같은 형식이다.

## 4. 브리핑

1. **packet.** `# Snapshot` 표 앞에 `# Goal outcomes`를 둔다: done·closed가 아닌 Goal마다 `<goal>\t<title>\t<summary>` 한 줄 (summary가 비었으면 `-`). 예약 Goal은 지금처럼 빠진다. 표 형식과 나머지 Snapshot은 그대로다 (`core/briefer/packet.go` `briefStatus`).
2. **`## How to brief`.** Goal마다 `<goal-id> (<title>)` 아래 첫 줄에 결과(summary), 다음에 "남은 것": done이 아닌 Task를 사용자 행동 필요 → 막힘·대기(Maestro 처리 중) → 진행 중 → 시작 전 순으로, 각 줄은 `<goal>/<task> 「<title>」 — <지금 상태 한 마디>`. 끝난 Task는 개수만 쓴다. attempt·round·경과 같은 단계 세부는 막힌 이유를 설명할 때와 질문이 물을 때만 쓴다. summary가 `-`인 Goal은 제목만 쓴다. 사용자 행동 필요의 정의(Maestro 인계만), `answer`의 뜻, 엔진 내부·quota 언급 조건, 시각 규칙, 두 skill은 그대로다.

## 5. Goal 리뷰

`roles/reviewer/agent.md` `## Goal review`의 "check Goal purpose/design, cross-Task mismatches and omissions"를 "when the design has `## 0. 결과`, check whether that outcome and its checks now hold on main, then design, cross-Task mismatches and omissions; an outcome that does not hold is blocking"으로 바꾼다. 늘어나는 글자는 같은 절의 다른 문장을 줄여 상한 16,000자 안에 둔다 (테스트가 지킨다). `## 0. 결과`가 없는 설계(옛 `## 0. 관측` 형식 포함)는 지금처럼 목적·설계와 대조하며, 선언하지 않은 결과로 blocking finding을 내지 않는다. `core/graph/goal_review.go:39`의 Task spec 문장은 바꾸지 않는다.

## 6. 하지 않는 것

1. 엔진이 결과 문장·확인 방법·부족한 것 대응을 기계적으로 검증하는 것 (카드 검증 `ParseGoalSpec`·`save_draft` 거부). 계약과 `sketch-review`로 둔다. 어기는 초안이 실제로 나오면 그때 검증을 더한다.
2. Goal JSON에 `outcome`·`checks` 같은 새 필드. `summary`와 설계 §0으로 충분하다.
3. 등록된 옛 Goal의 제목·summary 고치기.
4. Maestro 계약의 보고 방식 변경, 콘솔 Goal 화면에 결과 표시 강조.
5. grilling 동의를 store에 기록하는 상태 (대화 기록에 이미 남는다).

## 7. DESIGN에 쓰는 곳

- §12 (`12-roles.md`): designer 항목에 "제목·초안 형식·grilling 게이트·skill은 outcome-first 2–3절" 한 문장, briefer 항목에 "결과 기준 브리핑은 outcome-first 4절" 한 문장.
- `docs/design/designer-chat.md` 4절 3항: 첫머리에 "제목·초안 형식·skill(`grill`·`sketch-review`, brainstorm 없음)은 outcome-first 2–3절로 대체" 한 줄.
- `docs/core/design/17-13-briefing.md`: "브리핑 형식과 skill" 문단 끝에 "Goal별 결과 기준 순서는 outcome-first 4절" 한 문장.

## 8. Task (Goal `outcome-first`)

설계는 이 파일이 정본이다. 테스트는 실제 provider·Telegram 네트워크와 운영 `.theora/`를 쓰지 않는다. 계약 길이 4,000–16,000자(`TestRoleContractsLengthAndContent`)를 지킨다.

1. **`designer-grill` — 설계자를 결과 확정 뒤 초안으로 한다** (약 220줄, 대부분 계약 문서) — 2·3절, 7절의 designer 두 줄. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-8(designer 부분). `roles/designer/agent.md`(게이트·제목·초안 형식·Task 묶기·summary·skill 문단), `skills/grill.md` 새로 씀, `skills/sketch-review.md`(옛 grill 본문 + 두 줄), `skills/brainstorm.md` 삭제, `AGENTS.md` 한 문장, 7절의 `12-roles.md` designer 문장과 `designer-chat.md` 4절 3항 한 줄. 완료 조건 테스트: `TestRoleContractsLengthAndContent`의 designer 단어를 `grill`·`sketch-review`·`초안으로 작성할까요?`·`## 0. 결과`·`## 1. 부족한 것`·`부족한 것:`·`summary`로 바꾸고 `brainstorm`·`## 0. 관측`이 계약에 없음을 단언, `TestDesignerSkillsContent`가 `grill`(위 description, 단어 `one question`·`초안으로 작성할까요?`·`확인`·`2–3`)과 `sketch-review`(옛 grill description, 옛 단어 + `1. 부족한 것`)를 검사하고 skill 디렉터리에 정확히 두 파일만 있음을 단언, `TestDesignRunUsesRepositoryContract`가 `grill:`·`sketch-review:`를 요구하고 `brainstorm:`이 없음을 단언. 변경 허용 경로: `roles/designer/agent.md`, `roles/designer/skills/`, `AGENTS.md`, `docs/core/design/12-roles.md`, `docs/design/designer-chat.md`, `core/agent/packet_test.go`, `core/agent/skills_test.go`, `core/engine/designer_test.go`. touches: `roles/designer/agent.md`, `roles/designer/skills/grill.md`, `roles/designer/skills/sketch-review.md`, `roles/designer/skills/brainstorm.md`, `AGENTS.md`, `docs/core/design/12-roles.md`, `docs/design/designer-chat.md`. deps: 없음.
   brief — 왜: 설계자가 기능 요청을 바로 초안으로 만들어 결과가 확정되지 않은 설계가 나온다. 무엇을: grill로 결과를 확정하고 "초안으로 작성할까요?" 동의 뒤에만 결과 → 부족한 것 → 묶은 Task 형식의 초안을 쓰는 설계자. 어떻게: 계약과 skill 파일만 바꾸고 skill 로딩·`save_draft` 경로는 그대로 쓴다.

2. **`brief-outcome` — 브리핑과 Goal 리뷰를 결과 기준으로 한다** (약 120줄) — 4·5절, 7절의 briefer·17.13 문장. 부족한 것: 1-5, 1-6, 1-7, 1-8(briefer 부분). `core/briefer/packet.go`의 `# Goal outcomes`, `roles/briefer/agent.md` `## How to brief`, `roles/reviewer/agent.md` `## Goal review` 문장(길이 유지), `12-roles.md` briefer 문장, `17-13-briefing.md` 한 문장. 완료 조건 테스트: `TestBriefPacketGoalOutcomes`(진행 중 Goal 둘 — summary 있음·없음 — 과 done Goal 하나, closed Goal 하나: `# Goal outcomes`가 `# Snapshot`보다 앞에 있고 진행 중 둘만 `<goal>\t<title>\t<summary 또는 ->`로 나오며 예약 Goal·done·closed는 없음, Snapshot 표 머리 줄은 그대로), `TestRoleContractsLengthAndContent`의 briefer 단어에 `# Goal outcomes`·`남은 것`을 더하고 `running → user action needed`가 없음을 단언, reviewer 단어에 `outcome`·`## 0. 결과`를 더하고 길이 16,000자 이하. 기존 brief packet 테스트 통과. 변경 허용 경로: `core/briefer/packet.go`, `core/briefer/packet_test.go`, `roles/briefer/agent.md`, `roles/reviewer/agent.md`, `core/agent/packet_test.go`, `docs/core/design/12-roles.md`, `docs/core/design/17-13-briefing.md`. touches: `core/briefer/packet.go`, `roles/briefer/agent.md`, `roles/reviewer/agent.md`, `docs/core/design/12-roles.md`, `docs/core/design/17-13-briefing.md`. deps: 없음.
   brief — 왜: 브리핑과 Goal 리뷰가 Goal의 결과를 모르거나 묻지 않아, "무엇이 남았나" 대신 단계 목록과 diff 대조만 나온다. 무엇을: packet에 Goal별 결과(summary)를 넣고, 브리핑은 결과까지 남은 것을, Goal 리뷰는 §0 결과의 성립 여부를 말한다. 어떻게: 이미 있는 `summary` 필드와 설계 §0을 쓰고 엔진 흐름은 바꾸지 않는다.

두 Task는 `core/agent/packet_test.go`와 `12-roles.md`를 같이 고친다 (다른 줄). 엔진의 touches 직렬화가 순서를 정한다.
