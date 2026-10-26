# 리뷰 수정 요청 답을 칸별로 정리한다 (review-answer-layout)

리뷰어가 지적을 규칙·근거·경위·제안 칸으로 나눠 내고, 설계 대화의 수정 요청 답은 그 칸들을 지적별 하위 항목, 이전 지적 판정 표, 분리된 리뷰 요약으로 보인다.

## 0. 결과

**처음 요청.** 사용자(2026-10-26 대화 84): "리뷰 결과 말할 때는 꽤 자주 포맷이 없는 것 같아." 첨부 화면은 설계 리뷰 r4 수정 요청 답이다. 지적 머리 줄 아래의 규칙·이유·리뷰 요약이 한 문단으로 붙어 보인다.

**사용자 결정.** 결정 카드에서 "리뷰어 출력까지 구조화"를 골랐다. 범위는 세 가지다.
- 답 배치를 정리한다.
- 이전 지적 판정 표를 더한다.
- 리뷰어가 이유를 근거·경위·제안 칸으로 나눠 제출한다.

**결과 (착륙 뒤 참이어야 하는 것)**
1. 리뷰어의 `submit_review` 지적에 `reason`(근거)과 함께 `trigger`(경위)와 선택 칸 `fix`(제안)가 있다.
   - blocking 지적의 `trigger`가 비면 제출이 거부된다.
   - 이 제출 도구는 Task 리뷰·Goal 리뷰·설계 리뷰가 함께 쓴다(§2). 따라서 세 리뷰 모두 같은 칸으로 낸다.
   - 칸의 뜻과 필수 여부는 실행 중인 바이너리의 `submit_review` 스키마 설명과 검증이 정한다. 리뷰어 계약은 칸 이름을 고정하지 않는다. 그래서 계약과 바이너리가 다른 판본인 교체 구간에도 리뷰어가 받는 안내가 모순되지 않는다(§4).
2. 칸이 나뉘어도 정보가 사라지지 않는다.
   - implementer·reviewer·Maestro packet은 지적을 JSON으로 옮기므로 새 칸이 그대로 실린다.
   - GitHub issue 병합 댓글도 각 지적의 근거·경위·제안을 싣는다.
3. 설계 대화에서 리뷰가 수정을 요청하면 답은 다음 모양이다.
   - 머리 줄 뒤에 빈 줄이 있다.
   - 지적마다 번호 항목 한 줄이 있고 그 아래 `규칙`·`근거`·`경위`·`제안` 하위 항목이 있다. 빈 칸은 생략한다.
   - 이전 판본 지적이 있으면 `이전 지적 판정` 표가 있다.
   - 마지막에 빈 줄로 떨어진 `리뷰 요약` 문단이 있다.
   - 설계자에게 가는 `# Review findings` 글도 같은 본문을 쓴다.
4. PASS 답(대응표)과 재사용 답의 형식은 그대로다.

**확인 방법**
- 리뷰 전 필수: 각 Task의 완료 조건 테스트(§6)를 후보 gate의 affected 테스트로 실행한다. 별도 `checks`는 없다. gate(`theora.gate.json`)가 영향받는 패키지의 테스트를 돌린다.
- 착륙 뒤 관찰은 다음과 같다.
  - 담당: 사용자(운영자).
  - 환경: 교체된 바이너리의 실제 콘솔.
  - 시점: 착륙 뒤 처음 수정 요청이 나온 설계 리뷰와, 그다음 판본의 수정 요청.
  - 확인할 것(REVIEW-PROTOCOL §8 화면 검수):
    - 번호 목록마다 굵은 이름의 하위 항목이 있다.
    - 리뷰 요약이 마지막 지적과 다른 문단이다.
    - 두 번째 수정 요청에 이전 지적 판정 표가 있다.
  - 증거: 화면 캡처를 대화에 첨부한다.
- 이 Goal은 콘솔 코드를 바꾸지 않는다. 답 글은 기존 Markdown 요소(번호·하위 목록, 굵은 글, 표, 문단)만 쓴다. 화면 모양과 동작은 기존 렌더링을 따른다([UI 디자인 표준](../../docs/core/ui-design-standard.md), [UI/UX 원칙](../../docs/core/uiux-principles.md)).

