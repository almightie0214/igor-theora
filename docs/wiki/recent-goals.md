---
description: 이 위키에 반영한 최근 Goal들이 무엇을 바꿨는지, 어느 코드와 페이지에서 확인하는지 한눈에 보는 표
---

# 최근 Goal 결과 표

각 줄은 `docs/design/<goal>.md`의 결과를 현재 코드 위치로 연결한다. 모든 Goal의 구현이 같은 깊이로 확인된 것은 아니므로 "확인한 코드"가 비어 있거나 설계 문서에만 의존한 항목은 해당 페이지에 그 사실이 적혀 있다. 시간순 연대기가 아니라 현재 상태의 안내다.

| Goal | 현재 결과 | 확인한 코드 | 자세히 |
| --- | --- | --- | --- |
| `simplify-exec-control` (`drop-old-commands`, `selection-only`, `drop-contract`, `drop-run-columns`, `goal-review`) | 실행 의도는 저장된 실행 선택(start/stop/restart·자동시작·우선순위) 하나다. 실행 계약 번호·활성화·백업, 옛 mode·target, `--until`·`--now`·Telegram `/halt`·`runtime/halt`, 공유 UI 계약 검사가 사라졌고 `run_control`은 세 열과 행 하나다. 비교 Goal만 전용 시작·종료로 선택된다 | `core/store/execution.go`, `execution_schema.go`, `goal_stop.go`, `core/engine/execution.go`, `run_control.go`, `cmd/theora/child_start.go`, `run_control.go`, `console_execution_view.go`, `console_api.go` | [[exec-control-selection]], [[engine-process]], [[storage-sqlite]] |
| `no-preempt` (`vacant-slots`) | 우선순위·병렬 수 감소가 실행 중 Task를 멈추지 않는다. 우선순위는 다음 빈자리의 후보 순서에만 쓰고 점유가 한도 이상이면 새 시작만 기다린다. 선점 계산·취소 hook이 제거되었고 사용자 정지·안전 교체는 그대로다 | `core/engine/scheduler.go`(`admit`, `ready`, `designSelection`), `execution.go`, `run_control.go`, `compare.go`(`startCandidates`), `core/graph/priority.go` | [[task-lifecycle]] |
| `simplify-landing` (`drop-pr-publish`, `drop-pr-merge`, `local-origin`, `goal-review`) | main에 들어가는 길이 merge 잠금 아래 fetch → upstream non-force push 하나다. PR 착륙·`project.landing`·엔진 소유 `refs/theora/<branch>` 게시·`local_main_diverged`가 없다. upstream이 없으면 엔진이 `.theora/origin.git`과 `theora-local`을 만들고, hosting은 `GitHubRepo`가 성공할 때만 켠다(아니면 `not_github`) | `core/gitops/local_origin.go`(`AttachLocalOrigin`), `push.go`(`PushCommit`), `cmd/theora/command_git.go`(`ensureUpstream`), `run.go`(`hostingEnabled`, `errRunUpstreamIncomplete`), `core/engine/goal_branch.go`(`publishMain`) | [[git-and-publishing]], [[first-run-and-hosting]] |
| `chat-table-read` (`wide-answer`) | 대화 답 열이 사진 옆 남은 폭을 모두 쓰고(824px 상한·85%/95% 답 열 제한 제거) 답 말풍선 안 Markdown 표 본문 셀은 줄바꿈한다. 다른 표와 공통 표 틀은 그대로다. 실제 화면 확인은 설계상 착륙 뒤 몫이다 | `cmd/theora/console/console.css.d/38-design.css` | [[console-chat-thread]] |
| `answer-spacing` (`bubble-gap`) | 답 말풍선(`.design-bubble.theirs`)만 바깥 오른쪽 여백을 689px 이상 24px·미만 8px 둔다(왼쪽·안쪽 padding·답 열 폭 유지). 본문 말단 margin은 본문/메타 경계에서 0으로 정리하고 메타 앞 4px을 두어 시각 줄을 당긴다. 터치 44×44와 표 줄바꿈은 그대로다. 실제 화면 확인(A01~A04)은 설계상 착륙 뒤 몫이다 | `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md` §20.9, `docs/core/ui-design-standard.md` | [[console-chat-thread]] |
| `chat-bubbles` (`queue-hold`, `chat-preview`, `list-rows`, `bubble-thread`, `queue-actions`, `send-retry`, `compose-line`, `phone-panel`, `goal-review`) | 설계 대화가 텔레그램식 말풍선(내 글 오른쪽·답 왼쪽, 카드는 답 아래), 아이콘 상태, 대기 글 버튼(끼어들기 토글·수정·취소), 요청별 보내기 기록, `[+][입력·모델][보내기]` 입력 줄과 휴대폰 모델 패널, 미리보기 두 줄 목록 행이 되었다. 중지는 그 답만 멈춘다 | `design.js.d/00-templates.js`, `10-compose.js`, `26-files.js`, `30-send.js`, `24-models.js`, `38-design.css`, `core/store/design_delivery.go`, `design_stops.go`, `design_chats.go`, `cmd/theora/console_design.go` | [[console-chat-thread]], [[console-chat-composer]], [[design-chat]] |
| `chat-work-line` (`work-line`) | 설계 대화의 작업 기록은 답 말풍선 앞의 테두리 없는 한 줄(글 뒤 펼침 화살표)이 되었고, 응답 중 답 후보는 그 줄의 다음 형제다. `다른 프로젝트로 보내기`는 답 말풍선 시각 줄(`data-fold-keep`) 왼쪽의 `forward` 아이콘 버튼이며 메뉴와 함께 메타가 접혀도 남는다 | `design.js.d/00-templates.js`, `20-progress.js`, `22-stream.js`, `views.js.d/04-icons.js`, `console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs` | [[console-chat-thread]] |
| `console-trim` (`start-unblocks`, `board-trim`, `compose-row`, `goal-review`) | 막힌 Task는 `restart` 실행 동작 하나(`다시 시작`)로 막힘을 풀고 시작한다. 보드 동작 열은 68px·비저장, 정밀 포인터 본문 오른쪽 여백 4px. 대화 모델 버튼은 `모델 · 강도`, 추론 슬라이더는 모델 선택창 안 | `core/store/execution.go`, `console_execution.go`, `16-board.js`, `04-execution.js`, `table.js`, `30-models.css`, `24-models.js` | [[console-board-and-detail]], [[console-chat-composer]] |
| `thin-window-icons` (`thin-icons`) | 창 버튼 4종과 `panel` 아이콘만 `stroke-width` 1.5, 창 닫기는 전용 `close` 아이콘 | `views.js.d/04-icons.js` | [[console-ui]] |
| `project-wiki` (`librarian-role`, `wiki-commit`, `wiki-run`, `wiki-publish`, `wiki-read`, `goal-review`) | `docs/wiki/` 위키를 사서 역할이 Goal done마다 갱신하고 엔진이 `Wiki` commit으로 게시, 다섯 역할이 목차를 읽는다 | `core/agent/wiki.go`, `core/engine/wiki.go`, `wiki_publish.go`, `core/gitops/wiki.go`, `roles/librarian/` | [[project-wiki]] |
| `lang-touches` (`lang-touch-rule`) | 번역 문구를 바꾸는 Task는 `core/lang/` 폴더 전체가 아니라 영역 파일만 touches에 적는다 | `roles/designer/theora.md` | [[config-and-home]] |
| `budget-removal-rule` (`removal-scope`) | 일반 Task의 상한 수정 금지는 유지하고, 사용자가 예산 체계 폐지를 명시적으로 요청한 Goal에서만 설계자가 `theora.budget.json` 삭제와 소비·강제 경로 제거를 함께 설계할 수 있다. 제출 점검·gate·독립 검토는 그대로이고 예산 파일·실행 코드는 바뀌지 않았다 | `roles/designer/theora.md`, `docs/core/design/03-budgets.md` §3.1, `docs/core/OPERATOR-BRIEF.md`, `core/agent/contract_role_files_test.go` | [[gate-and-quality-rules]] |
| `detail-head-line` (`context-buttons`) | Task 상세의 버튼 줄이 맥락 줄 오른쪽 끝으로 합쳐졌다 | `console.css.d/14-detail.css` | [[console-board-and-detail]] |
| `compare-ab` (`arm-plan`, `arm-apply`, `grade-run`, `compare-report`, `goal-review`) | arm이 구현 모델 외에 리뷰어·뺄 도구·계약 폴더를 정하고 고정 심판이 채점하며 보고서가 쌍 비교를 보인다 | `cmd/theora/compare.go`, `core/engine/compare.go`, `grade.go`, `compare_projection.go` | [[compare-ab]] |
| `served-model` (`served-record`) | 응답 본문의 모델명을 `Response.Served`에 모으고 요청과 다르면 로그에 보인다 | `core/claude/decode.go`, `core/codex` 디코더, 콘솔 로그 §18.6 | [[providers-and-accounts]] |
| `switch-keep-stages` (`keep-stages`) | 바이너리 교체가 진행 중인 capture·gate·review·merge를 끊지 않고 구현 중인 attempt는 `held`로 멈춘다 | `core/engine/rebuild.go`, `cmd/theora/engine_host.go`, `engine_host_replace.go` | [[engine-process]] |
| `task-mcp` (`task-mcp-run`) | implementer·reviewer run도 `{worktree}`가 있는 command MCP 서버의 읽기 도구를 쓴다 | `core/agent/mcp.go`, `core/engine/mcp.go` | [[mcp-and-landing-check]] |
| `check-mcp` (`check-mcp-run`) | checker가 브라우저 조작 MCP로 임시 serve를 조작하고 이미지 증거를 look과 같은 이름으로 다룬다 | `core/agent/mcp.go`, `look.go`, `check.go`, `core/engine/check*.go` | [[mcp-and-landing-check]] |
| `judge-choice` (`judge-card`, `judge-chat`, `goal-review`) | 판정을 Jev·로컬 서버·채팅 모델 중에서 고르고 기능별 제한과 401 정지 규칙을 따른다 | `core/config/judge.go`, `cmd/theora/judge.go`, `console_judge.go`, `core/codex/judge.go` | [[judge-service]] |
| `handover-autosend` (`auto-tell`) | 넘김 대화의 비서가 `theora task tell`로 Maestro에게 바로 지시를 보내고 짧은 보고만 알린다 | `core/store/assistant.go`, `core/engine/maestro_tell.go`, `cmd/theora/telegram_assistant.go` | [[design-chat]] |
| `round-cache-pause-wait` (`pause-wait`) | `RoundCache/paused` 테스트가 캐시 worker 종료가 아니라 Task가 `paused`로 저장되는 것을 tick 신호로 기다린 뒤 엔진을 끈다. 제품 코드 변경 없음 | `core/engine/contract_cache_refresh_test.go` | [[gate-and-quality-rules]] |
| `priority-handle-drag` (`handle-drag`) | 순서 이동 손잡이를 마우스로 잡아도 행 본문과 같은 드래그 경로를 탄다 | `console.js.d/44-drag.js` | [[console-board-and-detail]] |
| `priority-over-detail` (`priority-takes-panel`) | Task 상세가 열린 채 `우선순위`를 누르면 상세가 닫히고 패널이 열린다. 보임 판정은 `priorityPanelShown()` 하나이고 버튼 눌림은 패널이 실제로 보일 때만 켜진다 | `console.js.d/30-goal-board.js`, `38-project-panel.js`, `50-detail.js`, `28-board.js` | [[console-board-and-detail]] |
| `first-run-setup` (`git-guide`, `roles-empty`, `branch-choice`, `goal-review`) | Git 설치 안내와 재탐색, 빈 역할 기본값과 "처음 설정" 안내, 통합 브랜치 선택 | `core/gitops/repo.go`, `core/config/config.go`, `console_snapshot.go` | [[first-run-and-hosting]] |
| `gh-default` (`gh-rules`, `gh-guide`, `goal-review`) | GitHub 작업은 gh 하나, 없으면 설치·로그인 안내와 다시 확인, 비서 기본 규칙에 gh 끝 명령 allow | `core/gitops/hosting.go`, `cmd/theora/run.go`, `core/config/assistant.go` | [[first-run-and-hosting]] |
| `assistant-name` (`name-display`) | 대화 상대 이름을 설정 `assistant.name`으로, 없으면 `Theora`로 부른다 | `core/config/assistant.go`, `core/engine/contract_assistant_test.go` | [[design-chat]] |
| `screen-terms` (`terms-display`) | 사람에게 보이는 글에서 역할은 화면 역할명, 채팅은 대화로 부른다. 화면 경계(Telegram `/status`, 받은편지함 조율자 행, 정지·한도 알림, 로그 요약, 보고자·검토 실패 안내, 넘김 대화, retro 카드 상담)와 agent의 `# Language` 용어 줄이 대상이고 저장 글·식별자는 원문 | `cmd/theora/telegram_status.go`의 `consoleRoleName`, `console_log_summary.go`, `console_snapshot.go`, `handover_chat.go`, `core/agent/loop.go`의 `languageSection`, `views.js.d/08-assistant-turn.js`의 `retroCardText` | [[screen-terms]] |
| `review-terms` (`review-display`) | 화면의 활동어 "리뷰"를 "검토"로 통일했다. 새 설계 검토 턴·답·안내는 `설계 검토 …`로 저장하고 콘솔은 옛 `설계 리뷰 …` 머리도 읽는다. 단계 이름과 새 goal-review Task 제목은 `Goal 최종 검토`. 열린 Task의 옛 제목 전환은 운영자 몫 | `core/engine/design_review.go`, `design_review_answer.go`, `designer_continue.go`, `core/store/tasks.go`, `design.js.d/00-templates.js`의 `reviewText`, `views.js.d/12-names.js`, `core/lang/` | [[screen-terms]] |

