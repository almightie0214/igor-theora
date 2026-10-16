# 콘솔 위쪽 알림 줄을 토스트로 바꾼다 (console-toast)

콘솔의 위쪽 한 줄 알림 `#notice`를 없애고, 알릴 것이 있을 때만 화면 구석에 토스트로 띄운다. 성공 확인 문구는 띄우지 않는다. 오류는 닫을 때까지 남고, 상태가 풀리면 저절로 닫히는 알림은 그때 닫힌다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** "UI 재시작이나 바이너리 리빌드, 엔진 재시작을 더 명확하게 파악할 수 있으면 좋겠어. 먼저, UI 재시작버튼 누르면 나오는 상단의 한 줄 짜리 알림이 언제언제 나오는지 한번 확인해줘. 그거 다 없애고 싶거든." 조사 결과를 본 뒤 운영자 결정: "노티스는 토스트같은걸 사용하는게 나을것 같아." "provider 계정이라면 남아있는게 맞아." "일반 입력이나 순서 저장때는 나올 필요가 없어."

**관측 (main 0b94a02b, `cmd/theora/console/console.js`).** `#notice`(`index.html:53`)는 본문 위 한 줄이며, `일부 프로젝트 조회 불가`를 빼면 다른 글이 덮어쓰거나 페이지가 다시 열릴 때까지 남는다. `$('notice')`를 쓰는 줄은 13줄이다.

| # | 글 | 언제 | 위치 |
|---|---|---|---|
| 1 | `UI 재시작 중…` | UI 재시작 요청 성공. 새 `ui_revision`을 보고 다시 열 때까지 | `:1493` |
| 2 | `저장되었습니다.` | 엔진 동작·로그인 URL·`inbox-*`가 아닌 버튼 동작 성공 | `:1493` |
| 3 | `저장되었습니다.` | provider 계정 순서 드래그 저장 | `:956` |
| 4 | `엔진 상태가 아직 바뀌지 않았습니다` / `긴급종료가 아직 끝나지 않았습니다 (자식 pid N)` | 실행 제어 뒤 30초(긴급종료 60초) 안에 목표 상태가 아님. 실행 제어를 누르는 순간 줄 전체를 비운다(`:1487`) | `:288` |
| 5 | `일부 프로젝트 조회 불가: …` | 프로젝트 조회 응답(`/api/project-board`·`/api/project-done`, `state.browse`)의 `partial`. `browseHeader`가 그리고, 적용된 응답의 `partial`이 거짓이면 지운다 | `:99-100` |
| 6 | `설정 파일이 다른 곳에서 바뀌어 다시 불러왔다` | 설정 저장 409 뒤 다시 읽음 | `:1321` |
| 7 | `로그인이 진행 중이다` | provider 로그인 중 `계정 추가`를 다시 누름 | `:1475` |
| 8 | `로그인 페이지 열기` 링크, ` 인증 코드: …` | 팝업이 막힘, device-flow 코드. 응답을 받으면 줄 전체를 비운 뒤 쓴다(`:1489`) | `:1489-1490` |
| 9 | 오류 원문 | `fail()` 경로 18개(직접 호출 14곳, `.catch(fail)` 4곳 `:1542,1552,1575,1595`), credits·judge 토글 실패(`:1341`, `:1348`). UI 재시작을 기다리는 동안은 `fail()`이 쓰지 않는다 | `:246` |

**바뀐 뒤.**
- `#notice` 줄은 없다. 알림 때문에 본문 배치가 밀리지 않는다. 토스트는 위쪽 막대 아래 오른쪽에 떠 있는 스택 `#toasts`에 쌓인다(새 것이 아래). 위쪽 막대는 덮지 않고, 본문 위에는 떠서 겹칠 수 있다. 좁은 화면(390px)에서는 좌우 16px 여백으로 폭을 채운다. 어느 폭에서도 ×, 로그인 링크, 인증 코드가 화면 안에서 눌리고 읽힌다.
- 토스트는 두 종류다.
  - **오류**: `role="alert"`, 경고색. ×를 누르거나 아래 표의 닫히는 때까지 남는다.
  - **안내**: `role="status"`. 4초 뒤 닫히고 ×로도 닫는다.
- **같은 토스트의 판정.** key가 있는 토스트는 key로만 구별한다. 같은 key의 새 토스트는 이전 것을 바꾸고, key로 닫으면 그 하나만 닫힌다. key가 없는 오류 토스트끼리는 글로 구별해 같은 글은 하나만 두고, 다시 오면 맨 아래로 옮긴다. key 있는 토스트와 key 없는 토스트는 글이 같아도 따로 있다.
- key는 넷이다: `engine`(4번), `partial`(5번), `login`(8번), `refresh`(9번의 `refreshOnce`).
- 경우별 처리:

