# 하루 넘는 상대 시각에 시간을 붙이고 창 이름을 배지로 한다 (relative-day-hours)

콘솔의 상대 시각은 하루가 넘으면 `2일 5시간 후`·`3일 7시간 전`처럼 일과 시간을 함께 보이고, 사이드바 사용현황의 창 이름은 계정 표와 같은 배지로 리셋 시간과 떨어져 읽힌다.

## 0. 결과

- **요청:** "2일 후 대신 2일 몇 시간 후로 제대로 표시해 줘. 5h, 1주 등에 배지가 없어서 1주 2일 후처럼 보이는 걸 고쳐 줘." 계정 표와 사이드바 화면 캡처 두 장이 첨부되었다.
- **사용자 결정:**
  - 일·시간 표시는 앞으로의 시각(`…후`)과 지난 시각(`…전`)에 같이 적용한다.
  - 사이드바 창 이름은 계정 표와 같은 배지로 감싼다.
  - UI 디자인 표준의 배지 규칙은 '상태·샘플·종류 구분 라벨'로 넓힌다. 로그 동작 태그, 사용량 창 이름, `API 키` 같은 구분 라벨은 배지로 허용한다. 모델 이름·시각·회차 같은 값은 일반 글자로 둔다.
- **결과 (관찰 가능한 상태):** 콘솔에서 상대 시각이 하루 이상이면 앞으로든 지난 시각이든 `<일>일 <시간>시간 후|전`으로 보인다. 시간이 0이면 `2일 후`·`3일 전`처럼 일만 적는다. 분은 지금처럼 하루 미만일 때만 붙는다. 이 규칙은 공용 `relative()`를 쓰는 완료 시각(`doneTime`), `<time>` 표시(`timeTag`), 앞으로의 리셋 시간(`resetText`)에 모두 적용된다. 지난 리셋은 예외로 지금처럼 일·시간을 보이지 않는다. 계정 표는 `리셋 지남`(`resetText`), 사이드바는 `갱신 대기`(`quotaReset`)로 그대로 둔다. 사이드바 사용현황의 창 이름(`5h`, `1주`, `1주 · Fable`)은 `chip quota-label` 배지 안에 있고, 리셋 시간은 그 배지 밖의 별도 요소에 있다. UI 디자인 표준 §5.3과 금지 목록은 이미 화면에 있는 구분 라벨 배지와 어긋나지 않는다.
- **확인 방법:**
  - 리뷰 전 필수 — 구현자가 attempt worktree에서 `go test ./cmd/theora -run TestConsoleQuota/ConsoleUsagePanelJS -count=1`을 실행한다. 이 테스트는 candidate gate의 `cmd/theora` 패키지 테스트에 들어가므로 결과가 후보 revision에 묶여 리뷰어에게 간다. 검증 내용은 §6 Task의 완료 조건 테스트와 같다. 설계자가 등록 전 현재 main에서 같은 명령을 `-v`와 함께 실행했고 `--- PASS: TestConsoleQuota/ConsoleUsagePanelJS`, `ok ... cmd/theora`, exit 0을 확인했다.
  - 착륙 뒤 운영 관찰 — 담당: 사용자(운영자). 환경: 실제 브라우저 콘솔. 콘솔 계정 화면, 사이드바 사용현황, 완료 시각이 보이는 목록을 열어 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자) 절차로 검수한다. 기준은 세 가지다. 하루 넘는 리셋이 `N일 M시간 후`로 보일 것, 사이드바 창 이름이 배지로 리셋 시간과 떨어져 보일 것, 좁은 사이드바에서 배지가 줄바꿈되거나 잘리지 않을 것. 화면 캡처를 증거로 남긴다.

## 1. 부족한 것

1-1. `cmd/theora/console/views.js:332`의 `relative()`는 하루 이상일 때 `${Math.floor(abs/86400)}일 ${tail}`만 돌려주고 남은 시간을 버린다. 그래서 2일 5시간 남은 리셋도 `2일 후`로 보인다. 하루 미만 분기(`views.js:328-331`)는 `N시간 M분`을 쓰며 그대로 둔다. `doneTime`(`views.js:351`), `timeTag`(`views.js:354`), `resetText`(`views.js:356`)가 모두 `relative()`를 쓰므로 한 곳만 고치면 된다. 단, `resetText`는 지난 시각이면 `relative()`를 부르기 전에 `리셋 지남`을 돌려주고(`views.js:356`), 사이드바 `quotaReset()`은 지난 시각이면 `갱신 대기`를 돌려준다(`views.js:563`). 그래서 지난 리셋은 이 수정의 영향을 받지 않는다(관찰).

1-2. 사이드바 `quotaWindows()`(`views.js:566`)는 창 이름을 `<span>${esc(w.label)}</span>`으로 내보낸다. 바로 뒤에 `quotaReset()`(`views.js:563`)의 리셋 시간이 붙어서 캡처처럼 `1주 2일 후`, `1주 · Fable 2일 후`로 이어 읽힌다. 계정 표 `quotaCells()`(`views.js:607`)는 같은 이름을 `<span class="chip quota-label" tabindex="0" data-tip="…">`로 감싼다(관찰). `.chip`의 기본 모양은 `cmd/theora/console/console.css:176`에 있다. 사이드바 행의 첫 span은 `flex:none`이고(`console.css:191`) 리셋 시간은 `flex:1`·말줄임이다(`console.css:192`).

