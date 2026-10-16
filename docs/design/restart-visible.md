# 재빌드와 재시작을 토스트로 알리고 UI도 스스로 교체한다 (restart-visible)

새 바이너리를 빌드하는 동안, 교체를 기다리는 동안, 엔진이 재시작하는 동안을 콘솔이 토스트로 알린다. 각 토스트는 그 상태가 끝나면 닫힌다. 교체 대기 상한은 3분이다. UI도 엔진 교체를 따라 스스로 새 바이너리로 바뀌고, 설계 채팅에 쓰던 글과 첨부는 채팅을 옮기거나 페이지가 다시 열려도 남는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).**
- "UI 재시작이나 바이너리 리빌드, 엔진 재시작을 더 명확하게 파악할 수 있으면 좋겠어."
- 상태 목록을 본 뒤: "상태 표시도 그냥 토스트같은걸로 해버리면 안되나? 정해진 시간 후에 사라지는게 아니라, 재시작 완료되면 사라지게 하면 될것같은데." "빌드중 상태를 상세하게 알 필요는 없어. 빌드 시작할 때 '빌드중' 알리고, 빌드 끝나면 '빌드 완료. 교체 대기중' 하고 표시해주면 되겠지."
- "엔진은 자동교체하는데 UI는 자동교체 하지 않는 이유는 뭐지?" 이유(2026-10-07 결정 12: 부모가 UI까지 감독하면 부모 로직이 는다)를 들은 뒤, 새로고침으로 입력이 사라지는 문제에 대해: "설계 채팅은 항상 보존하게끔 하자. 다른 채팅방 다녀와도 기존에 쓰던게 남아있을 수 있게." "첨부파일도 그냥 저장하는게 나을것같은데. 어차피 로컬 세션이면 문제 없지 않나?" 포트 공유에 대해: "다른 프로젝트라고 해봤자 어차피 theora에서 만드는 프로젝트고, 그 프로젝트의 검증용 프론트엔드를 7470이 아닌걸로 하면 상관없지 않을까?"
- 교체 대기 상한: "3분으로 줄이고, 리빌드가 끝나면 '3분 안에 재시작 됩니다.' 하고 안내하기로 하자."

**관측 (main 0b94a02b).**
- 빌드 중(`e.building`, `core/engine/rebuild.go:266`)과 교체 대기(`e.switching`, `:150-154`)는 엔진 메모리에만 있다. 빌드 실패는 WARN 로그뿐이다(`:301`). `run.state`에 없으므로 콘솔이 읽지 못한다. `docs/core/design/17-10-rebuild.md:25`가 "대기 상태는 `run.state`·`status`에 더하지 않는다"고 정해 두었다.
- 교체 대기 중에는 새 attempt·Maestro·Goal review가 시작하지 않는다(`core/engine/scheduler.go:58-61`). 상한은 대기 진입부터 30분이고, 교체 조건보다 먼저 검사한다(`rebuild.go:24,95-98`).
- `run.log`에서 `rebuild ready; waiting` 다음 첫 새 자식 시작 줄(`upstream: …`)로 짝지은 55건(조사 시점 2026-10-16 10시까지) 중 대부분은 10초 안에 교체됐고, 11건은 2~10분 기다렸다. 이와 따로 30분 상한 도달 WARN이 3건 있다(2026-10-12).
- 엔진 재시작 중은 snapshot의 `engine.restarting`으로 보이고(`cmd/theora/console_snapshot.go:515-520`), 위쪽 막대에 `재시작 중`이 뜬다(`console.js:314-315`).
- UI는 엔진과 별개 프로세스다(`17-11-console.md:19` 결정 2). `next_ready`가 참이면 `UI 재시작` 버튼만 뜨고 사람이 눌러야 바뀐다(`console.js:328`, `console_lifecycle.go:39-44`, `ui_lifecycle.go:49-71`).
- 자동 리빌드는 실행 중인 바이너리의 revision이 그 저장소에 있을 때만 켜진다(`rebuild.go:276-295`). 그래서 UI를 바꿀 새 바이너리는 Theora 저장소의 빌드뿐이다.
- 실행 계약 0에서 새 바이너리가 시작 10초 안에 실패하면 부모는 이전 바이너리로 돌아가지만(계약 1에서는 실패로 끝난다, `parent.go:191`) `runtime/next`는 실패한 바이너리를 계속 가리킨다(`cmd/theora/parent.go:160-163`). `next_ready`는 이를 보지 않는다(`console_snapshot.go:543-551`).
- 설계 채팅의 입력(`#design-text`)과 첨부(`files`, 항목은 `readFile`이 만든 `{name,mime,bytes,data,preview}`, `design.js:636-641`)는 화면 상태뿐이다. 다른 채팅으로 가면 비우고(`design.js:187`), 새로고침하면 사라진다.

