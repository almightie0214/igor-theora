---
description: CLI provider turn이 에이전트 루프·엔진과 만나는 경계 — 작업 폴더 기본값과 읽기 전용 역할의 run 임시 worktree, 측정이 아닌 응답(Agent), agy 대상의 창 판정 제외, 진행 기록, 설계자 노출 상태, lane 제외
---

# CLI 대상의 루프와 작업 폴더

구독 CLI provider([[구독-CLI-provider]])는 요청 하나가 바이너리 turn 하나다. 루프와 엔진은 어느 사슬 대상이 CLI일지 미리 모르므로, CLI일 수 있는 모든 요청에 같은 맥락을 싣고, CLI 응답에서만 달라지는 곳(측정·cache 관측)을 한 규칙으로 맞춘다. 이 페이지는 그 경계를 설명한다. 바이너리 안의 읽기·쓰기·명령은 Theora가 판정하거나 막지 않는다(사용자 결정). 여기 적은 경계는 보안 경계가 아니라 "바이너리가 기본으로 쓰는 위치를 착륙 경로 밖으로 두는 것"과 "Theora 도구의 약속을 지키는 것"이다.

## 루프: CLI 맥락과 진행 기록

`core/agent/design_stream.go`의 `loop.cliContext`가 `codex.CLIContext`를 만들어 본 요청·compaction checkpoint 요청(`compaction_run.go`)·Task 입력 요청(`task_input.go`)에 싣는다. HTTP client는 이 값을 쓰지 않는다.

