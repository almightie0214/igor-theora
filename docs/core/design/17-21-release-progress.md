### 17.21 release 진행 표시

> p2-goal-branch로 대체됨: [설계 정본](../../design/p2-goal-branch.md) §8. 현재 표시는 Goal 카드의 착륙 단계(sync·gate·review·merge)와 PR·issue 링크다 (헤더 release 칩 없음). status의 RELEASE는 LANDING(착륙 중·대기 Goal과 단계)으로 바뀌며 Telegram은 gate note 뒤 `land-start:<run id>`로 시작을 한 번, 닫힌 run의 `land:<run id>`로 착륙·같은 Goal fix/sync Task 추가·수정 한도·실패를 알린다 (interrupted는 보내지 않는다). 아래 release 표시 문장은 이력이다.

**관측 (2026-10-08, 첫 실제 release).** `project.release_branch: "main"`으로 처음 돈 release run 1047(PR #511, `core/p2` → `main`, Task `p2-console-fixes/console-pages`에 매달림)은 08:21에 시작해 08:33에도 reviewer 루프를 돌고 있었다 (14,209줄 diff, compaction 한 번). 그동안 사용자가 볼 수 있던 것:
1. **콘솔.** 기본 화면인 Task 보드는 `Running 0`이고 위쪽 카운터에도 release가 없다. release를 보이는 곳은 프로젝트 화면 맨 아래 카드(`releaseCard`) 하나이며 거기도 `running` 배지 한 개다: 어느 단계인지(push·gate·PR·리뷰·코멘트·병합), 얼마나 됐는지, 로그가 어디 있는지 없다. release run의 로그는 그 Task(`/task/p2-console-fixes/console-pages`)의 상세에 이미 나오지만(`/api/log`가 run 1047 `release-r1 [running]`을 준다) 그리로 가는 길이 없다. 받은편지함은 끝난 뒤의 `fix_goal`·`head_moved`·`fix_limit`·실패만 받는다 (§17.11-2. 사람이 할 일이 있을 때만이라 맞다).
2. **`theora status`.** `RELEASE` 절이 `PR #511 <url>  running  <started_at>` 한 줄이다. 단계가 없다.
3. **Telegram.** `release:<run id>`는 닫힌 release run만 보낸다 (§17.11-4). 시작은 알리지 않고, 끝 메시지도 `PR #511 <url>  merged <commit>  <시각>`처럼 상태 표시 줄 그대로다.

그래서 사용자는 GitHub에서 PR이 열린 것을 본 것 말고는 release가 돌고 있는지 알 수 없었다 (사용자: "github에 가지 않고서는 되고있는지 아닌지 알 수가 없어").

**변경.** 엔진이 release의 단계 경계를 run의 event로 남기고, 콘솔은 모든 화면의 위쪽 막대에 release 칩을 보이며, 프로젝트 화면의 카드는 단계 표로 바꾼다. Telegram은 시작을 한 번 알리고 끝 메시지를 결과별 문장으로 바꾼다. `theora status`의 줄에 단계를 더한다. store schema·release 절차(§17.9의 0~7)·결과 JSON은 바꾸지 않는다.

#### 17.21-1 단계 event (`core/engine`)

release run은 각 단계를 시작하기 직전에 같은 run에 `note` event `{"release_step":"<step>"}`를 남긴다 (`AppendEvent`. 실패하면 그 오류가 release run의 오류다). 단계와 위치(§17.9 절차 번호):

| step | 위치 |
| --- | --- |
| `push` | 0의 `releasePublish` 직전 (push·fetch·조상 검사) |
| `gate` | 1의 `releaseGate` 직전 (`nothing_to_release`면 여기 오지 않는다) |
| `pr` | 2의 `releasePR` 직전 |
| `review` | 3의 `releaseReview` 안, gate가 통과했을 때 reviewer 루프 직전 (gate 실패면 review가 없으므로 남지 않는다) |
| `comment` | 5의 `CommentPR` 직전 (`releaseFinish` 처음. 6의 fix Goal 등록도 이 단계다) |
| `merge` | 7의 `releaseMerge` 처음 (`pass`일 때만) |

note는 실제로 시작한 단계만 기록한다. 다른 note 읽기(`reset.go`·`restart_order.go`·`merge_answer.go`·브리핑 로그)는 모르는 키를 무시하므로 바뀌지 않는다.

#### 17.21-2 콘솔 snapshot의 `release`

`consoleRelease`(`cmd/theora/console_snapshot.go`)가 지금 행(`run`·`pr`·`url`·`state`·`detail`·`at`·`text`)에 더한다:
- `steps`: 그 run의 `release_step` note 값들 (event 순서, 중복 없음). `step`: 그중 마지막 (없으면 `""`).
- `started_at`(run의 `started_at`), `finished_at`(running이면 `null`), `goal`·`task`(run이 매달린 Task. 로그 링크용).
- `fix_status`: 결과에 `fix_goal`이 있으면 그 Goal의 `graph.GoalStatus`, 없으면 `""`.
- `state`: 지금 값(`running`·`merged`·`fix_goal`·`failed`·`head_moved`·`fix_limit`·`nothing_to_release`)에 `interrupted`를 더한다. 지금은 interrupted run이 `failure=interrupted`라 `consoleRelease`가 `state=failed`로 만든다. run status가 `interrupted`인지를 일반 failure보다 먼저 판정해 `state=interrupted`(`detail` 빈 값)로 바꾼다 (`releaseOutcome`의 문자열은 그대로 `interrupted`).
- `text`: running이면 `PR #<n> <url>  running <step>` (step이 비면 `running`). 나머지는 그대로. Telegram `/status`의 "마지막 release 한 줄"(§17.11-4)이 이 `text`라 같이 바뀐다.

steps를 읽는 함수 하나를 snapshot·`theora status`·Telegram이 같이 쓴다.

#### 17.21-3 콘솔 화면

**위쪽 막대의 release 칩 (모든 화면).** 엔진 상태(`#engine`) 앞에 칩 자리 `id="release-chip"`. 보이는 조건: `release.state`가 `running`이거나, `fix_status`가 `open`·`blocked`이거나, `finished_at`이 24시간 안이다. 그 밖(또는 `release`가 null)이면 비운다. 문구는 아래 표이며 `<n>`은 PR 번호(없으면 `#<n>` 생략), `<경과>`는 `started_at`부터 지금까지(60분 미만은 `m분`, 이상은 `h시간 m분`), `<시각>`은 `relative(finished_at)`다. 칩을 누르면 프로젝트 화면의 release 카드(`/projects#release`)로 간다. 카드는 snapshot을 받은 뒤 그려지므로, 화면을 그린 직후 `location.hash`가 `#release`이고 카드가 있으면 `scrollIntoView`한다 (처음 그릴 때 한 번. 이미 프로젝트 화면이면 칩 클릭이 바로 스크롤한다).

| state | 칩 문구 | 색 |
| --- | --- | --- |
| `running` | `Release #<n> · <단계 이름> · <경과>` | accent, 앞의 점이 깜빡임 (`prefers-reduced-motion: reduce`면 깜빡이지 않는다) |
| `fix_goal`, fix_status `open`·`blocked` | `Release #<n> · 수정 중 <fix goal id>` | accent (blocked면 warning) |
| `fix_goal`, 그 밖 | `Release #<n> · 수정 끝, 다시 release 대기 · <시각>` | 보통 |
| `merged` | `Release #<n> · <release 브랜치>에 병합됨 · <시각>` | success |
| `head_moved` | `Release #<n> · head가 바뀌어 다음 release가 다시 리뷰 · <시각>` | 보통 |
| `fix_limit` | `Release #<n> · 수정 한도 — 확인 필요 · <시각>` | warning |
| `nothing_to_release` | 칩 없음 (§17.26-1). 프로젝트 카드 문구는 `Release · 보낼 변경 없음 · <시각>` | 보통 |
| `failed` | `Release #<n> · 실패 <detail> · <시각>` | warning |
| `interrupted` | `Release #<n> · 중단됨, 엔진 재시작 때 다시 함 · <시각>` | 보통 |

단계 이름: `push` 브랜치 올리는 중, `gate` gate 검사 중, `pr` PR 준비 중, `review` 리뷰 중, `comment` 리뷰 결과 기록 중, `merge` 병합 중, `""` 시작 중. 칩은 snapshot 갱신마다 다시 그리고, running이면 경과를 위해 60초마다도 다시 그린다 (snapshot을 다시 받지 않는다).

**프로젝트 화면의 release 카드.** `releaseCard`를 바꾼다. 카드는 `id="release"`. 제목 `Release #<n>`과 `<통합 브랜치> → <release 브랜치>` (`project.branch`·`project.release_branch`), 칩과 같은 상태 문구, 그리고 단계 여섯 줄(위 단계 이름, 17.21-1 표 순서). 각 줄의 표시: `steps`에 있고 `step`이 아니면 `✓`. `step`이면 running일 때 `●`(현재), 끝났을 때 `failed`·`interrupted`면 `✕` 아니면 `✓`. `steps`에 없으면 `step`보다 앞 순서는 `—`(건너뜀), 뒤는 `○`. 그 아래 링크 둘: `PR 열기`(URL이 `^https?://`일 때, 새 탭, `noopener noreferrer`)와 `로그 보기`(`/task/<goal>/<task>`. §17.20-2가 그 Task의 상세를 열고 로그에 release run이 있다). 시작 시각(`stamp(started_at)`), 끝났으면 끝 시각, fix Goal이 있으면 `fix goal <id>`와 `fix_status` 배지. `release`가 null이면 지금처럼 카드를 그리지 않는다.

받은편지함 규칙(§17.11-2, §17.20-1), Task 보드, 상태 카운터는 바꾸지 않는다.

#### 17.21-4 `theora status`

`RELEASE` 절의 첫 줄에서 running이면 상태 칸이 `running <step>`이다 (step이 비면 `running`). 나머지 형식은 §17.9 그대로다.

#### 17.21-5 Telegram

§17.11-4의 알림 대상에 한 줄을 더하고 release 결과 메시지를 바꾼다.

| 대상 | 키 | 메시지 |
| --- | --- | --- |
| release 시작 (running release run에 `gate` note가 있음. 조상 검사에서 `nothing_to_release`로 끝나는 run은 알리지 않는다) | `release-start:<run id>` | `🚀 Release 시작 <통합 브랜치> → <release 브랜치>` + 줄바꿈 + `진행은 콘솔 위쪽 막대와 프로젝트 화면에 보입니다` |
| release 결과 (닫힌 release run. `interrupted`는 보내지 않는다: 재시작의 (b)가 새 run을 연다) | `release:<run id>` (그대로) | 아래 결과별 문장 + 줄바꿈 + PR URL (있을 때) |

결과별 문장: `merged` → `✅ Release PR #<n> <release 브랜치>에 병합 (<commit 12자>)`, `fix_goal` → `🔧 Release PR #<n> 리뷰 지적 — 수정 Goal <id> 등록, 끝나면 다시 release`, `fix_limit` → `⛔ Release PR #<n> 수정 한도(3) 도달 — 사람 확인 필요`, `head_moved` → `↻ Release PR #<n> head가 바뀌어 병합하지 않음 — 다음 release가 다시 리뷰`, `nothing_to_release` → `Release 보낼 변경 없음`, 실패 → `⚠️ Release 실패 <failure>` (PR이 있으면 뒤에 ` PR #<n>`). 연결 직후의 "기록만"(§17.11-4) 규칙은 두 키 모두에 그대로다. 브랜치 이름은 UI가 읽은 설정(`project.branch`·`project.release_branch`)이다.

#### 17.21-6 바뀌는 문장과 예산

이 절의 Task가 고친다: §17.9 "상태 표시" 문단(running의 step), §17.11-2 공통 틀의 위쪽 막대 문장(release 칩)과 프로젝트 문단(release 카드), §17.11-4 알림 표(release 두 줄). `cmd/theora`·`core/engine`의 logical lines가 §3.1 상한을 넘으면 같은 PR에서 상한을 올리고 `core/policy`의 값을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

#### 17.21-7 Task (Goal `p2-release-progress`)

절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 요청). Task 하나 **`release-progress`**. 테스트는 실제 gh·provider·Telegram 네트워크와 운영 `.theora/`를 쓰지 않는다. JS 실행 테스트(Node·브라우저)는 쓰지 않는다 (2026-10-08 사용자 결정): httptest의 API 응답과 제공되는 정적 자원의 내용으로 단언한다.

