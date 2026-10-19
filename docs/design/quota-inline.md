# 계정 사용량을 막대 한 줄로 보인다 (quota-inline)

설정 › Provider 계정 표의 사용량 칸에서 한도 창 하나는 `기간 · 막대 · 사용률 · 리셋 시각`을 한 줄로 보이고, API 키 계정은 `잔액 · 관측 시각`을 한 줄로 보인다.

## 0. 결과

**요청.** "bar 하단의 사용량을 bar 우측으로 옮기자." 첨부 화면은 설정 › Provider 계정이며, 막대 아래 줄에 리셋 시각(`5일 후`, `2시간 52분 후`)이 따로 있다. 같은 메시지에서 "coral쪽 credit이 갱신이 안되고있어"라고 했다.

**사용자 결정.**
- 리셋 시각을 막대 오른쪽(사용률 뒤)으로 올려 창 하나를 한 줄로 만든다. 이렇게 이해한 것이 맞다고 확인받았다.
- Coral 키 행의 `잔액 $19.78`과 `관측 방금`도 한 줄로 합친다.
- Coral 크레딧은 "좀 늦게 갱신되나봐. 지금은 문제가 없는걸 확인했어." 그래서 이 Goal에서 뺀다.

**결과(관찰 가능한 상태).** 운영자가 설정 › Provider 계정을 열면 다음처럼 보인다.
- Codex·Claude·xAI 계정의 한도 창은 하나당 한 줄이다. 그 줄에 기간 칩, 막대, 정수 사용률, (해당하면) `건너뜀`·`크레딧` 칩, 리셋 남은 시간이 차례로 들어간다. 막대 아래에 따로 있던 리셋 줄은 없다.
- Coral 키 행은 `잔액 $34.14 · 관측 <시각>` 한 줄이다. 조회 오류(`마지막 확인 n분 전`)가 있으면 그 아래 별도 줄에 둔다.
- Claude 키 행은 지금처럼 `API 크레딧` 한 줄이며, 관측·오류 줄이 없다.
- 사이드바 사용현황 목록은 바뀌지 않는다.

**확인 방법.**
1. `리뷰 전 필수`
   - 담당·환경: 구현자, Task worktree.
   - 실행: `go test ./cmd/theora -run 'TestConsoleSettings|TestConsoleQuota' -count=1`.
   - 관찰 결과: `TestConsoleSettings/settingsBrowser`(`console_account_table_test.mjs`)가 다음을 단언한다.
     - 구독 계정의 사용량 칸 자식은 `.quota-line` 둘뿐이고, 각 줄 안에 그 창의 리셋 문구가 있다.
     - Coral 행의 `.quota-balance` 요소 하나에 `잔액 $34.14`와 `관측`이 함께 있고, 조회 오류는 그 요소 밖에 있다.
     - `TestConsoleQuota/ConsoleUsagePanelJS`의 기존 키 계정 단언도 그대로 통과한다.
   - 남는 증거: run 기록의 테스트 출력.
2. `착륙 뒤 운영 관찰`
   - 담당·환경: 운영 세션이 REVIEW-PROTOCOL §8에 따라 진행한다. headless Chromium/Edge에서 1440×900, 1024×768, 390×844 × 라이트·다크로 설정 › Provider 계정을 캡처한다.
   - 관찰 결과:
     - 창 하나가 한 줄로 보인다.
     - 리셋 문구가 잘리거나 말줄임되지 않는다. 줄어드는 것은 막대다.
     - 390 폭에서는 기존처럼 표가 가로로 스크롤된다.
     - Coral 행의 잔액과 관측이 한 줄로 보인다.
   - 남는 증거: `.theora/evidence/quota-inline/`의 캡처와 확인·미확인 항목 목록. 캡처는 사용자에게 보낸다.

## 1. 부족한 것

1. 리셋 시각이 막대 아래 별도 줄에 있다.
   - `cmd/theora/console/views.js:560`의 `quotaCells`는 창마다 `<div class="quota-line">`(칩·막대·%·칩·값)를 만들고, 그 뒤에 형제 `<div class="reset-line">`로 `timeTag(w.resets_at,…,resetText(…))`를 붙인다.
   - 재사용: `timeTag`·`resetText`(`views.js:312-316`). 지난 리셋은 `리셋 지남`, 모르는 값은 `—`이다.
2. 키 계정의 잔액과 관측이 두 줄이다.
   - `quotaCells`는 키 계정에 `quotaWindows(q)`를 쓴다(`views.js:560`). 이 함수는 `<small>`에 `keyCredits` 문구만 넣는다(`views.js:523`, `views.js:551`).
   - 그 뒤에 따로 `<small class="quota-observed">관측 …</small>`을 붙인다(`views.js:560`).
   - `.quota-observed`는 `display:block`이다(`console.css:128`). 계정 표의 모든 `small`(저장 표시 제외)도 블록이다(`console.css:406`). 그래서 `small`이 둘이면 두 줄이 된다.
   - `quotaWindows`는 사이드바 `quotaDetails`도 쓴다(`views.js:546`). 그래서 이 함수를 바꾸면 사이드바도 바뀐다.
   - 재사용: 조회 오류 표시 `stale`(`views.js:265-269`).