| # | 바뀐 뒤 |
|---|---|
| 1 | 토스트 없음. `state.uiRestart`가 있는 동안 위쪽 막대의 `UI 재시작` 버튼이 `disabled`·`aria-busy="true"`·글자 `UI 재시작 중…`이다. `header()` 재렌더(`state.engineHTML` 캐시, `state.holding` 해제 뒤 포함)와 `writeAction`의 `finally`에서도 이 표시가 유지된다. 요청이 실패하면 `state.uiRestart`를 비우고 오류 토스트를 띄우며 버튼은 원래대로 돌아간다. 새 `ui_revision`을 보면 다시 여는 동작과 대기 중 `fail()` 억제는 지금 그대로다 |
| 2·3 | 아무것도 띄우지 않는다 |
| 4 | key `engine` 오류 토스트. 글은 지금 그대로다(긴급종료 문구 제거는 이 Goal 밖). 실행 제어를 누르면 key `engine`만 닫는다(지금의 줄 전체 비우기 대신) |
| 5 | key `partial` 오류 토스트. ×를 두지 않는다. `browseHeader`에 적용된 프로젝트 조회 응답의 `partial`이 거짓일 때만 닫힌다. snapshot 성공, 프로젝트 조회 실패, serial이 지나 버려진 응답으로는 닫히지 않는다 |
| 6 | 안내 토스트 |
| 7 | key 없는 안내 토스트. key `login` 토스트(링크·코드)가 떠 있으면 띄우지 않는다. 링크·코드 토스트는 이 안내로 바뀌거나 닫히지 않는다 |
| 8 | key `login` 오류 종류(머무름) 토스트에 링크와 인증 코드를 함께 보인다(지금의 줄 전체 비우기 대신 key 교체). `state.loginPending`이 비면 닫힌다: `loginDone`(`:658`)과 요청 실패(`:1495`) 두 경로 |
| 9 | key 없는 오류 토스트. 단 `refreshOnce`의 실패(`:998`, snapshot·quotas·`view()` 등 그 안의 모든 오류)는 key `refresh`이고, 현재 serial의 `refreshOnce`가 오류 없이 끝나면 닫힌다. 대기 중 억제는 그대로다 |

- 바뀌지 않는 것: 각 동작의 요청·재시도·`fail()` 호출 위치, 실행 제어 대기(`waitEngine`), 설정 오류 칸(`settingsError`), Goal 등록 대화상자의 `goal-error`, 비교 대화상자의 `compare-error`.
- 이 설계는 `docs/design/run-control.md:164`의 "`#notice`에 쓴다" 표시 규칙을 key `engine` 오류 토스트로 대체한다. 문구는 그대로다.

**확인 방법.**
1. 테스트: 2절의 완료 조건.
2. 착륙 뒤 운영 확인(운영 세션, 새 UI 재시작 뒤): 일반 설정 입력과 계정 순서 드래그 뒤 토스트가 없다. `UI 재시작` 버튼이 다시 열릴 때까지 `UI 재시작 중…`이다. 1440×900·390×844, light·dark 네 조합에서 오류·안내·로그인 토스트를 띄워 위쪽 막대를 덮지 않고, ×·링크·코드가 화면 안에 있는지 스크린샷으로 확인해 운영자에게 보낸다.

## 1. 부족한 것

1. `index.html`의 `#notice`와 `console.css`의 `#notice` 규칙을 토스트 스택과 두 종류 스타일로 바꿔야 한다.
2. `console.js`에 토스트를 띄우고 key로 닫는 함수가 없다. `$('notice')`를 쓰는 13줄과 `fail()`을 0절 표대로 옮겨야 한다. `:1487`·`:1489`의 줄 전체 비우기는 전체 토스트 지우기가 아니라 key 하나의 닫기·교체가 되어야 한다.
3. 위쪽 막대 `header()`의 `UI 재시작` 버튼이 재시작 대기 상태를 모른다.
4. 기존 테스트가 `$('notice')` 문자열과 `#notice` 글, `fail` 본문을 직접 본다: `console_tidy_test.go:46,61`, `console_view_test.go:316`, `console_run_control_test.go:315`, `console_polish_test.go:153`, `console_graph_interaction_test.mjs:75,81`, `console_project_route_test.mjs:224-225`.
5. 현행 설계 문서가 알림 줄을 정한다: `docs/core/design/17-26-console-cleanup.md` 17.26-2의 16행("`저장되었습니다.`는 그대로다")과 17행(시간 초과 `#notice`), `docs/core/design/17-31-settings-select.md:18`의 409 "알림 줄", `docs/design/run-control.md:164`의 긴급종료 `#notice`. 과거 구현·검증 기록(`docs/design/inbox-dismiss.md`, `docs/design/design-chat-ui.md`)은 고치지 않는다.

