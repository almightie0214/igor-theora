---
description: 설정 역할과 계약 파일의 출처·조립, 모델 루프와 tool 경계, 캐시 유지, 예산·무진전 규칙을 설명한다
---

# 역할 계약과 에이전트 루프

정본은 `docs/core/design/12-roles.md`(§12)와 `docs/core/design/07-agent.md`(§7)다. 코드는 `core/agent/`(루프·tool·packet), `core/engine/`(역할 run 조립), `roles/`(계약 원문)에 있다.

## 역할 목록

설정 역할은 implementer·reviewer·maestro·curator·retro·checker·librarian 일곱이다 (`core/config/config.go`의 `Roles`). `cause`와 `advisor`는 별도 설정 없이 reviewer 설정으로 도는 읽기 전용 역할이고, designer는 설정 역할이 아니라 모든 대화가 쓰는 설계·PC 비서 계약이다 ([[design-chat]]). Jev 같은 판정은 역할이 아니라 `judge` 설정의 서비스다 ([[judge-service]]).

| 역할 | 하는 일 |
| --- | --- |
| implementer | Task worktree에서 구현하고 `submit`한다. `delegate`로 lane을 띄울 수 있다. 비종료 `record_decision`으로 Goal 안의 판단·경로 확장을 기록하고 `ask_reviewer`로 질문을 보내며, `save_skill`·`save_tool`로 개발 보조물 후보를 저장한다 ([[implementation-decisions]], [[agent-assets]]). |
| reviewer | 읽기 전용으로 diff를 보고 `submit_review`한다. 다음 리뷰는 이전 지적의 해결 여부부터 본다. |
| cause | submit 때 직전 지적 중 `fixed`로 보고된 것의 원인이 실제로 해결됐는지 `submit_cause`로 판정한다. |
| maestro | 막힌 Task의 원인을 보고 예산 승인·재시도·Goal 종료·답글·사람 넘김(`escalate`) 중 하나로 끝낸다. 파일 도구는 읽기뿐이고 `run`과 Task 명령 승인 요청은 없다. |
| advisor | 구현자가 확정한 결정 또는 질문 한 건을 읽기 전용으로 판단하는 자식 run(`roles/advisor/agent.md`, `core/engine/advisor.go`의 `runAdvised`가 implementer run에만 붙는다). 화면 이름은 검토자다. 사람 질문과 답의 흐름은 [[task-question-chat]]에 있다 (`docs/design/advisor.md`, DESIGN §12.3). |
| curator·retro | 교훈 digest 정리, 운영 회고 카드. |
| checker | 착륙 뒤 확인 ([[mcp-and-landing-check]]). |
| librarian | `docs/wiki/` 작성 ([[project-wiki]]). |

보고자(briefer)는 더 이상 설정 역할이 아니다. `roles/briefer/`와 `core/briefer` 패키지는 없고, 엔진은 보고자 run을 열지 않는다. 열려 있던 `brief` run은 엔진 reset에서 `interrupted`로 닫기만 한다 (`core/engine/reset.go`가 부르는 `core/engine/brief.go`의 `resetBrief`, `contract_brief_test.go`가 이력·사용량 보존과 모델 미요청을 검사한다). 저장된 이력·사용량과 역할명 번역(`consoleRoleName`의 `briefer`·`brief`)은 남아 있다. 사람에게 상황을 짧게 알리던 일은 Telegram 브리핑과 함께 없어졌고 지금의 알림은 [[push-notifications]]와 콘솔 받은편지함이다 (DESIGN §12.5).

## 계약 조립

역할 일·판단 기준·제출 형식은 `roles/<role>/agent.md`, 저장소 전용 규칙은 `theora.md`, 도구 설명은 `roles/tools.md`와 `roles/<role>/tools.md`, 상황별 절차는 `skills/*.md`다. run마다 계약 스킬·홈 공용 스킬(`~/.theora/skills/<role>/`)·작성자 후보를 계약 우선으로 합치고 작업 관련성 p≥0.7만 고른 목록을 `RequestFrame`에 고정한다(20개 상한 없음, 판정 실패 시 전체, [[agent-assets]]). 프로젝트의 `.theora/AGENTS.md`와 `.theora/roles/<role>/`가 있으면 Theora 것을 **디렉터리 전체**로 대체하고, 대상 저장소 루트의 `AGENTS.md`는 지시로 읽지 않는다. 존재하는데 읽을 수 없는 프로젝트 계약은 다른 출처로 물러나지 않고 run을 시작하지 않는다. agent.md는 4,000 rune 미만이면 시작 오류이고 64 KiB 상한이다 (`core/agent/skills.go`의 계약 읽기가 `role contract unreadable` 오류를 내며, 길이 하한·상한의 정본은 §12.1이다. 상한 검사 위치는 확인하지 않았다). 비교 arm의 `contracts`는 digest로 복사해 역할 폴더 선택에만 적용한다 ([[compare-ab]]). tool은 엔진 소유라 프로젝트·arm 계약이 권한을 바꿀 수 없다. 설계자의 저장소 규칙 `roles/designer/theora.md`는 일반 Task의 예산 파일 수정·상한 증액 나열을 금지하되, 사용자가 예산 체계 폐지를 명시적으로 요청한 Goal에는 삭제와 소비·강제 경로 제거를 함께 설계하는 좁은 예외를 둔다 ([[gate-and-quality-rules]]).

implementer·reviewer·cause·advisor·maestro·designer 계약에는 `docs/wiki/index.md`가 있으면 판단 전에 `read_file`로 읽고 관련 링크를 따라가며, 코드와 다르면 코드가 맞고 위키는 고치지 않는다는 문단이 있다 ([[project-wiki]]).

## 루프

`core/agent`의 `Provider.Complete(ctx, codex.Request)`가 모델 경계다 (`core/agent/types.go`, `loop.go`). 요청은 stateless로 전체 Items를 보낸다.

1. `RequestFrame`이 계약·tool·skill 사본을 반영한 Instructions·Tools를 run 시작에 고정한다. 이 목록이 모델에 보이는 도구이자 실제 허용 목록이다.
2. 남은 토큰·시간을 검사하고 필요하면 compaction한다 (`compaction.go`, `checkpoint.go`).
3. 요청·응답·사용량을 events에 기록한다. 저장 오류는 `internal_error`다.
4. function_call을 순서대로 하나씩 실행한다(병렬 없음). 고정 목록 밖 이름은 `unknown tool`로 거절한다.
5. 종료 tool이 검증을 통과하면 끝난다. 일반 tool 오류는 결과로 돌려주고 계속한다.

`reply` 하나로 끝나는 역할(designer 대화)은 tool 호출 없이 글만 있어도 그 글을 답으로 받는다. 연속 두 번 진전이 없으면 `no_progress`, provider 응답이 `incomplete`로 반복되면 `provider_rejected`다. step 횟수 상한은 없고 캐시 입력을 뺀 토큰·실행 시간·무진전·거부 횟수로 제어한다 (`budget`은 `limits`, [[config-and-home]]).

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