3. 스타일이 리셋 줄을 전제로 한다.
   - `.reset-line` 규칙이 있다(`console.css:413`, `console.css:435`).
   - 계정 표의 `.quota-line` 아래 여백은 리셋 줄이 이어진다고 보고 `8px 0 2px`로 되어 있다(`console.css:414`).
   - 계정 표의 `.quota-line small`은 줄어들며 말줄임된다(`console.css:538`). 리셋 문구를 `small`로 넣으면 이 규칙 때문에 잘린다.
   - 막대는 `flex:1; min-width:40px`이다(`console.css:433`).
4. DESIGN이 현재 배치를 적고 있다. `docs/core/design/18-console.md:187`(§18.9)에 "사용량 창 아래에는 리셋 정보를" 둔다고 되어 있다. 키 계정의 잔액·관측·오류를 함께 남기는 규칙(`18-console.md:217`, §18.10)은 그대로 유효하다.
5. 테스트가 현재 배치를 고정한다.
   - `cmd/theora/console_account_table_test.mjs:94-96`은 사용량 칸 자식이 `quota-line, reset-line`을 번갈아 갖는다고 단언한다. 리셋 문구는 첫 `.reset-line`에서만 확인한다.
   - fixture(`console_account_table_test.mjs:69`)에서 계정마다 창이 둘이다. `5h`는 `2030-02-01T00:00:00Z`, `1주`는 `2030-02-02T00:00:00Z`에 리셋되므로 두 줄의 리셋 문구가 다르다.
   - Coral 행 단언(`console_account_table_test.mjs:545-550`)은 칸 전체 `textContent`만 본다. 그래서 잔액과 관측이 한 줄인지는 가리지 못한다.
   - 이 파일은 `TestConsoleSettings/settingsBrowser`가 돌린다(`browser_contract_test.go:28-30`, `contracts_test.go:127-128`).
   - `console_usage_panel_test.mjs:197-202`는 `V.quotaCells`의 키 계정 출력에 잔액·오류·관측·`마지막 확인`이 있고, Claude 키에는 관측·오류가 없다고 단언한다(`contracts_test.go:115-117`).

