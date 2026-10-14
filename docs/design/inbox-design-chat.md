# 받은편지함의 자가개선·구조 검토 카드를 누르면 설계 상담이 열린다 (inbox-design-chat)

받은편지함의 `🔁 자가개선`·`📐 구조 검토` 카드는 카드 전체가 버튼 하나이고, 누르면 그 카드로 설계 채팅이 열린다. 따로 있던 `설계 상담` 버튼과 `issue 사본` 링크는 없앤다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14).** "구조검토는 설계 상담이 없는 이유가 뭐야?" → "차라리 retro에서 설계 상담 버튼을 없애고, 자가개선 카드도 구조검토카드처럼 그 자체를 버튼으로 만들자. 그리고 버튼은 항상 설계로 가게끔 하면 되지 않을까?"

**관측 (main ec0e033b).**
- 구조 검토 카드는 `n.task`가 있어 Task 카드 분기(`cmd/theora/console/console.js:232-235`)를 타고, 누르면 그 단계를 넘긴 착륙 Task 상세로 간다. 설계로 가는 길이 없다. 03-budgets는 "사용자가 카드를 보고 설계부터 가져간다"고만 적었다 (`docs/core/design/03-budgets.md:7`).
- 자가개선 카드는 `div` 안에 `issue 사본` 링크와 `설계 상담` 버튼이 따로 있다 (`console.js:236`). 상담은 `sendAction`의 `retro-chat`(`console.js:1150-1156`)이 `POST /design/send`로 연다.

**관측할 결과.**
- 자가개선 카드 아무 곳이나 누르면 지금의 `설계 상담`과 같은 요청(chat 0, text `retro 카드 <id>를 상담하자`, `<id>.md` 원문 첨부)이 가고 `/design/<chat>`으로 이동한다. 카드 안에 다른 버튼·링크가 없다.
- 구조 검토 카드 아무 곳이나 누르면 chat 0, 2-3의 text(예: `구조 검토 카드(core/engine 12070줄 — 12000 단계를 넘음, T-375 착륙)를 상담하자`), 첨부 없음으로 새 설계 채팅이 열리고 `/design/<chat>`으로 이동한다.
- 다른 kind(질문·blocked·Maestro·계정 등) 카드의 동작은 그대로다.

**확인 방법.**
1. gate exit 0 (2절의 테스트 포함).
2. 착륙 뒤 운영 세션이 콘솔에서 구조 검토 카드와 자가개선 카드를 각각 눌러 설계 채팅이 열리는지 본다.

## 1. 부족한 것

1-1. 구조 검토 카드에 설계로 가는 길이 없다.
1-2. 자가개선 카드는 누르는 곳이 셋(카드 본문은 안 눌림, 링크, 버튼)으로 나뉘어 다른 카드와 다르게 동작한다.
1-3. 구조 검토 행에 카드를 가리킬 id가 없다. `sendAction`은 retro처럼 snapshot에서 카드를 다시 찾아야 한다 (화면을 그린 뒤 사라진 카드면 오류를 보인다).

## 2. 바꾸는 것

2-1. **행 id.** `cmd/theora/console_structure.go`의 structure 행에 `"id": step.Key + ":" + step.Package`를 더한다 (활성 단계는 key·package마다 하나라 유일하다, `store.ActiveLineSteps`).

2-2. **카드 렌더.** `paintInbox`에서 `if (n.task)` 분기보다 **앞에** retro·structure를 처리한다:
- retro: `<button class="inbox-item" data-action="design-chat" data-card="<id>">${text}</button>`
- structure: 같은 모양, `data-card`는 2-1의 id. 예산 승인 버튼은 structure에 붙지 않으므로(blocked Task 아님) 잃는 것이 없다.