## 1. 빈틈

1. 수정 요청 답 조립이 줄을 빈 줄 없이 잇는다.
   - `core/engine/design_review.go:311-326`(`designReviewFindings`)은 지적 머리 줄, `규칙: …`, 이유를 한 줄바꿈으로만 잇는다.
   - `:367-368`은 그 뒤에 `리뷰 요약: …`을 바로 붙인다. 머리 줄과 본문 사이에도 빈 줄이 없다.
2. 콘솔 Markdown은 이 모양을 한 덩어리로 그린다. 실행하지 않고 코드로 확인한 관찰이다.
   - `cmd/theora/console/views.js.d/02-markdown.js:65-79`의 목록은 항목마다 한 줄만 받는다.
   - `:121-126`은 이어지는 일반 줄을 빈 줄이 나올 때까지 한 `<p>`로 합친다. 그래서 규칙·이유·요약이 한 문단이 된다.
   - 들여쓴 `-` 항목은 `:74-76`에서 하위 목록이 된다. 이 동작은 재사용한다.
3. 지적에 이유 칸이 하나뿐이다.
   - `core/agent/types.go:235-243`의 `Finding`과 `core/agent/schema.go:115`의 `submit_review` 스키마에는 `reason` 하나만 있다.
   - `roles/reviewer/agent.md:37`은 제안과 경위를 reason 안에 쓰라고 하고, `:69`도 reason에 근거·경위·영향·요구를 모두 담으라고 한다.
4. `core/agent/finish.go:308-316`의 검증은 blocking 지적에 `rule`만 요구한다.
5. 수정 요청 답에 이전 지적 판정이 없다.
   - `review.Prior`는 저장만 된다. 판정 표는 PASS 답에만 있다(`design_review.go:473-497`, DESIGN §20.6 `20-design-chat.md:168`·`:173`).
   - 첨부 화면에서는 판정이 리뷰 요약 문장 속에만 있다.
6. GitHub issue 병합 댓글은 지적마다 `reason` 한 줄만 옮긴다(`core/engine/goal_issue.go:157-159`).
7. 리뷰어 계약 길이 여유가 거의 없다.
   - `roles/reviewer/agent.md`+`theora.md`가 19,996자다. PowerShell `.Length`로 잰 값이며, BMP 문자뿐이므로 rune 수와 같다.
   - 상한은 20,000이다(`core/agent/contract_role_files_test.go:292-294`, DESIGN §12.1).
   - 언어 문장은 `contract_role_files_test.go:112`와 `agent.md:65`에 고정돼 있다.
8. 계약과 바이너리가 다른 판본인 구간이 있다(설계 리뷰 r1-1).
   - 계약은 소스 checkout에서 run마다 읽는다(`core/config/contracts.go:71-78`, `core/agent/skills.go:77-90`, DESIGN §12.1).
   - 바이너리는 교체 뒤에야 바뀐다(DESIGN §15.4).
   - 구 스키마는 모르는 칸을 거부한다(`core/agent/finish.go:74-81`의 `DisallowUnknownFields`).
   - 그래서 계약이 새 칸을 이름으로 요구하면, 교체 대기 중인 구 바이너리의 리뷰어는 지킬 수 없는 지시를 받는다.
   - DESIGN §12.1(`12-roles.md:7`)은 같은 종류의 전환에서 코드를 먼저 바꾸고 계약은 바이너리 반영을 확인한 뒤 바꾸라고 정한다.
9. `core/engine/design_review.go`는 빈 줄·주석 줄을 뺀 PowerShell 근사 측정으로 588줄이다. production 하드 상한은 600이다(DESIGN §3, `03-budgets.md:19`).
10. DESIGN과 TESTS.md에 현재 형식이 적혀 있다.
    - §7.3 `07-agent.md:82`: `submit_review` 칸.
    - §12.3 `12-roles.md:51`: 언어 대상 칸.
    - §20.6 `20-design-chat.md:168`: 수정 요청 답.
    - TESTS.md의 SubmitContract(`:23`)·GoalIssueCopy(`:125`)·DesignRegistration(`:134`) 줄.