관찰한 사실: Coral 잔액 해석(`core/codex/quota.go:184-196`)은 문서(https://www.coralbricks.ai/docs#credits)의 `GET /v1/quota` `balance`(대기 중 차감을 뺀 USD)를 읽는다. 사용자가 지금은 정상이라고 확인했으므로 이 Goal의 부족한 것에 넣지 않는다.

## 2. 사용량 칸 구성

`quotaCells`(`views.js`)만 고친다. 출력 순서는 다음과 같다.

- **구독 계정(창이 있는 계정).** 조회 오류 `stale`가 있으면 지금 위치(창들 위)에 그대로 둔다. 창마다 `.quota-line` 하나를 만들고, 그 안에 다음을 차례로 넣는다.
  1. 기간 칩
  2. `progress`
  3. 정수 사용률 `strong`
  4. `quotaSkipChip`
  5. 값 `small`(지금과 같음)
  6. 리셋 요소 `<small class="quota-reset">${timeTag(w.resets_at,Date.now(),resetText(w.resets_at))}</small>`

  `.reset-line` 요소는 만들지 않는다. 리셋 문구·title(`data-tip` 일시)·`리셋 지남`·`—`은 지금 값을 그대로 쓴다.
- **키 계정.** `quotaWindows`를 부르지 않고 `<small class="quota-balance">` 한 요소로 한 줄을 만든다. 이 줄 안에 블록 요소를 두지 않는다.
  - 내용은 `keyCredits(q)`(`잔액 <값>` 또는 `API 크레딧`)이다.
  - 조회 대상(`quotaTracked`, 곧 Coral 키)이면 그 뒤에 ` · 관측 ${timeTag(q.observed_at)}`를 붙인다. `timeTag`는 인라인 `<time>`이다.
  - 조회 오류가 있으면 이 줄 다음에 `stale(...)`를 별도 요소로 둔다.
  - Claude 키는 `API 크레딧`만 있고, 관측·오류가 없다.
- **연결 안 됨·창 없음.** 지금처럼 `한도 정보 없음`이다.
- **사이드바.** `quotaWindows`·`quotaDetails`는 바꾸지 않는다.

## 3. 스타일

`console.css`를 고친다. 기준은 UI 디자인 표준(`docs/core/ui-design-standard.md`)의 §3.3 글자·§3.4 간격·§3.2 상태 색이다.

- `.reset-line` 규칙 두 개를 지운다.
- `.quota-reset`: `.quota-line`(flex)의 항목이다. 계정 표 `small`의 블록 규칙(`console.css:406`)이 있어도 같은 줄에 놓인다. 줄어들지 않고(`flex:none`), 계정 표의 `.quota-line small` 말줄임 규칙(`console.css:538`)을 이기는 선택자로 말줄임·잘림을 하지 않는다. muted 보조 글자다.
- 한 줄에서 공간이 모자라면 막대가 기존 최소 폭 40까지 줄어든다.
- `.quota-balance`: 블록 한 줄, muted 보조 글자. 긴 값은 `.quota-observed`처럼 줄 안에서 접힌다.
- 리셋 줄이 없어지므로 계정 표의 `.quota-line` 여백을 창 사이 간격으로 다시 잡는다. 간격 토큰 안에서 고른다.
- 좁은 화면은 지금처럼 `.provider-scroll` 가로 스크롤(`console.css:537-539`)에 맡긴다.

UI/UX 원칙(`docs/core/uiux-principles.md`)의 "비교해야 하면 한 줄짜리 행"과 "0과 모름 구별"을 지킨다. 리셋을 모르면 `—`, 지났으면 `리셋 지남`이다.

## 4. 문서

DESIGN §18.9(`docs/core/design/18-console.md`)의 Provider 계정 문단을 제자리에서 고친다. 고친 뒤의 내용은 다음과 같다.
- 사용량 칸은 창마다 기간·사용량 바·사용률·리셋 남은 시간을 한 줄에 둔다.
- 키 계정은 잔액(또는 `API 크레딧`)과 관측 시각을 한 줄에, 조회 오류를 그 아래에 둔다.

§18.10은 바꾸지 않는다.

## 5. 하지 않는 것

1. 사이드바 사용현황 목록(`quotaDetails`·`quotaWindows`)의 배치는 바꾸지 않는다.
2. Coral 잔액 조회·해석·갱신 시점(`core/codex/quota.go`, `child_signals.go`)은 바꾸지 않는다. 사용자가 늦게 반영될 뿐 정상이라고 확인했다. run이 끝난 뒤 자동으로 다시 조회하는 것도 하지 않는다.
3. 상세·동작 칸, 크레딧 숫자 표기(§18.10의 Coral `$` 문자열 규칙)는 바꾸지 않는다.
4. 390 폭 전용 배치는 새로 만들지 않는다. 기존 가로 스크롤을 쓴다.
5. 화면 모양(px·폭·색)을 자동 테스트로 단언하지 않는다. 이것은 착륙 뒤 운영 관찰로 본다(§3.3).

## 6. Task

1. **`quota-inline` — 사용량 칸의 리셋과 잔액을 한 줄로 한다** (약 40줄) — §2, §3, §4. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: `TestConsoleSettings/settingsBrowser`(`cmd/theora/console_account_table_test.mjs`)에서 (a) 94-96행의 단언을 바꾼다: codex·claude·claude-2 행의 `.quota-use` 자식이 `quota-line` 둘뿐이고 `.reset-line`이 없다. 각 `.quota-line` 안에는 그 창의 리셋 문구가 있다. 69행 fixture 기준으로 첫 줄에는 `V.resetText('2030-02-01T00:00:00Z')`, 둘째 줄에는 `V.resetText('2030-02-02T00:00:00Z')` 문구가 있다. (b) Coral 단언(545-550행)을 보강한다: `.quota-use` 안의 `.quota-balance` 요소 하나의 `textContent`에 `잔액 $34.14`와 `관측`이 함께 있다. 오류를 넣은 뒤에는 `balance query failed`가 `.quota-balance` 밖의 별도 요소에 있고, `.quota-balance`의 잔액·관측은 남는다. 리셋을 별도 줄로 두는 구현에서는 (a)가 실패하고, 잔액과 관측을 서로 다른 요소로 나누는 구현에서는 (b)가 실패해야 한다. `TestConsoleQuota/ConsoleUsagePanelJS`(`console_usage_panel_test.mjs:197-202`)의 키 계정 단언은 고치지 않고 그대로 통과한다. 이 단언은 잔액·오류·관측·`마지막 확인`이 있고 Claude 키에는 관측·오류가 없다는 것이다. 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_usage_panel_test.mjs`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/18-console.md`. deps: 없음.

   brief — 왜: 계정 표에서 리셋 시각과 키 잔액의 관측 시각이 별도 줄로 떨어져 있어서 행이 길어지고, 창끼리 비교하기 어렵다. 무엇을: 창 하나를 `기간·막대·%·리셋` 한 줄로, Coral 키를 `잔액 · 관측` 한 줄로 보인다. 조회 오류는 따로 남긴다. 어떻게: `quotaCells`만 고치고, 기존 `timeTag`·`resetText`·`keyCredits`·`stale`을 그대로 쓴다. 사이드바가 쓰는 `quotaWindows`는 건드리지 않고, `.reset-line` CSS를 `.quota-reset`·`.quota-balance`로 바꾼다. DESIGN §18.9를 같은 Task에서 고친다.
