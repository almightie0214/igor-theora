---
description: 설정 역할과 계약 파일의 출처·조립, 모델 루프와 tool 경계, 캐시 유지, 예산·무진전 규칙을 설명한다
---

# 역할 계약과 에이전트 루프

정본은 `docs/core/design/12-roles.md`(§12)와 `docs/core/design/07-agent.md`(§7)다. 코드는 `core/agent/`(루프·tool·packet), `core/engine/`(역할 run 조립), `roles/`(계약 원문)에 있다.

## 역할 목록

설정 역할은 implementer·reviewer·curator·retro·checker·librarian 여섯이고 필수는 implementer·reviewer 둘이다 (`core/config/config.go`의 `Roles`). `cause`와 `advisor`는 별도 설정 없이 reviewer 설정으로 도는 읽기 전용 역할이고, designer는 설정 역할이 아니라 모든 대화가 쓰는 설계·PC 비서 계약이다 ([[design-chat]]). Jev 같은 판정은 역할이 아니라 `judge` 설정의 서비스다 ([[judge-service]]).

| 역할 | 하는 일 |
| --- | --- |
| implementer | Task worktree에서 구현하고 `submit`한다. `delegate`로 lane을 띄울 수 있다. 비종료 `record_decision`으로 Goal 안의 판단·경로 확장을 기록하고 `ask_reviewer`로 질문을 보내며, `save_skill`·`save_tool`로 개발 보조물 후보를 저장한다 ([[implementation-decisions]], [[agent-assets]]). |
| reviewer | 읽기 전용으로 diff를 보고 `submit_review`한다. 다음 리뷰는 이전 지적의 해결 여부부터 본다. |
| cause | submit 때 직전 지적 중 `fixed`로 보고된 것의 원인이 실제로 해결됐는지 `submit_cause`로 판정한다. |
| advisor | 구현 중 결정·질문 또는 종료한 소모 실패 source를 읽기 전용으로 판단하는 자식 run이다. 일반 구현 부모와 실패 부모의 검증은 별개다 (`roles/advisor/agent.md`, `core/engine/advisor.go`, `core/engine/attempt_advice.go`). 화면 이름은 검토자다. 실패 판단은 [[fresh-attempt]], 사람 질문과 답은 [[task-question-chat]]에 있다. |
| curator·retro | 교훈 digest 정리, 운영 회고 카드. |
| checker | 착륙 뒤 확인 ([[mcp-and-landing-check]]). |
| librarian | `docs/wiki/` 작성 ([[project-wiki]]). |

조율자(maestro)도 더 이상 역할이 아니다. 이유와 남은 이력 읽기는 아래 "없어진 조율자" 절에 있다.

보고자(briefer)는 더 이상 설정 역할이 아니다. `roles/briefer/`와 `core/briefer` 패키지는 없고, 엔진은 보고자 run을 열지 않는다. 열려 있던 `brief` run은 엔진 reset에서 `interrupted`로 닫기만 한다 (`core/engine/reset.go`가 부르는 `core/engine/brief.go`의 `resetBrief`, `contract_brief_test.go`가 이력·사용량 보존과 모델 미요청을 검사한다). 저장된 이력·사용량과 역할명 번역(`consoleRoleName`의 `briefer`·`brief`)은 남아 있다. 사람에게 상황을 짧게 알리던 일은 Telegram 브리핑과 함께 없어졌고 지금의 알림은 [[push-notifications]]와 콘솔 받은편지함이다 (DESIGN §12.5).

## 없어진 조율자 (remove-coordinator)

설계 `docs/design/remove-coordinator.md`의 결과다. 막힌 Task를 따로 읽고 재시도·Goal 종료·답글·사람 넘김을 고르던 조율자 run은 더 이상 열리지 않는다. 판단·질문·실패 처리는 구현 중 advisor, Task 대화, 새 attempt 흐름이 맡는다 ([[fresh-attempt]], [[task-question-chat]]). 조율자를 대신하는 새 역할·큐·감시자·설정은 만들지 않았다.