재사용할 것:
- `core/agent/packet.go:280-285`의 `writeFindings`는 지적을 JSON으로 싣는다. 새 칸은 implementer 수정 round, reviewer `# Prior findings`, Goal 리뷰 지적, Maestro packet에 코드 변경 없이 전달된다.
- `design_review.go:476-517`의 `designReviewTable`·`designFindingResponse`는 PASS 표의 칸 규칙과 판정 문구를 갖고 있다.
- `core/lang/*/talk.json:21,24`는 답 문구의 번역 목록이다.

## 2. 지적 칸

- `agent.Finding`에 `Trigger string `json:"trigger,omitempty"``와 `Fix string `json:"fix,omitempty"``를 더한다.
  - `reason`(필수, 근거): 직접 확인한 사실(file:line·인용), 그 영향, 어긴 요구.
  - `trigger`(blocking 필수, minor 선택, 경위): 허용된 입력이나 상황에서 결함이 드러나는 순서.
  - `fix`(선택, 제안): 무엇이 바뀌면 닫히는지. 제안일 뿐이며 implementer는 원인을 자기 말로 적는다.
- `reviewSchema`의 finding 속성에 `trigger`·`fix`를 더한다.
  - 두 속성과 `reason`에 위 뜻을 JSON 스키마 `description`으로 붙인다.
  - 필수 목록은 그대로 둔다.
  - 도구 설명은 `blocking needs rule and trigger`로 바꾼다.
- `validateReview`는 blocking 지적의 `trigger`가 공백뿐이면 `blocking finding requires trigger: the allowed input or situation and the steps that expose the defect`로 거부한다.
- 이 제출 도구는 reviewer 역할 하나가 Task 리뷰·Goal 리뷰·설계 리뷰에 같이 쓴다(`schema.go:33-38`). 모드별 스키마는 두지 않는다. 이미 저장된 결과는 새 칸이 비어 있는 것으로 읽힌다.
- 리뷰어 계약(`roles/reviewer/agent.md`)은 칸 이름을 쓰지 않는 문장으로 바꾼다(§4 전환 규칙).
  - `:37`과 `:69`: 지적의 근거·경위·제안은 `submit_review` 스키마가 그 뜻으로 설명한 칸에 나눠 쓴다. 자기 칸이 없는 부분은 reason에 쓴다. 한 칸의 내용을 다른 칸에 되풀이하지 않는다.
  - `:65` 언어 문장은 "각 지적의 글 칸"으로 줄인다.
  - agent.md+theora.md는 20,000자 이하를 지킨다.
- GitHub issue 병합 댓글(`issueReviews`)은 지적 줄 아래에 근거 줄을 둔다. 칸이 있을 때만 `   Trigger: …`, `   Fix: …` 줄을 더한다. 기존 영어 문구 형식을 따른다.

## 3. 설계 리뷰 수정 요청 답

`finishDesignReview`의 changes_requested 답은 아래 모양이다. `<…>`는 값이고, 굵은 이름은 `lang.Text` 번역 목록으로 바꾼다.

```
설계 리뷰 r<n>: 수정 요청 — blocking <b>, minor <m>

1. [<severity>] <file>[:<line>] — <summary>
   - **규칙**: <rule>
   - **근거**: <reason>
   - **경위**: <trigger>
   - **제안**: <fix>
2. …

**이전 지적 판정**

| 지적 | 심각도 | 내용 | 대응 | 결과 |
| --- | --- | --- | --- | --- |
| r<이전 판본>-<번호> | … | … | … | … |

**리뷰 요약**: <summary>
```

