# 결과 확인 카드를 초안 요청으로 바꾼다 (draft-on-request)

설계자는 사람이 초안을 요청할 때까지 결과·대상·확인 방법을 묻고, 더 물을 것이 없으면 결정 카드 없이 답 글로 "초안 만들까요?"를 물으며, 초안 요청이나 그 물음에 대한 동의를 받으면 다시 묻지 않고 초안을 쓴다.

## 0. 결과

**처음 요청.** "이 '이 결과로...' 는 좀 별로인것 같아. 앞 카드에서 고칠걸 다 말해놔도 저게 뜨는게 좀 불편해." 첨부 화면에는 앞 질문에 모두 답한 뒤에도 `아래 결과로 설계를 진행할까요?` 결정 카드(`이 결과로 설계`·`고칠 점이 있음`·`직접 입력`)가 다시 뜬 모습이 담겨 있다.

**사람이 정한 것.**
- 확인을 생략하는 시점: 사람이 초안을 만들자고 할 때까지 계속 묻는다(grill).
- 확인이 필요할 때 묻는 방식: 카드 없이 답 글로만 묻는다.
- 초안 고치기: 사람이 "초안 좀 고치자"고 하고 고칠 점을 말하면 같은 방식으로 묻는다. 더 물을 게 없으면 그때 묻는다.
- 더 물을 게 없으면 "초안 만들까요?"라고 묻는다.

**결과.**
- 새 초안: 설계자는 결과·대상·확인 방법을 계속 묻는다. 더 물을 것이 없으면 결과와 확인 방법을 답 글로 보이고, 결정 카드 없이 "더 여쭐 것은 없습니다. 초안 만들까요?"처럼 묻는다. 사람이 그렇다고 하거나 먼저 "초안 만들자"고 하면 다시 묻지 않고 같은 run에서 초안을 써 저장하고 검토를 요청한다.
- 초안 고치기: 저장된 초안을 고치자는 요청에는 같은 방식으로 고칠 점을 묻는다. 더 물을 것이 없으면 답 글로 "초안 고칠까요?"를 묻고, 동의하거나 바로 고치라고 하면 고쳐 저장한다.
- "이 결과로 설계할까요?"처럼 결과 동의만 묻는 결정 카드는 띄우지 않는다. 다른 독립 결정을 묻는 결정 카드는 그대로 쓴다.
- 그대로인 것: `# Review findings` 대응(엔진이 진행), 결정 카드 답 턴의 등록 제한(review만), 초안 동의와 등록 승인의 구분.

**확인.**
- 검토 전 필수 검사(Task `checks`): `["go","test","./core/agent","-run","^TestRoleFiles$","-count=1"]`. 후보 gate가 이 명령을 후보 판본에서 실행해 `Gate results:`로 리뷰어에게 넘긴다. `TestRoleFiles`(`core/agent/contract_role_files_test.go:31`)의 하위 검사 `RoleContractsLengthAndContent`는 설계자 계약에서 새 규칙 문구(초안 요청까지 묻기, 결정 카드 없이 묻기, `초안 만들까요?`, `초안 고칠까요?`)를 확인하고, `DesignerSkillPlacement`(같은 파일 :38)·`SkillsCarryNoContractRules`는 skill 배치와 skill의 계약 문구 반복 금지를 확인한다. 옛 문구(`I will design this outcome`, `Shall I revise the draft?`, `Only if the next user message or card answer agrees`)를 요구하던 줄은 새 문구로 바꾼다. 저장소 전체 테스트는 기존 gate가 맡는다. 등록 전 확인: 이 명령을 `-v`와 함께 main(11139496) checkout에서 실행해 `RoleContractsLengthAndContent`·`DesignerSkillPlacement`·`SkillsCarryNoContractRules`를 포함한 하위 검사 PASS와 `ok github.com/almightie0214/igor-theora/core/agent`, exit 0을 봤다(새 단언은 아직 없다).
- 착륙 뒤 관측: 코리스 님이 콘솔 설계 대화에서 직접 본다. (1) 질문에 모두 답한 뒤 결과 확인 결정 카드가 뜨지 않고, 더 물을 게 없으면 답 글로 "초안 만들까요?"를 묻는지. (2) "초안 만들자"고 하면 다시 묻지 않고 초안이 저장되고 검토가 요청되는지. (3) 저장된 초안에 "초안 좀 고치자"고 하면 고칠 점을 묻고, 끝에 답 글로 "초안 고칠까요?"를 묻는지. 증거는 그 대화 기록 자체다.

## 1. 빈 곳

모두 main(`11139496`)에서 직접 읽었다. 프로젝트 checkout도 이 판본이다. 설계자 계약은 매 턴 계약(`roles/designer/agent.md`)과 상황별 skill(`roles/designer/skills/draft.md`·`grill.md` 등)로 나뉘어 있다(DESIGN §12.6, `docs/core/design/12-roles.md:139`).