**바뀐 뒤.**

*엔진: `run.state.rebuild`.*
- 엔진은 자기 상태 전체를 쓸 때(`writeStateLocked`) 최상위에 자기 pid(`os.Getpid()`)를 `writer_pid`로 넣는다. 옛 파일의 key 하나만 고치는 `stateJudgeReset`은 `writer_pid`를 바꾸지 않는다(옛 `rebuild`·`binary_revision`을 남기므로). 부모가 `parent`만 고쳐 쓸 때는 이 값이 바뀌지 않는다. 콘솔은 `writer_pid`가 지금 자식 pid일 때만 `run.state`의 엔진 값(`rebuild`, `binary_revision`)을 지금 자식의 것으로 본다.
- 빌드 job을 만들 때(`rebuild.go:266`) `rebuild: {stage: "building", head, at}`를 쓴다. 리빌드 꺼짐·변경 없음·head 건너뜀·조회 경고는 빌드가 아니므로 쓰지 않는다.
- 빌드 성공을 거둘 때(`collectBuild`) `{stage: "ready", head, at, deadline}`을 쓴다. `deadline`은 처음 대기에 들어간 시각(`switching.since`) + 3분이다. 대기 중 새 head를 다시 빌드하면 `building`이 되었다가, 성공하면 새 head의 `ready`가 되고 `deadline`은 그대로다.
- 빌드가 실패할 때 들고 있는 바이너리가 없으면 `{stage: "failed", head, at, error}`를 쓴다(`error`는 한 줄, 최대 200자). 들고 있는 바이너리가 있으면 그 head와 처음 `deadline`으로 `ready`를 다시 쓴다(지금처럼 그 바이너리로 교체한다).
- 쓰기는 `stateMu` 아래 `writeStateLocked`로 한다. 엔진 판단은 이 값을 읽지 않는다(`run_state.go:42`).
- 새 자식은 첫 상태 쓰기에서 `rebuild` 없는 `run.state`를 쓴다(지금 `initRebuild` 경로). 그 전(자식이 lock을 잡은 뒤 초기화 중), crash 재시작, fallback, 정지 때 파일에 남은 옛 값은 `writer_pid`가 달라 콘솔이 쓰지 않는다.
- 대기 상한 `rebuildWaitCap`은 30분 → **3분**이다. `deadline`은 교체를 결정하는 시각이다. 그 뒤 worker 정리(최대 30초)와 새 자식 기동 시간이 더해진다. 3분은 이 결정 시각에 대한 약속이다. 상한 검사 순서, 상한 도달 시 열린 run의 `interrupted` 처리, 대기 중 시작한 설계 run의 중단과 새 자식의 재시작(§17.2, `TestDesignRunsClosedAtStart`)은 그대로다.
- `theora status`는 `rebuild`·`writer_pid` key를 출력하지 않는다(`stateLines`의 제외 목록에 더한다). 출력은 지금과 같다.

*snapshot.*
- `engine.rebuild`: `writer_pid`가 지금 자식 pid(`run.lock`, snapshot의 `pid`이고 `restarting`이 아님)와 같을 때만 `run.state`의 값을 낸다. 그 밖(옛 자식이 쓴 값, 재시작 중, 정지)에는 `null`이다.
- `engine.next_ready`: 지금 조건에 둘을 더한다. `writer_pid`가 지금 자식 pid이고, `next` 바이너리 옆 `.revision`(크기·mtime이 맞을 때, `revisionMatch`)의 head가 그 `run.state`의 `binary_revision`과 같아야 한다. 이전 바이너리로 돌아간 경우나 새 자식이 아직 자기 `binary_revision`을 쓰기 전에는 거짓이다. `POST /ui/restart`의 409 판정도 이 값을 쓴다.