## 읽을 때 주의

- `console-trim`의 `compose-row`가 만든 "설정 줄 한 줄" 규칙은 `chat-bubbles`의 `compose-line`이 설정 줄을 없애면서 대체되었다 ([[console-chat-composer]]).
- `chat-bubbles`의 실제 브라우저 화면 검수와 실기기 확인은 설계상 착륙 뒤 운영자·사용자 몫이다. 이 위키는 그 결과를 확인하지 못했다.
- README의 일부 서술(역할 기본값 등)은 이 표의 Goal들보다 오래됐을 수 있다. 코드와 DESIGN이 맞다 ([[config-and-home]]).
- `simplify-landing`의 착륙 뒤 운영 관찰(빈 저장소 add, 기존 로컬 모드 프로젝트의 재참가, GitHub 프로젝트의 hosting·issue 사본, 콘솔 gh 단계 문구)과 `chat-table-read`의 W01~W04, `answer-spacing`의 A01~A04 화면 확인은 설계상 운영자·착륙 확인의 몫이다. 이 위키는 그 결과를 확인하지 못했다.
- `simplify-exec-control`의 착륙 뒤 운영 관찰(UI 재시작 시점, 두 프로젝트의 콘솔 실행 조작 검수, `theora status` 첫 줄)도 운영자 몫이며 이 위키는 결과를 확인하지 못했다.
- 리뷰에서 나온 교훈은 [[review-lessons]]에 있다.