1. 설계자 계약이 결과 동의를 따로 받게 한다. `roles/designer/agent.md:41`은 결과와 확인 방법을 "reply or a decision card"로 보이고 동의("I will design this outcome")를 물으며, "Only if the next user message or card answer agrees" 초안을 쓰고 "Even a request meaning \"write the draft\" requires this confirmation first."라고 한다. 앞 카드에서 다 답해도 동의 카드가 한 번 더 뜨는 원인이다. 엔진 쪽에 이 확인을 강제하는 코드는 없다(`core/` 검색에서 이 문구는 테스트에만 나온다).
2. 저장된 초안의 §0을 바꾸는 요청에도 "Shall I revise the draft?"를 따로 묻고, 결과를 바꾸지 않는 수정은 묻지 않고 바로 저장한다(`roles/designer/agent.md:43`). 정하신 "초안 좀 고치자 → 묻기 → 초안 고칠까요?" 흐름과 다르다.
3. `roles/designer/agent.md:51`이 grill을 "until the outcome gate permits drafting"까지 쓰라고 한다. 같은 표현이 저장 규칙을 가진 `roles/designer/skills/draft.md:63`("Once the outcome gate permits drafting or revision")에도 있다.
4. `roles/designer/skills/grill.md:2`의 설명이 "Use until the person agrees to drafting"이다.
5. `roles/designer/tools.md:17`이 "card agreement may start drafting and review"라고 해 결정 카드 동의를 초안 시작 조건으로 적는다.
6. DESIGN §20.5(`docs/core/design/20-design-chat.md:134`)가 `이 내용으로 설계하겠습니다.`로 동의를 묻고 "일반 reply나 결정 카드로 물을 수 있으며", 초안 요청이 먼저 와도 이 확인을 먼저 한다고 적는다. §12.6(`docs/core/design/12-roles.md:139`)은 grill을 "결과 동의를 구하는 `grill`"로 부른다.
7. 계약 문구 테스트가 옛 문구를 고정한다. `core/agent/contract_role_files_test.go:258`의 `designerFileTexts`가 `"I will design this outcome"`, `"Shall I revise the draft?"`, `"Only if the next user message or card answer agrees"`를 요구한다.

재사용하는 것: 결정 카드의 다른 쓰임(`roles/designer/agent.md:47`의 여러 결정 묶기), 카드 답 턴의 review 한정(`roles/designer/tools.md:17`), 리뷰 지적 대응(`roles/designer/skills/draft.md`의 `# Review findings` 문단). 엔진의 카드 답 → review 흐름 테스트(`core/engine/contract_design_review_test.go:433`의 `designConsentAnswer`)는 카드 제목을 fixture로 쓸 뿐 계약 문구에 기대지 않으므로 바꾸지 않는다.

## 2. 바뀌는 규칙

### 2.1 새 초안

`roles/designer/agent.md`의 `## Confirm the outcome before drafting` 절을 초안 요청 기준으로 다시 쓴다(제목도 그에 맞게). 넘김 분석 대화의 handover 규칙 문장은 그대로 둔다. 그 밖의 새 대화나 초안 없는 대화에서는:
- grill로 무엇이 일어나야 하는지, 누구를 위한지, 어떻게 확인할지를 사람이 초안을 요청할 때까지 계속 묻는다.
- 결과 동의만 묻는 결정 카드는 쓰지 않는다.
- 더 물을 것이 없으면 결과와 확인 방법을 답 글로 보이고 결정 카드 없이 초안을 쓸지 묻는다(뜻: "초안 만들까요?").
- 사람의 초안 요청이나 그 물음에 대한 동의가 곧 동의다. 다시 묻지 않고 같은 run에서 초안을 써 save_draft하고 review를 제안한다. 그 전에는 초안을 쓰지 않는다.

### 2.2 초안 고치기

저장된 초안이 있는 대화에서 사람이 고치자고 하고(예: "초안 좀 고치자") 고칠 점을 말하면 같은 방식으로 묻는다. 더 물을 것이 없으면 결정 카드 없이 답 글로 고칠지 묻는다(뜻: "초안 고칠까요?"). 그 물음에 대한 동의나 바로 고치라는 요청이 동의이며, 다시 묻지 않고 고쳐 save_draft한다. 결과를 바꾸는 수정과 그렇지 않은 수정을 따로 나누지 않는다. "초안 동의는 등록 승인이 아니다"와 "다른 skill이 저장을 권해도 이 규칙이 우선한다"는 문장은 남긴다.

### 2.3 함께 맞추는 자리