- **작업 폴더 `Dir`.** `Spec.CLIDir`(엔진이 준 판)이 있으면 그것이다. 없으면 도구 목록에 Theora 쓰기 도구 `write_file`이 있는 역할(구현자·checker·librarian·설계자)은 그 도구가 쓰는 곳 `Spec.Worktree`(`Assistant`가 있는 run은 `Assistant.ProjectDir`)이고, 쓰기 도구가 없는 역할은 빈 `Spec.TempDir`이다. `Spec.Worktree`는 역할의 쓰기 영역이 아니라 Theora 도구의 경계이기 때문이다(`retro`의 `curate` 단계는 사용자 checkout을 `Worktree`로 가지지만 저장소를 읽지 않는다). 그래서 기본은 안전한 쪽이고, 저장소를 읽어야 하는 읽기 전용 역할에는 엔진이 판을 명시한다(아래).
- **`Paths`·`IdleTimeout`.** `{tmp}`·`{assets}`·`{tools}`의 실제 경로와 `Spec.RunIdleTimeout`(`tools.run_idle_timeout`)이다.
- **진행 기록 `Tool`.** 바이너리 도구가 시작·끝날 때 콜백 `loop.cliTool`이 `tool_call` event(`{"type":"cli_tool_call", call_id, name, arguments}`)와 `tool_result` event(`{"type":"cli_tool_output", call_id, output}`, 출력은 `clipOutput` 64 KiB)를 남긴다. 그래서 run 로그에 바이너리 도구 호출이 실시간으로 보인다. `Request.Observer`(HTTP stream 미리보기)는 쓰지 않는다. observer 유무가 HTTP decoder의 진행 파싱을 바꾸기 때문이고, 설계자 본 요청에만 붙는 지금 규칙을 그대로 둔다 → [[Goal-설계-대화]]. `tool_result`의 type이 `function_call_output`이 아니라서 요청 재구성(`EventItems`·`AssembleRequests`)은 이 기록을 대화로 읽지 않는다.
- **끝 답의 호출 검증.** `loop.executeCall`이 `responseToolAllowed`로, 직전 응답이 `Agent`이면 `codex.CLIToolAllowed`가 거절하는 이름(바이너리 대체 여섯 도구와 `delegate`; `run`은 submit에 인용할 검사용으로 허용 → [[검사-증거-실행-기록#구독 CLI 구현자]])을 `unknown tool`로 돌려준다. 나머지는 기존 `executeCall` 경로(기록·인자 검증·종료·안내)다 → [[에이전트-루프]].

## 측정이 아닌 응답

원인은 응답 usage가 늘 "보낸 요청 하나의 크기"이고 그래서 대화 크기 비율(`CharsPerToken`)을 실측 응답에서만 얻는다는 가정이다. 바이너리 turn의 usage는 바이너리 안 여러 요청의 합이라 Theora 대화 크기의 측정이 아니다. 응답이 `Response.Agent`로 이를 알리고, usage를 측정으로 쓰는 곳이 같은 규칙을 쓴다.

- **창 측정.** `Conversation.MeasureInput(req, resp)`(`core/agent/types.go`)는 `resp.Agent`이면 usage로 비율을 갱신하지 않는다. 대화에 비율이 아직 없으면(`CharsPerToken <= 0`) `AgentDefaultCharsPerToken`(1.3)을 둔다. 이 값은 운영 측정 최저 중앙값(claude-opus-5-5 1.36, 552건, 2026-11-19 이후)보다 낮게 잡은 보수 비율이고, 상수 옆 주석에 그 근거가 있다. 모델 이름별 표나 설정 키는 없다. 대화에 이미 `Prior`나 이전 non-agent 응답에서 온 비율이 있으면 agent 응답은 그 값을 바꾸지 않고, 첫 실측 응답이 오면 실측 비율로 바뀐다.

  비율을 1(문자 하나 = 토큰 하나)로 두던 때는 실제보다 1.4~2.5배 크게 재서, 약 35만 자 Goal review 패킷이 `requestWindow`(`core/agent/compaction_run.go`, `입력 글자/(비율×compaction_percent)+고정 프롬프트`)에서 약 52만 토큰 창을 넘겼다. 근거 없는 1 대신 실측에 가까운 값을 쓰는 것이 이 상수의 이유이며, agent 응답의 누적 `Usage.Input`은 여전히 비율·창 계산에 쓰지 않는다. 기본 비율 덕에 바이너리 turn만 거친 대화도 요청마다 `NeedsWindow`가 있어, 사슬이 작은 창의 HTTP 대상이나 `claudecode` 대상으로 가면 기존 `ErrWindowTooSmall` → compaction 경로로 먼저 줄인다. 반면 `agy` 대상은 스스로 창을 관리하므로 Theora 창 판정·compaction을 하지 않고 요청을 그대로 보내며(`cmd/theora/account_switch.go`), 설계 대화의 이어가기 판정(`ContinuationFits`)만 예외로 1.3 비율과 설정 창을 쓴다 → [[CLI-대상의-루프와-작업-폴더#agy에는 창을 맡긴다]]. HTTP만 쓰는 대화의 첫 요청은 바뀌지 않는다(비율이 없으면 재지 않는다).
- **같은 함수를 live 루프와 복원이 쓴다.** 루프(`loop.complete`)와 run 복원(`core/engine/conversation_events.go`의 `conversationFromEvents`)이 모두 이 함수로 응답을 받는다. `Agent`가 `model_response` payload에 저장되므로 복원도 같은 값을 본다. 비율은 `Conversation`에 있어 다음 round·설계 대화 턴(`Prior`)과 복원이 같은 값을 받는다.
- **다음 요청 입력 측정.** `loop.lastInput`·`Result.Last.Input`은 `Agent` 응답이면 0이다.
- **cache 관측.** `cacheNext`는 `Agent` 응답 뒤 비교 기준을 두지 않고 `judge`는 `Agent` 응답을 판정하지 않는다(`core/agent/cache_observation.go`) → [[캐시-유지-갱신]].
- Usage 합계·`model_response` 기록·`usage` 행은 그대로 남는다.

## agy에는 창을 맡긴다

원인은 "CLI 응답의 대화 크기를 Theora가 1.3자/토큰으로 추정해도 agy 안의 실제 창과 맞는다"는 가정이었다. 운영에서 Goal review가 agy로 돌 때 이 추정이 실제보다 두 배 이상 커서(설계 자료의 2026-11-25 실측: 실제 약 2.83자/토큰, 실제 약 23만 토큰인 대화를 Theora는 약 49만으로 봄) 설정 창 512K의 compaction 시작선을 넘었고, 아직 읽지 않은 diff인 보호분이 목표선을 넘어 `compaction_failed`가 났다. 같은 실측에서 agy 자신은 약 52만 토큰을 넘기자 스스로 checkpoint(자체 compaction)를 돌려 거부 없이 이어서 응답했다. 이 수치는 설계 자료의 측정이며 이 위키를 쓰며 다시 재지 않았다. 그래서 agy 안의 context 관리는 agy에 맡기고 Theora는 원본(events)과 결과(submit·판정)만 쥔다.

- **판정 한 곳.** `cmd/theora/account_switch.go`의 `windowTooSmall(sent, needs)`가 `fileProvider.Complete`의 고른 대상마다 부른다. `sent.Provider != "agy"`일 때만 `ContextTokens`와 `NeedsWindow`를 비교하므로 agy 대상은 요청 크기와 무관하게 보낸다. `ErrWindowTooSmall`을 만들고 루프가 `compactToWindow`로 받는(`core/agent/loop.go`) 경로는 이 판정 하나다. agy가 quota 등으로 건너뛰어져 사슬의 codex 같은 API 대상으로 넘어가면 그 대상의 창으로 판정한다(`cmd/theora/agy_quota_fallback_contract_test.go`의 `checkAgyWindowOutsourced`: agy는 창을 넘는 요청을 그대로 보내고, quota 건너뛰기 뒤 codex 872000은 `ErrWindowTooSmall`).
- **claudecode는 그대로다.** claudecode는 세션을 놓치면 전체를 user 메시지 하나로 다시 보내 스스로 줄일 수 없고 agy처럼 측정하지도 않았다. 같은 방식으로 측정한 뒤에 옮길 후속이다.
- **한 메시지 분할은 그대로다.** 메시지 하나가 약 20만 자를 넘으면 agy가 뒤를 자르므로 Theora가 보내는 쪽에서 나누는 규칙(`acpPrompt`)은 창 판정과 별개다 → [[구독-CLI-provider#agy의 긴 메시지 나누기]].
- **설계 대화의 이어가기 판정은 예외다.** `core/agent/continuation.go`의 `ContinuationFits`는 agy에도 1.3 비율과 설정 창으로 추정한다. 넘으면 실패가 아니라 새 대화(checkpoint)로 전환하는 설계 대화 크기의 상한이기 때문이다. 설계 packet 예산(`designTextBudget`·`designContext`)도 agy의 `context_tokens`를 그대로 쓴다. 이것은 첫 패킷의 내용 선택이지 실패 판정이 아니다.
- **받아들이는 비용.** agy가 줄인 내용은 Theora events에 남지 않는다. 원본은 events에 다 있고 agy는 `diff`와 자기 읽기 도구로 원문을 다시 읽을 수 있다(CLI에서 Theora `read_file`은 막혀 있다). 실측에서 agy 요약은 손실이 컸고(약 53.9만 → 1.9만 토큰) 자체 compaction에 약 286초가 걸렸다. 무출력 상한(`run_idle_timeout`, 기본 30분 → [[구독-CLI-provider]])이 그보다 크므로 통과하며, 이 상한을 5분 아래로 낮추면 안 된다.
- **사슬 중간 전환.** agy run 도중 API 대상으로 넘어가면 Theora가 줄이지 않은 대화를 그 대상 창으로 다시 판정하므로 Theora compaction이 돌고 `compaction_failed`가 날 수도 있다. API 대상은 스스로 줄이지 않으므로 의도한 동작이다.
- **Goal review 사전 검사.** 사슬에 API 대상이 하나라도 있으면 첫 대상이 agy여도 `checkGoalSpecSize`가 그 최소 창으로 미리 검사한다 → [[Goal-review-입력과-재시작#모델을 부르기 전에 압축이 성립하는지 본다]].

## 읽기 전용 역할의 작업 폴더

검토자·cause·advisor 등은 Theora에서 쓰기 도구가 없는 것으로 읽기 전용이 지켜진다. 바이너리는 자기 도구로 쓸 수 있고(agy는 workspace 안 쓰기를 묻지 않고 `plan` 모드도 다음 메시지에 실행했다는 실측이 있다) 그것을 막지 않는다. 그대로 두면 Task 리뷰 바이너리의 쓰기가 round gate와 다음 capture에, cause의 쓰기가 같은 후보에, advisor의 쓰기가 동시에 일하는 구현자 파일에, 설계 검토의 쓰기가 사용자 checkout에 리뷰 없이 닿는다. 브라우저로 serve한 검토는 제출 때 `guardReviewTree`가 Theora 쪽 worktree가 후보와 같은지 보고 다르면 `tool_denied`로 끝내는데, 출처를 가리지 않는 이 검사가 바이너리 쓰기로 run을 실패시키므로 "일회용 worktree라 재사용해도 된다"는 예외도 두지 않는다 → [[브라우저-도구#검토 run 뒤 worktree 검사]].

그래서 `core/engine/run_temp.go`의 `prepareCLIWorkDir`가 프로젝트 임시 폴더 아래에 run 임시 detached worktree `run-<id>-cli`를 만들어 `Spec.CLIDir`에 둔다. 조건은 `cliChain`(그 run 사슬의 주 대상과 `Fallback`에 `config.CLIProviders` 대상이 하나라도 있음)이고, 사슬에 CLI가 없으면 아무것도 만들지 않는다. Theora 도구(`diff`·`read_output` 등)는 지금처럼 `Spec.Worktree`를 쓰며, `guardReviewTree`·브라우저 serve 검사도 그대로 Theora 쪽 worktree를 본다. worktree는 `runCLIReadOnly`(또는 advisor는 `prepareAdvisorCLI`)가 run이 끝날 때 지운다. 엔진 시작 때 남은 `-cli`·`-gate-base` 임시 worktree는 `resetRunTemp`가 git 경로로 지운다.

| 역할 | CLI 작업 폴더의 판 | 호출 위치 |
| --- | --- | --- |
| Task 리뷰 | 후보 commit | `core/engine/stages.go` |
| Goal review | 그 run worktree를 만든 `head` commit | `core/engine/goal_review.go` |
| 비교 채점 | 후보 commit | `core/engine/grade.go` |
| 설계 검토 | 사용자 checkout HEAD commit(`Git.Local`로 `rev-parse`) | `core/engine/design_review.go` |
| cause | 제출 시점 tree의 snapshot commit(parent는 attempt base) | `core/engine/cause_check.go` |
| advisor | 요청 시점 구현자 worktree 내용(`SubmitTree`)의 snapshot commit | `core/engine/advisor_packet.go` |
| retro의 `retro` 단계 | attempt base commit | `core/engine/retro.go` |
| retro의 `curate` 단계 | 빈 run 임시 폴더(기본값, 저장소를 읽지 않음) | — |
| 구현자·checker·librarian·설계자 | 기본값(쓰기 도구가 쓰는 곳, 설계자는 프로젝트 checkout) | — |

- snapshot commit은 `gitops.Repo.SnapshotCommit`(`core/gitops/submit_tree.go`)이 ref·index 없이 `commit-tree`로 만든다. cause는 아직 capture하지 않은 제출 시점 tree를, advisor는 구현자가 계속 일하는 동안의 요청 시점 내용을 얼려서 쓴다. advisor는 요청 id를 돌려주기 전에 얼린다.
- run 임시 detached worktree의 이름은 `run-<id>-gate-base`와 `run-<id>-cli`만 허용된다(`core/gitops/detached.go`의 `detachedPath`).
- 설계 검토에서 사용자 checkout HEAD를 일반 조회 API(`WorktreeHead`)로 읽으면 실제 Git이 거절한다. 그 API는 `.theora/worktrees` 전용이어서 `design_review.go`가 `Local`로 읽는다. 공용 준비 함수는 빈 commit이면 암묵적으로 조회하지 않고 오류를 낸다(교훈).
- 바이너리가 절대 경로로 원래 worktree나 다른 곳에 쓰는 것은 막지 않는다. 이것은 사용자 결정이다.

## lane 제외

lane(`delegate`)은 같은 worktree를 나눠 쓰며 경로 소유를 Theora 쓰기 도구의 잠금(`Spec.Locked`)으로만 지킨다. CLI turn의 쓰기는 그 잠금을 지나지 않으므로 둘을 함께 두지 않는다(`core/engine/lanes.go`).

- `bindLanes`는 부모 run의 구현자 사슬에 CLI 대상이 있으면 `Delegate`·`Join`·`Close`·`Locked`를 묶지 않는다. 도구 목록에서 빠지므로 JSON으로 불러도 `unknown tool`이다.
- `delegate`는 lane을 열 때 설정을 다시 읽고(`modelSettings`) 지금 구현자 사슬이나 attempt 모델에 CLI 대상이 있으면 lane을 열지 않고 `tool_error: delegate is unavailable with CLI targets in the implementer chain`을 돌려준다. 바이너리는 자기 하위 에이전트를 가진다.

## 설계자의 노출 상태

비서 행동 정책(`forward_chat`·`new_chat`·쓰기 MCP 판정)은 run이 바깥 자료에 노출됐는지(`taint`, 영속 `assistant_exposed` note)를 본다 → [[Goal-설계-대화#개인 PC 비서]]. 지금까지는 Theora 도구가 바깥 자료를 읽을 때만 바뀌었다. 바이너리 도구가 무엇을 읽었는지 Theora는 판정하지 않으므로, `Assistant`가 있는 run에서 `CLI.Tool`로 바이너리 도구 호출이 하나라도 오면 `loop.cliTool`이 기존 `taint`(`core/agent/assistant_run.go`)로 그 run을 노출로 둔다(보수적, note의 source는 그 도구 이름). 같은 턴의 Theora send 판정, 다음 턴 이어 받기, `new_chat`에 넘기는 taint가 기존 규칙대로 엄격해진다. 설계 대화 이어 받기의 노출 판정 `designCallsExposed`(`core/engine/designer_continue.go`)도 `cli_tool_call` 기록을 노출로 센다. 이것은 바이너리를 막는 것이 아니라 Theora 도구의 행동 정책 약속을 유지하는 것이다.

## 대화형 역할

설계자는 턴마다 run이고 run은 직전 실행의 대화(`Prior`)를 이어 받으므로 세션 표로 바이너리 세션도 이어진다([[구독-CLI-provider#세션 표]]). steer는 도구 경계(`chatBoundary`)에서, stop은 provider 요청 취소(바이너리 멈춤)로 반영된다. 답글 글은 끝 답의 `reply` 인자로 오고, 바이너리 진행 중에는 도구 호출 기록이 보이지만 답글 미리보기 stream은 없다.

## 테스트

`core/agent/contract_cli_loop_test.go`(맥락·측정·진행 기록, 첫 agent 응답의 기본 비율과 이어진 실측 덮어쓰기), `core/agent/contract_agent_ratio_test.go`(35만 자 패킷 + agent 응답 + 도구 결과 8개가 창 52만·`compaction_percent` 75에서 압축 없이 이어지는 것과, 비율 1이면 창 거절·`compaction_failed`로 가는 것), `core/engine/contract_cli_workdir_test.go`(역할별 작업 폴더·lane·정리), `core/engine/contract_cli_restore_test.go`(복원·설계자 이어 쓰기·노출 판정). 모두 가짜 provider와 가짜 Git을 쓰고 실제 바이너리는 쓰지 않는다.