- 빈 칸(규칙 없는 minor, 경위·제안 없음)의 하위 항목은 쓰지 않는다.
- 하위 항목과 번호 항목 값의 CR·LF·CRLF는 공백 하나로 바꾼다. 목록 항목이 한 줄이어야 목록이 이어진다(빈틈 2).
- 지적 사이에는 빈 줄을 두지 않는다. 빈 줄이 목록을 끝내기 때문이다.
- 이전 지적 판정 표:
  - `review.Prior`가 비어 있지 않을 때만 둔다.
  - 이번 턴 이전에서 같은 초안의 직전 리뷰 라운드를 읽는다. `designReviewPrior`·`designPassAnswer`가 쓰는 `designReviewLatest`/`designReviewRounds`와 같은 경로다.
  - 직전 라운드 지적을 번호 순서로 한 행씩 쓴다.
  - 칸 내용과 이스케이프는 PASS 대응표와 같다. 지적은 `r<판본>-<번호>`, 내용은 summary다. 대응·결과는 `designFindingResponse`가 정한다(`해결`, `미해결`, `미해결 (r<n>-<m> 재지적)`).
  - 결과 읽기 오류는 PASS 답과 같이 오류로 돌려준다.
- `리뷰 요약`은 빈 줄 뒤의 별도 문단이다.
- revise 턴의 `# Review findings` 글은 지금처럼 머리 두 줄 뒤에 같은 본문(지적·표·요약)을 붙인다.
- 머리 줄 문자열, PASS 답(대응표), `PASS (run <id> 재사용).` 답은 바꾸지 않는다.
- `design_review.go`는 줄 상한에 가깝다(빈틈 9). 그래서 답 조립 함수를 새 파일 `core/engine/design_review_answer.go`로 옮긴다. 옮길 함수는 `designReviewFindings`·`designReviewTable`·`designFindingResponse`와 새 수정 요청 답 조립이다. `design_review.go`는 호출만 한다.
- 번역 목록 `core/lang/{en,ja,zh-Hans,zh-Hant}/talk.json`에 새 이름(규칙·근거·경위·제안·리뷰 요약·이전 지적 판정)을 더한다. 쓰지 않게 된 옛 키(`규칙: %s\n`, `리뷰 요약: `)는 목록 검사 규칙에 맞게 정리한다.

## 4. 검증, 전환 구간, 실패 경로

- 제출 검증: blocking의 trigger 누락·공백은 `submit_review rejected`로 리뷰어에게 되돌아간다. 기존 rule 누락 처리와 같은 경로다.
- **전환 규칙 (설계 리뷰 r1-1).** 칸의 이름·뜻·필수 여부는 바이너리 쪽에만 둔다. 즉 `submit_review` 스키마의 속성·`description`과 `validateReview`의 거부 문구다. 계약은 "스키마가 설명한 칸에 나눠 쓰고, 칸이 없으면 reason에 쓴다"만 말한다. 이렇게 하면 계약과 바이너리의 네 조합이 모두 모순 없이 제출된다.
  - 새 계약 + 구 바이너리(교체 대기·빌드 실패): 구 스키마에는 trigger·fix가 없다. 계약대로 모두 reason에 쓰고, 구 검증은 그것을 받는다.
  - 새 계약 + 새 바이너리: 스키마 설명대로 칸을 나누고, 새 검증이 blocking trigger를 강제한다.
  - 구 계약 + 새 바이너리(바이너리 내장 계약이 아닌 소스 계약이 늦는 경우): 구 계약은 trigger를 reason에 쓰라고 한다. 리뷰어가 trigger를 빼면 새 검증의 거부 문구가 칸 뜻을 알려 같은 run에서 고쳐 제출하게 한다. 기존 rule 누락 거부와 같은 경로다.
  - 구 계약 + 구 바이너리: 지금과 같다.
- 그래서 바이너리 활성화를 확인한 뒤 계약을 바꾸는 별도 배포 단계나 Task는 두지 않는다. DESIGN §12.1의 순서 규칙(코드 먼저, 계약 정리는 반영 확인 뒤)은 계약이 바이너리에만 있는 칸을 요구할 때를 막기 위한 것이다. 이 설계는 계약이 칸을 요구하지 않으므로 그 순서가 필요 없다. 이 이유를 DESIGN §12.3에 적는다.
- 새 칸은 선택 JSON 칸이다. 옛 결과·옛 packet 읽기는 그대로 된다. 저장 형식(run result JSON)에는 표·열 변경이 없다.
- 설계 답 조립이 직전 라운드를 읽지 못하면 PASS 답과 같은 오류 경로를 탄다. 새 대체 경로는 두지 않는다.
- 설계 답 Task(`design-review-answer`)는 계약을 바꾸지 않는다. 구 바이너리가 만드는 답은 지금 형식이고, 교체 뒤 답부터 새 형식이다. 같은 대화에 두 형식이 섞일 수 있지만 저장된 답을 다시 쓰지 않는다.