1-3. 기존 테스트는 하루 넘는 값으로 정확히 3일 전(`'3일 전'`, `console_project_route_test.mjs:469`)만 본다. 이 `checkDoneTime`은 `done-time` 인자로만 실행되는데(`console_project_route_test.mjs:464`), Go 테스트는 `done-views`로만 부른다(`browser_contract_test.go:16`). 그래서 gate에서 돌지 않는다(관찰). 사이드바 출력 테스트(`console_usage_panel_test.mjs:16-22`)는 창 이름의 배지 여부를 보지 않는다. 이 파일은 `TestConsoleQuota/ConsoleUsagePanelJS`로 실행된다(`contracts_test.go:170`, `console_usage_panel_contract_test.go:8`). 지난 리셋이 계정 표에서 `리셋 지남`으로 보이는 것은 `console_usage_panel_test.mjs:24`가 이미 확인한다(관찰).

1-4. DESIGN §18.6 `docs/core/design/18-console.md:121`은 상대 시각에 절대 시각 툴팁이 붙는다는 것만 적고 형식은 적지 않는다. §18.10 `18-console.md:239`는 창별 기간·리셋 남은 시간을 보인다고만 적는다. 창 이름이 배지라는 규칙은 없다(관찰).

1-5. UI 디자인 표준 §5.3 `docs/core/ui-design-standard.md:230`은 "배지는 상태와 '샘플' 표시에만 씁니다. 모델, 시간, 회차는 일반 글자로 씁니다."라고 적는다. 금지 목록 `ui-design-standard.md:431`도 "상태 외 정보(모델, 시간)의 배지"를 금지한다. 그런데 화면에는 이미 상태가 아닌 구분 라벨 배지가 있다(관찰).
- 로그 동작 태그: `kind-chip`(`views.js:558-560`). DESIGN 테마 절은 이것을 '로그 태그'라 부른다(`18-console.md:189`).
- 계정 표 창 이름: `chip quota-label`(`views.js:607`).
- 계정 표의 `API 키` 표시: `<span class="chip">API 키</span>`(`views.js:765`).

`5h`·`1주`는 기간 라벨인데 금지 목록의 '시간'으로 읽힐 수 있다. 사용자는 규칙을 '상태·샘플·종류 구분 라벨'로 넓히기로 했다(결정).

## 2. 상대 시각 형식

`relative(value, now)`의 하루 이상 분기만 바꾼다.

- `abs >= 86400`이면 `days = floor(abs/86400)`, `hours = floor((abs%86400)/3600)`로 나눈다.
- `hours > 0`이면 `${days}일 ${hours}시간 ${tail}`, 아니면 `${days}일 ${tail}`로 적는다. 분은 버린다(예: 2일 5시간 30분 → `2일 5시간 후`).
- `tail`은 지금처럼 미래면 `후`, 과거면 `전`이다. 하루 미만 분기와 `관측 없음`·`방금`·`1분 이내 후`는 바꾸지 않는다.
- 지난 리셋은 예외다. `resetText`는 지난 시각에 지금처럼 `리셋 지남`을 돌려주고, `quotaReset`은 `갱신 대기`를 돌려준다. 두 함수의 지난 시각 분기는 바꾸지 않는다. 없는 값의 `—`와 절대 시각 툴팁(`timeTag`의 `data-tip`)도 그대로다.
- 그래서 `…전` 형식은 `doneTime`과 텍스트 없이 쓰인 `timeTag`(관측 시각 등)에 나타나고, `…후` 형식은 이에 더해 앞으로의 리셋에 나타난다.

DESIGN §18.6의 상대 시각 문단(`18-console.md:121`)에 이 형식과 지난 리셋 예외를 현재 동작으로 적는다.

## 3. 사이드바 창 이름 배지

`quotaWindows()`의 창 이름 span을 계정 표와 같은 `<span class="chip quota-label" tabindex="0" data-tip="${esc(w.label)}">${esc(w.label)}</span>`으로 바꾼다. 리셋 시간은 지금처럼 `small.quota-reset-time` 안에 두어 배지 밖에 남는다. 툴팁과 키보드 포커스는 계정 표와 같은 방식이다.

`.chip`에는 `white-space:nowrap`이 있고(`console.css:176`) 사이드바 첫 span은 `flex:none`이다(`console.css:191`). 그래서 배지는 줄지 않고 리셋 시간 쪽이 말줄임된다. 좁은 화면에서 정렬이 어긋날 때만 `console.css`의 `#quota-list .quota-window .row` 규칙(`console.css:190-193`)에서 맞춘다. 새 클래스나 색 토큰은 만들지 않는다.