완료 조건: `TestReleaseRecordsSteps`(core/engine, 기존 release e2e fixture로: `pass` → note 순서 `push,gate,pr,review,comment,merge`. `changes_requested` → `push,gate,pr,review,comment`이고 `merge` 없음. gate 실패 → `push,gate,pr,comment`. 조상 검사로 `nothing_to_release` → `push`만), `TestConsoleReleaseProgress`(httptest `/api/snapshot`: running release run에 `push`·`gate` note → `state` running, `step` gate, `steps` [push gate], `started_at`, `finished_at` null, `goal`·`task`, `text`가 `running gate`로 끝남. 닫힌 run의 결과 `fix_goal` → `fix_status`가 그 Goal의 상태. `interrupted` run → state `interrupted`), `TestConsoleReleaseChipAssets`(제공되는 `index.html`에 `id="release-chip"` 칩 자리가 있고 `id="release"`는 없음, `views.js`의 `releaseCard`가 `id="release"`, `views.js`에 단계 이름 여섯과 `수정 중`·`병합됨`·`로그 보기`·`/task/`·`/projects#release`, `console.js`가 60초 다시 그리기와 `#release` 해시의 `scrollIntoView`를 하고 `console.css`에 `prefers-reduced-motion`), `TestStatusShowsReleaseStep`(`theora status`의 RELEASE 줄이 running이면 `running review`, note가 없으면 `running`), `TestTelegramReleaseNotices`(running run에 `gate` note → `release-start:<id>` 한 번, `push`만 있는 running run → 없음. 닫힌 run의 결과별 문장 여섯과 PR URL 줄, `interrupted` → `release:` 알림 없음). 기존 release·status·telegram 테스트 중 바뀐 문구를 단언하는 것은 새 문구에 맞춰 고친 뒤 통과.

