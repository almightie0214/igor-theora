# 펼친 작업 기록을 맨 아래에서 따라가게 한다 (progress-log-follow)

설계·비서 대화에서 펼친 `생각 중` 작업 기록 상자는 처음 펼치면 맨 위에서 시작합니다. 상자 하단을 보고 있으면 새 기록을 따라 내려가고, 위를 읽고 있으면 보던 위치를 그대로 둡니다.

## 0. 결과

**요청(사용자, 2026-10-20, 설계 대화).** 대화의 생각 중 내용과 도구 사용을 펼쳐 보면 스크롤이 아래로 따라가지 않습니다. 그래서 계속 휠을 내리며 봐야 합니다. 로그 화면처럼 맨 아래에 있을 때는 자동으로 최신을 보여 주고, 그 밖의 위치에서는 사람이 보던 위치를 바꾸지 않아야 합니다.

**사용자 결정.**
- 처음 펼쳤을 때는 맨 위에서 시작합니다. 흐름을 처음부터 확인하기 좋기 때문입니다.
- 위를 읽고 있을 때 로그 화면의 `새 로그 n개` 같은 알림 버튼은 두지 않습니다.

**결과(관찰 가능한 상태).** 설계 화면(`/design/<id>`)과 비서 화면(`/assistant`)의 각 턴 작업 기록 상자에서 다음이 성립합니다.
- 처음 펼치면 상자 scrollTop이 0입니다. 펼칠 때 기록이 아직 없어 펼친 뒤 처음 채워지는 경우에도 0입니다.
- 펼친 상자가 하단 40px 안에 있을 때 진행 설명이나 도구 기록이 붙으면, 상자가 맨 아래로 내려가 최신 기록이 보입니다.
- 그보다 위를 보고 있을 때 기록이 붙으면 scrollTop이 바뀌지 않습니다.
- 사람이 다시 하단 40px 안으로 내리면, 다음 기록부터 다시 따라갑니다.
- 접었다 다시 펼치면 접기 직전 상태로 돌아갑니다. 따라가던 중이었으면 그사이 붙은 기록까지 포함해 맨 아래이고, 위를 읽던 중이었으면 그 scrollTop입니다.
- 대화 전체(`#design-thread`)의 읽기 위치 규칙은 바뀌지 않습니다.

**확인 방법.**
- 리뷰 전 필수
  - 담당: 구현자
  - 환경: 실제 `cmd/theora/console/design.js`를 불러와 가짜 DOM에서 돌리는 `cmd/theora/console_rows_test.mjs`
  - 관찰 결과: 7절 Task의 완료 조건 테스트 결과(맨 위 시작, 하단 따라가기, 위치 고정, 다시 펼침, 빈 상자 첫 채움). 각 단언은 7절에 적은, 그 동작을 빼거나 바꾼 구현에서 실패해야 합니다.
  - 남길 증거: 그 테스트의 PASS 줄
- 착륙 뒤 운영 관찰
  - 담당: 운영자
  - 환경: 실제 브라우저의 설계 화면과 비서 화면, [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자) 화면 검수
  - 관찰 결과:
    - 응답 중인 턴의 기록을 펼치면 맨 위에서 시작합니다.
    - 휠로 맨 아래까지 내린 뒤에는 휠 없이 최신 줄이 계속 보입니다.
    - 위로 올리면 새 기록이 붙어도 보던 줄이 움직이지 않습니다.
    - 접었다 펼치면 직전 상태로 돌아갑니다.
  - 남길 증거: 검수 기록

## 1. 부족한 것

관찰한 것:

1. 펼친 상자에 기록이 붙을 때 아래로 따라가지 않습니다.
   - 작업 기록은 최대 높이 360px의 별도 스크롤 상자입니다(`cmd/theora/console/console.css:718`).
   - 새 기록은 `progressTask` 안에서 `drawLogRun`으로 상자의 section에 덧붙기만 하고, 상자 scrollTop은 건드리지 않습니다(`cmd/theora/console/design.js:449-457`).
   - 같은 대화를 다시 그릴 때는 상자 scrollTop을 이전 값 그대로 되돌릴 뿐입니다(`cmd/theora/console/design.js:323`, `cmd/theora/console/design.js:337`).
   - 그래서 상자가 차면 최신 기록이 보이는 범위 아래로 밀려납니다.
2. 처음 펼칠 때의 위치 규칙이 없습니다.
   - 펼침 버튼은 `hidden`과 화살표만 바꾸고, 아직 읽지 않은 기록이면 읽기를 시작합니다(`cmd/theora/console/design.js:384-390`).
   - 따라가기를 단순히 붙이면 펼친 직후 비어 있던 상자가 하단으로 판정됩니다. 그러면 첫 채움에서 맨 아래로 내려가 "맨 위에서 시작"이 깨집니다.
