# 콘솔 화면을 UI 기준에 맞춘다 (console-standard)

콘솔(`cmd/theora/console/`)의 모든 화면을 [UI 디자인 표준](../core/ui-design-standard.md)(모양)과 [UI/UX 원칙](../core/uiux-principles.md)(동작)에 맞춘다. 또한 gate의 실제 브라우저 검사가 그 기준을 지키게 해서, 다음 Goal이 콘솔을 다시 조금씩 망가뜨리지 못하게 한다.

이 파일이 이 Goal의 설계 정본이다. 두 기준 문서는 선행 Goal `ui-standard`가 `docs/core/`에 올린다.

## 0. 결과

**요청 (사용자, 2026-10-16).** 콘솔 UI가 Goal마다 조금씩 망가져 왔다. 원인은 셋이다.
- 기준이 없었다.
- 렌더된 화면을 보지 않았다.
- 기존 셀에 기능을 덧붙였다.

사용자는 기준 두 문서를 직접 만들어 확정했다(선행 Goal `ui-standard`). 이 Goal은 그 기준으로 콘솔 UI·UX·디자인을 전면 개편한다.

**사용자 결정 (2026-10-16).**
- 기준 문서의 결정(디자인 표준 §0·원칙 §0)을 모두 따른다.
- G-189에서 정한 배치 가운데 기준과 다른 것은 기준대로 바꾼다.
  - 표 행: ID 위·제목 아래 두 줄 → 한 줄(ID 열 → 제목 열)
  - 머리 막대와 표 위 도구 줄 → 툴바 40 한 줄
  - 토스트: 오른쪽 아래
  - 상세 탭: `로그 · 개요 · Goal`
  - 상태 그룹 순서: 흐름 순서(대기 → 준비 → 실행 중 → 막힘)
- 층 단위 13개 Task로 나눈다.

**이 설계가 정한 것 (기준 문서에 값이 없는 곳).**
- Task·Goal·프로젝트의 실행 중지(계약 1의 `stop`)는 결과 상태가 `paused`다. 그래서 `pause` 아이콘과 `일시정지` 이름을 쓴다. `square`/`중단`은 결과가 일시정지가 아닌 동작(설계 대화 생성 정지 등)에만 쓴다.
- 계약 0 프로젝트의 화면은 기능을 그대로 두고 모양만 바꾼다.
  - `여기까지 실행`·긴급종료는 Theora 고유 동작이므로 작은 라벨 버튼으로 바꾼다.
  - `in-scope`·`scope-preview` 표시는 각각 `--bg-sub`·`--bg-hover` 배경으로 바꾸고, 왼쪽 4px 띠는 없앤다.
- 테마 전환은 툴바 오른쪽의 `moon` 아이콘 토글(`aria-pressed`)이다.
- 휴대폰 배치의 아래 막대에는 `Task 보드`·`완료`·`설계`·`프로젝트`와 `⋯`가 있다. `⋯` 메뉴에는 사용량·비교·설정·사용현황이 들어간다.
- 상태 단계 이름은 `구현`·`검토`·`병합`·`Goal 리뷰`로 쓴다. `Gate`·`commit`·`Goal`·`Task`는 고유명사로 그대로 둔다. stage 값이 더 있으면 같은 방식의 한국어 이름을 쓴다.

**결과.**
1. 콘솔의 모든 화면(Task 보드 상태별·Goal별·그래프, 완료, 프로젝트와 패널, 사용량, 비교, 설계 대화, 설정 네 탭, Task 상세 세 탭, 엔진 메뉴, 받은편지함, 대화상자, 토스트)이 표준의 토큰·치수·컴포넌트·상태 모양과 원칙의 동작을 따른다. 1440×900, 1024×768, 390×844(CSS px)와 라이트·다크 모두에서 그렇다.
2. gate의 `TestConsoleStandard`가 위 화면들을 실제 Chromium/Edge로 열어 표준의 기계 판정 항목을 검사한다. 다음 Goal이 기준을 깨면 gate가 실패한다. 항목은 2절 Task별 완료 조건에 있고, 13번 Task가 전수 검사로 닫는다.
3. 표준 §10 금지 목록 위반이 화면에 없다.

**확인 방법.**
1. 각 Task의 완료 조건 테스트와 `theora gate`.
2. 마지막 `goal-review`는 표준 §9 체크리스트와 원칙 '검수할 때'의 항목을 하나씩 `TestConsoleStandard`의 검사와 대조한다. 기계 판정이 빠진 항목이 있으면 지적한다.
3. 착륙 뒤 운영자가 REVIEW-PROTOCOL §8(선행 Goal이 추가)대로 화면 검수를 한다. 세 창 크기 × 두 테마로 위 화면을 캡처하고, 터치 배치(`hover: none`)의 누르는 영역 겹침, 브라우저 확대 200%·글자만 200%, 한글 IME를 확인해 사용자에게 보낸다. 이 관찰은 자동 검사로 대신하지 않는다.

## 1. 부족한 것

(관측: main d04948e1, 2026-10-16. 줄 번호는 그 판본이다.)