*UI 자동 교체.*
- UI 프로세스는 5초마다 자기 프로젝트의 엔진 상태를 읽어 **교체 가능**을 판정한다: `next_ready`가 참이고, 같은 자식 pid로 그 상태를 처음 본 뒤 15초가 넘었다(부모의 10초 fallback 구간을 넘김). pid가 바뀌거나 `next_ready`가 거짓이 되면 다시 센다.
- 교체 가능이 되면 `/ui/restart`와 같은 `control.exit` 경로로 `next` 바이너리의 `ui`로 바뀐다. 수동 `POST /ui/restart`도 같은 판정을 써서, 교체 가능이 아니면 409다. 둘이 겹치면 먼저 들어간 하나만 처리된다(지금 `select default`).
- 위쪽 막대의 `UI 재시작` 버튼은 없앤다. `POST /ui/restart`는 남긴다.
- 브라우저는 처음 받은 snapshot의 `ui_revision`을 기억하고, 다른 `ui_revision`의 snapshot을 받으면 페이지를 다시 연다. 이 판정은 버튼이나 `next_ready`를 거치지 않으므로 어느 브라우저든 같다. `state.uiRestart`와 그 쓰기 차단·오류 억제는 없앤다.
- UI 프로세스는 교체로 끝나기 직전에 연결된 브라우저에 SSE `event: ui`를 보낸다(지금 `changed`·`engine`과 같은 `consoleSignals` 경로, 보낸 뒤 최대 1초 기다렸다가 종료). 브라우저는 이 이벤트를 받으면 key `ui` 안내 `UI 재시작 중`을 띄운다. 조회·quotas·렌더 실패는 지금처럼 오류 토스트다.
- 다시 열기는 미루지 않는다. 대화 내용은 서버에 저장돼 있고, 설계 채팅의 미전송 입력은 아래대로 저장돼 다시 열린 뒤 되돌아온다. 전송 중에 다시 열리면 그 전송의 결과는 대화 목록에 보이며, 수용 응답을 처리하기 전이었다면 보낸 글이 입력란에도 남아 있을 수 있다(운영자가 지운다).

*콘솔 토스트.* G-180 console-toast의 토스트 함수에 **머무는 안내**(자동으로 닫히지 않는 안내)를 더한다. 일반 안내의 4초 닫힘은 그대로다.

| 상태 | 토스트 | 닫히는 때 |
|---|---|---|
| `rebuild.stage == building` | key `rebuild` 머무는 안내: `새 바이너리 빌드 중` | 같은 key가 바뀌거나 `rebuild`가 `null`일 때 |
| `rebuild.stage == ready` | key `rebuild` 머무는 안내: `빌드 완료. 3분 안에 재시작됩니다.` | 같은 key가 바뀌거나 `rebuild`가 `null`일 때 |
| `rebuild.stage == failed` | key `rebuild` 오류: `빌드 실패 · <head 8자> · <error>` | ×, 또는 같은 key가 바뀔 때 |
| `engine.restarting` 참 | key `engine-restart` 머무는 안내: `엔진 재시작 중` | `restarting`이 거짓이거나 엔진이 `stopped`일 때 |
| 위의 UI 교체(`event: ui`) | key `ui` 머무는 안내: `UI 재시작 중` | 페이지 다시 열기, 또는 × |

*설계 채팅 작성 보존.*
- 채팅마다 미전송 입력(보내지 않은 글과 첨부)을 브라우저 IndexedDB(DB `theora-design`, store `compose`, key는 채팅 id이고 새 대화는 `0`)에 `{text, files: [{name, mime, blob}]}`로 저장한다.
- 저장은 작성값이 바뀔 때마다 바로 한다: 글 입력, 첨부 추가·삭제, 수정 닫기(내용이 일반 작성값으로 남을 때), 전송 완료. 저장은 그 사건 때의 채팅 id와 작성값으로 묶인다. 같은 key의 쓰기는 순서대로 한다. 빈 작성값을 저장하는 것은 key 삭제다.
- 전송이 수용되면 **요청 당시 채팅**의 작성값에 적용한다. 화면이 아직 그 채팅이면 화면 작성값, 다른 채팅으로 옮겼으면 그 채팅의 저장값이다. 작성값의 글이 보낸 글과 같으면 글을 비우고, 보낸 첨부를 뺀다. 결과를 응답의 채팅 id key에 쓰고, 첫 전송(요청 key `0`)이면 key `0`을 지운다. 지금처럼 전송 뒤에 더 쓴 글은 남는다. 화면이 옮겨 가 있어도 수용 응답의 이 저장 처리는 한다(화면 갱신은 지금처럼 하지 않는다).
- 채팅에 들어갈 때(`design.js:187`) 그 채팅의 저장값을 읽어 되돌린다. 첨부는 `blob`을 `File`로 만들어 `readFile`을 다시 거쳐 `bytes`·`data`·`preview`를 만든다. 읽는 동안 채팅이 바뀌었거나 입력란·첨부가 이미 바뀌었으면 되돌리지 않는다.
- 저장하는 것은 미전송 입력뿐이다. 지우면 지운 대로 저장된다. 이미 보낸 대기 메시지를 수정하는 중(`editor.editing`)인 글은 미전송 입력이 아니므로 저장하지 않는다(수정 전 메시지는 서버에 남아 있다).
- IndexedDB를 열 수 없거나 쓰기·용량 오류가 나면 화면 상태는 그대로 두고 토스트를 띄우지 않는다.