DESIGN §18.10의 창별 표시 항목(`18-console.md:239`)에 "창 이름은 계정 표와 같은 배지로 보인다"를 적는다.

## 4. UI 디자인 표준의 배지 규칙

`docs/core/ui-design-standard.md`의 두 곳을 현재 화면에 맞게 고쳐 쓴다. 문서만 바꾸며 다른 화면의 마크업은 건드리지 않는다.

- §5.3 배지 항목(`ui-design-standard.md:230`): 배지는 상태, '샘플', 종류 구분 라벨에 쓴다고 적는다. 종류 구분 라벨은 정해진 몇 가지 종류 중 하나를 가리키는 짧은 이름이다. 예로 로그 동작 태그(읽기·수정·명령 등), 사용량 창 이름(`5h`·`1주` 같은 기간 라벨), 계정 종류 `API 키`를 든다. 샘플 배지는 섹션당 하나라는 규칙은 그대로 둔다. 모델 이름, 시각·남은 시간, 회차 같은 값은 일반 글자로 쓴다고 적는다.
- §10 금지 목록(`ui-design-standard.md:431`): "상태 외 정보(모델, 시간)의 배지"를 "상태·종류 구분 라벨이 아닌 값(모델 이름, 시각·남은 시간, 회차)의 배지"로 바꾼다. 같은 줄의 "상태색 작은 글자" 규칙은 그대로 둔다.

## 5. 하지 않는 것

5-1. `checkDoneTime`(`console_project_route_test.mjs:466`)이 gate에서 실행되지 않는 문제(1-3)는 고치지 않는다. 이 Goal의 시각 검증은 실행되는 `console_usage_panel_test.mjs`에 둔다.

5-2. 하루 미만 표시(`N시간 M분`), 분 단위 반올림, 주·월 단위 표시는 바꾸지 않는다.

5-3. 지난 리셋 표시(`리셋 지남`·`갱신 대기`), 계정 표(`quotaCells`)의 배지·열 배치, 리셋 일시 툴팁 형식(`stamp`), 리셋 재조회 시점은 바꾸지 않는다.

5-4. 넓힌 표준에 맞지 않는 배지가 다른 화면에 있는지 전수 조사하거나 정리하지 않는다. 로그 태그·`API 키` 배지의 모양도 바꾸지 않는다.

## 6. Task

1. **`day-hours-chip` — 상대 시각에 시간을 붙이고 창 이름을 배지로 한다** (약 45줄) — §2, §3, §4, DESIGN §18.6·§18.10, UI 디자인 표준 §5.3·§10. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: `console_usage_panel_test.mjs`(`TestConsoleQuota/ConsoleUsagePanelJS`)에 표 단언을 더한다. (a) 기준 시각에서 `V.relative`가 +2일 5시간 → `2일 5시간 후`, +2일 5시간 30분 → `2일 5시간 후`, +2일 → `2일 후`, −3일 7시간 → `3일 7시간 전`, −3일 → `3일 전`, +3시간 16분 → `3시간 16분 후`를 돌려준다. (b) `V.resetText`는 +2일 5시간에 `2일 5시간 후`, −3일 7시간에 `리셋 지남`을 돌려준다. `V.doneTime`은 −3일 7시간에 `3일 7시간 전`을 돌려준다. (c) `V.quotaWindows`에 창 `1주 · Fable`과 +2일 5시간 리셋을 넣으면 출력에 `<span class="chip quota-label"`로 시작하는 요소가 있다. 그 요소의 글자는 `1주 · Fable`뿐이고, `2일 5시간 후`는 그 배지 밖의 `quota-reset-time` 요소에 있다. 기존 `relative()`나 span 출력으로는 (a), (b)의 `2일 5시간 후`·`3일 7시간 전`, (c)가 실패해야 한다. (b)의 `리셋 지남`은 유지할 동작을 고정하는 단언이라 기존 코드에서도 통과한다. 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_usage_panel_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: 없음.

   brief — 왜: 하루 넘는 리셋이 `2일 후`로 뭉개지고, 사이드바 창 이름이 리셋 시간과 붙어 `1주 2일 후`처럼 읽힌다. UI 표준의 배지 규칙은 이미 화면에 있는 구분 라벨 배지와 어긋난다. 무엇을: 하루 이상 상대 시각은 `N일 M시간 후|전`으로 보이고(지난 리셋은 `리셋 지남`·`갱신 대기` 그대로), 사이드바 창 이름은 계정 표와 같은 `chip quota-label` 배지로 보인다. 표준은 상태·샘플·종류 구분 라벨에 배지를 허용한다. 어떻게: 공용 `relative()`의 하루 이상 분기만 고쳐 `resetText`·`doneTime`·`timeTag`가 함께 따르게 하고, `resetText`·`quotaReset`의 지난 시각 분기는 건드리지 않는다. `quotaWindows()`는 `quotaCells()`가 이미 쓰는 배지 마크업을 그대로 쓴다. DESIGN §18.6·§18.10과 표준 §5.3·§10은 같은 Task에서 현재 동작으로 고친다.