- **코드가 없다.** `roles/maestro/`, `core/engine`의 조율자 시작·packet·tell·action 파일, `core/store`의 현재 알림·trigger·조율 횟수 API, `core/agent`의 전용 schema·dispatch는 지워졌다. `startAncillary`는 retro·check·grade·wiki만 시작한다 (`core/engine/scheduler.go`).
- **남은 소유 경계.** 대화 결과형은 `core/agent/reply.go`의 `ReplyResult`(designer의 `Action`·`Text`·`DraftAction`·`Decision`)이고, 도구 목록 고정과 종료 dispatch 진입(`specTools`·`hasTool`·`acceptTerminal`)은 `core/agent/role_tools.go`에 있다. 등록 Goal 조립은 `core/engine/goal_definition.go`가 갖고 착륙 확인도 같은 조립을 쓴다. 조율자 파일에 섞여 있던 남는 역할의 자료를 삭제에 휘말리지 않게 먼저 옮긴 것이다.
- **이력은 읽는다.** 과거 `maestro` stage의 runs·events·사용량은 지우지 않고 로그·사용량·회고에서 읽는다. 열린 과거 조율자 run은 엔진 초기화의 `resetMaestro`(`core/engine/reset.go`)가 결과·사용량을 그대로 두고 `interrupted`로만 닫으며 Task 상태·선택·미전달 입력을 바꾸지 않는다. 읽기나 종료가 실패하면 오류를 반환해 `e.reset`이 서지 않는다 (`core/engine/contract_coordination_history_test.go`의 `caseCoordinationHistory`). 옛 detached worktree는 지우지 않는다. 과거 stage 필터와 회고 집계가 쓰는 `"maestro"` 문자열은 역사 지원이지 새 실행이 아니다 ([[storage-sqlite]]).
- **설정.** `roles.maestro`가 파일에 남아 있으면 로드 오류다(오류 문구에 역할 이름이 들어가며 사용자가 파일에서 지운다). 필수 역할 목록(`setupRoles`)·엔진 `Roles`·콘솔 역할 목록(`consoleRoleLists`)은 모두 여섯 역할 기준이다 ([[config-and-home]], [[first-run-and-hosting]]).
- **현재 알림과 status.** CLI `theora status`는 MAESTRO 절 없이 실행 선택 줄, 엔진 줄, `run.state`에서 읽은 `key: value` 줄(`stateLines`, `cmd/theora/state.go`), Goal 표 순으로 낸다 (`cmd/theora/output.go`의 `statusOutputAll`). 콘솔 받은편지함에서 막힌 Task는 `consoleTaskNotice`로 직접 행이 되고, 과거 `maestro` run은 숨김 키의 발생 식별(`consoleInboxOccurrence`)에서 제외되어 이력이 현재 질문을 가리거나 중복시키지 않는다 (`cmd/theora/console_inbox.go`, `console_snapshot.go`, 이력 계약은 `caseInboxHistoricalHandover`).

## 계약 조립

역할 일·판단 기준·제출 형식은 `roles/<role>/agent.md`, 저장소 전용 규칙은 `theora.md`, 도구 설명은 `roles/tools.md`와 `roles/<role>/tools.md`, 상황별 절차는 `skills/*.md`다. run마다 계약 스킬·홈 공용 스킬(`~/.theora/skills/<role>/`)·작성자 후보를 계약 우선으로 합치고 작업 관련성 p≥0.7만 고른 목록을 `RequestFrame`에 고정한다(20개 상한 없음, 판정 실패 시 전체, [[agent-assets]]). 프로젝트의 `.theora/AGENTS.md`와 `.theora/roles/<role>/`가 있으면 Theora 것을 **디렉터리 전체**로 대체하고, 대상 저장소 루트의 `AGENTS.md`는 지시로 읽지 않는다. 존재하는데 읽을 수 없는 프로젝트 계약은 다른 출처로 물러나지 않고 run을 시작하지 않는다. agent.md는 4,000 rune 미만이면 시작 오류이고 64 KiB 상한이다 (`core/agent/skills.go`의 계약 읽기가 `role contract unreadable` 오류를 내며, 길이 하한·상한의 정본은 §12.1이다. 상한 검사 위치는 확인하지 않았다). 비교 arm의 `contracts`는 digest로 복사해 역할 폴더 선택에만 적용한다 ([[compare-ab]]). tool은 엔진 소유라 프로젝트·arm 계약이 권한을 바꿀 수 없다. 저장소 규모 예산은 없으며 구조 규칙과 gate는 남는다 ([[gate-and-quality-rules]]).