3. 접었다 다시 펼칠 때의 위치 규칙이 없습니다.
   - 같은 펼침 버튼(`cmd/theora/console/design.js:384-390`)이 접기 직전의 위치나 따라가기 상태를 기억하지 않습니다.
   - 접힌 사이에 붙은 기록을 펼칠 때 반영하지도 않습니다.
4. DESIGN §20.8에는 따라가기 규칙이 없습니다.
   - 지금은 "턴별 progress node·펼침 상태·로그 스크롤은 Map에 유지한다"라고만 적혀 있습니다(`docs/core/design/20-design-chat.md:142`).
5. 테스트가 없고, 가짜 DOM이 접힌 상자의 스크롤 초기화를 흉내 내지 않습니다.
   - 작업 기록 테스트는 기록 순서·append·reset만 확인하고, 상자 스크롤은 확인하지 않습니다(`cmd/theora/console_rows_test.mjs:219-229`).
   - 가짜 DOM의 `scrollTop`과 `hidden`은 일반 속성입니다. scrollTop은 0에서 시작하고, 접혀도 0으로 돌아가지 않습니다(`cmd/theora/rows_dom.mjs:4`).
   - 그래서 지금 그대로 테스트하면, 위치를 기억하지 않는 구현도 다시 펼친 위치 검사를 통과합니다.

재사용할 기존 동작:

- 로그 화면은 붙이기 전에 `scrollHeight-scrollTop-clientHeight<40`으로 하단 여부를 재고, 붙인 뒤 하단이면 `scrollHeight`로, 아니면 이전 scrollTop으로 둡니다(`cmd/theora/console/console.js:2657`, `cmd/theora/console/console.js:2664`).
- 대화 전체도 같은 40px 기준을 씁니다(`cmd/theora/console/design.js:95`, `docs/core/design/20-design-chat.md:164`).
- 이 Goal은 새 수치를 만들지 않고 이 40px 기준을 그대로 씁니다.
- 테스트용 가짜 DOM에서 `#design-thread`가 아닌 노드는 `clientHeight`가 28이고 `scrollHeight`가 자식 높이의 합입니다(`cmd/theora/rows_dom.mjs:38-39`). 따라서 기록 몇 줄만으로 상자가 넘치는 상황을 만들 수 있습니다.

참고 기준:

- [UI/UX 원칙](../core/uiux-principles.md) 167행은 실시간 로그가 맨 아래를 볼 때만 따라가고, 읽는 중이면 위치를 유지한다고 정합니다(`docs/core/uiux-principles.md:167`).
- 같은 행의 `새 로그 n개` 안내는 이 상자에 두지 않습니다. 사용자 결정이며, 근거는 6절에 적습니다.
- 겉모습은 바꾸지 않습니다. 상자 높이와 테두리는 [UI 디자인 표준](../core/ui-design-standard.md)과 지금 CSS 그대로입니다.

## 2. 흐름

모든 작업은 `design.js`의 턴별 progress 상태 `p`가 맡습니다. 새 저장소, API, 서버 변경은 없습니다.

상자 하단 판정은 `scrollHeight - scrollTop - clientHeight < 40`입니다(1절의 기존 기준).

1. **처음 펼침** (`p.opened`가 거짓일 때 펼침)
   - `hidden`을 푼 뒤 상자 scrollTop을 0으로 둡니다.
   - `p.opened`를 참으로 바꿉니다.
2. **펼친 상자에 기록이 붙음** (`progressTask`의 그리기, push와 GET 보충 모두)
   - 그리기 전에 상자의 하단 여부, scrollTop, 그려진 기록 행이 있었는지를 잽니다.
   - 그린 뒤 다음 규칙을 적용합니다.
     - 그리기 전에 행이 없었으면 scrollTop을 0으로 둡니다. 펼친 뒤의 첫 채움은 맨 위에서 시작합니다.
     - 그렇지 않고 하단이었으면 scrollTop을 `scrollHeight`로 둡니다.
     - 그 밖에는 이전 scrollTop으로 둡니다.
3. **접힌 상자에 기록이 붙음**: scrollTop을 건드리지 않습니다. 보이지 않는 상자의 크기로 하단 여부를 판정하지 않습니다.
4. **접기**
   - 접기 직전에 상자의 하단 여부를 `p.follow`에, scrollTop을 `p.logTop`에 기록합니다.
   - 그 뒤 `hidden`을 겁니다. 브라우저는 숨긴 상자의 스크롤 위치를 보장하지 않으므로, 다시 펼칠 때는 상자에 남은 값이 아니라 `p`에 기록한 값을 씁니다.
