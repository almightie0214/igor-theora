# 설계자 계약의 초안·등록 절차를 skill로 옮긴다 (designer-draft-skill)

설계자 계약에는 매 턴 필요한 규칙과 "이 상황에서는 이 skill을 읽는다"는 지정만 남는다. 초안 형식·검사·카드·저장·리뷰 지적·등록 절차와 retro 카드 처리는 skill로 옮긴다. 역할 계약의 20,000 rune 상한은 없앤다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션, 원문):

- (origin/main `f645b5b4`에서 설계자 계약이 20,195 rune이 되어 `go test ./core/agent/`가 실패한다는 보고에) "저놈의 상한을 계속 늘리면서까지 가져갈 필요를 모르겠는데, 혹시 이유가 있어?"
- (상한의 근거가 DESIGN에 없고 계약이 상한에 붙어 매 Task가 문장을 깎는다는 설명 뒤) "상한도 없애고, 매 턴 필요한 내용이 아니면 스킬로 옮기자."

이 Goal이 끝나면 다음이 성립한다.

1. **상한 없음.** 저장소 역할 계약 검사에는 agent.md 4,000 rune 최소만 남는다. agent.md 20,000 rune 상한과 agent.md+theora.md 20,000 rune 합계 상한은 없다. 런타임 `prepareSpec`의 4,000 rune 이상·64 KiB 이하 검사는 그대로다.
2. **계약에 남는 것.** `roles/designer/agent.md`에는 매 턴 쓰는 규칙만 남는다. 역할과 권한, 사람과 일하기(그림 블록·`forward_chat` 포함), 권한·파일·메모리, 근거와 읽는 순서, 결과 확인 gate(grill·handover·초안 고치기 전 동의), 사람의 선택과 결정 카드, skill 사용 규칙, 턴마다 reply 하나, 초안 id·revision 유지와 `new-chat`이 여기에 속한다. 새로 "초안을 쓰거나 고치거나 저장하거나, `# Review findings`에 답하거나, 등록·리뷰를 제안하기 전에는 skill `draft`를 읽는다. 첫 턴이 `retro 카드 <id>`로 시작하면 skill `retro-card`를 읽는다." 한 문단이 더해진다.
3. **옮기는 것(문장 그대로, 고쳐 쓰지 않는다).**
   - `skills/draft.md`로 옮기는 것:
     - "Read in order, with evidence" 절의 gate 표 단락(“If the repository has no theora.gate.json”부터 “never delegate gate creation to the engine.”까지)
     - "Design draft format"·"Check timing and evidence"·"Goal card rules" 세 절 전체
     - "Save the draft, then reply" 절의 save_draft 절차 단락과 등록 요청·`# Review findings` 단락들
   - `skills/retro-card.md`로 옮기는 것: retro 카드 단락(“When the first turn starts with `retro 카드 <id>`”)
   - 옮긴 문장은 agent.md에서 지운다. 두 곳에 두지 않는다.
   - 두 skill은 §12.1 Skill 형식(머리말 `description` 200자 이하, 본문 16,000 rune 이하)을 따른다.
   - 측정값(origin/main `f645b5b4`): agent.md 18,063자 중 draft로 약 9,000자, retro-card로 약 500자가 옮겨 가고 약 8,500자가 남는다. theora.md 2,159자를 더해도 약 10,700자다.
4. **의무와 절차의 경계.**
   - 언제 어느 skill을 읽어야 하는지는 계약이 정한다. 결과 2의 문단이 그 의무다. skill은 그 상황의 절차를 담는다.
   - 등록 경계는 지금처럼 skill 호출 여부와 무관하게 엔진이 지킨다. 카드는 `save_draft`의 `ParseGoalSpec`이 검증하고, 설계는 등록 전 독립 리뷰 PASS를 거친다.
   - 엔진이 skill 호출을 추적하거나 도구를 거부하는 새 검사는 두지 않는다.
   - DESIGN §12.1 Skill 단락의 "계약상 의무를 skill 호출 여부에 맡기지는 않는다"를 다음으로 바꾼다. "skill을 읽을 상황은 계약이 정하고, 등록 경계(`save_draft` 검증·독립 리뷰)는 skill 호출 여부와 무관하게 엔진이 지킨다."
