# 계정 표의 열 경계를 끌고 리셋을 사용률에 붙인다 (account-column-boundaries)

설정 › Provider 계정 표에서는 세 열 경계를 끌면 그 경계 양옆의 두 열만 폭을 주고받고, 표 전체 폭은 영역 폭 그대로이며, 한도 창 줄의 리셋 문구는 사용률 바로 뒤에 붙는다.

## 0. 결과

**요청.**
- "컬럼 조절이 사용량 만 가능한 점."
- "사용량과 리셋타이밍의 거리가 멀어서 한 눈에 잘 안들어오는 점."
- 첨부 화면은 설정 › Provider 계정이다. `73%`와 `4일 후` 사이가 크게 벌어져 있고, 손잡이는 `계정`·`상세` 오른쪽에만 있다.

**사용자 결정.**
- 경계마다 손잡이를 둔다(`계정|사용량`, `사용량|상세`, `상세|동작`). 끄는 경계 양옆의 두 열만 폭을 주고받는다(A안).
- 표 전체 폭은 화면 밖으로 나가지도, 영역보다 작아지지도 않는다.
- 조절은 드래그로 한다. 키보드 조절(Tab 포커스 뒤 화살표)은 기존 보조 수단으로 함께 둔다.
- 리셋 문구는 사용률 바로 뒤로 옮긴다. `건너뜀`·`크레딧` 칩은 그 뒤로 보낸다.
- 영역이 열 최소 폭의 합(880px)보다 좁으면 지금처럼 표 안에서 가로로 스크롤한다.

**결과(관찰 가능한 상태).** 운영자가 설정 › Provider 계정을 열면 다음과 같다.
1. 표 머리의 `계정|사용량`, `사용량|상세`, `상세|동작` 세 경계에 열 너비 손잡이가 있다.
   - 손잡이를 드래그하면 그 경계 양옆의 두 열만 폭이 바뀐다. 한쪽이 늘어난 만큼 다른 쪽이 줄고, 손잡이는 포인터를 따라간다. 나머지 열은 그대로다.
   - 두 열 중 하나가 최소 폭에 닿으면 경계는 더 움직이지 않는다.
   - 키보드로도 같다. 화살표는 10px, Shift+화살표는 50px씩 옮기고, Home/End를 쓰며, Enter로 확정하고 Esc로 취소한다.
2. 영역 폭이 880px 이상이면 표 전체 폭은 조절 전후 늘 영역 폭과 같다. 가로 스크롤도 오른쪽 빈 여백도 없다.
3. 바꾼 폭은 새로고침해도 남는다. 창 크기가 바뀌면 늘고 주는 폭은 지금처럼 `사용량` 열이 받는다.
4. 한도 창 줄은 `기간 | 막대 | 사용률 | 리셋 | 표시 칩` 순서다.
   - 리셋 문구는 사용률 바로 뒤에서 왼쪽 정렬로 시작한다.
   - 막대 양 끝, 사용률, 리셋 문구는 모든 계정 줄에서 지금처럼 세로로 맞는다.

**확인 방법.**
1. `리뷰 전 필수`
   - 담당·환경: 구현자, Task worktree.
   - 실행: `go test ./cmd/theora -run 'TestConsoleTables|TestConsoleSettings' -count=1`.
   - 관찰 결과: §6 Task의 완료 조건 테스트가 다음을 단언한다.
     - 손잡이 세 개마다 양옆 두 열만 같은 양만큼 늘고 줄며, 열 합은 영역 폭 그대로다.
     - 사용량 열이 1600px보다 넓은 영역에서도 같다.
     - 최소 폭에서 멈추고, 저장할 열은 저장 상한(1600px)을 넘지 않는다.
     - Home/End는 계산한 하한·상한까지 간다.
     - 바꾼 열의 저장 값이 남고, 저장 키는 작업 표와 섞이지 않는다.
     - 손잡이는 `account`·`usage`·`detail` 셋이다.
     - 창 줄에서 리셋 칸이 사용률 바로 다음에 있다.
   - 남는 증거: run 기록의 테스트 출력.
   - 사용률과 리셋이 붙어 보이는지, 실제 마우스 드래그로 손잡이가 포인터를 따라가는지는 픽셀 배치라 자동 테스트로 단언하지 않는다(DESIGN §3.3). 아래 운영 관찰로 본다.