5. **다시 펼침** (`p.opened`가 참일 때 펼침)
   - `hidden`을 푼 뒤 `p.follow`가 참이면 scrollTop을 `scrollHeight`로, 아니면 `p.logTop`으로 둡니다.
6. **같은 대화 다시 그리기**: 지금처럼 연결된 상자의 scrollTop을 되돌립니다(`design.js:323`, `design.js:337`).

대화 전체 읽기 위치(`changeReading`/`applyReading`)는 지금처럼 이 모든 동작을 감쌉니다. 상자의 최대 높이는 고정이어서, 상자 안 스크롤은 대화 전체의 높이를 바꾸지 않습니다.

```svg
<svg viewBox="0 0 520 150" xmlns="http://www.w3.org/2000/svg" style="font:12px sans-serif">
<rect x="10" y="10" width="150" height="40" rx="6" fill="var(--bg-sub)" stroke="var(--line)"/><text x="85" y="35" fill="var(--text)" text-anchor="middle">처음 펼침 → 맨 위</text>
<rect x="185" y="10" width="150" height="40" rx="6" fill="var(--bg-sub)" stroke="var(--accent)"/><text x="260" y="35" fill="var(--text)" text-anchor="middle">하단 40px 안 → 따라감</text>
<rect x="360" y="10" width="150" height="40" rx="6" fill="var(--bg-sub)" stroke="var(--warn)"/><text x="435" y="35" fill="var(--text)" text-anchor="middle">위를 읽음 → 고정</text>
<text x="260" y="80" fill="var(--text-sub)" text-anchor="middle">사람이 휠로 하단까지 내리면 따라감, 위로 올리면 고정</text>
<rect x="110" y="95" width="300" height="40" rx="6" fill="var(--bg-sub)" stroke="var(--line)"/><text x="260" y="120" fill="var(--text)" text-anchor="middle">접기 → 상태 기억 → 다시 펼치면 그대로</text>
</svg>
```

## 3. 실패와 경계

- **로그 읽기 실패**: 기존 오류 줄 표시(`design.js:459-461`)를 그대로 쓰고 scrollTop은 바꾸지 않습니다.
- **기록이 상자보다 짧음**: 하단 판정이 참이므로 따라가기 상태입니다. 그 뒤 상자를 넘기는 기록이 붙으면 맨 아래로 내려갑니다. 로그 화면과 같은 동작입니다.
- **push와 GET 보충이 겹침**: 둘 다 `p.queue` 직렬 그리기를 지나므로(`design.js:440-463`), 그리기마다 2절의 판정을 한 번씩 적용합니다.
- **화면을 떠났다 돌아옴**: progress node를 새로 만드는 경로에서는 `p.opened`가 거짓에서 시작합니다. 펼침 상태는 지금처럼 기본 접힘입니다(§20.8).
- **도구 행 안쪽의 `.event-detail` 상자**: 지금처럼 다시 그릴 때 scrollTop만 되돌립니다. 따라가기를 붙이지 않습니다.

## 4. 바꾸는 문서

- DESIGN §20.8(`docs/core/design/20-design-chat.md`)의 142행 문장을 제자리에서 고칩니다.
- 고친 문장은 현행 규칙만 담습니다: 처음 펼치면 맨 위에서 시작하고, 펼친 뒤 첫 채움도 맨 위입니다. 상자 하단 40px 안이면 새 기록을 따라가고, 아니면 scrollTop을 유지합니다. 다시 펼치면 접기 직전의 따라가기 상태 또는 위치로 돌아갑니다.
- 날짜, 결정 경위, 이 Goal 파일 참조는 넣지 않습니다.

## 5. 검증

리뷰 전 필수 검증은 `cmd/theora/console_rows_test.mjs`의 작업 기록 구간(`cmd/theora/console_rows_test.mjs:219-229` 근처)에서 실제 `design.js`로 확인합니다.
- 가짜 DOM의 상자 `clientHeight`는 28입니다. 기록 몇 줄로 상자를 넘기고, 사람의 스크롤은 상자 scrollTop을 직접 바꾸어 흉내 냅니다.
- `cmd/theora/rows_dom.mjs`는 `hidden`이 참이 될 때 scrollTop을 0으로 돌리도록 고칩니다. 숨긴 상자의 위치를 브라우저가 보장하지 않는 상황을 흉내 내어, 위치를 기억하지 않는 구현이 다시 펼침 검사에서 실패하게 합니다. 기존 가짜 DOM 사용처의 동작은 이 경우 말고는 바뀌지 않아야 합니다.
- 각 단언이 어떤 깨진 구현에서 실패하는지는 DESIGN §3.3(2)의 기준("요구 동작을 빼거나 바꾼 구현에서 실패")에 따라 7절에 단언별로 적습니다.
- 착륙 뒤 운영 관찰은 0절에 적은 대로 운영자가 실제 브라우저에서 합니다.

