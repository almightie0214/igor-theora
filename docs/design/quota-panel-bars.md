# 사용현황 패널을 연결 계정과 두꺼운 막대로 한다 (quota-panel-bars)

사용현황 패널은 연결된 계정만 보이고, 각 한도 창 줄 전체가 사용률만큼 차는 두꺼운 막대가 되며 75%·90%에서 노랑·빨강으로 바뀐다.

## 0. 결과

**처음 요청(코리스):** "이 패널에 아직 coral이 들어가있어. 연결 다 해제했는데도. 각 사용량의 하단bar를 없애고 저 '1주 fable' 같이 두께가 있는 bar로 가져가보자. 사용량만큼 차고, 75% 이상은 노란색, 90% 이상은 빨간색으로 되는거야."

**사람의 결정**
- 끊긴 계정: 연결된 계정만 보인다. 서버 응답(`/api/quotas`)과 마지막 관측 보존은 바꾸지 않는다.
- 막대 모양: 줄 전체가 막대가 된다. 칩 높이의 줄 배경이 사용률만큼 연한 색으로 차고, 창 이름 칩·리셋 남은 시간·%는 그 위에 그대로 있으며 아래 3px 막대는 없앤다.
- 설정 > 계정 표: 색 기준(75%·90%)만 표에도 적용하고 표의 막대 모양은 그대로 둔다.

**결과(관찰 가능한 상태)**
- 사용현황 패널의 계정 목록과 접힌 요약에는 `connected:true`인 행만 나온다. 연결을 끊은 계정과 계정이 없는 provider의 빈 행(지금의 Coral)은 provider 묶음째 보이지 않는다.
- 연결된 계정이 하나도 없으면 목록에는 `연결된 계정 없음 · 계정 연결 설정`(설정 링크 `/settings/accounts`), 접힌 요약에는 `연결된 계정 없음`만 보인다.
- 패널의 각 한도 창 줄은 칩 높이의 막대이며 표시 정수 사용률(0–100으로 자름)만큼 채움이 찬다. 줄 아래 별도 `progress` 막대는 없다.
- 표시 정수 사용률 75 미만은 기본색, 75 이상은 노랑(`--warn` 계열), 90 이상은 빨강(`--blocked` 계열) 채움이다. provider가 보낸 `severity`가 `normal`이 아니면 75 미만이어도 노랑이다(지금 동작 유지). 상태색은 채움(연한 배경)에만 쓰고 줄 안 글자는 표준 글자 토큰(`--text`·`--text-sub`)이다. 같은 색 기준을 설정 > 계정 표의 사용량 칸에도 쓴다.

**확인 방법**
- 리뷰 전 필수 (implementer, attempt worktree, 엔진 candidate gate 안의 콘솔 테스트): `go test ./cmd/theora -run '^(TestConsoleQuota|TestConsoleSettings|TestConsoleNavigation)$/^(ConsoleUsagePanelJS|settingsBrowser|navigationBrowser)$' -count=1`가 exit 0. 이 명령은 등록 전 현재 main에서 exit 0을 확인했다. 단언은 계정 고르기·경계값에 따른 DOM 상태(`data-used`·tone class)·그리기 경로의 `--used` 적용이며 내용은 §7 Task 완료 조건에 있다. 증거는 gate 기록이다.
- 리뷰 (독립 리뷰어, candidate diff): CSS 규칙이 §3대로 채움·글자 토큰을 쓰는지, `progress`가 패널 줄에서 빠졌는지는 테스트 글자 단언이 아니라 코드 리뷰로 본다(DESIGN §3.3).
- 착륙 뒤 운영 관찰 (코리스, 실제 콘솔, 착륙 뒤): [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자) 화면 검수. 모든 계정을 끊은 provider(Coral)가 패널에서 사라졌는지, 막대 두께·채움 비율·노랑/빨강·채움 위 글자 가독성을 데스크톱 폭과 휴대폰 배치 폭, 라이트·다크 테마에서 보고 스크린샷을 남긴다. 화면 모양은 [UI 디자인 표준](../core/ui-design-standard.md)의 토큰(§3)·검수 체크리스트(§9), 동작은 [UI/UX 원칙](../core/uiux-principles.md)을 따른다.

## 1. 부족한 것