## 5. 하지 않는 것

1. Jev 판정 자료는 바꾸지 않는다(`core/engine/judge_input.go:210-222`). DESIGN §13 판정 자료(`13-security.md:66`)는 외부로 보내는 칸을 번호·file·summary·reason으로 정한다. 경위·제안을 더하면 외부 전송 범위가 넓어지므로 reason만 둔다.
2. 이미 저장된 답·리뷰 결과는 다시 쓰지 않는다.
3. 다음 형식은 바꾸지 않는다: PASS 대응표·재사용 답, 콘솔 Markdown 렌더러, Task 로그의 `submit_review` 표시(DESIGN §18).
4. 리뷰 요약(summary)의 길이·내용 규칙은 바꾸지 않는다.
5. 텔레그램 쪽 표시는 확인하지 않았고, 이 Goal에서 바꾸지 않는다.
6. retro 지표는 summary·reraises만 읽으므로(`retro_packet.go:157-158`) 영향이 없다.
7. 계약 출처 선택이나 계약·바이너리 판본을 맞추는 일반 장치는 만들지 않는다. 전환 구간은 §4의 칸 이름 없는 계약으로만 다룬다.

## 6. Task

1. **`finding-fields` — 리뷰 지적에 경위·제안 칸을 더한다** (~130)
   - 읽을 곳: 이 설계 §0·§1·§2·§4·§5, DESIGN §3·§7.3·§12.1·§12.3·§15.4, `roles/reviewer/agent.md`.
   - 빈틈: 3·4·6·7·8, 그리고 10의 §7.3·§12.3과 TESTS.md SubmitContract·GoalIssueCopy 줄.
   - 완료 조건 테스트:
     - `TestSubmitContract/CauseAndRule`에 다음 경우를 더한다.
       - trigger 없는 blocking과 공백 trigger blocking은 `blocking finding requires trigger`로 거부된다.
       - rule·trigger·fix가 있는 blocking은 받아들여지고 `Review.Findings[0]`의 Trigger·Fix가 보존된다.
       - trigger 없는 minor는 받아들여진다.
     - 새 `TestSubmitContract/ReviewFieldSchema`: reviewer `submit_review` 스키마의 finding 속성에 `trigger`·`fix`·`reason`이 비지 않은 `description`과 함께 있다. `additionalProperties`는 false다.
     - `TestPacket/PreviousFindingsAreReference`: trigger·fix가 있는 지적의 JSON 줄에 `"trigger"`·`"fix"`가 있다. fix 없는 지적에는 `"fix"` 키가 없다.
     - 새 `TestGoalIssueCopy/IssueReviewFields`: 리뷰를 거쳐 병합된 Task의 issue 댓글에 각 지적의 근거 줄이 있다. `Trigger:`·`Fix:` 줄은 칸이 있을 때만 있다.
     - `TestRoleFiles`:
       - reviewer agent.md에 "스키마가 설명한 칸에 나눠 쓰고, 칸이 없으면 reason에 쓴다"는 고정 문장이 있다.
       - 칸 이름 `` `trigger` ``·`` `fix` ``는 없다.
       - 바뀐 언어 문장과 20,000자 상한을 지킨다.
   - 기존 리뷰 응답 fixture에 trigger를 더하는 것은 §3.5-1 준비 수정이다.
   - 허용 경로: `core/agent/types.go`, `core/agent/schema.go`, `core/agent/finish.go`, `core/agent/contract_submit_contract_test.go`, `core/agent/contract_packet_test.go`, `core/agent/contract_role_files_test.go`, `core/engine/goal_issue.go`, `core/engine/contract_goal_issue_test.go`, `core/engine/contracts_test.go`, `core/engine/fixture_test.go`, `core/engine/contract_submit_scope_boundary_test.go`, `core/engine/contract_design_review_test.go`, `core/engine/contract_goal_review_test.go`, `core/engine/contract_lessons_pairs_test.go`, `core/engine/contract_cause_check_test.go`, `roles/reviewer/agent.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`.
   - touches: `core/agent/types.go`, `core/agent/schema.go`, `core/agent/finish.go`, `core/engine/goal_issue.go`, `roles/reviewer/agent.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`.
   - deps: 없음.
   - brief:
     - why: 리뷰어가 근거·경위·제안을 reason 한 칸에 섞어 써서 답과 수정 지시가 긴 한 문단이 된다.
     - what: submit_review 지적에 trigger(blocking 필수)·fix(선택) 칸과 스키마 설명을 더하고 검증·issue 댓글을 맞춘다. 계약은 칸 이름 없이 "스키마가 설명한 칸에 나눠 쓴다"로 바꾼다.
     - how: 기존 Finding·reviewSchema·validateReview의 rule 검사 자리에 칸과 검사를 더한다. packet은 기존 JSON 직렬화로 전달된다. 칸 정의를 바이너리 쪽에만 두어 계약·바이너리 교체 구간에도 모순이 없게 한다.