## 6. 하지 않는 것

1. `새 로그 n개` 알림 버튼은 두지 않습니다.
   - 사용자 결정입니다. 상자가 최대 360px로 작아서 휠 한 번이면 하단에 닿고, 닿는 즉시 다시 따라갑니다.
   - 로그 화면 원칙(`docs/core/uiux-principles.md:167`)의 안내 버튼은 로그 화면에 그대로 둡니다.
2. 대화 전체(`#design-thread`)의 읽기 위치 규칙과 `새 응답으로 이동`은 바꾸지 않습니다.
3. 로그 화면(`console.js`)의 따라가기와 알림은 바꾸지 않습니다.
4. 작업 기록 상자의 최대 높이, 테두리, 접힘 머리줄 문구는 바꾸지 않습니다.
5. 도구 행 안쪽 `.event-detail` 상자에는 따라가기를 넣지 않습니다.
6. 화면을 떠났다 돌아오거나 새로고침한 뒤에는 펼침 상태와 상자 위치를 이어받지 않습니다.

## 7. Task

1. **`log-follow` — 작업 기록 상자에 하단 따라가기를 넣는다** (약 100줄) — 0절, 2절, 3절, 4절, 5절. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: 먼저 `cmd/theora/rows_dom.mjs`에서 `hidden`이 참이 될 때 scrollTop이 0이 되게 합니다. 그다음 `cmd/theora/console_rows_test.mjs` 작업 기록 구간에 PASS 줄 하나로 묶은 검사를 추가합니다. 각 단언과, 그 단언이 실패해야 하는 깨진 구현(DESIGN §3.3(2))은 다음과 같습니다. (a) 기록이 상자(가짜 DOM clientHeight 28)를 넘는 턴을 처음 펼치면 상자 scrollTop이 0입니다. 첫 펼침을 다시 펼침과 구분하지 않고 하단으로 보내는 구현(따라가기 상태의 기본값이 참)에서 실패합니다. (b) scrollTop을 `scrollHeight-clientHeight`로 둔 뒤 기록을 push하면, scrollTop이 새 `scrollHeight-clientHeight` 이상입니다. 따라가기가 없는 지금 코드에서 실패합니다. (c) scrollTop을 하단에서 40px보다 위인 0이 아닌 값으로 둔 뒤 push하면 scrollTop이 그 값 그대로입니다. 위치와 무관하게 늘 맨 아래로 내리는 구현에서 실패합니다. (d) 하단에서 접고 push한 뒤 다시 펼치면 새 하단입니다. 이것은 지금 코드에서 실패합니다. 하단에서 40px보다 위인 0이 아닌 위치에서 접고 push한 뒤 다시 펼치면 접기 전 scrollTop입니다. 이것은 `p.logTop`을 기억하지 않는 구현에서 실패합니다(접힐 때 가짜 DOM이 scrollTop을 0으로 돌리므로). (e) 기록이 없는 상태로 펼친 상자에 상자를 넘는 기록이 처음 들어오면 scrollTop이 0입니다. 그리기 전 행 유무를 보지 않고 하단 판정만으로 따라가는 구현에서 실패합니다. 기존 작업 기록 순서·append·reset 검사와 대화 전체 읽기 위치 검사도 그대로 통과해야 합니다. 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/20-design-chat.md`. touches: `cmd/theora/console/design.js`, `docs/core/design/20-design-chat.md`. deps: 없음.

   brief — 왜: 펼친 작업 기록이 360px 상자를 넘으면 최신 기록이 보이지 않습니다. 그래서 사람이 계속 휠을 내려야 합니다. 무엇을: 처음 펼치면 맨 위, 하단 40px 안이면 새 기록을 따라감, 위를 읽으면 위치 고정, 다시 펼치면 직전 상태로 돌아가는 상자를 만들고, DESIGN §20.8을 그 현행 규칙으로 고칩니다. 어떻게: 로그 화면과 대화 전체가 쓰는 40px 하단 판정을 `progressTask`의 직렬 그리기와 펼침 버튼 처리에 적용합니다. 턴별 progress 상태 `p`에 `opened`·`follow`·`logTop`을 둡니다. 테스트용 가짜 DOM은 접힌 상자의 scrollTop을 0으로 돌려 실제 브라우저의 불확실성을 흉내 냅니다. 서버, 저장소, CSS는 바꾸지 않습니다.