**저장소 전용 규칙.** Theora 저장소 run은 `roles/<role>/theora.md`를 instructions 끝에 `# Theora repository rules` 절로 받는다(`core/agent/skills.go`의 `addTheoraRules`). 조건은 `Spec.TheoraRules`가 참이고 계약 출처가 Theora 기본 계약이며 역할이 `cause`가 아닌 것이고, 파일이 없으면 조용히 건너뛰되 일반 파일이 아니거나 읽지 못하면 오류다. `Deps.TheoraRules`는 호스트가 켠다. `attachTheoraRules`(`cmd/theora/theora_rules.go`)가 통합 head의 `go.mod`를 `Git.FileAt`로 읽어 `config.IsTheoraModule`(`core/config/go_build.go`, 따옴표 module 지원, `-trimpath` 판정 `goModuleRoot`와 같은 함수)이 참일 때 `TheoraRules`와 retro 줄 수 측정 `MeasureLines`를 함께 켠다. `go.mod`가 없으면(`gitops.ErrFileNotFound`) 거짓이고 오류가 아니며, 통합 head 오류와 그 밖의 읽기 오류는 호스트의 프로젝트 조립(`buildProject`)을 실패시킨다. 이전에는 문서 파일(`docs/core/REVIEW-PROTOCOL.md`) 유무가 판정 근거였고 그 문서가 지워지면서 규칙 전달이 조용히 끊겼다. 지워질 수 있는 문서 이름에 판정을 걸지 않는 것이 이 선택의 이유다 (`docs/design/repo-rules.md` §1). 같은 `TheoraRules`가 구현자·검토자 입력에 붙는 `# Engine revision` 절도 켠다 ([[implementation-decisions]]). 판정 표는 `cmd/theora/engine_host_contract_test.go`의 `hostRulesMarker`가 통합 head 기준 여섯 사례(Theora·다른 module·go.mod 없음·로컬 head에만 있음·head 오류·읽기 오류)로 지킨다. 착륙 뒤 첫 구현자 run의 model_request에 이 절이 실제로 있는지는 설계가 운영 관찰로 남겼고 이 위키는 확인하지 못했다.

implementer·reviewer·cause·advisor·designer 계약에는 `docs/wiki/index.md`가 있으면 판단 전에 `read_file`로 읽고 관련 링크를 따라가며, 코드와 다르면 코드가 맞고 위키는 고치지 않는다는 문단이 있다 ([[project-wiki]]).

## 루프

`core/agent`의 `Provider.Complete(ctx, codex.Request)`가 모델 경계다 (`core/agent/types.go`, `loop.go`). 요청은 stateless로 전체 Items를 보낸다.

1. `RequestFrame`이 계약·tool·skill 사본을 반영한 Instructions·Tools를 run 시작에 고정한다. 이 목록이 모델에 보이는 도구이자 실제 허용 목록이다.
2. 모델 context에 맞게 필요하면 compaction한다 (`core/agent/loop.go`, `compaction_run.go`).
3. 요청·응답·사용량을 events에 기록한다. 저장 오류는 `internal_error`다.
4. function_call을 순서대로 하나씩 실행한다(병렬 없음). 고정 목록 밖 이름은 `unknown tool`로 거절한다.
5. 종료 tool이 검증을 통과하면 끝난다. 일반 tool 오류는 결과로 돌려주고 계속한다.