*바뀌지 않는 것.* 교체 조건(§17.10-4), 빌드 절차, 부모의 교체·fallback, 엔진 재시작 이유(교체·crash 구분) 기록은 하지 않는다.

**확인 방법.**
1. 테스트: 2절 각 Task의 완료 조건.
2. 착륙 뒤 운영 확인(운영 세션):
   1. 지금 떠 있는 UI에는 자동 교체 코드가 없으므로, 착륙 뒤 엔진이 새 바이너리로 바뀌면 한 번 `UI 재시작`(옛 버튼 또는 `POST /ui/restart`)으로 새 UI를 띄운다. 부모가 이 기능 전 바이너리로 UI를 다시 띄운 경우에도 같다.
   2. 다음 core 변경이 착륙할 때 콘솔에서 `새 바이너리 빌드 중` → `빌드 완료. 3분 안에 재시작됩니다.` → `엔진 재시작 중` → `UI 재시작 중` → 새 UI로 다시 열림을 본다. `run.log`에서 `rebuild ready`부터 새 자식 시작 줄까지의 시간을 기록한다(교체 결정 뒤 worker 정리와 기동이 더해지므로 3분을 조금 넘을 수 있다. 3분 결정 자체는 `TestRebuildPendingCap`이 본다).
   3. 그 사이 설계 채팅에 글과 이미지 하나를 넣어 두고, 다른 채팅을 다녀온 뒤와 다시 열린 뒤에도 남아 있는지 본다.

## 1. 부족한 것

1. 엔진이 빌드 시작·대기·실패를 `run.state`에 쓰지 않는다. `rebuildWaitCap`이 30분이다. `theora status`가 새 key를 그대로 출력한다. `17-10-rebuild.md`의 6(30분)과 25행(run.state에 넣지 않음)이 바뀐다.
2. `next` 바이너리의 revision을 밖에서 읽는 함수가 없다(`revisionMatch`는 자기 실행 파일만 본다).
3. snapshot `engine`에 `rebuild`가 없고, `next_ready`가 이전 바이너리로 돌아간 경우를 거르지 않는다.
4. UI 프로세스가 스스로 교체하지 않는다. 위쪽 막대에 `UI 재시작` 버튼이 있고, 페이지 다시 열기는 버튼을 누른 브라우저(`state.uiRestart`)에서만 일어난다.
5. 콘솔이 `rebuild`·`restarting`·UI 교체를 토스트로 보이지 않는다. G-180 토스트에 머무는 안내가 없다.
6. 설계 채팅 글과 첨부가 채팅 이동·다시 열기에 남지 않는다.
7. 문서: `17-11-console.md`의 결정 12·17.11-1 `UI 재시작`·17.11-5 snapshot `engine` 필드, `17-24-console-layout.md:22`의 위쪽 막대 버튼, `17-10-rebuild.md`. 과거 Goal 기록(`docs/design/design-during-rebuild.md` 등)은 고치지 않는다.

## 2. Task

### rebuild-state — 엔진이 빌드·교체 대기를 run.state에 쓰고 대기 상한을 3분으로 한다

읽을 것: 본 설계 §0~1, DESIGN §17.10(`docs/core/design/17-10-rebuild.md`), §17.5, §17.2(`docs/core/design/17-02-continuation.md`), `docs/design/design-during-rebuild.md`.

생산 변경 예상 약 60~100줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `core/engine/rebuild.go`
- `core/engine/run_state.go`
- `core/engine/run_state_test.go`
- `core/engine/rebuild_state_test.go` (새 파일)
- `core/engine/rebuild_pending_test.go`
- `core/engine/rebuild_test.go`
- `cmd/theora/state.go`
- `cmd/theora/state_test.go`
- `docs/core/design/17-10-rebuild.md`