5. **계약 내용 검사.** `designerFileTexts`가 확인하던 문구 가운데 옮긴 문구는 계약 대신 해당 skill 파일에 있는지 확인한다. 금지 문구(`!`)는 계약과 skill 모두에 없어야 한다.

확인 방법:

- `TestRoleFiles`: 상한 검사 없음, 옮긴 문구가 skill에 있고 계약에 없음, 결과 2의 지정 문단이 계약에 있음
- gate의 `core/agent` 통과(main의 현재 실패가 풀림)
- 착륙 뒤 운영 관찰(운영자): 새 설계 대화 하나의 초안 저장 턴과 등록 요청 턴에서 `skill draft` 호출이 run log에 보이는지 본다. 증거는 `.theora/evidence/designer-draft-skill/`에 둔다. 빠지면 계약 문단을 고치는 후속 Goal로 다룬다.

## 1. 부족한 것

1. `core/agent/contract_role_files_test.go`의 `roleContractContent`가 agent.md+theora.md 20,000 rune을 넘으면 실패한다. origin/main `f645b5b4`(a1fe6566 이후)에서 설계자 계약이 20,195 rune이라 지금 실패한다. 상한의 이유는 DESIGN §12.1에 없다.
2. `roles/designer/agent.md`는 초안 형식·검사·카드 규칙·저장·리뷰 지적·등록 절차를 매 턴 지시에 싣는다. 이 내용은 초안을 다루는 턴에만 쓴다.
3. `designerFileTexts`는 옮길 문구를 계약 본문(`roleContractContent`)에서만 찾는다.

## 2. 변경

- `roles/designer/agent.md`: 결과 3의 문장을 지우고 결과 2의 한 문단을 더한다. "Save the draft, then reply" 절에는 턴마다 reply 하나 단락과 초안 id·`new-chat` 단락만 남긴다.
- `roles/designer/skills/draft.md`·`retro-card.md` 새 파일: 결과 3의 문장을 그대로 담는다.
- `core/agent/contract_role_files_test.go`: 상한 검사를 지우고, 결과 5에 맞춰 옮긴 문구를 skill에서 찾는다.
- DESIGN §12.1(계약 길이 문장, Skill 단락의 의무 문장을 결과 4로), §12.6(설계자 skill 목록과 읽는 상황).

## 3. 하지 않는 것

- 다른 역할(reviewer 19,954, implementer 17,583, Maestro 17,524 rune) 계약은 옮기지 않는다. 상한이 없어져 막히는 일이 없고, 사용자 요청은 설계자의 매 턴 지시였다.
- 옮기는 문장을 고쳐 쓰거나 줄이지 않는다.
- `grill`·`handover`·`sketch-review` skill과 그 호출 규칙은 그대로다.
- 런타임 64 KiB 검사와 skill 본문 16,000 rune 검사는 그대로다.
- skill 호출을 엔진이 강제하는 장치는 두지 않는다(결과 4).

## 4. Task

Task 하나라 `goal-review`는 붙지 않는다. 전체 검사는 gate가 한다.

1. **`draft-skill` — 설계자 초안·등록 절차를 skill로 옮기고 상한을 없앤다** (production 0줄. 계약·skill 문서 이동과 계약 테스트 수정).
   - 읽을 것: 이 설계 §0~3, DESIGN §12.1 출처·조립·길이와 Skill, §12.6
   - 코드: `core/agent/contract_role_files_test.go`의 `roleContractContent`·`designerFileTexts`·`checkRoleSkillFilesValid`
   - 완료 조건: `TestRoleFiles`(상한 없음, 옮긴 문구가 skill에 있고 계약에 없음, 지정 문단이 계약에 있음, 새 skill 두 개가 형식 검사를 통과)
   - 리뷰 전 필수 검사: 없음. `TestRoleFiles`는 고치려는 결함 때문에 현재 main에서 실패하므로 필수 검사로 둘 수 없다. gate의 `core/agent`가 확인한다(`roles/` 변경이 이 패키지를 선택한다).
   - 변경 허용 경로: `roles/designer/agent.md`, `roles/designer/skills/`, `core/agent/contract_role_files_test.go`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`