1. **CSS가 압축되어 있다.** `console.css`는 47 KB를 39줄에 담았고 설계 대화 규칙만 한 줄 10 KB다. 층별 변경을 diff로 읽을 수 없다. 테스트 다수는 압축된 문자열을 바이트 단위로 고정한다(`cssDeclBlock`, `}#toolbar-right{` 같은 규칙 경계).
2. **토큰이 표준과 다르다.**
   - `:root`에 표준 토큰(`--text-sub`, `--line-strong`, `--accent-text`/`-fill`/`-soft`/`-ring`/`-strong`, `--on-accent`, `--danger-*`, `--add-text`/`--del-text`, `--*-icon`, 로그 별칭, `--fs-*`, `--sp-*`, `--r-*`, `--shadow-pop`, `--dur-*`)이 없다.
   - 실행 중이 보라(#6e56cf)이고, 선택이 `--select`/`--selected`와 2px 외곽선이며, 계약 0 미리보기가 청록 `--preview`와 왼쪽 4px 띠다.
   - `--muted` #8b8d98은 기준값(#6F717C)이 아니다.
3. **기본 모양이 표준과 다르다.**
   - `font-weight:700`이 23곳에 있다.
   - 버튼·입력 높이가 30/32이고 `.icon-btn`이 30이다.
   - 모서리 10·16이 섞여 있다.
   - 떠 있지 않은 요소에도 그림자가 있다.
   - 입력 테두리가 `--line`이다.
4. **아이콘이 섞여 있다.**
   - `views.js:68-86`의 `icons`는 viewBox 16·선 1.5의 자체 도형 15개다.
   - `design.js:18`은 별도 아이콘(18px, 선 2)을 쓴다.
   - 기호 문자(`▶|`·`❚❚`·`▸`/`▾`·`▲`/`▼`·`⚡`·`ϟ`·`×`·`✓`·`↓`·`→`)와 이모지(`📐`·`🔧`·`🧭`)가 아이콘으로 쓰인다.
   - 툴팁은 브라우저 `title`뿐이라 포커스로 나타나지 않는다.
   - 작은 라벨 버튼 컴포넌트가 없다.
5. **글자가 영어·약어다.**
   - 상태 카운터·배지가 `Blocked`/`ready`이고, 역할 카드가 `Implementer`이며, 실행 상태가 `paused`/`waiting`이다.
   - 진행 칸이 `implement · r2`, 상대 시간이 `3m 전`·`2h 5m`, 열 머리가 `Attempt`다.
   - 상대 시간의 절대 시각을 hover로만 볼 수 있다.
6. **틀이 표준과 다르다.**
   - 사이드바가 240/56이다.
   - 머리 막대(46~60)와 표 위 도구 줄(`#filters`)이 두 줄이다.
   - 상세는 48%·최소 520이고, 900 미만에서는 목록 위에 덮인다.
   - 1024 미만에서 사이드바가 고정되지 않는다.
   - 휴대폰 배치·아래 막대가 없고 터치 배치가 없다.
7. **표가 표준과 다르다.**
   - ID와 제목이 두 줄이다.
   - 그룹 순서가 막힘 → 실행 중 → 준비 → 대기다.
   - 행 동작이 늘 보이고 32×32다.
   - 선택이 2px 외곽선이다.
   - 빈 상태와 로딩 모양이 표준과 다르다.
8. **상세·로그가 표준과 다르다.**
   - 탭이 `로그|Goal|Task`이고 밑줄 모양이다.
   - 원본 전환이 글자 버튼이다.
   - 실행 머리에 굵은 글자를 쓰고, 역할이 영어다.
   - 지난 로그를 읽는 중 새 로그가 와도 안내가 없다.
   - 답변·지시 작성창이 한 줄 높이다.
9. **떠 있는 레이어가 표준과 다르다.**
   - 토스트가 머리 아래 위쪽에 뜨고, 4초 뒤 사라지며, 점으로 종류를 구분한다.
   - 대화상자가 390 폭을 넘는다.
   - 명령 승인 argv·오류 원문·이벤트 상세·리뷰 지적이 제각각의 `pre`다.
   - 받은편지함이 카드 모양이다.
10. **설정이 표준과 다르다.**
    - 섹션이 테두리 카드(모서리 10)다.
    - 이진 설정이 체크박스다(`한도 뒤 크레딧`, Jev `사용`).
    - 강도가 select이고, fast가 `⚡` 글자 버튼이다.
    - 병렬 수에 `저장` 버튼이 있다.
    - 저장 상태가 `저장됨 HH:MM` 글자 하나뿐이다.
    - 연결 해제를 확인 없이 바로 한다.
11. **설계 대화가 표준과 다르다.**
    - 전달 시점이 select(`대기열에 보내기`/`지금 끼어들기`)다.
    - 작성창이 한 줄(`rows="1"`)이다.
    - 말풍선 모서리가 16이고, fast가 `ϟ`다.
    - 읽는 글의 크기·폭이 표준(14/23, 760)과 다르다.
12. **그래프가 표준과 다르다.**
    - 노드가 180×52 안에 id·제목만 있고 상태 점·라벨이 없다.
    - 선택이 2px 안쪽 그림자이고, 검색 일치가 점선 외곽선이다.
    - 완료 선이 성공색이다.
13. **렌더 결과를 판정하는 검사가 없다.**
    - 기존 브라우저 검사(`TestConsoleShellDOM`, `console_table_test.mjs`, `console_execution_test.mjs`)는 배치 일부만 본다.
    - 굵기·글자 크기·모서리·그림자·띠·대비·페이지 넘침·아이콘 규칙을 화면 전체에서 보는 검사가 없다.

## 2. 모든 Task의 공통 규칙

- **읽을 것.** 각 Task의 "읽을 것"에 적은 표준·원칙의 절과 본 설계 0·2절·3절. DESIGN은 §3(예산·규칙)만 읽는다. 콘솔의 기능·API·데이터·실행 계약은 바꾸지 않는다. 바뀌는 것은 화면의 모양·배치·문구와 원칙이 정한 화면 동작(저장 방식, 알림, 맥락 유지, 키보드)뿐이다.
- **변경 허용 경로**는 모든 Task가 같다.
  - `cmd/theora/console/` (정적 자산)
  - `cmd/theora/console_` (접두어: `console_*_test.go`, `console_*_test.mjs`, `console_graph_fixture.html`, 새 `console_standard_test.go`·`console_standard_check.js`, 그리고 화면 문구를 만드는 `console_*.go`)

  Go production 변경은 화면에 보이는 문자열과 그 문자열에 딸린 선언만이다. API 필드·상태 값·라우트는 바꾸지 않는다. Telegram·CLI 문구도 바꾸지 않는다.
- **touches**는 각 Task가 확실히 바꾸는 파일이다. 거의 모든 Task가 `console.css`를 고치므로 Task는 차례로 돈다. `deps`는 진짜 순서만 적는다.
- **테스트.**
  - 기존 테스트가 이 Task가 바꾸는 옛 모양을 고정하고 있으면, 단언을 새 기준값으로 바꾼다. 대상은 압축 CSS 문자열, 옛 높이·색·굵기, 기호 문자, 영어 라벨, DOM 구조 등이다. spec이 그 모양을 바꾸므로 DESIGN §3.5의 "spec이 바꾸는 동작"에 해당한다.
  - 기능·동작을 지키는 단언(쓰기 경로, 키보드, 맥락 유지, 접근 가능한 이름)은 지우지 않는다. 같은 뜻으로 옮긴다.
  - 가능하면 문자열 고정 대신 `TestConsoleStandard`의 계산된 스타일 검사로 옮긴다.
  - fake DOM 하네스(`console_project_route_test.mjs` 등)가 새 마크업을 읽지 못하면 하네스를 넓힌다.
- **`TestConsoleStandard`** (2번 Task가 만들고 이후 Task가 검사를 더한다).
  - 파일
    - `cmd/theora/console_standard_test.go`: Go fixture와 브라우저 실행.
    - `cmd/theora/console_standard_check.js`: 페이지 안 검사. Go가 읽어 `/standard-check.js`로 내준다.
  - 실행: `TestConsoleShellDOM`(`console_shell_test.go:396-480`)의 방식(호스트 iframe + 검사 스크립트 + 결과 POST + `exec.CommandContext` 종료)을 그대로 쓴다. 창 크기는 1440×900, 1024×768, 390×844다(iframe의 width·height). 크기마다 브라우저를 한 번 띄우고, 그 안에서 화면을 차례로 열며 `documentElement.dataset.theme`를 라이트·다크로 바꿔 각각 검사한다.
  - fixture(임시 HOME·store)
    - Goal 둘: pending·ready·running·blocked·done·paused Task, 닫힌 Goal 하나.
    - running Task 하나에는 읽기·수정·명령·제출·지적 이벤트가 든 실행 두 개.
    - 받은편지함에 명령 승인(긴 argv) 하나와 막힘 하나.
    - 설계 대화 하나(사용자·설계자 메시지).
    - 비교 하나.
  - 화면(경로와 탭 상태):
    - `/tasks` 상태별. Task 상세를 열고 로그·개요·Goal 탭을 각각 연다.
    - `/tasks?view=goals`, `/tasks?view=graph`, `/done`(Goal별·Task별).
    - `/projects` 패널(개요·목표 탭), `/usage`, `/compare`, `/compare/report/<id>`, `/design/<id>`.
    - `/settings/accounts`, `/settings/roles`, `/settings/notify`, `/settings/budget`.
  - 열림 상태(엔진 메뉴, 받은편지함, Goal 추가·계정 추가·비교 만들기 대화상자, 모델 메뉴, 사용현황 목록, 묶음 동작 확인 대화상자, 오류 토스트)는 9번 Task가 순회 목록에 더한다.
  - 각 층 Task의 할 일은 위 화면 가운데 그 층의 컴포넌트가 나오는 모든 곳에 적용한다. 예: 비교 리포트의 표는 `table-rows`, 그 결과 버튼의 `❓`는 `icon-buttons`.
  - fixture의 Goal 제목 하나와 프로젝트 이름 하나에 이모지를 넣는다. 사용자 데이터는 아이콘 규칙의 대상이 아니다(검사 (h)).
  - 검사 하나가 실패하면 화면·창 크기·테마·선택자·값을 결과에 적는다. 고정 포트·운영 데이터를 쓰지 않는다. `projectHome`처럼 `t.Setenv`를 쓰면 병렬로 돌리지 않는다.
  - CDP·DevTools는 쓰지 않는다(에이전트 환경에서 원격 디버깅이 막혀 있다). 그래서 실제 마우스 hover는 만들 수 없다. hover 상태는 CSSOM의 `:hover` 규칙과 계산값으로 판정한다(검사 (ar)).
  - 전체 실행 시간은 60초 안이다. 전체 검사는 gate가 한다.
- **기능 보존.** Task마다 엔진과 콘솔이 동작하는 상태로 끝난다. 각 Task 뒤에 main이 재빌드되어 운영 UI가 그 판본으로 돈다. 모든 화면은 열리고 모든 쓰기 동작은 지금처럼 된다.
- **새 의존성·외부 글꼴·외부 URL 없음.** `TestConsoleAssetsOffline`이 그대로 지킨다. 글꼴은 지정 글꼴이 설치되어 있으면 쓰고, 없으면 대체 글꼴로 표시한다.

## 3. 아이콘 도형

모두 `viewBox="0 0 24 24"`, `width="16" height="16"`, `fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"`이다. 아래 내용은 `<svg>` 안의 요소다. `xmlns` 속성은 넣지 않는다(오프라인 검사의 `http://` 금지와 인라인 SVG에 필요 없음).

**표준 §7의 33개**

| 이름 | 도형 |
|---|---|
| play | `<path d="M6 3l14 9-14 9z"/>` |
| square | `<rect x="4" y="4" width="16" height="16" rx="2"/>` |
| pause | `<rect x="14" y="4" width="4" height="16" rx="1"/><rect x="6" y="4" width="4" height="16" rx="1"/>` |
| playall | `<path d="M3 6h11M3 12h7M3 18h7"/><path d="M15 10l6 4-6 4z"/>` |
| retry | `<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>` |
| plus | `<path d="M5 12h14M12 5v14"/>` |
| refresh | `<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>` |
| send | `<path d="M14.54 21.69a.5.5 0 0 0 .94-.03l6.5-19a.5.5 0 0 0-.64-.64l-19 6.5a.5.5 0 0 0-.03.94l7.93 3.18a2 2 0 0 1 1.11 1.11z"/><path d="M21.85 2.15 10.91 13.09"/>` |
| clip | `<path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"/>` |
| copy | `<rect x="8" y="8" width="14" height="14" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>` |
| pencil | `<path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z"/>` |
| trash | `<path d="M3 6h18M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/>` |
| x | `<path d="M18 6 6 18M6 6l12 12"/>` |
| code | `<path d="m16 18 6-6-6-6M8 6l-6 6 6 6"/>` |
| zap | `<path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/>` |
| link | `<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>` |
| key | `<circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6M15.5 7.5l3 3L22 7l-3-3"/>` |
| power | `<path d="M12 2v10M18.4 6.6a9 9 0 1 1-12.77.04"/>` |
| filter | `<path d="M22 3H2l8 9.46V19l4 2v-8.54z"/>` |
| checkcheck | `<path d="M18 6 7 17l-5-5M22 10l-7.5 7.5L13 16"/>` |
| reply | `<path d="M9 17l-5-5 5-5M20 18v-2a4 4 0 0 0-4-4H4"/>` |
| expand | `<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>` |
| collapse | `<path d="M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7"/>` |
| panel | `<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M15 3v18"/>` |
| down | `<path d="m6 9 6 6 6-6"/>` |
| newchat | `<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z"/>` |
| bell | `<path d="M10.268 21a2 2 0 0 0 3.464 0M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/>` |
| alert | `<circle cx="12" cy="12" r="10"/><path d="M12 8v4M12 16h.01"/>` |
| check | `<path d="M20 6 9 17l-5-5"/>` |
| list | `<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>` |
| layers | `<path d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65M22 12.65l-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/>` |
| graph | `<circle cx="12" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><circle cx="18" cy="6" r="3"/><path d="M18 9v2c0 .6-.4 1-1 1H7c-.6 0-1-.4-1-1V9M12 12v3"/>` |
| more | `<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>` |

**표에 없는 내비·보조 아이콘** (같은 Lucide 세트, 견본 사이드바에서 뽑음)

| 이름 | 쓰임 | 도형 |
|---|---|---|
| folder | 프로젝트 | `<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>` |
| board | Task 보드 | `<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 3v18M15 3v18"/>` |
| chat | 설계 | `<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>` |
| chart | 사용량 | `<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="m19 9-5 5-4-4-3 3"/>` |
| compare | 비교 | `<path d="M12 3v18M7 21h10M3 7h18M6 7l-3 7a3 3 0 0 0 6 0zM18 7l-3 7a3 3 0 0 0 6 0z"/>` |
| settings | 설정 | `<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>` |
| search | 검색 | `<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>` |
| spinner | 진행 중(회전) | `<path d="M21 12a9 9 0 1 1-6.22-8.56"/>` |
| moon | 테마 전환 | `<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>` |

## 4. Task

### css-lines — 콘솔 CSS를 규칙마다 한 줄로 편다

읽을 것: 본 설계 §1-1·§2.

생산 변경: `console.css` 줄바꿈만(값·순서 변경 없음).

touches: `cmd/theora/console/console.css`. deps: `ui-standard/standard-docs`.

할 일: 최상위 규칙 하나(선택자 + 선언 블록)와 at-rule 블록 하나(`@media`·`@container`·`@keyframes`, 안쪽은 지금처럼 한 줄)마다 한 줄이 되도록, 줄바꿈만 조정한다(최상위 규칙 사이에 넣고 빈 줄은 없앤다). 그 밖의 공백·순서·값은 바꾸지 않는다. 독립 주석은 제 줄에 둔다. 규칙 경계(`}#a{`)를 고정한 테스트는 새 줄바꿈에 맞춘다.

완료 조건:
- `TestConsoleCSSOneRulePerLine`: `console.css`의 모든 줄이 중괄호가 맞는 최상위 규칙 또는 at-rule 블록 정확히 하나이거나 주석 한 줄이다(빈 줄 없음).
- 리뷰어 대조: base와 candidate의 `console.css`에서 줄바꿈을 모두 지운 문자열이 같다.
- 기존 콘솔 테스트가 통과한다(전체 검사는 gate).

brief — 왜: 압축 CSS는 층별 개편의 diff를 읽을 수 없게 한다. 무엇을: 규칙마다 한 줄로 편다. 어떻게: 최상위 규칙 사이 줄바꿈만 넣고, 줄 형식을 테스트로 고정한다.

### base-tokens — 색·글자·간격 토큰과 기본 모양을 기준으로 바꾼다

읽을 것: 표준 §2·§3 전부·§6·§10, 원칙 §0·12, 본 설계 §0(이 설계가 정한 것)·§1-2·§1-3·§2.

생산 변경 예상 약 250~350줄 (CSS 중심).

touches: `cmd/theora/console/console.css`, `cmd/theora/console_standard_test.go`, `cmd/theora/console_standard_check.js`. deps: `css-lines`.

할 일:
- **토큰.** 라이트 `:root`와 다크 `[data-theme=dark]`를 표준 §3.1·§3.2의 토큰과 값으로 바꾼다.
  - 표준 §3.1 토큰 전부와 §3.2의 상태 색·연한 배경(`--<상태>-bg`)·단독 아이콘(`--<상태>-icon`, 다크는 기본 색과 같음), 위험·변경량 글자, 로그 별칭(§3.2).
  - §3.3 글자(`--fs-*`), §3.4 간격, §3.5 모서리, §3.6 그림자, §3.8 움직임.
  - 옛 `--select`·`--selected`·`--preview`·`--preview-line`·보라 `--running`은 없앤다. 그 이름을 쓰던 규칙은 표준 토큰으로 옮긴다.
  - 글꼴 묶음은 §3.3대로 바꾼다.
- **기본 모양.**
  - 굵기는 400·500·600만 쓴다(700 → 600).
  - 11px 미만 글자가 없다.
  - 모서리는 4·6·8과 정사각형 원(점·손잡이·아바타)만 쓴다.
  - 그림자는 떠 있는 레이어의 `--shadow-pop`만 쓴다.
  - 버튼·입력·선택의 기본 높이는 28, 작게는 24다. `.icon-btn`은 28×28이다.
  - 입력·선택 테두리는 `--line-strong`이고, 포커스에서 `--accent` 테두리 + 2px `--accent-soft` 링이다.
  - 전역 `:focus-visible`은 2px `--accent`, offset 2다.
  - 비활성 버튼은 opacity .4다.
  - `prefers-reduced-motion`에서는 전환이 0이다.
- **선택·hover.** 표 행·그래프 노드·사용현황 계정 행·내비의 선택은 `--accent-soft` + 1px `--accent-ring` 안쪽 테두리(`box-shadow: inset 0 0 0 1px`)이고, hover는 `--bg-hover`다. 선택·hover 위 메타 글자는 표준 §3.1의 대체 규칙을 따른다. 계약 0의 `in-scope`·`scope-preview`는 본 설계 §0대로 바꾸고 왼쪽 띠를 없앤다.
- **실행 중 색.** 실행 중 상태 색을 청록(`--running`)으로 바꾸고, 선택 표시와 함께 한 번에 전환한다. 둘이 같은 청록 계열로 겹치지 않는지 본다(옛 `--preview` 청록은 없어진다).
- **`TestConsoleStandard`** 하네스를 만든다(§2). 이 Task가 넣는 검사는 아래와 같다. 모든 화면 × 세 창 × 두 테마에서 확인한다.
  - (a) 표준 토큰의 계산값이 표준 값과 같다(라이트·다크, 반투명은 문자열이 아니라 rgba 값으로 비교).
  - (b) 보이는 모든 요소의 `font-weight` ≤ 600, `font-size` ≥ 11px.
  - (c) 모서리 반지름이 0·4·6·8 또는 가로세로가 같은 요소의 원뿐이다.
  - (d) 한쪽 색 띠가 없다.
    - 한 변만 1px보다 두꺼운 테두리, 다른 변과 색이 다른 한 변 테두리, x·y 오프셋이 0이 아닌 inset 그림자를 띠로 본다.
    - 예외: 1px `--line` 구분선, `.markdown blockquote`의 2px `--line`, 계층 연결선(`.run-nested`의 1px `--line`).
  - (e) `box-shadow`가 `none`, `--shadow-pop`, 1px `--accent-ring` inset, 입력 포커스의 2px `--accent-soft` 링 가운데 하나다. `--shadow-pop`은 `[popover]`·`dialog`·`[role=menu]`·`[role=listbox]`·`[role=tooltip]`·토스트·사용현황 목록과 떠 있는 새 로그 안내(8번 Task)에만 있다.
  - (f) 페이지 자체가 넘치지 않는다(`scrollWidth`·`scrollHeight` ≤ 창 + 1).

완료 조건: `TestConsoleStandard`가 위 검사로 통과한다. `TestConsoleThemeTokens`·`TestConsoleSelectedDistinct`·`TestConsoleFlatEdges`·`TestConsoleNoThickSideBorders`·`TestConsoleUntilIcon`(색)·로그 색 검사·`console_table_test.mjs`의 사이드바 색 검사는 새 토큰에 맞춘다.

brief — 왜: 토큰이 표준과 다르고 굵기·모서리·그림자·띠가 섞여 있다. 무엇을: 표준 토큰과 기본 모양으로 바꾸고 화면 전체를 검사하는 gate 테스트를 만든다. 어떻게: CSS 변수·기본 규칙을 바꾸고, 실제 브라우저에서 계산된 스타일을 전수 검사한다.

### icon-buttons — 아이콘·툴팁·작은 라벨 버튼을 기준으로 바꾼다

읽을 것: 표준 §5.4·§5.5·§5.6·§7·§10, 원칙 6·7·9·12, 본 설계 §0·§1-4·§3.

생산 변경 예상 약 200~300줄.

touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/table.js`, `cmd/theora/console/index.html`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `base-tokens`.

할 일:
- **아이콘 세트.** `views.js`의 `icon`·`icons`를 본 설계 §3의 도형으로 바꾼다. `design.js`의 자체 아이콘도 `V.icons`를 쓰게 한다. `data-icon` 이름을 새 이름으로 바꾼다(`close`→`x`, `stop`→`pause`/`square`(§0), `gear`→`settings`, 사이드바 접기→`panel`).
- **기호·이모지 아이콘을 없앤다.**
  - `▸`/`▾`(펼침): `down` 아이콘을 회전해 쓴다.
  - `▲`/`▼`(정렬): `down` 아이콘을 회전해 쓴다.
  - `⚡`·`ϟ`: `zap`.
  - `×`: `x`.
  - `✓`: `check`.
  - `↓`·`→`: 지운다. 필요하면 `down`.
  - 계약 0의 `▶|`·`❚❚`: 작은 라벨 버튼(§0).
  - 받은편지함 종류의 이모지(`📐`·`🔧`·`🧭`·`❓`): 콘솔 표시에서 뺀다. Go가 만든 제목 앞의 이모지도 콘솔 표시에서만 뺀다. Telegram 문구는 그대로다.
- **아이콘 버튼.**
  - 28/24 두 크기다. 기본·주 동작(`--accent-fill`)·위험(hover 시 라이트 `--danger-icon`, 다크 `--danger`) 세 종류다.
  - 버튼 사이는 4다. 한 블록에서 3개를 넘으면 `more` 메뉴로 접는다.
- **툴팁.**
  - 모든 아이콘 버튼과 `[data-tip]` 요소에 표준 §5.4의 툴팁을 단다. hover 300ms 뒤에, 그리고 키보드 포커스에서 바로 뜬다.
  - 단축키는 옅게 쓴다.
  - 툴팁 글자와 `aria-label`은 같다.
  - 아이콘 버튼에서 `title` 속성은 지운다(툴팁이 두 번 뜨지 않게).
- **작은 라벨 버튼**(§5.5) 컴포넌트를 만든다. 원칙 7의 Theora 고유 동작에 쓴다. 이 Task에서 바꾸는 것은 계약 0의 `여기까지 실행`·긴급종료와 그 밖에 기존 글자 버튼 가운데 원칙 7의 네 경우가 아닌 것이다. 표·상세·설정·설계 대화의 개별 버튼 배치는 각 층 Task가 한다.
- **세그먼트**(§5.6): 보드 보기(`list` 상태별·`layers` Goal별·`graph` 그래프), 완료 보기(`layers` Goal별·`list` Task별). 아이콘이 없는 세그먼트(사용량 Goal별·역할별·모델별)는 짧은 라벨만 쓴다.

`TestConsoleStandard`에 더하는 검사:
- (g) 보이는 글자 없는 버튼마다 `aria-label`이 있고 툴팁 글자와 같다.
- (h) 앱이 정한 라벨(아이콘 버튼의 이름·툴팁, 표 머리, 배지, 탭, 세그먼트, 메뉴 항목, 내비 라벨, 툴바 글자)에 기호 문자·이모지(위 목록과 Unicode `Extended_Pictographic`)가 없다. 사용자 데이터를 그리는 요소(프로젝트 이름, Goal·Task 제목, 원문)는 `data-user` 속성으로 표시해 제외한다. fixture의 이모지 제목으로 이 구분을 확인한다.
- (i) 모든 `svg[data-icon]`와 버튼 안 `svg`가 viewBox `0 0 24 24`, `stroke="currentColor"`이며 색을 박아 넣지 않았다.
- (j) 아이콘 버튼 크기가 28×28 또는 24×24다(터치 배치 제외).
- (k) 키보드 포커스를 아이콘 버튼에 옮기면 툴팁이 보인다.

완료 조건: 위 검사가 통과한다. `TestConsoleShellMarkup`의 아이콘 검사, `TestConsoleUntilIcon`, `console_board_columns_test.mjs`의 아이콘 버튼 검사, 설계 대화의 아이콘 경로 검사를 새 도형·이름에 맞춘다.

brief — 왜: 아이콘이 세 벌 섞이고 기호 문자·이모지가 아이콘으로 쓰이며 툴팁이 포커스로 뜨지 않는다. 무엇을: Lucide 한 벌, 아이콘 버튼·툴팁·작은 라벨 버튼 컴포넌트로 바꾼다. 어떻게: `V.icons`를 원본으로 두고 기호를 지우며, 브라우저 검사로 이름·도형·툴팁을 확인한다.

### words — 상태·역할 이름과 시간 표기를 한국어 기준으로 바꾼다

읽을 것: 원칙 5·6, 표준 §3.3·§8, 본 설계 §0(단계 이름)·§1-5.

생산 변경 예상 약 120~200줄.

touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/table.js`, `cmd/theora/console/index.html`, `cmd/theora/console_standard_check.js`. deps: `icon-buttons`.

할 일:
- `views.js`에 상태·역할·단계·실행 상태의 한국어 이름표를 한 곳에 둔다. 모든 화면이 그것을 쓴다.
  - 상태: 대기·준비·실행 중·막힘·완료·일시정지·닫힘
  - 역할: 설계자·구현자·검토자·조율자·보고자·정리자·회고자
  - 단계: §0
  - 실행 상태(`unselected`/`waiting`/`paused`/`active`/`stopping`): 각각 한국어
- API 값은 그대로다. 열 머리 `Attempt`는 `시도`다. 진행은 `전체 N / 완료 M`, 과정은 `시도 N · 검토 N회차`로 쓴다.
- 상대 시간은 `방금`·`3분 전`·`2시간 5분 전`·`3일 전`·`1분 이내 후`다.
  - 목록·요약의 시간은 상대 시간이다.
  - 상대 시간을 담은 요소는 `<time datetime>` + `tabindex="0"` + `data-tip`(절대 시각 `YYYY-MM-DD HH:MM KST`)이다. 그래서 hover·키보드 포커스·터치(탭으로 포커스)로 절대 시각을 볼 수 있다.
  - 로그 시각은 `HH:MM:SS`다.
- 숫자 열은 `tabular-nums`다.
- Go가 만드는 화면 문구 가운데 영어 상태·역할 단어가 콘솔에 그대로 보이는 것은 콘솔 쪽 이름표로 바꿔 표시한다(Go 값은 그대로).

`TestConsoleStandard`에 더하는 검사:
- (l) 표·카운터·배지·상세 머리·설정 역할 제목에 영어 상태·역할 단어(`Blocked|Running|Ready|Pending|Done|paused|waiting|active|stopping|Implementer|Reviewer|Maestro|Briefer|Designer|Curator|Retro`)가 없다. 고유명사·코드·원문은 예외다.
- (m) 상대 시간 요소에 포커스를 주면 KST 절대 시각 툴팁이 보인다.

완료 조건: 위 검사가 통과한다. 영어 단어·시간 형식을 고정한 테스트(`TestConsoleShellMarkup` 카운터, `TestQuotaResetText`, `TestConsoleDoneTime`, `console_board_columns_test.mjs`의 머리·진행 칸 등)를 새 표기에 맞춘다.

brief — 왜: 상태·역할이 영어와 약어로 보이고 절대 시각을 hover로만 본다. 무엇을: 한국어 이름표와 시간 표기로 통일한다. 어떻게: 이름표 하나를 모든 화면이 쓰게 하고, `<time>`에 툴팁을 단다.

### shell-bar — 사이드바와 툴바를 한 줄 틀로 바꾼다

읽을 것: 표준 §3.7·§4(툴바·사이드바)·§5.3(요약)·§5.6, 원칙 1·2·7·11, 본 설계 §0·§1-6.

생산 변경 예상 약 200~300줄.

touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `words`.

할 일:
- **사이드바.**
  - 접힘 48 / 펼침 220. 접힘 상태는 기억한다.
  - 접힘에서는 로고, 가운데 내비 아이콘(28), 아래 `panel` 접기 버튼과 사용현황 점이 보인다.
  - 펼침에서는 내비 라벨, 프로젝트 목록, 사용현황이 보인다.
  - 선택된 내비는 `--accent-soft` 배경 + `--accent` 아이콘이다.
- **툴바**(높이 40, 좌우 12, 한 줄).
  - 머리 막대와 `#filters` 도구 줄을 이 한 줄로 합친다.
  - 왼쪽: 화면 제목(15/600) → 프로젝트 선택 → 보기 세그먼트 → 검색.
  - 오른쪽: 상태 요약 → 화면의 아이콘 동작 → 테마(`moon` 토글) → 엔진 상태 트리거 → 알림(`bell`).
    - 상태 요약은 점 + `--text-sub` 라벨 + 숫자 600이다. 순서는 대기 · 준비 · 실행 중 · 막힘이고, 완료 수는 `/done` 링크다.
    - 아이콘 동작의 예: `plus` Goal 추가, `plus` 비교 만들기, 프로젝트 묶음 `playall` 전체 시작·`pause` 전체 일시정지, 작은 라벨 버튼 `자동시작`(`aria-pressed`).
  - 화면마다 쓰지 않는 칸은 숨긴다(지금 `applyRoute`의 화면별 규칙과 같다).
- **넘침.** 폭이 모자라면 줄을 바꾸지 않는다. 보조 동작부터 `more` 메뉴로 접고, 그다음 검색을 `search` 아이콘으로 접는다. 접힌 검색은 그 아이콘과 `/` 키(입력 중이 아닐 때)로 연다.
- 페이지 제목에 선택 프로젝트 이름을 다시 쓰지 않는다(G-189 결정 유지).

`TestConsoleStandard`에 더하는 검사:
- (n) 1440·1024에서 툴바 높이가 40이고, 툴바의 직계 보이는 자식이 모두 한 줄에 있다(세로 겹침).
- (o) 사이드바 폭이 48 또는 220이고, 접기 버튼을 누르면 바뀌며 새로고침 뒤에도 유지된다.
- (p) 툴바 안 컨트롤 높이가 28이고, 작은 라벨 버튼만 24다.
- (q) 좁혀서 넘치면 `more` 버튼이 생기고 툴바가 한 줄로 남는다.

완료 조건: 위 검사가 통과한다. `TestConsoleShellDOM`·`TestConsoleShellFitsViewport`·`console_toolbar_test.mjs`·`console_project_route_test.mjs`의 `#filters` 구조 검사·`console_execution_test.mjs`의 머리 검사를 새 틀에 맞춘다(기능 단언은 같은 뜻으로 옮긴다).

brief — 왜: 머리 막대와 도구 줄이 두 줄이고 사이드바가 표준 폭이 아니다. 무엇을: 사이드바 48/220과 툴바 40 한 줄로 바꾼다. 어떻게: 머리와 도구 줄을 합치고, 넘치는 동작은 `more`로 접으며, 실제 브라우저로 한 줄 배치를 검사한다.

### split-narrow — 목록·상세 분할과 좁은 화면 배치를 바꾼다

읽을 것: 표준 §3.7(내용 폭·최소 폭·상세 패널·휴대폰·터치·글자 확대)·§4(상세 패널·좁은 화면)·§5.11·§5.12(위치만), 원칙 11·13, 본 설계 §0(아래 막대).

생산 변경 예상 약 200~300줄.

touches: `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/index.html`, `cmd/theora/console_standard_check.js`. deps: `shell-bar`.

할 일:
- **상세 패널.**
  - 기본 50%, 끌기 범위 35–75%다. 범위는 목록 최소 480·상세 최소 420 안으로 좁힌다.
  - 경계 위 4px 투명 손잡이는 `col-resize`이고, `role="separator"`·`aria-valuenow`와 ←/→ 키를 지원한다. 폭은 기억한다.
  - 내용 폭이 900(480 + 420) 미만이면 상세를 내용 전체 폭으로 열고 머리에 작은 라벨 버튼 `뒤로`를 둔다. `뒤로`는 목록과 선택·스크롤을 그대로 돌려준다.
  - 프로젝트 패널(`#page-detail`)도 같다.
- **창 폭.** 1024 미만에서는 사이드바를 48로 고정한다. 휴대폰 배치(창 − 49 < 640)에서는 사이드바 대신 아래 탭 막대(56, §0의 구성)를 두고, 툴바 동작을 `more`로 접는다.
- **터치 배치**(`hover: none` 또는 `pointer: coarse`): 표준 §3.7 그대로다.
  - 표 행·그룹 행 44, 아이콘 버튼 44×44, 버튼 사이 0.
  - 툴바·탭 줄·메뉴 항목은 44 대상을 담는 높이.
  - 행 동작은 1개 + `more`. 행 동작은 늘 보인다.
- **글자만 확대**했을 때 고정 높이가 글자를 자르지 않게 한다. 높이 대신 `min-height`를 쓰고 안쪽 여백을 유지한다.

`TestConsoleStandard`에 더하는 검사:
- (r) 1440에서 상세를 열면 목록 ≥ 480, 상세 ≥ 420이고 폭 비율이 50%(±1px)다. 손잡이에서 →를 누르면 상세 폭이 변하고 새로고침 뒤에도 같다.
- (s) 390에서는 사이드바가 없고, 아래 막대 높이가 56이며, 상세가 전체 폭에 `뒤로`가 있다. `뒤로`를 누르면 같은 행이 선택된 목록으로 돌아온다.
- (t) iframe 폭을 1000으로 줄이면 사이드바 폭이 48로 고정되고 펼치기 버튼이 숨거나 비활성이다. 1024로 돌리면 기억한 상태로 돌아온다.

터치 배치의 누르는 영역 겹침은 운영자 확인이다(§0 확인 방법 3).

완료 조건: 위 검사가 통과한다. 상세 폭·덮기 배치를 고정한 테스트(`TestConsoleShellFitsViewport`의 `#detail` 48%·520, `console_table_test.mjs`의 넘침 경계, `TestConsolePanelNavStyles`)를 새 배치에 맞춘다.

brief — 왜: 상세가 고정 48%로 목록을 짓누르고 좁은 화면·휴대폰·터치 배치가 없다. 무엇을: 최소 폭이 우선하는 분할, 전체 폭 상세, 아래 막대, 터치 배치로 바꾼다. 어떻게: 폭 판정을 내용 폭으로 하고, 실제 브라우저로 세 창 크기를 검사한다.

### table-rows — 표 행·그룹·상태·행 동작을 기준으로 바꾼다

읽을 것: 표준 §5.1·§5.2·§5.3·§6, 원칙 2·3·4·7·14, 본 설계 §0·§1-7.

생산 변경 예상 약 200~300줄.

touches: `cmd/theora/console/views.js`, `cmd/theora/console/table.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `split-narrow`.

할 일:
- **행·머리.**
  - 표 행 36, 그룹 행 32, 표 머리 32, 셀 좌우 12다.
  - 셀은 한 줄이고 넘치면 말줄임한다. 말줄임된 제목은 `data-tip`으로 전체를 보이고, 상세에서 전체를 읽는다.
  - ID는 자기 열(muted 모노 12)이다.
    - 보드 열: ID · 제목 · Goal(`G-n` 모노 + 제목, 한 줄) · 진행 · 동작
    - Goal별 열: ID · 제목 · 상태 · 동작
    - 완료 열: Goal · ID · 제목 · 시도 · commit · 완료
  - 열 폭 조절·저장(table.js)은 그대로 둔다.
- **그룹.**
  - 상태 그룹 순서는 대기 → 준비 → 실행 중 → 막힘이다(원칙 2).
  - 그룹 행은 `--bg-sub`, 상태 점 + 이름(13/600) + 개수(muted), 펼침은 `down` 아이콘이다.
  - 그룹이 상태를 보이므로 그 안 행은 점·라벨을 생략한다. 보조기기 이름(`aria-label`)에는 상태를 남긴다.
- **상태 표시.** 표·요약 안에서는 6px 점 + 라벨(12, `--text-sub`)이고 배경이 없다. 상태 태그(§5.3)는 상세 머리 전용이다(8번 Task). 배지는 상태와 '샘플' 표시에만 쓴다.
- **행 동작.**
  - 오른쪽 끝에 24 아이콘 버튼으로 두고, 최대 2개 + `more`다.
  - 지금 가능한 것만 보인다: 실행 중 → `pause` 일시정지, 시작 가능 → `play` 시작, 막힘 → 작은 라벨 버튼 `재시도`(원칙 7: 새로고침과 혼동하기 쉬움). 상세 머리의 재시도도 같다.
  - 숨길 때는 opacity 0으로 자리를 유지한다. 행 hover·포커스(행 안 포함)·선택 때 보이고, 터치에서는 늘 보인다.
  - 잠시 할 수 없으면 비활성 + muted 이유 글자다. 행은 흐리게 하지 않는다.
- **선택·hover·포커스**는 표준 §6의 겹침 규칙을 따른다.
- **빈 상태·로딩**은 표준 §6이다. 빈 상태는 영역 위 1/3에 한 줄 + 다음 동작 링크이고, 필터로 비었으면 `필터 지우기`다. 처음 읽을 때는 스켈레톤 3줄, 다시 읽을 때는 툴바 회전 아이콘이고 목록은 비우지 않는다.
- **오래된 값**(원칙 5, 표준 §6). 스냅숏 갱신이 실패하면 이전 목록·요약을 그대로 둔다. 툴바 상태 요약 옆에 `alert`(단독 경고 색) + `마지막 확인 n분 전`(11 muted)을 둔다. 툴팁에는 실패 원인 한 줄이 있다. 다음 갱신이 성공하면 표시가 사라진다. 사용현황 계정 값에도 같은 규칙을 쓴다(지금의 `observed_at`).
- 프로젝트 표·사용량 표·비교 표·완료 표도 같은 행 규칙을 따른다.

`TestConsoleStandard`에 더하는 검사:
- (u) 마우스 배치에서 `tr[data-task]` 36, 그룹 행 32, `th` 32다.
- (v) 제목 셀이 한 줄이다(`scrollHeight == clientHeight`).
- (w) 행 동작이 기본 opacity 0이고, 행에 포커스가 들어오면 1이다. 보이는 행 동작은 ≤ 2개(+`more`)다. 막힌 행의 재시도는 글자 `재시도`가 보이는 작은 라벨 버튼이다.
- (x) 선택 행의 계산된 그림자가 1px `--accent-ring` inset이다.
- (y) 그룹 순서가 대기·준비·실행 중·막힘이다.
- (au) harness의 test-only 스위치로 `/api/snapshot`을 실패시키면 행이 그대로 남고 `마지막 확인` 표시가 보인다. 다시 성공시키면 표시가 사라진다.

완료 조건: 위 검사가 통과한다. `console_table_test.mjs`·`console_board_columns_test.mjs`·`console_execution_test.mjs`(행 버튼 32×32, `.blocked-mark` 16×16)·`TestBoardTableMarkup`·완료 표 테스트를 새 열·크기에 맞춘다. 열 폭 키보드·포인터 조절 검사는 유지한다.

brief — 왜: 두 줄 셀·늘 보이는 큰 행 버튼·외곽선 선택·알파벳 상태가 촘촘한 비교를 막는다. 무엇을: 한 줄 36 행, 흐름 순서 그룹, 점 + 라벨 상태, 숨는 24 행 동작으로 바꾼다. 어떻게: views.js 행 렌더와 CSS를 바꾸고 실제 브라우저로 높이·표시를 검사한다.

### detail-log — 상세 머리·탭·로그를 기준으로 바꾼다

읽을 것: 표준 §4(상세 패널 머리)·§5.2·§5.3(상태 태그)·§5.6·§5.7(여러 줄 입력)·§5.14, 원칙 2·4·11·14, 본 설계 §1-8.

생산 변경 예상 약 200~300줄. Go 표시 문자열 변경이 있으면 `console_log.go`·`console_log_summary.go`.

touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `table-rows`.

할 일:
- **머리.**
  - 맥락 경로(12 muted) → 제목(15/600) + id(muted 모노) → 상태 한 줄이다. 상태 줄은 상태 태그(높이 20, `--bg-active`, 앞에 점)와 `시도 N · 검토 N회차` 일반 글자다.
  - 오른쪽 위에 아이콘 동작(28)을 둔다: `expand`/`collapse`, `x`, 상태에 맞는 실행 동작.
- **탭.**
  - 순서는 `로그 · 개요 · Goal`이고 기본은 로그다. 지금의 `Task` 탭이 `개요`다.
  - 높이 24, 선택은 `--bg-active`이고 밑줄이 없다.
  - 탭 줄 오른쪽에 `code` 원본 보기 토글(`aria-pressed`)과 `copy`를 둔다.
  - 탭은 ←/→/Home/End 키를 지원한다.
- **로그.**
  - 실행마다 머리줄(32, `--bg-sub`)이 하나다: `역할 · 모델 · 강도`(12/500, 역할은 한국어) + 회차(muted). 역할·모델은 행마다 반복하지 않는다.
  - 행(32): 시간(`HH:MM:SS` 모노 12 muted) → 종류 태그(로그 별칭 배경 + `--text-sub`, 11/500) → 문장(`동작 · 대상 · 결과`, 경로·명령·commit은 모노 12) → 결과(오른쪽, 모노 12 muted, tabular-nums).
  - 변경량은 `+42` `−6`처럼 쓰고 `--add-text`/`--del-text`다.
  - 진행 중 실행의 마지막 줄은 `spinner` + `다음 이벤트 대기 중`이다.
  - 문장 순서가 Go 요약 문자열에서 정해지면 그 문자열을 고친다(값의 뜻은 그대로).
- **새 로그 안내.** 맨 아래(40px 안)를 보고 있으면 새 줄을 따라간다. 지난 로그를 읽는 중에는 위치를 두고, 로그 영역 아래 가운데에 작은 라벨 버튼 `down` + `새 로그 n개`(`--bg` + `--shadow-pop`)를 띄운다. 누르면 맨 아래로 가고 안내가 사라진다.
- **답변·지시 작성창**은 여러 줄 입력(최소 72)이다. Ctrl+Enter로 보내고 Enter는 줄바꿈이며, 한글 조합 중 Enter는 아무것도 보내지 않는다. 화면 갱신·실패·이동 뒤에도 쓰던 글과 커서가 남는다.

`TestConsoleStandard`에 더하는 검사:
- (z) 탭 글자가 `로그 · 개요 · Goal` 순서이고, 높이 24에 밑줄·아래 테두리가 없다.
- (aa) 로그 행 32, 실행 머리 32이고, 실행 머리 글자에 영어 역할 이름이 없다.
- (ab) 로그를 위로 스크롤한 뒤 fixture에 이벤트를 더하면 위치가 그대로이고 `새 로그 1개`가 보인다. 누르면 맨 아래로 가고 안내가 사라진다. fixture에 이벤트를 더하는 test-only 경로는 harness가 둔다.
- (ac) 작성창 높이가 72 이상이다.

완료 조건: 위 검사가 통과한다. 탭·원본 버튼·로그 행 마크업을 고정한 테스트(`TestConsoleDetailTabs`·`TestDetailPanelLayout`·`TestConsoleLogKeepsScroll`·`TestConsoleLogRowsJoin`·`TestConsoleLogNestedSections`·`TestConsoleLogOpenRunAssets`)를 새 모양에 맞추되 맥락 유지(따라가기 40px 경계, 섹션 재사용) 단언은 유지한다.

brief — 왜: 탭이 밑줄·옛 순서이고 로그 행이 역할을 반복하며 지난 로그를 읽는 중 새 로그를 알 수 없다. 무엇을: 표준 상세 머리·탭·로그 행과 새 로그 안내로 바꾼다. 어떻게: 머리·탭·로그 렌더를 바꾸고 실제 브라우저로 높이·순서·안내 동작을 검사한다.

### overlays — 메뉴·대화상자·토스트·원문 상자를 기준으로 바꾼다

읽을 것: 표준 §5.10·§5.11·§5.12·§5.13·§5.15, 원칙 9·10·12·14, 본 설계 §1-9.

생산 변경 예상 약 200~300줄.

touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `detail-log`.

할 일:
- **메뉴·팝오버**(엔진 메뉴, 모델 메뉴, 사용현황 목록, `more` 메뉴).
  - 표준 §5.10 모양이다. 위험 항목은 맨 아래 구분선 뒤 `--danger-text`다.
  - ↑/↓/Home/End/Enter/Esc를 지원한다. Esc로 닫으면 연 버튼으로 포커스가 돌아온다.
- **대화상자**(계정 추가, Goal 추가, 비교 만들기, 그리고 10번 Task의 확인 대화상자).
  - 최대 폭 440(넓은 것 560)이고, 실제 폭은 `100vw − 32`를 넘지 않는다. 높이는 화면 안이다.
  - 본문만 스크롤하고 제목과 `[취소] [확정]` 줄은 고정한다.
  - 표준 §5.11 구성이다. 확정 버튼에는 동작 이름을 쓴다(`[예]/[아니오]` 없음).
- **토스트.**
  - 위치·모양: 오른쪽 아래, 가장자리 16, 최대 폭 360이다. 휴대폰 배치에서는 아래 막대 위다. 중립 면에 맨 앞 16 상태 아이콘(완료 `check`, 오류 `x`, 경고 `alert`, 정보 `alert` `--accent`; 라이트는 단독 아이콘 값), 제목 13/600, 설명 12, 닫기 `x` 24다. 띠·점·색 배경이 없다.
  - 수명: 성공 5초이고 hover·포커스 동안 멈춘다. 오류는 닫을 때까지 남는다. 같은 원인은 하나로 합친다.
  - 토스트를 없애는 경우: 결과가 지금 화면에 바로 보이는 일상적 성공(설정 자동 저장, `저장됨` 같은 것)에는 띄우지 않는다.
  - 토스트에 띄운 오류는 행 상태나 받은편지함에서도 다시 볼 수 있어야 한다. 지금 없는 경우만 받은편지함 항목을 만들지 않고 해당 영역의 오류 글자로 남긴다.
- **안내 문구**(§5.13): 16 아이콘 + 한 줄이다. 한쪽 색 선이 없다.
- **긴 원문 상자**(§5.15) 컴포넌트를 만들어 명령 승인 argv, 오류 원문, 이벤트 상세(diff·JSON·출력), 설계 대화의 리뷰 지적에 쓴다.
  - 최대 높이 240, 안에서 스크롤한다.
  - 문장·argv는 줄바꿈(`pre-wrap` + `overflow-wrap:anywhere`)이고, 코드·diff는 줄을 바꾸지 않고 가로 스크롤한다.
  - 오른쪽 위에 `copy` 24를 둔다. 원문이 잘려 왔으면 `alert` + `원문이 n자에서 잘렸습니다`를 붙인다.
- **묶음 동작 확인**(원칙 9).
  - 대상: 여러 Task에 한꺼번에 적용되는 동작. 프로젝트·Goal의 전체 시작·전체 일시정지(툴바, Goal 그룹 머리, Goal 탭, 그래프 Goal 머리, 프로젝트 표)가 여기에 든다.
  - 확인 대화상자가 대상과 결과를 한 문장으로 말한다. 예: "<프로젝트> 의 Task 12개를 시작할까요? 필요한 미완료 선행 Task도 함께 시작합니다."
  - 버튼은 `[취소] [시작]`/`[취소] [일시정지]`다.
  - 취소하면 요청을 보내지 않는다. 확정하면 지금의 `bulkCommand` 요청을 한 번 보낸다.
  - Task 하나의 시작·일시정지에는 확인이 없다.
- **받은편지함.**
  - 카드 대신 목록 행이다(종류 라벨 + 제목 + 시간, 행마다 `x` 지우기).
  - 맨 위 `checkcheck` 모두 읽음이 있다.
  - 명령 승인 행은 argv를 원문 상자로 보이고, `[거부] [승인]`은 확인 버튼 쌍이다.

`TestConsoleStandard`에 더하는 열림 상태(§2 화면 목록): 엔진 메뉴, 받은편지함, Goal 추가·계정 추가·비교 만들기 대화상자, 모델 메뉴, 사용현황 목록, 묶음 동작 확인 대화상자, 오류 토스트 하나(fixture가 일으킴).

더하는 검사:
- (ad) 세 창에서 메뉴·대화상자·토스트가 창 안이다. 대화상자 폭 ≤ 창 − 32이고 확정 버튼이 보인다.
- (ae) 토스트가 오른쪽 아래(가장자리 16 ± 1)이고, 390에서는 아래 막대 위다.
- (af) 원문 상자의 최대 높이가 240이고 넘치면 `overflow-y:auto`다. argv 상자는 `pre-wrap`이다.
- (ag) 메뉴·대화상자를 Esc로 닫으면 연 버튼에 포커스가 있다.
- (av) 프로젝트 전체 시작을 누르면 확인 대화상자가 뜬다. 취소하면 `/execution` 요청이 0회이고, 확정하면 같은 범위로 1회다.

완료 조건: 위 검사가 통과한다. `console_toast_test.mjs`(점·4초·위치)·`TestConsoleFlatEdges`(토스트·엔진 메뉴)·`TestInboxShowsRunRequest`(pre 두 개)·`TestConsoleInboxDismissAssets`·`console_engine_menu_test.mjs`(메뉴 위치)·`console_execution_test.mjs`와 `console_board_columns_test.mjs`(묶음 버튼이 바로 요청)를 새 모양·수명·확인 흐름에 맞춘다. argv 원문 전체 보존 단언은 유지한다.

brief — 왜: 토스트 위치·수명·점, 넘치는 대화상자, 제각각의 원문 상자가 기준과 다르다. 무엇을: 표준 메뉴·대화상자·토스트·안내·원문 상자로 바꾼다. 어떻게: 공용 컴포넌트를 만들어 모든 자리에 쓰고, 실제 브라우저로 위치·크기·포커스 복귀를 검사한다.

### settings-controls — 설정 화면을 섹션과 자동 저장 컨트롤로 바꾼다

읽을 것: 표준 §4(섹션)·§5.7·§5.8·§5.9·§6, 원칙 3·7·8·9, 본 설계 §1-10.

생산 변경 예상 약 250~350줄.

touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `overlays`.

할 일:
- **섹션.**
  - 테두리 카드를 없애고 섹션(`제목 15/600 ······ 아이콘 동작` → 설명 12 muted → 내용, 사이 1px 선 + 위아래 24)으로 바꾼다.
  - 역할 일곱 개도 섹션이다. 제목은 한국어 역할 이름이다.
  - 설정 내비(고정)는 그대로 둔다.
- **컨트롤.**
  - 독립 이진 설정은 아이콘 토글(§5.8)이고 옆에 `켜짐`/`꺼짐`이 있다: fast(`zap`), Jev 사용(`power`).
  - 계정의 `한도 뒤 크레딧`은 Theora 고유 동작이므로 작은 라벨 버튼 토글(`aria-pressed`)이다.
  - 강도는 모델 트리거(값 + `down`) 바로 오른쪽의 단계 슬라이더(§5.9)이고, ←/→로 한 칸씩 움직인다.
  - 다중 선택(사용 모델 목록)은 체크박스를 유지한다.
- **자동 저장**(원칙 8).
  - 대상은 독립 설정값이다: 역할 모델·강도·fast·순서, 병렬 수, 사용 모델, 자가개선 주기, 크레딧, Jev 사용.
  - 유효한 입력이 끝나고 0.5초 뒤 저장한다. 필드 오른쪽에 `저장 대기` → `저장 중`(`spinner`) → `저장됨`(`check`) / 실패(필드 테두리 `--danger` + 아래 `--danger-text` 한 줄 + 다시 시도)를 보인다.
  - 병렬 수의 `저장` 버튼은 없앤다.
  - 실패해도 입력값은 그대로 두고, 저장 전에 화면을 옮겨도 잃지 않는다(지금의 `leaveSettings` 흐름).
  - API 키·Telegram 토큰 입력은 작성·등록이므로 `[취소] [저장]` 확정을 유지한다.
- **확인**(원칙 9).
  - 계정 연결 해제(`x`): 확인 대화상자 "<계정> 연결을 해제할까요? 다시 쓰려면 로그인해야 합니다." `[취소] [해제]`.
  - 키 삭제(`trash`): `[취소] [삭제]`.
  - 새로고침(`refresh`)에는 확인이 없다.

`TestConsoleStandard`에 더하는 검사:
- (ah) 설정 화면에 테두리 상자 섹션이 없다(섹션 요소의 네 변 테두리 없음).
- (ai) 독립 이진 설정에 `input[type=checkbox]`·스위치가 없다(사용 모델 목록 안은 예외).
- (aj) 병렬 수를 바꾸면 `저장 대기` → `저장됨`이 필드 옆에 보이고, fixture 설정 파일이 바뀐다.
- (ak) 강도 슬라이더가 →로 한 칸 움직인다.
- (al) 연결 해제는 확인 대화상자를 거친다.

완료 조건: 위 검사가 통과한다. 설정 마크업을 고정한 테스트(`console_select_test.go`·`console_picker_test.go`·`TestSettingsSecondNav`·`TestConsoleAccountRows`·`console_account_table_test.mjs`·`TestConsoleProviderCredits`·`TestConsoleJudgeKey`·`TestSettingsBudgetCard`·`TestSettingsLimitsRejectsOutOfRange` 등)를 새 컨트롤·저장 흐름에 맞춘다. 저장 API·충돌(409) 처리 단언은 유지한다.

brief — 왜: 설정이 테두리 카드·체크박스·저장 버튼·글자 하나짜리 저장 표시라 기준과 다르다. 무엇을: 섹션, 아이콘 토글, 단계 슬라이더, 0.5초 자동 저장과 저장 상태, 확인 대화상자로 바꾼다. 어떻게: 기존 저장 API는 그대로 두고 화면 컨트롤·상태 표시만 바꾸며 브라우저로 저장 흐름을 검사한다.

### design-chat — 설계 대화 화면을 기준으로 바꾼다

읽을 것: 표준 §3.3(`--fs-read`)·§5.5·§5.7·§5.8·§5.9·§5.15, 원칙 3·7·8·11·14, 본 설계 §1-11.

생산 변경 예상 약 200~300줄.

touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `settings-controls`(모델 트리거 + 단계 슬라이더 컴포넌트를 함께 쓴다).

할 일:
- **읽는 글.**
  - 설계자 답변·사용자 메시지는 14/23, 최대 폭 760이다.
  - 사용자 메시지는 `--bg-sub` 면 + `--r-lg`이다(모서리 16 없음).
  - 리뷰 지적은 원문 상자다. 날짜 구분·시각은 muted다.
- **대화 목록**은 한 줄 행(36)이다. 배지는 상태(답하는 중·오류·등록됨)만이다.
- **작성창.**
  - 여러 줄 입력이다(최소 72, 최대 영역의 40%, 넘치면 안에서 스크롤).
  - Ctrl+Enter 보내기, Enter 줄바꿈, 한글 조합 중 Enter 무시다.
  - 작성창 바로 아래 한 줄에 둔다: `clip` 첨부 · 모델 트리거 + 강도 단계 슬라이더 · `zap` fast 토글 · 오른쪽 `send` 주 동작. 보내기와 `square` 생성 정지의 전환 조건은 지금의 `paintSend` 규칙 그대로다(작성 중·첨부·대기 메시지 수정 중에는 보내기 유지).
- **전달 시점.**
  - `#design-mode` select를 없앤다. 설계자가 답하는 동안에만 작성창 아래에 작은 라벨 버튼 짝 `[끝나면 보내기] [지금 끼어들기]`(`aria-pressed`, 하나만 켜짐)를 둔다. 각각 지금의 `queue`·`steer`다.
  - 답하지 않을 때는 숨긴다. 기본은 `끝나면 보내기`다.
  - 대기열·반영 상태 라벨과 대기열 동작(지금 보내기·수정·취소)은 작은 라벨 버튼이다.
- **초안 패널**: 탭(설계·Task·JSON)은 표준 탭이다. 초안 열기/닫기는 `panel` 아이콘이고 `copy`가 있다.

`TestConsoleStandard`에 더하는 검사:
- (am) 설계 대화 작성창 높이 ≥ 72, 읽는 글 폭 ≤ 760, 글자 14px.
- (an) 대기 중 화면에 전달 시점 버튼이 없다. 답하는 중(fixture)에는 두 버튼이 있고 하나만 `aria-pressed="true"`다.
- (ao) `select#design-mode`가 없다.

완료 조건: 위 검사가 통과한다. 설계 대화 테스트(`console_design_*_test.go`의 마크업·CSS 고정, `designModelScript`·`designStreamDOM`·`designQueuePage` 하네스)를 새 마크업에 맞춘다. 하네스가 새 요소를 읽지 못하면 넓힌다. 전송·대기열·끼어들기·IME·읽던 자리 유지 단언은 유지한다.

brief — 왜: 전달 시점이 select이고 작성창이 한 줄이며 말풍선·기호가 기준과 다르다. 무엇을: 여러 줄 작성창, 답하는 동안만 보이는 `[끝나면 보내기] [지금 끼어들기]`, 표준 읽는 글로 바꾼다. 어떻게: design.js 마크업과 CSS를 바꾸고 기존 전송 경로(queue/steer)는 그대로 쓴다.

### graph-nodes — 그래프 노드와 연결선을 기준으로 바꾼다

읽을 것: 표준 §5.16·§6, 원칙 3·12, 본 설계 §1-12.

생산 변경 예상 약 120~200줄.

touches: `cmd/theora/console/views.js`, `cmd/theora/console/graph.js`, `cmd/theora/console/console.css`, `cmd/theora/console_standard_check.js`. deps: `table-rows`.

할 일:
- **노드.**
  - `--bg` 면, 1px `--line`, `--r-lg`, 안쪽 여백 8·12다.
  - 왼쪽 위에 상태 6px 점 + 라벨, 그 아래 id(muted 모노 12) + 제목(13/500, 두 줄까지)이다.
  - 상태를 테두리 색으로 나타내지 않는다.
  - 크기는 내용에 맞게 키우고(예: 200×80), graph.js의 카드 크기 상수와 ELK 입력을 같이 바꾼다.
- **상태 표현.**
  - 선택 노드는 `--accent-soft` + 1px `--accent-ring`이다.
  - hover는 `--bg-hover`다.
  - 검색 일치는 `--accent-soft`(링 없음)다.
  - 포커스는 표준 외곽선이다.
- **연결선**은 1px `--line-strong`이다. 선택 노드에 닿은 선만 `--accent`다. 대기·교차 선은 점선 모양을 유지하되 색은 같은 규칙이다. 완료 선의 성공색을 없앤다.
- Goal 머리의 묶음 버튼은 아이콘 버튼(`playall`·`pause`)이다.

`TestConsoleStandard`에 더하는 검사:
- (ap) `.graph-node`의 테두리·모서리·여백이 표준 값이고, 상태 점과 라벨이 있다.
- (aq) 연결선 `stroke-width` 1, 색 `--line-strong`이다. 노드를 선택하면 닿은 선이 `--accent`다.

완료 조건: 위 검사가 통과한다. `console_graph_test.mjs`(180×52, CSS 문자열)·`console_graph_interaction_test.mjs`·`console_graph_fixture.html`·`TestConsoleSelectedDistinct`(노드)·`TestConsoleToggleInPlace`(일치 표시)를 새 크기·모양에 맞춘다. 겹침 없음·결정적 배치·선 경로 단언은 유지한다.

brief — 왜: 노드에 상태가 없고 선택·일치·완료 선 표현이 기준과 다르다. 무엇을: 표준 노드·연결선으로 바꾼다. 어떻게: 노드 크기 상수와 렌더·CSS를 바꾸고 기존 배치 테스트를 새 크기로 맞춘다.

### standard-sweep — 대비와 남은 위반을 전수 검사로 막는다

읽을 것: 표준 §3.9·§9·§10, 원칙 '검수할 때', 본 설계 §0 결과 2·3.

생산 변경 예상 약 80~200줄 (검사에서 드러난 위반 수정).

touches: `cmd/theora/console_standard_check.js`, `cmd/theora/console/console.css`. deps: `table-rows`, `detail-log`, `overlays`, `settings-controls`, `design-chat`, `graph-nodes`.

`TestConsoleStandard`에 더하는 검사:
- (ar) **대비.** 모든 화면 × 세 창 × 두 테마에서 확인한다.
  - 보이는 글자 요소의 글자색과 실제 배경(조상 배경을 위에서부터 합성)의 대비가 4.5 이상이다. 판정은 반올림 전 값이다.
  - 입력 테두리, 선택 링, 단독 아이콘(라벨 없는 상태 아이콘)은 3 이상이다.
  - 선택 행도 포함한다.
  - hover는 실제로 만들 수 없다(§2). 대신 CSSOM에서 표·메뉴·내비·버튼의 `:hover` 규칙을 찾아 판정한다.
    - 배경이 `--bg-hover`(선택 행은 표준 §6-1대로 선택 모양 유지)인지 확인한다.
    - 글자색을 `--text`·`--text-sub` 밖으로 바꾸지 않는지 확인한다.
    - 그 상태의 글자색 × 합성 배경 대비를 계산값으로 잰다. 선택+hover 조합도 잰다.
- (as) **금지 목록 기계 판정**(표준 §10).
  - 가로세로가 다른 999 모서리 배지가 없다.
  - 탭 밑줄이 없다.
  - 상태색 작은 글자가 없다: 15px 미만 글자의 색이 상태 기본 색이면 안 된다. `--*-text` 토큰은 예외다.
  - 장식 그라데이션(`background-image` gradient)이 없다.
  - 툴바가 두 줄이 아니다.
  - 비활성 행 전체에 opacity가 없다.
  - 연결 해제 버튼이 `trash`가 아니다.
- (at) 위 (a)~(aq)와 (au)·(av)가 모두 같은 실행에서 함께 돈다.

드러난 위반은 이 Task에서 고친다. 고칠 곳이 층 하나에 크게 몰려 있으면(production 150줄 넘음) 이 Task는 그 위반을 고치지 않는다. 대신 `ask_user`로 후속 Goal을 요청한다.

완료 조건: `TestConsoleStandard`가 전체 검사로 통과한다. 표준 §9의 각 항목이 어느 검사로 판정되는지, 또는 운영자 관찰(터치 겹침·확대 200%·IME·보조기기·생소한 아이콘의 이해도)인지 대응표를 `console_standard_check.js` 머리 주석에 둔다.

brief — 왜: 층별 검사만으로는 대비와 금지 목록 전체를 막지 못한다. 무엇을: 화면 전체 대비·금지 목록 검사를 gate에 넣고 남은 위반을 고친다. 어떻게: 계산된 색을 합성해 대비를 재고, 표준 §9와 검사의 대응표를 남긴다.