1-1. 서버는 연결 계정이 없는 provider에도 빈 행을 만들고(`cmd/theora/console_settings.go:40-42`), 끊긴 계정의 마지막 관측 행도 이어 붙인다(`console_settings.go:34-38`). 패널은 이 행을 거르지 않고 provider별로 모두 그린다(`cmd/theora/console/console.js.d/26-quotas.js:26-27`). 그래서 연결이 없는 Coral 묶음이 남는다. 서버 쪽 보존은 계정 표·조회 대기 판정(`console.js.d/52-log.js:279`의 `quotaQueryable`)이 쓰므로 그대로 두고 패널에서 거른다(제안).
1-2. 접힌 요약의 계정 선택 `quotaChoice`(`views.js.d/22-quota.js:10-14`)는 끊긴 행도 고를 수 있고, `26-quotas.js:4-5`는 행이 없을 때 패널을 아예 그리지 않는다. 연결 계정이 없을 때의 안내가 없다.
1-3. 패널 행의 `연결 안 됨 · 계정 연결 설정` 문구(`22-quota.js:26`)와 DESIGN의 "연결 안 됨… 남긴다"(`docs/core/design/18-console.md:278`)가 끊긴 계정 표시를 현재 규칙으로 적고 있고, §18.10 창 목록은 "사용량 바"라고만 적는다(`18-console.md:282`).
1-4. 패널의 창 줄은 글자 줄 아래에 별도 `<progress>`를 두고(`22-quota.js:4`) 3px 높이로 그린다(`console.css.d/04-sidebar.css:41`). 두꺼운 줄 막대가 없다.
1-5. 경고 기준은 `used_percent>=80` 하나뿐이다(`22-quota.js:36`). 이 `quotaTone`을 패널(`22-quota.js:4`)과 계정 표(`22-quota.js:43`)가 함께 쓰고, 표의 경고 막대색은 `.warning progress`(`console.css.d/02-base.css:38`) 하나만 있다. 90% 빨강 단계가 없다.
1-6. 콘솔은 `default-src 'self'` CSP로 제공된다(`cmd/theora/console_pages_contract_test.go:15`가 응답 헤더를 확인한다). HTML 문자열의 `style` 속성으로 채움 폭을 줄 수 없으므로, 삽입 뒤 `style.setProperty`로 CSS 변수를 넣는 기존 방식(`views.js.d/30-models.js:87-88`, `console.js.d/14-panels.js:42`)을 쓴다(제안).
1-7. 채움 위 글자색: 리셋 남은 시간은 `--muted`(`04-sidebar.css:42`)인데 UI 디자인 표준 §3.1(`docs/core/ui-design-standard.md:55`)은 `--accent-soft` 같은 틴트 위 메타 글자에 `--text-sub`를 요구한다. 전역 `.warning{color:var(--text-sub)}`(`02-base.css:39`)는 warning 줄 전체 글자에 걸린다. 상태색은 점·아이콘·연한 배경에만 쓰고 작은 글자에는 쓰지 않는다(`ui-design-standard.md:60`).
1-8. 기존 테스트가 지금 동작을 단언한다: 패널에 끊긴 계정의 `연결 안 됨`·설정 링크가 보임(`cmd/theora/console_usage_panel_test.mjs:131`, `:151`), 응답에 새로 온 끊긴 계정 `added`가 패널에 추가됨(`cmd/theora/console_toolbar_test.mjs:504`, `:514`). 바뀐 계약에 맞게 준비·단언을 고쳐야 한다.

재사용할 기존 동작: 상태색 연한 배경 토큰 `--warn-bg`·`--blocked-bg`와 `--accent-soft`(`console.css.d/00-tokens.css:16`, `:18`, `:38`), 창 이름 칩 `chip quota-label`과 `quota-reset-time`(`22-quota.js:1`, `:4`), 열린 패널의 위치·포커스·스크롤 보존(`26-quotas.js:29-35`).

## 2. 패널의 행 고르기

- `quotas()`(`26-quotas.js`)는 `state.quotas`에서 `connected`가 참인 행만 `shown`으로 고른 뒤, 그 목록으로 `quotaChoice`·provider 묶음·접힌 요약을 그린다. provider 묶음은 `shown`에 행이 있는 provider만 만든다.
- `state.quotas`가 비어 있으면(아직 읽기 전) 지금처럼 그리지 않는다. 행은 있는데 `shown`이 비면 메뉴를 만들고, 접힌 요약은 연결 점 없이 `연결된 계정 없음`, 목록은 상태 아이콘(조회 중·정지·오류)과 `<small class="warning">연결된 계정 없음 · <a href="/settings/accounts">계정 연결 설정</a></small>`, Jev 줄을 그린다.
- 저장된 선택(`state.quota`)이 끊긴 계정이면 `quotaChoice`가 연결 행 중에서 대신 고른다. `state.quota`·localStorage 값은 바꾸지 않는다.
- 조회 대기 판정(`quotaProgress`)·리셋 타이머·`state.quotas` 자체는 바꾸지 않는다. 서버 응답과 계정 표는 끊긴 행을 계속 받는다.
- `quotaDetails`의 `연결 안 됨` 문구는 패널에 끊긴 행이 들어오지 않으므로 지운다.