touches: `core/engine/rebuild.go`, `core/engine/run_state.go`, `cmd/theora/state.go`, `docs/core/design/17-10-rebuild.md`. deps: 없음.

완료 조건:
- `TestRebuildStateStages`(가짜 시계): 빌드 job 생성 → `run.state`의 `rebuild.stage`가 `building`이고 `head`가 같으며 최상위 `writer_pid`가 자기 pid다. 성공 → `ready`, `deadline`이 대기 진입 + 3분. 대기 중 새 head 빌드 → `building` → `ready`(새 head)이고 `deadline`이 그대로다. 대기 중 새 head 실패 → 들고 있던 head의 `ready`, 같은 `deadline`. 들고 있는 바이너리 없이 실패 → `failed`, `error` 한 줄 200자 이하. 리빌드 꺼짐·변경 없음 → `rebuild` 없음.
- `TestRebuildPendingCap`을 3분으로 맞춘다(3분 − 1ns에는 교체 없음, 3분에 교체, 열린 run은 `interrupted`).
- `writer_pid`: `writeStateLocked` 뒤 최상위 `writer_pid`가 자기 pid다. `judge_unauthorized`·옛 `rebuild`·옛 `binary_revision`·옛 `writer_pid`가 있는 파일에서 시작해 `stateJudgeReset`만 돈 상태에서는 `writer_pid`가 옛 값 그대로다(`run_state_test.go`).
- `engine.BinaryRevisionOf(path string) (string, bool)`: `path` 옆 `.revision`을 `revisionMatch`로 읽는다. 맞음·크기 다름·파일 없음을 테스트한다.
- `theora status`의 상태 줄에 `rebuild`·`writer_pid`가 나오지 않는다(`state_test.go`).
- 기존 rebuild·설계 재시작 테스트가 그대로 통과한다.

brief — 왜: 빌드·교체 대기가 엔진 메모리에만 있어 운영자가 볼 수 없고, 대기가 최대 30분 새 작업을 막는다. 무엇을: `run.state.rebuild` 관찰값, 3분 상한, 바이너리 revision 읽기 함수. 어떻게: 기존 빌드·대기 지점에서 상태를 쓰고 가짜 시계 테스트로 확인한다.

### restart-console — 콘솔이 재빌드·재시작을 토스트로 보이고 UI가 스스로 교체하며 설계 작성을 보존한다

읽을 것: 본 설계 §0~1, DESIGN §17.11(`docs/core/design/17-11-console.md`), §17.24(`docs/core/design/17-24-console-layout.md`), G-180 console-toast 설계(토스트 함수), `docs/design/designer-chat.md`의 입력·첨부 부분.