`reply` 하나로 끝나는 역할(designer 대화)은 tool 호출 없이 글만 있어도 그 글을 답으로 받는다. 연속 두 번 진전이 없으면 `no_progress`, provider 응답이 `incomplete`로 반복되면 `provider_rejected`다. step 횟수와 run 전체 토큰·누적시간 상한은 없다. 부모 취소, 무진전, provider 오류와 실제 context 초과는 여전히 처리한다. 사용량과 대화·캐시 연속성은 관측과 재진입에 남긴다 ([[config-and-home]], [[task-lifecycle]]).

## 사람에게 쓰는 글의 언어와 용어

모든 역할 지시문 끝에는 `core/agent/loop.go`의 `languageSection`이 만든 `# Language` 절이 붙는다(`finishSpec`). 사람에게 쓰는 글의 언어와 함께, 역할은 현재 언어 표의 화면 역할명(설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인)으로, 대화는 그 표의 `대화` 낱말로 부르라는 한 줄이 들어 있다. 역할 계약 본문의 내부 역할 이름은 그대로이고 사람에게 쓸 표현을 지정한 문장만 이 줄에 맞춘다. 이유와 화면 쪽 적용은 [[screen-terms]]에 있다.

## tool 경계

저장소 파일 tool은 worktree 상대 경로만 받고 `.git`·`.theora`·링크를 통한 탈출을 거부한다(`core/agent/paths.go`). checker는 `{tmp}`만 쓰고, librarian은 `docs/wiki/`(단 `human/` 제외)만 쓰며 `run`이 없다. `run` 명령은 worktree cwd에서 argv를 실행한다. 구현자 계열은 허용 목록·사람 승인 없이 `TaskCommandPolicy`의 고정 거부(`gh`·`theora`, 위험한 Git 하위 명령)만 지나고 `tools.run_idle_timeout`(기본 30분) 무출력 한도를 받으며, checker만 착륙 확인 정의의 `run_allow` 접두와 총시간 제한을 쓴다 ([[implementer-commands]], [[task-git-state]]). `{assets}`·`{tools}`는 제한된 읽기 별칭이다. 구현자는 자기 후보를, 검토자는 packet이 알려 준 고정 snapshot을 읽고, 실행은 `run` argv의 정확한 `{tools}/<name>/…` 인자로만 구현자·checker에게 열린다 ([[agent-assets]]). 서버 글·MCP 결과의 비밀은 가리되 엔진이 발급한 증거 이름은 원문으로 유지한다 ([[mcp-and-landing-check]], [[review-lessons]]).

## 캐시 유지

implementer가 긴 도구 대기나 gate·사람 대기에 들어가면 마지막 본 응답에 캐시 TTL이 있을 때 약 4분 30초마다 `Refresh` 요청을 보내 캐시가 만료되지 않게 한다. 비용은 `ka_*` 합으로 기록되고 캐시 유지 자체의 비용 예산을 넘기면 멈춘다. Refresh 쌍은 대화 복원·implement 예산·실행 시간에 넣지 않는다 (`core/agent/cache_refresh.go`, `core/engine/cache_refresh.go`). 캐시 끊김은 이유별(`compaction`·`prefix`·`target`·`gap_*`·`unknown`)로 `model_response`에 기록하며 그 관측·판정은 `core/agent/cache_observation.go`가 소유해 본 요청과 refresh 응답이 같은 함수를 쓴다 ([[feature-owned-files]]).

## 위치 정리

- 프롬프트·packet 조립: `core/agent/packet.go`, `core/engine/*_packet.go`
- 역할별 run 설정: `core/engine/compare.go`의 `attemptRole`, 설정 판본은 [[engine-process]]
- 계약 문구 검사 테스트: `RoleFiles`, `RoleInstructions` ([[gate-and-quality-rules]])