변경 허용 경로: `core/engine/release_run.go`와 테스트 `core/engine/release_test.go`·`core/engine/release_step_test.go`(새 파일)·`core/engine/release_boundary_test.go`(`TestReleaseFetchFailure`만), `cmd/theora/console_snapshot.go`·`cmd/theora/output.go`·`cmd/theora/telegram_notices.go`, `cmd/theora/console/index.html`·`console.js`·`views.js`·`console.css`, 테스트 `cmd/theora/release_status_test.go`·`cmd/theora/release_test.go`·`cmd/theora/console_snapshot_test.go`·`cmd/theora/console_view_test.go`·`cmd/theora/telegram_notices_test.go`·`cmd/theora/telegram_status_test.go`·`cmd/theora/telegram_test.go`·`cmd/theora/console_release_test.go`(새 파일), `core/policy/**`(상한만), `docs/core/DESIGN.md`(17.21-6의 문장과 §17.21만).

- 운영 확인(Goal 뒤 운영 세션): 이 Goal이 끝나면 §17.9 (a)가 release를 시작하므로, 그 release가 도는 동안 Task 보드 위쪽 막대의 칩이 단계와 경과를 보이는지, 칩 → 프로젝트 화면 카드의 단계 표와 `로그 보기`가 release run 로그를 여는지, Telegram에 시작·결과 메시지가 오는지 본다. 근거는 `.theora/evidence/`에 남긴다.