생산 변경 예상 약 180~260줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/console_snapshot.go`
- `cmd/theora/ui_lifecycle.go`
- `cmd/theora/console_lifecycle.go`
- `cmd/theora/console_events.go`
- `cmd/theora/console/console.js`
- `cmd/theora/console/design.js`
- `cmd/theora/console_snapshot_test.go`
- `cmd/theora/console_lifecycle_test.go`
- `cmd/theora/console_events_test.go`
- `cmd/theora/ui_test.go`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_toggle_place_test.go`
- `cmd/theora/console_tidy_test.go`
- `cmd/theora/console_toast_test.mjs`
- `cmd/theora/console_restart_test.go` (새 파일)
- `cmd/theora/console_restart_test.mjs` (새 파일)
- `cmd/theora/console_design_compose_test.go`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`

touches: `cmd/theora/console_snapshot.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console_lifecycle.go`, `cmd/theora/console_events.go`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `docs/core/design/17-11-console.md`, `docs/core/design/17-24-console-layout.md`. deps: `rebuild-state`, `console-toast/toast`.

완료 조건:
- Go:
  - `next_ready`는 `next`의 revision이 `binary_revision`과 다르면 거짓이다. `POST /ui/restart`는 그때 409다.
  - snapshot `engine.rebuild`는 `writer_pid`가 지금 자식 pid와 다르면(새 자식 초기화 중의 옛 값, crash 재시작, fallback) `null`이다. `next_ready`도 그때 거짓이다: 새 자식 pid + 옛 `binary_revision` 조합은 15초가 지나도 교체 가능이 아니다.
  - 교체 가능 판정(가짜 시계·주입한 시작 함수): 같은 자식 pid로 `next_ready` 참을 15초 넘게 본 뒤에만 참이다. 15초 안에 pid가 바뀌거나 `next_ready`가 거짓이 되면 다시 센다. 자동 교체와 `POST /ui/restart`가 같은 판정을 쓰고(아니면 409), 교체는 같은 종료·시작 경로를 탄다.
- `console_restart_test.go`의 `TestConsoleRestartJS`가 기존 `consoleModuleDir` 방식으로 `node console_restart_test.mjs`를 실행한다. 이 테스트는 실제 `console.js`·`design.js`를 실행해 확인한다:
  - 토스트: `rebuild` building → ready → `null` 순서에서 글이 표대로 바뀌고 닫힌다. `failed`는 오류 토스트로 남고 다음 `building`에 바뀐다. `restarting` 참 → `엔진 재시작 중`, 거짓 → 닫힘. 머무는 안내는 4초가 지나도 남고, 일반 안내는 4초에 닫힌다.
  - 다시 열기: 다른 `ui_revision`의 snapshot → 입력칸 포커스·열린 dialog·전송 중이어도 바로 1회. SSE `event: ui` → key `ui` 안내. `event: ui` → 옛 `ui_revision` snapshot → 새 `ui_revision` snapshot 순서에서 안내는 다시 열기까지 남는다. HTTP 실패 없이 새 UI에 다시 붙어 다시 열려도 그 전에 안내가 떴다. `refreshOnce`·quotas·렌더 실패는 key `ui`가 아니라 기존 오류 토스트다.
  - 위쪽 막대에 `UI 재시작` 버튼이 없다.
  - 설계 작성(가짜 IndexedDB): 글·이미지 첨부 → 바로 다른 채팅 → 돌아오면 같은 글·첨부(미리보기 포함)이고, 되돌린 첨부를 지우고 보낼 수 있다. 새로 시작한 `design.js`(다시 열기와 같음)에서도 같다. 늦게 끝난 읽기가 새 채팅이나 새 입력을 덮지 않는다. 첫 전송 수용 → key `0`이 지워지고 전송 뒤 더 쓴 글은 실제 id key에 남는다. 기존 채팅 전송 수용 → 남은 작성값만 남는다. 기존 채팅과 새 대화 각각 전송 중 다른 채팅으로 이동 → 수용 → 복귀하면 보낸 글·첨부가 남아 있지 않고(새 대화는 key `0` 없음, 실제 id key에 남은 것만), 이동 뒤 그 채팅의 저장값이 보낸 것과 다르면 그대로 남는다. 수정 중 글은 저장하지 않고 수정 닫기 뒤 남은 글은 저장한다. IndexedDB가 없거나 쓰기가 실패해도 화면 작성값과 전송은 그대로이고 토스트가 없다.
- G-180의 `console_toast_test.mjs`에서 UI 재시작 버튼 단언을 새 동작에 맞추고, 위의 기존 테스트(`TestUIRestartKeepsNoticeAndReloads`, `console_toggle_place_test.go:67`, `console_tidy_test.go`의 header 문자열 등)를 고친다. 문자열 검사만으로 이벤트 검증을 대신하지 않는다.
- `17-11-console.md`의 결정 12(UI는 스스로 교체한다. 부모 감독은 여전히 없다), 17.11-1 `UI 재시작`, 17.11-5 snapshot `engine` 필드와 `17-24-console-layout.md`의 위쪽 막대를 0절에 맞춘다.

brief — 왜: 운영자가 재빌드·재시작을 콘솔에서 알 수 없고, UI는 사람이 눌러야 바뀌며, 설계 채팅에 쓰던 것이 이동·다시 열기에 사라진다. 무엇을: 상태 토스트, UI 자기 교체와 안전한 다시 열기, 채팅별 작성 보존. 어떻게: snapshot에 `rebuild`와 보강한 `next_ready`를 내고, UI 프로세스의 교체 판정과 콘솔 토스트·IndexedDB 저장을 실제 JS 실행 테스트로 확인한다.

## 3. 이 Goal 밖

- 엔진 재시작 이유(교체·crash·halt) 기록과 표시.
- 부모 코드 변경으로 `theora run` 재시작이 필요한 상태, 로컬 main 멈춤, 리빌드 꺼짐·건너뜀의 콘솔 표시.
- 이전 바이너리로 돌아간 뒤 `runtime/next`가 실패한 바이너리를 가리키는 문제 자체(이 Goal은 UI 교체만 막는다).
- `.theora/runtime`에 쌓인 빌드 바이너리 정리.