2. `착륙 뒤 운영 관찰`
   - 담당·환경: 운영 세션이 [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 진행한다. headless Chromium/Edge에서 1440×900, 1024×768, 390×844 × 라이트·다크로 설정 › Provider 계정을 캡처한다.
   - 관찰 결과:
     - 세 손잡이를 각각 드래그하는 동안 손잡이가 포인터를 따라가고, 양옆 두 열만 바뀐다.
     - 1440·1024에서는 드래그 뒤에도 가로 스크롤이나 오른쪽 빈 여백이 없다.
     - `73%`와 `4일 후`처럼 사용률과 리셋이 붙어 보이고, 막대 양 끝은 세로로 일직선이다.
     - `23시간 59분 후`와 `100%`가 잘리지 않는다.
     - 390 폭에서는 표 안 가로 스크롤이 생긴다.
   - 남는 증거: `.theora/evidence/account-column-boundaries/`의 캡처와 확인·미확인 항목 목록. 캡처는 사용자에게 보낸다.

## 1. 부족한 것

1. 어느 손잡이를 끌든 늘고 준 폭을 `사용량` 열이 받는다.
   - 조절 중 폭 계산 `sized`는 끄는 열 `id`와 남는 폭 열(`rules[screen].room`)만 바꾼다(`cmd/theora/console/table.js:113`). 계정 표의 남는 폭 열은 `usage`다(`table.js:19`).
   - 그래서 `상세` 손잡이(상세 오른쪽 경계)를 끌면 상세와 사용량만 바뀐다. 동작 열은 고정이라 손잡이 위치(계정+사용량+상세의 합)는 그대로이고, 움직이는 것은 반대편의 `사용량|상세` 경계다.
   - 조절 상한 `resizeLimit`은 남는 폭 열의 최소만 보고, 끄는 열에는 늘 `maxWidth`(1600)를 건다(`table.js:49-52`, `:8`).
   - 키보드 Home은 `columns[id].min`, End는 `maxWidth` 상수로 보낸 뒤 `change`에서 자른다(`table.js:169`). 그래서 상한이 `maxWidth`가 아닌 손잡이에서는 End가 실제 상한까지 가지 않는다.
   - 확정 때는 끈 열 하나의 값만 저장한다(`table.js:125`).
   - 남는 폭 열은 기본·최대 폭 없이 영역의 나머지를 받는다(`table.js:46`). 그래서 넓은 영역에서는 1600을 넘을 수 있다. 예를 들어 기본 폭이면 영역이 2254(=1600+240+264+150)보다 넓을 때다.
   - 저장 값은 `maxWidth` 이하만 읽는다(`table.js:30`). 그래서 1600을 넘게 저장한 열은 새로고침하면 버려진다.
2. `사용량|상세` 경계에는 손잡이가 없고, 동작 열 폭은 저장하지 않는다.
   - 손잡이는 `saved` 목록의 열에만 그린다(`table.js:54`). 계정 표의 `saved`는 `account`·`detail`뿐이다(`table.js:19`).
   - `readWidths`는 `saved` 열만 읽는다(`table.js:28`).
   - 열 최소·기본 폭: account 240/160, usage 남는 폭/430, detail 264/140, accountActions 150/150이다(`table.js:6`). 동작 열은 기본 폭이 곧 최소 폭이다.
3. 리셋 문구가 사용률과 떨어져 있다.
   - 창 줄의 자식 순서는 기간 칩, `progress`, 사용률 `strong`, 표시 칸 `.quota-mark`, 리셋 `small.quota-reset`이다(`cmd/theora/console/views.js:566`).
   - 칸 폭은 `7em minmax(40px,1fr) 3em 5em 8.5em`이다(`cmd/theora/console/console.css:433`). 리셋은 `justify-self:end`로 칸 오른쪽 끝에 붙는다(`console.css:415`).
   - 그래서 칩이 없는 줄에서도 사용률과 리셋 사이에 빈 표시 칸(5em)과 리셋 칸의 빈 앞부분이 끼어 있다.
4. 문서가 지금 규칙을 적는다.
   - DESIGN §18.9 계정 문단은 "기간·막대·정수 사용률·표시 칩·리셋 남은 시간"의 칸 순서를 적는다(`docs/core/design/18-console.md:187`).
   - 열 폭 문단은 "손잡이는 `계정`·`상세`"이고 남는 폭을 사용량 열이 받는다고 적는다(`18-console.md:189`).
5. 테스트가 지금 규칙을 단언한다.
   - `console_table_test.mjs`의 계정 가짜 표는 손잡이를 `account`·`detail` 둘로 둔다(`cmd/theora/console_table_test.mjs:9`). account 손잡이에서 사용량이 줄어드는 것만 본다(`:59-64`). `readWidths('accounts')`가 `accountActions`를 버린다고 단언한다(`:67-68`).
   - `console_account_table_test.mjs`는 손잡이를 `['account','detail']`로 단언한다(`cmd/theora/console_account_table_test.mjs:93`). 창 줄 칸 순서를 `['chip','','','quota-mark','quota-reset']`로 단언한다(`:126-127`).

재사용하는 것(관찰):
- 포인터·키보드 조절, 확정·취소, 저장 실패 처리, 영역이 바뀔 때 저장 폭을 덮지 않는 맞춤은 `bindSizing`에 있다(`table.js:90-176`).
- 영역 맞춤 `fitWidths`는 남는 폭 열이 영역의 나머지를 받게 한다. 그래서 영역이 880 이상이면 열 합이 영역 폭과 같다(`table.js:37-48`). 이 성질은 테스트가 있다(`console_table_test.mjs:74-78`).
- 설정을 그린 뒤 `tableSizing.layout()`을 부르는 것(`cmd/theora/console/console.js:1200`), 조절 중 설정 다시 읽기를 미루는 것(`console.js:2461-2463`)은 이미 있다.
- 계정 표 최소 폭 880(`console.css:402`)과 손잡이 모양(`console.css:206-209`)은 그대로 쓴다.
- UI 디자인 표준 §4 표 항목은 비교 표에서 사용량 열이 남는 폭을 받는다고 이미 적는다(`docs/core/ui-design-standard.md:178`). TESTS.md의 `ConsoleTables` 근거에는 §18.9가 이미 있다(`docs/core/TESTS.md:252`). 둘 다 고치지 않는다.

## 2. 경계 손잡이

`table.js`만 고친다. 새 조절기를 만들지 않고 기존 `bindSizing`의 짝 계산만 넓힌다.

- **짝 규칙.** `rules`의 화면마다 손잡이 열과 그 짝 열을 둔다.
  - board·goals·done: 지금 그대로다. 손잡이 열의 짝은 남는 폭 열 `task`다. 동작·저장 키·손잡이 목록도 바뀌지 않는다.
  - accounts: 손잡이는 각 열의 오른쪽 경계에 있다. 짝은 오른쪽 이웃 열이다.

    | 손잡이(`data-size`) | 경계 | 짝 | 저장하는 열 |
    | --- | --- | --- | --- |
    | account | 계정\|사용량 | usage | account |
    | usage | 사용량\|상세 | detail | detail |
    | detail | 상세\|동작 | accountActions | detail, accountActions |

  - accounts의 저장 열은 `account`·`detail`·`accountActions`다. `usage`는 계속 남는 폭 열이라 저장하지 않는다.
- **조절 중 폭.** 손잡이 열 폭을 `start`에서 `value`로 바꾸면 짝 열은 `짝 폭 + start − value`가 된다. 다른 열은 그대로다. 그래서 열 합이 변하지 않고, 왼쪽 열의 오른쪽 경계인 손잡이가 포인터를 따라간다.
- **범위.** `start`는 조절 시작 때 손잡이 열 폭, `p`는 그때의 짝 폭이다. `value`는 아래 범위로 자른다.
  - 하한: `max(손잡이 열 최소, 짝이 저장 열이면 start + p − maxWidth)`. 그래서 짝 폭은 짝 최소 이상이고, 짝이 저장 열이면 `maxWidth` 이하로 남는다.
  - 상한: `min(손잡이 열이 저장 열이면 maxWidth, start + p − 짝 최소)`. 남는 폭 열인 `usage`처럼 저장하지 않는 손잡이 열에는 `maxWidth`를 걸지 않는다.
  - 그래서 사용량 열이 1600보다 넓은 영역에서도 첫 이동에 폭이 튀지 않는다. 저장되는 값은 늘 `readWidths`가 다시 읽는 범위(최소 이상, `maxWidth` 이하) 안에 있다.
  - 짝이 남는 폭 열인 board·goals·done의 손잡이는 저장 열이고 짝은 저장하지 않으므로, 이 범위는 지금 `resizeLimit`과 같은 값이다(영역이 열 최소 합 이상일 때). board 화면의 동작은 바뀌지 않는다.
  - 조절 중이 아닐 때는 `start`·`p` 대신 그린 폭을 쓴다. 손잡이의 `aria-valuemin`·`aria-valuemax`도 이 하한·상한을 쓴다(`applyWidths`, `table.js:86`).
- **키보드.** 화살표·Shift+화살표, Enter 확정, keyup·포커스 이탈 확정, Esc 취소는 지금 경로 그대로다. Home/End만 바꾼다.
  - Home은 위 하한으로, End는 위 상한으로 간다. 지금처럼 `columns[id].min`·`maxWidth` 상수로 보내지 않는다(`table.js:169`).
  - board·goals·done에서는 하한이 열 최소이고 상한이 지금 `resizeLimit`과 같으므로 결과가 바뀌지 않는다.
  - 그래서 End 결과는 늘 `aria-valuemax`와 같고, Home 결과는 `aria-valuemin`과 같다.
- **확정.** 저장 값은 기존 저장 값에 이 손잡이의 "저장하는 열" 값을 조절 뒤 폭으로 덮어 쓴 것이다. 실패·취소·Esc·포인터 취소는 지금 규칙 그대로다.
- **읽기·맞춤.** `readWidths('accounts')`는 저장 열 셋을 읽고, 모르는 열·범위 밖 값·깨진 JSON·storage 예외는 지금처럼 버린다. `fitWidths`는 바꾸지 않는다. 저장된 account·detail·accountActions를 쓰고 usage가 나머지를 받으므로, 같은 영역에서 다시 그려도 조절 직후와 같은 폭이 된다.
- **usage 손잡이의 처음 값.** `usage`는 기본 폭이 없다. 마크업의 `aria-valuenow`는 최소 폭으로 두고, 그린 뒤 `layout`의 `applyWidths`가 실제 폭으로 바꾼다(`table.js:86`). 조절 시작 폭은 지금처럼 `th`의 실제 폭이다(`table.js:108`).
- 조절 중 설정 다시 읽기 미루기와 끝난 뒤 다시 그리기는 기존 경로를 그대로 쓴다. `console.js`는 고치지 않는다.

UI/UX 원칙 §12([uiux-principles](../core/uiux-principles.md))의 "마우스 없이도 모든 동작"에 따라 새 손잡이도 포커스와 키보드 조절을 갖는다.

## 3. 리셋 칸 위치

`views.js`의 `quotaCells`와 `console.css`만 고친다.

- 창 줄의 자식 순서를 `기간 칩 | progress | 사용률 strong | 리셋 small.quota-reset | 표시 칸 span.quota-mark`로 바꾼다. 각 요소의 내용과 클래스는 그대로다.
- `.quota-line`의 칸 폭은 `7em minmax(40px,1fr) 3em 8.5em 5em`으로 순서만 바꾼다. 폭 값은 G-258에서 정한 기준 그대로다(`console.css:433`).
- `.provider-table .quota-reset`는 `justify-self:start`로 바꾼다. 그래서 리셋 문구는 사용률 칸 바로 뒤(칸 간격 8px)에서 시작한다. 리셋 칸 폭이 고정이므로 모든 줄에서 리셋 시작 위치와 막대 양 끝이 같다.
- 표시 칸은 맨 끝으로 간다. 칩이 없는 줄도 자리를 비워 두는 규칙은 그대로다.
- 사이드바 사용현황(`.quota-window`)은 바꾸지 않는다.

화면 모양은 [UI 디자인 표준](../core/ui-design-standard.md) §5.1의 숫자 열 규칙(오른쪽 정렬·tabular-nums)을 사용률에 그대로 둔다.

## 4. 문서

DESIGN §18.9 계정 문단 두 개(`docs/core/design/18-console.md:187`, `:189`)를 제자리에서 고친다.
- 칸 순서를 "기간·막대·정수 사용률·리셋 남은 시간·표시 칩"으로 바꾸고, 리셋은 사용률 바로 뒤에 붙는다고 적는다.
- 열 폭 문단을 다음 내용으로 바꾼다.
  - 손잡이는 `계정|사용량`, `사용량|상세`, `상세|동작` 세 경계에 있다.
  - 끄는 경계 양옆의 두 열만 폭을 주고받아 표 전체 폭이 영역 폭 그대로다.
  - 경계는 두 열 중 하나가 최소 폭에 닿거나 저장하는 열이 저장 상한에 닿으면 멈춘다. Home/End는 그 두 끝으로 간다.
  - 저장 열은 계정·상세·동작이고, 영역이 바뀔 때 남는 폭은 `사용량` 열이 받는다.
  - 저장 키와 조절 중 다시 읽기 규칙은 지금 문장 그대로다.
- §18.5는 작업 표 규칙이므로 고치지 않는다.

## 5. 하지 않는 것

1. 작업 표(board·goals·done)의 손잡이 동작은 바꾸지 않는다. 지금처럼 늘고 준 폭을 제목 열이 받는다.
2. 동작 열의 최소 폭 150은 바꾸지 않는다. 동작 열은 기본 폭이 최소 폭이라, 처음에는 `상세|동작` 경계를 왼쪽(동작 열이 넓어지는 쪽)으로만 옮길 수 있다.
3. 영역이 880px보다 좁을 때 열을 최소 폭 아래로 줄이지 않는다. 표 안 가로 스크롤을 쓰고, 이때 모든 열이 최소 폭이면 경계는 움직이지 않는다.
4. 사용률과 리셋을 한 글자열로 합치지 않는다. 칸은 따로 두고 순서와 정렬만 바꾼다.
5. 사이드바 사용현황, 키 계정 잔액 줄, 조회 오류, 상세·동작 칸의 내용은 바꾸지 않는다.
6. 화면 모양(px·간격·정렬 위치)은 자동 테스트로 단언하지 않는다(DESIGN §3.3). 착륙 뒤 운영 관찰로 본다.
7. 포인터 드래그의 짝 계산은 별도 테스트를 두지 않는다. 포인터와 키보드가 같은 `change` 경로를 쓰고, 포인터 경로는 board 표에서 이미 검사한다(`console_table_test.mjs:40-46`).
8. 저장 상한 `maxWidth`(1600) 값은 바꾸지 않는다.

## 6. Task

1. **`account-boundaries` — 계정 표 경계 손잡이와 리셋 칸을 고친다** (약 140줄) — §2, §3, §4. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트:
   - (a) `TestConsoleTables`(`cmd/theora/console_table_test.mjs`)의 accounts 가짜 표 손잡이를 `account`·`usage`·`detail`로 바꾸고, 영역 1400에서 다음을 단언한다.
     - `usage` 손잡이 ArrowRight: usage는 10 늘고 detail은 10 준다. account·accountActions는 그대로이고 열 합은 1400이다. keyup 뒤 `readWidths('accounts').detail`은 조절 뒤 detail 값이고, 저장 JSON에 `usage` 키가 없다.
     - `detail` 손잡이 ArrowLeft: detail은 10 줄고 accountActions는 10 는다. usage는 그대로이고 열 합은 1400이다. keyup 뒤 저장 값에 detail과 accountActions가 모두 조절 뒤 값으로 있다.
     - 최소 폭 경계: accountActions가 최소 150일 때 `detail` 손잡이 ArrowRight는 어느 열도 바꾸지 않는다. `usage` 손잡이 End는 detail을 최소 140에서 멈추고, usage는 `이전 usage + 이전 detail − 140`이 된다.
     - 넓은 영역: 저장 값을 지우고 영역을 2600으로 바꿔 `layout` 뒤 usage가 1600보다 넓은 상태에서 다음을 차례로 단언한다.
       - `usage` 손잡이 ArrowRight는 usage를 정확히 10 늘리고 detail을 10 줄이며, 열 합은 2600이다.
       - 이어서 `usage` 손잡이 Home은 detail을 1600에서 멈춘다. usage는 `이전 usage + 이전 detail − 1600`이 된다. keyup 뒤 `readWidths('accounts').detail`은 1600이다.
       - 이어서 `usage` 손잡이 End는 detail을 최소 140에서 멈춘다. usage는 `이전 usage + 이전 detail − 140`(1600보다 큼)이 되고, 손잡이 `aria-valuenow`는 `aria-valuemax`와 같다. keyup 뒤 `readWidths('accounts').detail`은 140이다.
     - `readWidths('accounts')`는 `{account:300,usage:900,accountActions:200,detail:1}`에서 `{account:300,accountActions:200}`을 남기고, `accountActions:100`(최소 미만)은 버린다.
     - 기존 account 손잡이 단언(사용량이 받음)과 board 단언, `theora.table.board` 값 불변은 그대로 통과한다.
   - (b) `TestConsoleSettings/settingsBrowser`(`cmd/theora/console_account_table_test.mjs`)에서 다음을 단언한다.
     - `.column-size`의 `data-size`는 `['account','usage','detail']`이다.
     - 창 줄 자식 태그는 `['span','progress','strong','small','span']`이고, 첫 클래스는 `['chip','','','quota-reset','quota-mark']`이다.
     - `건너뜀` 칩은 계속 `.quota-mark` 안에 있다.
   - 요구 동작이 없는 구현은 다음처럼 실패해야 한다.
     - 지금처럼 늘고 준 폭을 usage가 받으면 `detail` 손잡이 단언이 실패한다.
     - 짝 최소를 보지 않으면 최소 폭 경계 단언이 실패한다.
     - usage 손잡이에 `maxWidth`를 걸면 넓은 영역 ArrowRight 단언이 실패한다.
     - 짝의 `maxWidth`를 보지 않으면 넓은 영역 Home 단언이 실패한다.
     - End를 `maxWidth` 상수로 보내면 넓은 영역 End 단언이 실패한다.
     - accountActions를 저장하지 않으면 저장·`readWidths` 단언이 실패한다.
     - 사용량|상세 손잡이를 빼면 (b)의 손잡이 목록이 실패한다.
     - 리셋 칸을 옮기지 않으면 (b)의 칸 순서가 실패한다.
   - 기존 계정 표 단언(저장 폭 맞춤, 조절 중 다시 읽기 미루기, 긴 기간 이름 툴팁, 키 계정 잔액)도 그대로 통과한다.

   변경 허용 경로: `cmd/theora/console/table.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_table_test.mjs`, `cmd/theora/console_account_table_test.mjs`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/table.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/18-console.md`. deps: 없음.

   brief — 왜: 계정 표의 손잡이를 끌면 늘고 준 폭을 항상 사용량 열이 받는다. 그래서 상세 손잡이는 제자리에 있고 반대편 경계가 움직인다. 리셋 문구는 빈 칩 칸 너머 칸 오른쪽 끝에 있어 사용률과 떨어져 보인다. 무엇을: 세 경계 손잡이가 양옆 두 열만 바꾸고 표 전체 폭은 영역 폭을 지키며, 리셋은 사용률 바로 뒤에 붙는다. 어떻게: `bindSizing`의 조절·확정·Home/End를 화면별 짝 규칙과 저장 열 기준 범위로 넓히되 작업 표는 짝을 남는 폭 열로 둔다. `quotaCells`의 칸 순서와 grid 칸 순서·리셋 정렬을 바꾸고, §18.9를 제자리에서 고친다.