## 2. Task

### toast — 위쪽 알림 줄을 토스트로 바꾼다

읽을 것: 본 설계 §0~1, DESIGN §17.11(`docs/core/design/17-11-console.md`), §17.26-2(`docs/core/design/17-26-console-cleanup.md`), §17.31(`docs/core/design/17-31-settings-select.md`), §17.24의 위쪽 막대(`docs/core/design/17-24-console-layout.md`), `docs/design/run-control.md` 6절.

새 dependency·API·서버 변경 없이 콘솔 정적 파일과 테스트·문서만 고친다. 생산 변경 예상 약 60~100줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/console/index.html`
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_toast_test.mjs` (새 파일)
- `cmd/theora/console_toast_test.go` (새 파일)
- `cmd/theora/console_tidy_test.go`
- `cmd/theora/console_view_test.go`
- `cmd/theora/console_run_control_test.go`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_graph_interaction_test.mjs`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_usage_panel_test.mjs`
- `docs/core/design/17-26-console-cleanup.md`
- `docs/core/design/17-31-settings-select.md`
- `docs/design/run-control.md`

touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `docs/core/design/17-26-console-cleanup.md`, `docs/core/design/17-31-settings-select.md`, `docs/design/run-control.md`. deps: 없음.

완료 조건:
- `console_toast_test.go`의 `TestConsoleToastJS`가 기존 `consoleModuleDir` 방식(`console_usage_panel_test.go`와 같음)으로 `node console_toast_test.mjs`를 실행한다. 테스트가 다른 fixture를 import하면 그 파일도 임시 디렉터리에 복사한다.
- `console_toast_test.mjs`는 실제 `console.js`를 실행해 확인한다:
  - 일반 버튼 동작·계정 순서 저장 성공 뒤 토스트 0개.
  - key 없는 같은 글 오류 두 번 → 토스트 1개. 같은 글의 key 없는 오류와 key `refresh` 오류를 함께 띄운 뒤 `refreshOnce` 성공 → `refresh`만 닫히고 다른 하나는 남는다.
  - 안내 토스트는 4초 뒤 닫힌다(가짜 시계).
  - `refreshOnce` 실패(`/api/snapshot` 응답 실패) 뒤 정상 응답 → key `refresh` 닫힘. serial이 지난 실패는 토스트를 만들지 않는다.
  - 적용된 프로젝트 조회 응답 `partial` 참→거짓 → key `partial` 닫힘. snapshot 성공, 프로젝트 조회 실패, 버려진 응답으로는 닫히지 않는다.
  - `loginDone` 경로와 요청 실패 경로 각각에서 key `login`이 닫힌다.
  - 링크·코드 토스트가 뜬 뒤 `계정 추가`를 다시 누르고 4초가 지나도 링크·코드 토스트가 그대로 있다.
  - 실행 제어 시간 초과 → key `engine` 토스트, 다시 실행 제어를 누르면 그것만 닫히고 다른 오류 토스트는 남는다.
  - `ui-restart` 성공 → 토스트 0개이고 버튼이 `disabled`·`UI 재시작 중…`이며, 이후 `header()` 재렌더와 `finally` 뒤에도 그대로다. 실패 → 오류 토스트 1개이고 버튼 원래대로.
- `console.js`·`index.html`에 `notice` id가 남지 않는다.
- §1의 4번 기존 테스트를 새 동작에 맞춘다. 문자열 검사만으로 이벤트 검증을 대신하지 않는다.
- §1의 5번 문서를 0절에 맞춘다.
- 실제 화면 렌더 확인은 구현 Task의 완료 조건이 아니다. 착륙 뒤 운영 세션이 0절 확인 방법 2로 한다.

brief — 왜: 위쪽 한 줄 알림이 성공 문구까지 계속 남아 실제 문제를 가리고 본문을 민다. 무엇을: 성공 문구 없는 토스트 스택과 상태에 따라 닫히는 오류 알림, UI 재시작 대기 버튼 표시. 어떻게: 콘솔 정적 파일에서 `#notice` 사용처를 key 기반 토스트 함수로 옮기고 실제 JS 실행 테스트로 확인한다.

## 3. 이 Goal 밖

- 바이너리 재빌드 준비·교체 대기, 엔진 자식 재시작, UI 재시작을 위쪽 막대에서 한눈에 보이는 상태 표시(운영자 요청의 본래 목적). 다음 Goal로 설계한다.
- 긴급종료 기능과 그 문구의 제거.