## 3. 줄 막대

- `quotaWindows`는 창마다 `<div class="quota-window <tone>" data-used="<n>">` 안에 지금의 줄(칩·리셋 남은 시간·`<strong>n%</strong>`)만 두고 `<progress>`를 빼며, `n`은 `Math.round(used_percent)`를 0–100으로 자른 정수다. 글자 `%`는 지금처럼 자르지 않은 반올림 값을 보인다.
- views에 `quotaFill(root)`를 두어 `root` 안의 `[data-used]`마다 `style.setProperty('--used', 값)`을 넣는다. `quotas()`는 `$('quota-list').innerHTML`을 바꾼 직후 `V.quotaFill($('quota-list'))`를 부른다(HTML이 같아 일찍 끝나는 경우는 노드가 그대로라 다시 넣지 않아도 된다).
- CSS(`04-sidebar.css`) 채움: `#quota-list .quota-window`는 `position:relative`, 칩이 들어가는 높이, `--bg-sub` 바탕·`--line` 테두리·둥근 모서리, 안쪽 여백이다. `::before`가 `width:calc(var(--used,0) * 1%)`의 채움이며 기본 `--accent-soft`, `.warning`은 `--warn-bg`, `.critical`은 `--blocked-bg`다(UI 디자인 표준 §3.2의 연한 배경). 줄 내용은 채움 위에 놓인다. `#quota-list progress` 규칙(`04-sidebar.css:41`)은 지운다.
- CSS 글자: 줄 안 글자에는 상태색(`--warn`·`--blocked`·`--*-icon`)을 쓰지 않는다. `%`(`strong`)는 tone과 관계없이 `--text`다(전역 `.warning` 글자색 `--text-sub`를 이 요소에서 덮는다). 리셋 남은 시간은 채움 위에 놓이므로 이 줄 안에서 `--muted` 대신 `--text-sub`다(표준 §3.1). 창 이름 칩은 지금 칩 모양 그대로다. 위험 단계는 채움 색과 `%` 숫자로 구별되며 글자색에 기대지 않는다.
- 대비: `--text`·`--text-sub`는 `TestThemeContrast`가 `--accent-soft`(선택면) 위에서 4.5:1을 판정한다(`ui-design-standard.md:190`). `--warn-bg`·`--blocked-bg` 위 글자 조합은 그 판정 목록에 없으므로 착륙 뒤 화면 검수에서 라이트·다크 가독성을 본다. 대비 판정 목록 확장은 이 Goal에서 하지 않는다(§6-7).
- 좁은 폭에서도 줄은 한 줄이며 리셋 남은 시간이 말줄임된다(`04-sidebar.css:39` 유지).

## 4. 색 기준

- `quotaTone(w)`(`22-quota.js:36`)은 `p=Math.round(w.used_percent)`로 `p>=90`이면 `critical`, `p>=75` 또는 `severity`가 있고 `normal`이 아니면 `warning`, 그 밖은 빈 값이다. 패널과 계정 표가 이 함수 하나를 쓴다.
- 계정 표(`quotaCells`)의 막대 모양·다섯 칸 배치는 그대로이고, `.critical progress{accent-color:var(--blocked)}`를 `02-base.css`의 `.warning progress` 옆에 둔다. 막대 색이며 글자색이 아니다.

## 5. DESIGN 반영

같은 Task가 `docs/core/design/18-console.md`를 제자리에서 고친다.
- §18.10 첫 목록의 "연결 안 됨·거부·소진·조회 오류와 계정 설정 접근은 남긴다"를 "패널은 연결된 계정만 보이며 연결된 계정이 없으면 `연결된 계정 없음 · 계정 연결 설정`만 보인다. 거부·소진·조회 오류는 남긴다"로 바꾼다.
- §18.10 마지막 목록의 "사용량 바"를 창 줄 전체가 정수 사용률만큼 차는 막대이고 75% 이상 경고색, 90% 이상 위험색(`severity`가 normal이 아니면 경고색) 채움이며 줄 안 글자는 상태색을 쓰지 않는다는 문장으로 바꾼다.
- §18.9 계정 문단의 사용량 칸 설명에 같은 색 기준을 쓴다는 한 구절을 더한다.

## 6. 하지 않는 것