2-3. **상담 열기.** `sendAction`의 `retro-chat`을 `design-chat` 하나로 바꾼다. `state.snapshot.inbox`에서 `(n.kind==='retro'||n.kind==='structure') && n.id===button.dataset.card`를 찾고, 없으면 지금처럼 `카드가 더 이상 열려 있지 않습니다.`
- retro: 지금 요청 그대로.
- structure: `post('/design/send',{chat:0,text:`구조 검토 카드(${card.text}, T-${card.seq} 착륙)를 상담하자`})`, 첨부 없음.
- 응답 처리(`status!==200` 오류, inbox 닫기, `navigate('/design/'+result.chat)`)는 지금 그대로 공유한다.

2-4. **문서.** 다음 문장을 이 설계에 맞춘다.
- `docs/core/design/17-11-console.md:53`: "제목·문제 한 줄·issue 사본 링크와 `설계 상담` 버튼을 보인다. 버튼은 …" → "제목·문제 한 줄을 보이고, 카드를 누르면 …". issue 사본은 카드 파일과 GitHub에 그대로 있고 받은편지함에서만 링크를 뺀다.
- `docs/design/retro.md:20`, `:111`: "설계 상담"을 누르면 → 카드를 누르면.
- `docs/core/design/03-budgets.md:7`: "사용자가 카드를 보고 설계부터 가져간다" 뒤에 "카드를 누르면 그 카드로 설계 채팅이 열린다 (본문은 2-3의 문장, 첨부 없음)"를 더한다.

2-5. **테스트.**
- `cmd/theora/console_retro_test.go`의 `checkRetroChatWiring`을 파일 전체 문자열 검사에서 함수 구간 검사로 바꾼다 (기존 `consoleTextSection`·`requireConsoleSequence` 사용):
  - `paintInbox` 구간(`function paintInbox`부터 다음 `function ` 전까지)에서 retro 분기와 structure 분기(각각 `data-action="design-chat"`을 담은 줄)가 `if (n.task)`보다 **앞에** 있다. 이 구간에 `>설계 상담</button>`과 `issue 사본`이 없다.
  - `sendAction` 구간에서 `if(action==='design-chat')`, 두 kind 조회 조건(`(n.kind==='retro'||n.kind==='structure')&&n.id===button.dataset.card`), retro 요청(지금 문자열 그대로), structure 요청 문장, `if(result.status!==200)throw`, `navigate('/design/'+result.chat)`가 이 순서로 있다. `action==='retro-chat'`은 없다.
- `cmd/theora/console_structure_test.go`의 행 비교에 `"id": "core_package_lines:core/engine"`를 더한다.

## 3. 하지 않는 것

- 구조 검토 카드에서 착륙 Task로 가는 길. 그 Task는 단계를 넘긴 마지막 착륙일 뿐 구조 문제의 원인이 아니다. 필요하면 설계 채팅에서 T-번호로 찾는다.
- 다른 kind 카드를 설계로 보내기. 질문·blocked·Maestro 카드는 Task 상세에서 답하는 것이 맞다.
- 구조 검토 상담에 패키지별 줄 수 첨부. 설계자가 저장소를 직접 읽는다.
- Telegram·브리핑 Inbox 문구.

## 4. Task

1. **`inbox-design-chat`** — 2-1~2-5. 완료 조건:
   - 0절 관측할 결과 세 개, 2-5의 테스트, gate exit 0.
   - 변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console_structure.go`, `cmd/theora/console_retro_test.go`, `cmd/theora/console_structure_test.go`, `docs/core/design/17-11-console.md`, `docs/design/retro.md`, `docs/core/design/03-budgets.md`. touches: 같은 일곱 파일. deps: 없음.
   - brief — 왜: 구조 검토 카드는 설계로 갈 길이 없고, 자가개선 카드만 버튼·링크가 따로 있어 받은편지함 카드 동작이 제각각이다. 무엇을: 두 카드를 카드 전체가 버튼인 모양으로 바꾸고 누르면 그 카드로 설계 채팅을 연다. 어떻게: `paintInbox`에서 두 kind를 Task 분기 앞에 두고, `retro-chat`을 두 kind를 다루는 `design-chat`으로 바꾼다. structure 행에 id를 더한다.

Task가 하나라 goal-review는 붙지 않는다.
