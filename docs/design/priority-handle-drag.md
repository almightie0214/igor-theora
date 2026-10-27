# 순서 이동 손잡이를 마우스로 끌어도 순서를 바꾼다 (priority-handle-drag)

## 0. 결과

사용자 요청(2026-10-27): "'역할별 모델 설정 드래그 순서 변경'을 참고해서, goal 우선순위 목록이 드래그로 순서변경이 되지 않는 버그를 수정해줘."

지금 보드의 `우선순위` 패널은 각 행 앞에 순서 이동 손잡이(⠿, `orderHandle()`의 `button.order-handle`)를 정밀 포인터에서도 보인다. 사용자가 그 손잡이를 마우스로 잡아 끌면 드래그가 시작되지 않아 순서가 그대로이고 저장 요청도 없다. 행의 글자 부분을 잡으면 지금도 움직인다. 2026-10-27 browser pane(Chromium)에서 실제 마우스 드래그로 재현했다. 손잡이에서 시작하면 `pointerdown` 뒤 capture·`/execution/priority` 요청이 없고, 같은 행의 글자에서 시작하면 목록이 capture를 쥐고 새 순서로 요청을 보낸다.

결과로 바꿀 것:

- 공용 드래그(`44-drag.js`의 `dragKinds`)를 쓰는 세 목록(Goal 우선순위·역할 표·계정 표)에서 순서 이동 손잡이는 **보이는 배치라면 pointer 종류와 무관하게** 드래그를 시작한다. 마우스·펜에서 손잡이를 눌러 끌면 행 본문을 끈 것과 같은 드래그·drop·저장 경로를 탄다.
- 손잡이가 아닌 버튼·링크·입력·라벨과 각 목록의 기존 제외(역할 표의 모델 메뉴·강도 조절, 우선순위의 `x` 빼기 버튼)는 지금처럼 드래그를 시작하지 않는다.
- 정렬 중·제어 불가·저장 중에 순서를 받지 않는 규칙(`accountOrderable`·`roleOrderable`·`priorityOrderable`)과 터치 규칙(터치는 손잡이에서만 시작, 행 본문은 스크롤)은 그대로다.
- capture 소유권(목록이 쥠)·취소·저장 경로는 바꾸지 않는다.

확인:

1. `go test ./cmd/theora -run '^TestConsoleExecution$/^executionBrowser$' -count=1` exit 0. `console_board_columns_test.mjs`의 우선순위 드래그 시나리오 곁에 더한다: `pointerType:'mouse'`로 행의 `.order-handle`(그리고 그 안 아이콘 자식)에서 `pointerdown`→`pointermove`→`pointerup`하면 새 순서로 `/execution/priority` 요청이 한 번 간다. 같은 시나리오의 `x` 빼기 버튼에서 시작한 마우스 드래그는 지금처럼 요청을 만들지 않는다.
2. `go test ./cmd/theora -run '^TestConsoleSettings$/^settingsBrowser$' -count=1` exit 0. `console_account_touch_test.mjs`에 더한다: 역할 표와 계정 표의 손잡이에서 `pointerType:'mouse'`로 시작한 드래그가 drop 뒤 역할 배열 자동 저장과 `/provider/order`를 한 번씩 보낸다. 정렬 중에는 같은 마우스 드래그가 순서를 바꾸지 않고 저장하지 않는다.
3. 두 시나리오는 지금 main에서 실패한다(손잡이 버튼이 제외 목록에 걸려 드래그가 시작되지 않음).
4. 착륙 뒤 운영자: UI 재시작 뒤 Theora 창에서 우선순위 패널의 손잡이를 마우스로 끌어 순서가 바뀌고 `우선 n` 칩이 따라오는지 본다. gate가 아니다.
5. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. `44-drag.js`의 `pointerdown` 처리기는 마우스 입력에서 `event.target.closest(kind.skip)`이면 드래그에 들어가지 않는다. 세 목록의 `skip`은 모두 `button`을 담고, 손잡이 `orderHandle()`은 `button.order-handle`이다. 그래서 손잡이를 드래그 시작점으로 정한 `kind.touch`가 마우스에서는 오히려 제외된다. 손잡이를 정밀 포인터에서도 보이는 우선순위 패널(`12-tables.css`의 `.priority-list .order-handle`)에서 이 결함이 늘 드러난다. 역할·계정 표는 손잡이를 터치 배치에서만 보이므로 평소엔 숨지만, 같은 원인이라 터치 배치에서 마우스·펜으로 손잡이를 잡으면 똑같이 움직이지 않는다.
- 1-2. 같은 날의 역할 표 드래그 수정(`f5c79e661`, capture를 목록이 쥠)은 drop까지 간 드래그의 취소만 고쳤다. 드래그 진입 판정은 바꾸지 않았다.
- 1-3. DESIGN §18의 우선순위 단락("같은 프로젝트 묶음 안에서만 마우스 행 드래그·손잡이 터치·Alt+↑/↓로 순서를 바꾸며")과 계정·역할 표 단락("터치에서는 … 손잡이에서 시작한 pointer만"), UI 표준의 계정·역할 행 문장("순서 이동은 터치 배치에서만 보이는 44×44 아이콘 버튼 … 정밀 포인터의 행 드래그는 그대로"), TESTS.md ConsoleSettings·ConsoleExecution 계약은 보이는 손잡이를 마우스로 잡는 경우를 적지 않는다.

## 2. Task

**`handle-drag` — 보이는 순서 이동 손잡이는 어떤 pointer로도 드래그를 시작한다** — §0 전부. 부족한 것 1-1~1-3.

- `cmd/theora/console/console.js.d/44-drag.js`: `pointerdown`의 제외 판정이 그 kind의 손잡이(`kind.touch`가 가리키는 `.order-handle`) 안의 누름을 제외하지 않게 한다. 진입·`*Orderable` 확인·`dragPointer` 구성·capture·취소·drop은 그대로다. 손잡이 판정을 kind별로 다시 적지 않고 기존 `kind.touch` 선택자를 쓴다.
- CSS·`views.js.d`는 바꾸지 않는다.
- `cmd/theora/console_board_columns_test.mjs`: §0 확인 1. `cmd/theora/console_account_touch_test.mjs`: §0 확인 2. 새 테스트 함수·새 mjs 파일은 만들지 않는다.
- `docs/core/design/18-console.md`: 우선순위 단락과 계정·역할 표 단락에 "보이는 손잡이는 마우스·펜·터치 모두에서 드래그를 시작하고, 손잡이 밖 버튼·입력은 시작하지 않는다"를 현재 동작으로 적는다. `docs/core/ui-design-standard.md`의 계정·역할 행 순서 이동 문장도 같은 뜻으로 맞춘다. `docs/core/TESTS.md`의 ConsoleExecution(우선순위 드래그)·ConsoleSettings(손잡이 드래그) 계약 문장에 마우스 손잡이 drop을 더한다.
- 변경 허용 경로: `cmd/theora/console/console.js.d/44-drag.js`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_account_touch_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleExecution$/^executionBrowser$' -count=1`, `go test ./cmd/theora -run '^TestConsoleSettings$/^settingsBrowser$' -count=1`.
- 읽을 DESIGN 절: §18 보드 우선순위 패널 단락(Goal별 머리 동작·저장), §18 Provider 계정 표와 역할 표의 순서·터치 손잡이·capture 단락, UI 표준 계정·역할 행 순서 이동 문장.
- 생산 변경 예상 1~3줄. deps: 없음.

## 3. 착륙 뒤 운영자 확인

- §0 확인 4. 캡처는 `.theora/evidence/priority-handle-drag/`에 남긴다.