- `roles/designer/agent.md:51`: "until the outcome gate permits drafting" → 사람이 초안을 요청할 때까지.
- `roles/designer/skills/draft.md:63`: "Once the outcome gate permits drafting or revision" → 사람이 초안을 요청했거나 수정에 동의했을 때, 또는 `# Review findings`에 답할 때. 같은 skill의 `# Review findings` 문단은 그대로 둔다.
- `roles/designer/skills/grill.md:2`: 설명을 "Use until the person asks for the draft; …"로. 묻는 말 문구(`초안 만들까요?`)는 계약 규칙이므로 skill에 쓰지 않는다(`checkSkillsCarryNoContractRules`가 skill의 계약 문구 반복을 막는다).
- `roles/designer/tools.md:17`: "card agreement may start drafting and review but grants no registration authority" → 카드 답은 등록 권한을 주지 않는다. 카드 답 턴의 review 한정은 그대로.
- DESIGN §20.5(`20-design-chat.md:134`)를 위 규칙과 이유로 다시 쓴다. 이유: 앞 답에서 정한 결과를 다시 확인받는 중복을 없애고, 초안을 쓸 시점을 사람이 정하게 하기 위해서다. 날짜·옛 동작은 쓰지 않는다.
- DESIGN §12.6(`12-roles.md:139`)의 "결과 동의를 구하는 `grill`"을 "초안 요청까지 결과를 묻는 `grill`"로 고친다.

### 2.4 테스트와 검사

`core/agent/contract_role_files_test.go`의 `designerFileTexts`에서 옛 문구 세 줄을 새 계약의 문구로 바꾼다: 초안 요청까지 계속 묻는다는 문장, 결정 카드 없이 묻는다는 문장, `초안 만들까요?`, `초안 고칠까요?`. 새 최상위 테스트나 TESTS.md 계약은 더하지 않는다(기존 `TestRoleFiles` 표의 줄 교체다, DESIGN §3.3). 옛 문구의 부재를 단언하는 `!` 줄은 더하지 않는다(지워진 흐름의 부재 확인 금지, §3.3).

검토 전 필수 검사는 Task `checks`의 `["go","test","./core/agent","-run","^TestRoleFiles$","-count=1"]` 하나다. 구현자는 attempt worktree에서 이 명령을 그대로 실행할 수 있고, 후보 gate가 gate 파일 명령 뒤에 같은 명령을 후보 판본에서 실행해 결과를 리뷰어에게 넘긴다. 이 검사는 바뀐 계약 문구 표만 좁게 확인하며, 저장소 전체 테스트는 기존 gate가 맡는다.

## 3. 하지 않는 것

1. 엔진·콘솔 코드는 바꾸지 않는다. 결정 카드 답 턴의 review 한정, 카드 잠금·표시는 그대로다.
2. `# Review findings` 대응 절차(엔진이 진행)는 바꾸지 않는다.
3. 넘김 분석 대화(handover skill)와 retro 카드 대화의 흐름은 바꾸지 않는다.
4. 사람이 초안을 요청했을 때 아직 정하지 않은 것이 남아 있으면 초안을 막지 않는다. 기존 규칙대로 정하지 않은 것을 드러내 적는다.
5. `docs/design/review-then-register.md` 등 지난 Goal 설계 파일은 기록이므로 고치지 않는다.

## 4. Task

1. **`draft-request` — 초안을 사람이 요청할 때 쓴다** (~40) — DESIGN §3(특히 §3.3), §12.6, §20.5. 빈 곳: 1–7. 완료 조건 테스트: `TestRoleFiles/RoleContractsLengthAndContent` — 설계자 계약(agent.md+theora.md+tools.md)에 초안 요청까지 묻는 규칙, 결정 카드 없이 묻는 규칙, `초안 만들까요?`, `초안 고칠까요?`가 있어야 통과하고, 옛 세 문구를 요구하던 줄은 없다. 바꾸기 전 계약에서는 새 문구가 없어 실패한다. 기존 하위 검사 `TestRoleFiles/DesignerSkillPlacement`(`contract_role_files_test.go:38`)와 `TestRoleFiles/SkillsCarryNoContractRules`도 그대로 통과한다(grill.md에 묻는 말 문구를 넣지 않음). checks: `["go","test","./core/agent","-run","^TestRoleFiles$","-count=1"]` — 후보 gate가 후보 판본에서 실행해 리뷰어에게 넘기며, 저장소 전체 테스트는 기존 gate가 맡는다. 허용 경로: `roles/designer/agent.md`, `roles/designer/tools.md`, `roles/designer/skills/grill.md`, `roles/designer/skills/draft.md`, `docs/core/design/20-design-chat.md`, `docs/core/design/12-roles.md`, `core/agent/contract_role_files_test.go`. touches: `roles/designer/agent.md`, `roles/designer/tools.md`, `roles/designer/skills/grill.md`, `roles/designer/skills/draft.md`, `docs/core/design/20-design-chat.md`, `docs/core/design/12-roles.md`. deps: 없음.

   brief — why: 앞 질문에 모두 답해도 설계자 계약이 결과 동의 카드를 한 번 더 요구한다. what: 설계자는 초안 요청까지 묻고, 더 물을 게 없으면 답 글로 "초안 만들까요?"/"초안 고칠까요?"를 물으며, 요청·동의 뒤 바로 초안을 쓰거나 고친다. how: 엔진은 이 확인을 강제하지 않으므로 계약 문서(agent.md·tools.md·grill·draft skill)와 DESIGN §20.5·§12.6, 계약 문구 테스트만 고친다.