2. **`design-review-answer` — 설계 리뷰 수정 요청 답을 칸별로 보인다** (~180)
   - 읽을 곳: 이 설계 §0·§1·§3·§4·§5, DESIGN §3·§20.6.
   - 빈틈: 1·2·5·9, 그리고 10의 §20.6과 TESTS.md DesignRegistration 줄.
   - 완료 조건 테스트:
     - `TestDesignRegistration/DesignReviewChanges`를 갱신한다.
       - 저장된 답이 §3 모양과 정확히 같다: 머리 줄 뒤 빈 줄, 지적별 `**규칙**`·`**근거**`·`**경위**`·`**제안**` 하위 항목, 빈 칸 생략, 빈 줄 뒤 `**리뷰 요약**` 문단.
       - 여러 줄 근거가 한 줄로 바뀐다.
       - 첫 라운드에는 판정 표가 없다.
       - revise 턴 글이 같은 본문을 담는다.
     - 새 `TestDesignRegistration/DesignReviewChangesPriorTable`:
       - 수정 요청 뒤 다음 판본의 수정 요청 답에 `**이전 지적 판정**` 표가 있다.
       - 표는 직전 라운드 지적을 `r<판본>-<번호>` 순서로 담는다. 대응은 prior.reason, 결과는 `해결`·`미해결 (r<n>-<m> 재지적)`이다.
       - `|`·줄바꿈은 PASS 표처럼 이스케이프된다.
       - 다른 초안의 리뷰 결과는 섞이지 않는다.
     - 기존 `TestDesignRegistration/DesignReviewTable`(PASS 표)은 그대로 통과한다.
   - 허용 경로: `core/engine/design_review.go`, `core/engine/design_review_answer.go`, `core/engine/contract_design_review_test.go`, `core/engine/contracts_test.go`, `core/lang/en/talk.json`, `core/lang/ja/talk.json`, `core/lang/zh-Hans/talk.json`, `core/lang/zh-Hant/talk.json`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - touches: `core/engine/design_review.go`, `core/engine/design_review_answer.go`, `core/lang/en/talk.json`, `core/lang/ja/talk.json`, `core/lang/zh-Hans/talk.json`, `core/lang/zh-Hant/talk.json`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - deps: `finding-fields`.
   - brief:
     - why: 수정 요청 답이 한 줄바꿈으로만 이어져 콘솔에서 규칙·이유·요약이 한 문단이 되고, 이전 지적 판정이 보이지 않는다.
     - what: 지적별 하위 항목, 이전 지적 판정 표, 분리된 리뷰 요약으로 답과 revise 글을 만든다.
     - how: PASS 대응표의 라운드 읽기와 칸 규칙을 재사용한다. 답 조립 함수를 새 파일로 옮겨 줄 상한을 지킨다. 콘솔의 기존 하위 목록·표 렌더링을 쓴다.