6-1. 서버의 끊긴 계정 관측 보존과 빈 provider 행(`console_settings.go:34-42`)은 바꾸지 않는다. 계정 표·조회 대기 판정이 쓴다.
6-2. 설정 > 계정 표의 막대 모양·다섯 칸 배치는 바꾸지 않는다(색 기준만).
6-3. 접힌 요약의 `%` 색, 사이드바 접힌 상태 아이콘 색은 바꾸지 않는다.
6-4. 끊긴 계정의 리셋 시각이 refresh 타이머를 거는 동작(`26-quotas.js:23`)은 그대로 둔다.
6-5. 실제 브라우저 레이아웃 측정 테스트는 두지 않는다. 화면 모양은 착륙 뒤 운영 관찰로 본다.
6-6. CSS 규칙 글자, 색·폭 같은 UI 모양, 지운 `progress`의 부재는 테스트로 고정하지 않는다(DESIGN §3.3). 코드 리뷰와 착륙 뒤 화면 검수가 본다.
6-7. `TestThemeContrast` 판정 목록에 상태 연한 배경 위 글자 조합을 더하지 않는다.

## 7. Task

1. **`connected-bars` — 연결 계정만 두꺼운 막대로 보인다** (약 150줄) — §2, §3, §4, §5. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7, 1-8. 완료 조건 테스트: `go test ./cmd/theora -run '^(TestConsoleQuota|TestConsoleSettings|TestConsoleNavigation)$/^(ConsoleUsagePanelJS|settingsBrowser|navigationBrowser)$' -count=1`가 exit 0이며 그 안에서 (a) `console_usage_panel_test.mjs`: 연결 행·끊긴 행(마지막 관측 있음)·계정 없는 provider 빈 행(`coral`, `connected:false`)이 섞인 `state.quotas`로 `quotas()`를 그리면 목록과 접힌 요약에 끊긴 계정의 `data-quota` key와 `<h3>Coral</h3>` 묶음이 없고 연결 행만 있다. 저장 선택이 끊긴 계정이어도 요약은 연결 행을 보이고 `state.quota`는 그대로다. 모든 행이 끊겼으면 목록에 `연결된 계정 없음`과 `/settings/accounts` 링크, 요약에 `연결된 계정 없음`이 있고 `data-quota`가 없다. `state.quotas` 원본은 바뀌지 않는다. (b) 같은 파일: `quotaWindows`가 74·75·89·90·100·120·-5와 74.6(반올림 75)에서 `data-used`가 74·75·89·90·100·100·0·75이고 tone class가 없음·warning·warning·critical·critical·critical·없음·warning이며, `severity:'warning'`인 50%는 warning이다. `quotas()`가 그린 목록의 `[data-used]` 노드에는 `--used`가 그 값으로 들어가 있다(그리기 경로에서 `V.quotaFill` 적용). (c) `console_account_quota_test.mjs`: `quotaCells`의 줄 class가 74→없음, 75→`warning`, 89→`warning`, 90→`critical`, 100→`critical`이다. (d) `console_toolbar_test.mjs`: 조회 응답이 열린 패널을 다시 그릴 때 새로 온 연결 계정은 추가되고 새로 온 끊긴 계정은 추가되지 않으며 기존 측정·포커스·스크롤 단언은 그대로 통과한다. CSS 규칙 글자·색·폭·`progress` 부재는 테스트로 단언하지 않고 코드 리뷰와 착륙 뒤 화면 검수로 본다. 변경 허용 경로: `cmd/theora/console/console.js.d/26-quotas.js`, `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/console.css.d/04-sidebar.css`, `cmd/theora/console/console.css.d/02-base.css`, `cmd/theora/console_usage_panel_test.mjs`, `cmd/theora/console_account_quota_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/console.js.d/26-quotas.js`, `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/console.css.d/04-sidebar.css`, `cmd/theora/console/console.css.d/02-base.css`, `docs/core/design/18-console.md`. deps: 없음.

brief — 왜: 끊긴 계정과 빈 provider 행이 패널에 남아 Coral이 보이고, 3px 막대와 80% 단일 경고로는 사용량을 한눈에 구별하기 어렵다. 무엇을: 패널은 연결 계정만 보이고 창 줄 전체가 사용률만큼 차는 막대가 되며, 75%·90% 두 단계 채움 색을 패널과 계정 표가 함께 쓰고 줄 안 글자는 표준 글자 토큰으로 읽힌다. 어떻게: 서버 응답은 두고 `quotas()`에서 `connected` 행만 고르며, `quotaWindows`는 `data-used`와 tone class를 내고 삽입 뒤 `quotaFill`이 CSSOM으로 `--used`를 넣어 CSP를 지키고, 공용 `quotaTone`과 상태 연한 배경 토큰을 쓴다.
