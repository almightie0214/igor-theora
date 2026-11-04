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
| advisor | 구현 중 결정·질문을 판단하거나, 재시도도 소진된 실패에서 작은 선행 Task로 나누는 사양(`split`)만 쓰는 읽기 전용 자식 run이다(실패 요청에서 continue 판정이나 사람 질문은 없다). 일반 구현 부모와 실패 부모의 검증은 별개다 (`roles/advisor/agent.md`, `core/engine/advisor.go`, `core/engine/attempt_advice.go`). 화면 이름은 검토자다. 실패 분할은 [[fresh-attempt]], 사람 질문과 답은 [[task-question-chat]]에 있다. |
| curator·retro | 교훈 digest 정리, 운영 회고 카드. |
| checker | 착륙 뒤 확인 ([[mcp-and-landing-check]]). |
| librarian | `docs/wiki/` 작성 ([[project-wiki]]). |

조율자(maestro)도 더 이상 역할이 아니다. 이유와 지워진 범위는 아래 "없어진 조율자" 절에 있다.

보고자(briefer)도 설정 역할이 아니다. `roles/briefer/`·`core/briefer`·엔진의 보고자 run과 reset(`resetBrief`)은 없고, `runs.stage` CHECK에도 `brief` 값이 없다 (`core/store/schema.sql`). 사람에게 상황을 짧게 알리던 일은 Telegram 브리핑과 함께 없어졌고 지금의 알림은 [[push-notifications]]와 콘솔 받은편지함이다 (DESIGN §12.5). 이 두 역할의 코드·저장 허용값·화면 역할명 항목은 정리 Goal `cleanup-engine`의 `drop-maestro-briefer`에서 걷혔다. 이 Goal의 설계 `docs/design/cleanup-engine.md`는 저장소에서 읽지 못했고 아래는 현재 코드에서 확인한 사실이다.

## 없어진 조율자 (remove-coordinator)

설계 `docs/design/remove-coordinator.md`의 결과다. 막힌 Task를 따로 읽고 재시도·Goal 종료·답글·사람 넘김을 고르던 조율자 run은 더 이상 열리지 않는다. 판단·질문·실패 처리는 구현 중 advisor, Task 대화, 새 attempt 흐름이 맡는다 ([[fresh-attempt]], [[task-question-chat]]). 조율자를 대신하는 새 역할·큐·감시자·설정은 만들지 않았다.

- **코드가 없다.** `roles/maestro/`, `core/engine`의 조율자 시작·packet·tell·action 파일, `core/store`의 현재 알림·trigger·조율 횟수 API, `core/agent`의 전용 schema·dispatch는 지워졌다. `startAncillary`는 retro·check·grade·wiki만 시작한다 (`core/engine/scheduler.go`).
- **남은 소유 경계.** 대화 결과형은 `core/agent/reply.go`의 `ReplyResult`(designer의 `Action`·`Text`·`DraftAction`·`Decision`)이고, 도구 목록 고정과 종료 dispatch 진입(`specTools`·`hasTool`·`acceptTerminal`)은 `core/agent/role_tools.go`에 있다. 등록 Goal 조립은 `core/engine/goal_definition.go`가 갖고 착륙 확인도 같은 조립을 쓴다. 조율자 파일에 섞여 있던 남는 역할의 자료를 삭제에 휘말리지 않게 먼저 옮긴 것이다.
- **옛 이력을 위한 분기가 없다.** 처음에는 과거 `maestro` stage의 runs·events를 읽는 지원과 열린 과거 조율자 run을 `interrupted`로 닫는 초기화 단계(`resetMaestro`)를 남겼으나 `drop-maestro-briefer`가 모두 걷었다. `Engine.resetSideRuns`는 lanes·designer·retro·check·grade·wiki·curator·goal review만 초기화하고(`core/engine/reset.go`), `runs.stage` CHECK는 `prepare implement capture gate review merge curate goal_review design retro design_review check wiki grade advisor`뿐이다 (`core/store/schema.sql`). 그래서 `maestro`·`brief` stage 행을 가진 옛 DB를 이 코드가 그대로 열어 읽는다고 약속할 수 없다. `Open`은 `user_version`만 보고 기존 표의 정의를 바꾸지 않으므로 ([[storage-sqlite]]) 그런 DB의 변환은 바이너리 밖 일이며 이 위키는 그 절차를 확인하지 못했다. 마지막 정리 검토(`goal-review`)는 `currentAttemptRuns`(`core/engine/budget.go`)에 남은 조율자 stage 필터와 주석을 같은 이유로 지웠다 ([[review-lessons]]의 L18692.0).
- **설정.** `roles.maestro`가 파일에 남아 있으면 로드 오류다(오류 문구에 역할 이름이 들어가며 사용자가 파일에서 지운다). 필수 역할 목록(`setupRoles`)·엔진 `Roles`·콘솔 역할 목록(`consoleRoleLists`)은 모두 여섯 역할 기준이다 ([[config-and-home]], [[first-run-and-hosting]]).
- **현재 알림과 status.** CLI `theora status`는 MAESTRO 절 없이 실행 선택 줄, 엔진 줄, `run.state`에서 읽은 `key: value` 줄(`stateLines`, `cmd/theora/state.go`), Goal 표 순으로 낸다 (`cmd/theora/output.go`의 `statusOutputAll`). 콘솔 받은편지함에서 막힌 Task는 `consoleTaskNotice`로 직접 행이 되고, 숨김 키의 발생 식별 `consoleInboxOccurrence`는 `blocked` 행에 그 Task의 마지막 run id를, 그 밖의 행에는 행의 `at`을 쓴다 (`cmd/theora/console_inbox.go`). 예전의 과거 `maestro` run 제외 규칙은 없다.

## 계약 조립

역할 일·판단 기준·제출 형식은 `roles/<role>/agent.md`, 저장소 전용 규칙은 `theora.md`, 도구 설명은 `roles/tools.md`와 `roles/<role>/tools.md`, 상황별 절차는 `skills/*.md`다. run마다 계약 스킬·홈 공용 스킬(`~/.theora/skills/<role>/`)·작성자 후보를 계약 우선으로 합치고 작업 관련성 p≥0.7만 고른 목록을 `RequestFrame`에 고정한다(20개 상한 없음, 판정 실패 시 전체, [[agent-assets]]). 프로젝트의 `.theora/AGENTS.md`와 `.theora/roles/<role>/`가 있으면 Theora 것을 **디렉터리 전체**로 대체하고, 대상 저장소 루트의 `AGENTS.md`는 지시로 읽지 않는다. 존재하는데 읽을 수 없는 프로젝트 계약은 다른 출처로 물러나지 않고 run을 시작하지 않는다. agent.md는 4,000 rune 미만이면 시작 오류이고 64 KiB 상한이다 (`core/agent/skills.go`의 계약 읽기가 `role contract unreadable` 오류를 내며, 길이 하한·상한의 정본은 §12.1이다. 상한 검사 위치는 확인하지 않았다). 비교 arm의 `contracts`는 digest로 복사해 역할 폴더 선택에만 적용한다 ([[compare-ab]]). tool은 엔진 소유라 프로젝트·arm 계약이 권한을 바꿀 수 없다. 저장소 규모 예산은 없으며 구조 규칙과 gate는 남는다 ([[gate-and-quality-rules]]).

**저장소 전용 규칙.** Theora 저장소 run은 `roles/<role>/theora.md`를 instructions 끝에 `# Theora repository rules` 절로 받는다(`core/agent/skills.go`의 `addTheoraRules`). 조건은 `Spec.TheoraRules`가 참이고 계약 출처가 Theora 기본 계약이며 역할이 `cause`가 아닌 것이고, 파일이 없으면 조용히 건너뛰되 일반 파일이 아니거나 읽지 못하면 오류다. `Deps.TheoraRules`는 호스트가 켠다. `attachTheoraRules`(`cmd/theora/theora_rules.go`)가 통합 head의 `go.mod`를 `Git.FileAt`로 읽어 `config.IsTheoraModule`(`core/config/go_build.go`, 따옴표 module 지원)이 참일 때 `TheoraRules`를 켠다(예전에는 retro 줄 수 측정 `MeasureLines`도 함께 켰으나 현재 코드에는 없다. 이 함수를 같이 쓰던 `-trimpath` 판정 `goModuleRoot`도 `config.GoBuildArgs`와 함께 지워졌다, [[worktree-build-cache]]). `go.mod`가 없으면(`gitops.ErrFileNotFound`) 거짓이고 오류가 아니며, 통합 head 오류와 그 밖의 읽기 오류는 호스트의 프로젝트 조립(`buildProject`)을 실패시킨다. 이전에는 문서 파일(`docs/core/REVIEW-PROTOCOL.md`) 유무가 판정 근거였고 그 문서가 지워지면서 규칙 전달이 조용히 끊겼다. 지워질 수 있는 문서 이름에 판정을 걸지 않는 것이 이 선택의 이유다(`repo-rules` Goal의 설계 문서는 저장소에서 지워졌다). 구현자·검토자 입력에 붙던 `# Engine revision` 절은 `drop-runtime-revision-gate`에서 없어졌다 ([[implementation-decisions]]). 판정 표는 `cmd/theora/engine_host_contract_test.go`의 `hostRulesMarker`가 통합 head 기준 여섯 사례(Theora·다른 module·go.mod 없음·로컬 head에만 있음·head 오류·읽기 오류)로 지킨다. 착륙 뒤 첫 구현자 run의 model_request에 이 절이 실제로 있는지는 설계가 운영 관찰로 남겼고 이 위키는 확인하지 못했다.

implementer·reviewer·cause·advisor·designer 계약에는 `docs/wiki/index.md`가 있으면 판단 전에 `read_file`로 읽고 관련 링크를 따라가며, 코드와 다르면 코드가 맞고 위키는 고치지 않는다는 문단이 있다 ([[project-wiki]]).

## 루프

`core/agent`의 `Provider.Complete(ctx, codex.Request)`가 모델 경계다 (`core/agent/types.go`, `loop.go`). 요청은 stateless로 전체 Items를 보낸다.

1. `RequestFrame`이 계약·tool·skill 사본을 반영한 Instructions·Tools를 run 시작에 고정한다. 이 목록이 모델에 보이는 도구이자 실제 허용 목록이다.
2. 모델 context에 맞게 필요하면 compaction한다 (`core/agent/loop.go`, `compaction_run.go`).
3. 요청·응답·사용량을 events에 기록한다. 저장 오류는 `internal_error`다.
4. function_call을 순서대로 하나씩 실행한다(병렬 없음). 고정 목록 밖 이름은 `unknown tool`로 거절한다.
5. 종료 tool이 검증을 통과하면 끝난다. 일반 tool 오류는 결과로 돌려주고 계속한다.

`reply` 하나로 끝나는 역할(designer 대화)은 tool 호출 없이 글만 있어도 그 글을 답으로 받는다. 연속 두 번 진전이 없으면 `no_progress`, provider 응답이 `incomplete`로 반복되면 `internal_error`다(`provider_rejected`는 자격 거절에만 쓴다, `core/agent/loop.go`의 `responseStatus`, [[providers-and-accounts]]). step 횟수와 run 전체 토큰·누적시간 상한은 없다. 부모 취소, 무진전, provider 오류와 실제 context 초과는 여전히 처리한다. 사용량과 대화·캐시 연속성은 관측과 재진입에 남긴다 ([[config-and-home]], [[task-lifecycle]]).

**요청 기록은 증분이다 (`request-log-delta`).** `model_request` event의 payload는 같은 run의 직전 요청과 비교한 변경분이다. `BuildRequestRefs`(`core/agent/request_emit.go`)가 직전 요청과 앞에서부터 같은 `Items` 개수를 `Keep`으로, 이어 붙는 항목을 `Append`로 적는다. 항목은 이 run이 기록한 응답의 `{response: 번호, index}`, 이미 기록된 도구 결과의 `{tool_result: call_id}`, 아니면 원문 `{item}`이다. `Instructions`·`Tools`는 직전과 같으면 생략한다. 계속하는 run의 첫 요청은 `Keep`이 0이고 이전 run 항목을 `{item}` 원문으로 싣는다(run 사이 참조는 없다). 읽는 쪽은 `AssembleRequests`(`core/agent/request_refs.go`)이고 `Items`가 직접 들어 있는 payload는 전체 스냅샷으로 읽는다. 엔진은 `RunRequests`로 같은 조립을 쓰며(`conversationFromEvents`, 캐시 스냅샷), `theora log`는 `--raw`가 아니면 `RunRequestEvents`로 전체 요청을 펼쳐 보인다(`cmd/theora/output.go`). 기록 조립이 실패하면 `internal_error`다. 검사는 `core/agent/contract_request_history_test.go`의 `TestRequestHistory`다. 이 Goal의 설계 `docs/design/cleanup-engine.md`는 읽지 못했고 이전 기록 형식과의 차이나 크기 절감은 확인하지 못했다.

## 사람에게 쓰는 글의 언어와 용어

모든 역할 지시문 끝에는 `core/agent/loop.go`의 `languageSection`이 만든 `# Language` 절이 붙는다(`finishSpec`). 사람에게 쓰는 글의 언어와 함께, 역할은 현재 언어 표의 화면 역할명(설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인)으로, 대화는 그 표의 `대화` 낱말로 부르라는 한 줄이 들어 있다. 역할 계약 본문의 내부 역할 이름은 그대로이고 사람에게 쓸 표현을 지정한 문장만 이 줄에 맞춘다. 이유와 화면 쪽 적용은 [[screen-terms]]에 있다.

## tool 경계

저장소 파일 tool은 worktree 상대 경로만 받고 `.git`·`.theora`·링크를 통한 탈출을 거부한다(`core/agent/paths.go`). checker는 `{tmp}`만 쓰고, librarian은 `docs/wiki/`(단 `human/` 제외)만 쓰며 `run`이 없다. `run` 명령은 worktree cwd에서 argv를 실행한다. 구현자 계열은 허용 목록·사람 승인 없이 `TaskCommandPolicy`의 고정 거부(`gh`·`theora`, 위험한 Git 하위 명령)만 지나고 `tools.run_idle_timeout`(기본 30분) 무출력 한도를 받고(구현자는 `grep`·`cat`·`ls`·`bash` 같은 POSIX 파일 명령 이름을 `run`에 넣으면 실행 전에 `search`·`read_file`·`list_dir` 안내 `tool_error`를 받는다), checker만 착륙 확인 정의의 `run_allow` 접두와 총시간 제한을 쓴다 ([[implementer-commands]], [[task-git-state]]). `{assets}`·`{tools}`는 제한된 읽기 별칭이다. 구현자는 자기 후보를, 검토자는 packet의 manifest가 가리키는 attempt 후보 디렉터리를(별도 사본 없이) 읽고, 실행은 `run` argv의 정확한 `{tools}/<name>/…` 인자로만 구현자·checker에게 열린다 ([[agent-assets]]). 서버 글·MCP 결과의 비밀은 가리되 엔진이 발급한 증거 이름은 원문으로 유지한다 ([[mcp-and-landing-check]], [[review-lessons]]).

### search의 파일 목록 (`search-worktree`)

`search`(`core/agent/search.go`의 `searchTool`)는 정규식·`glob`·`max`(기본 200)를 검증하고 `checkedPath`로 경로 경계를 확인한 뒤 `searchFiles`가 만든 파일 목록을 하나씩 읽는다. 목록의 기준은 index가 아니라 **worktree의 현재 모양**이다. 구현자가 파일을 지우거나 이름을 바꿨는데 아직 `git add`하지 않았어도 index에는 옛 경로가 남는데, 이 경로가 목록에 들어가면 읽기 단계에서 없는 파일을 열다 실패한다. 그래서 `searchFiles`는 Git을 두 번 읽는다 (`Spec.commands().ReadGit`, 둘 다 `--literal-pathspecs ls-files -z`).

1. `--cached --deleted --others --exclude-standard -t`: 추적 파일과 추적하지 않은 새 파일을 태그와 함께 받는다. 항목은 `태그 경로`이며 worktree에 없는 추적 경로는 `--deleted`로 한 번 더 나와 `R` 태그를 받는다. `R` 경로는 목록에서 뺀다(같은 경로의 `cached` 항목도 함께).
2. `--cached --ignored --exclude-standard`: `.gitignore`에 걸리지만 추적 중인 파일을 따로 받아 뺀다. 첫 호출의 `--exclude-standard`는 추적하지 않은 파일에만 작용하므로 이 호출이 필요하다.

결과는 정렬 후 중복을 합쳐 이름 순으로 읽는다. `searchFile`은 `glob`(경로 전체 또는 base name 일치), 경로 경계 거부(`pathDenial`, 조용히 건너뜀), 바이너리(`binaryTextError`, 건너뜀)를 거르고 나머지 읽기 오류는 `search "<상대 경로>": …`로 올린다. 오류 문구에 worktree 절대 경로가 새지 않도록 `toolFailure`가 OS 오류의 이유만 남긴다. 둘 중 한 Git 호출이 실패하면 `list searchable files`/`list ignored tracked files` 오류가 도구 결과로 돌아간다. 출력은 `clipHeadTailOutput`으로 64 KiB에 맞춘다(`core/agent/tools.go`).

검사는 `core/agent/contract_file_tools_test.go`의 `checkSearchWorktreeList`(삭제·이름 바꾸기 뒤 index에 옛 경로가 남은 실제 Git 저장소에서 새 목록만 검색됨)와 `checkSearchReadFailure`(읽기 실패가 상대 경로로만 보임)다. 가짜 Git을 쓰는 `advisor_test.go`·`contract_role_tools_test.go`의 대역은 이제 `-t` 태그 형식(`H 경로`)으로 답한다. 설계 파일 `docs/design/search-worktree.md`는 저장소에서 읽지 못했고 이 위키는 테스트를 실행하지 않았다. 어시스턴트(designer 비서)의 `search`는 Git 목록과 무관한 별도 도구 정의(`core/agent/assistant.go`)이며 이 절의 대상이 아니다.

## 캐시 유지

마지막 본 응답에 캐시 TTL이 있을 때 약 4분 30초(`cacheRefreshInterval`)마다 `Refresh` 요청을 보내 캐시가 만료되지 않게 하는 곳은 정해진 세 군데뿐이다 (`cache-refresh-bounded`). Refresh 쌍은 대화 복원(`conversationFromEvents`가 건너뜀)·implement 예산·실행 시간에 넣지 않는다.

| 위치 | 시작 | 끝 |
| --- | --- | --- |
| 구현자의 도구 호출 중 (`core/agent/cache_refresh.go`) | `loop.executeCall`이 도구를 실행하기 전 `keepCache`를 부른다. `writerRole`(구현자)이고 `Sink`가 있을 때만 워커를 띄운다 | 도구 결과를 기록하기 전에 합류(`stop()`)한다. 이 구간에서는 그 워커만 이벤트를 쓴다. 공급자 실패는 keep-alive만 끝내고 `cache_refresh_error` note를 남기며 run은 계속된다. 기록 실패는 run 오류다 |
| 설계 대화가 답을 마친 뒤 (`core/engine/designer_stop.go`의 `startChatCache`) | 답한 턴의 run 스냅샷에 TTL이 있을 때 `startCache` | run 종료 시각 + 설정 `ChatKeepMinutes` (기본 10분, [[config-and-home]]) 또는 대화 정지·종료 |
| 엔진 재시작으로 in-run 사람 답 대기가 이어질 때 (`core/engine/answer_wait.go`의 `continueAnswerWait`) | 직전 implement run의 캐시 스냅샷(`latestImplementCache`)으로 `startCache` | 기한이 없다. 답이 오거나 대기가 끝날 때 취소된다 |

비용 상한은 세 군데가 공유한다. 이번 본 응답 뒤 누적한 Refresh 비용에 다음 읽기 비용을 더한 값이 "본 응답 입력 토큰 × (쓰기 단가 − 읽기 단가)" 이내일 때만 다음 Refresh를 보낸다(`refreshAllowed`, 엔진 쪽 `cacheSnapshot.affordsRefresh`, 단가는 `codex.CacheRates`). 넘으면 `cache refresh stopped: cost cap`을 남기고 멈춘다. 응답 없이 연속된 Refresh(`pending`)나 실패한 Refresh(`failed`) 뒤에는 새로 보내지 않는다. 엔진 쪽 워커는 한 번에 하나씩 시켜 기록하고(`refreshCache`), 완료된 호출의 비용을 취소로 잃지 않도록 응답은 취소와 분리된 ctx로 쓴다. 비용은 `usage`의 `kind='refresh'` 행이다 ([[usage-table]]).

**지워진 것.** 이전에는 엔진에 Task별 캐시 유지 워커(`syncTaskCaches`)가 있었다. 교훈 자료는 이 워커가 만든 Refresh와, 슬롯을 내놓은 `paused`/`AnswerWait` 동안의 유지가 함께 사라졌다고 적는다(워커의 정확한 대기 범위는 코드가 없어 확인하지 못했다). 이 워커는 지워졌고 저장소에 그 이름이 없다. 위 세 군데 호출자 밖에는 Refresh를 보내는 주체가 없으므로 gate·capture·review 같은 엔진 단계 동안에는 보내지 않는다. 다음 라운드의 캐시 판정은 이전 요청·응답에 더해 도구 호출 중에 이미 기록된 Refresh 응답을 기준으로 삼는다(`cacheSnapshot.read`→`applyRefresh`가 `agent.CacheBasis`의 `RefreshRequest`·`RefreshTarget`·`RefreshAt`을 채운다). `core/engine/contract_cache_refresh_test.go`의 `RoundCache/tool_kept`가 이 경로(`hit_5_60`, 유지된 9000 토큰, gap 301초)를 지킨다. 사람 답 대기를 이어 유지하는 일은 위 표의 세 번째 줄이 맡는다. 다만 슬롯을 내놓은 `paused`/`AnswerWait` 상태에서는 답을 기다리는 쪽(`readAnswerCandidates`)뿐이고 캐시를 유지하는 주체가 없다. 이는 정리 검토가 후속 보고로 남긴 사실이고 제품 동작은 고치지 않았다 ([[review-lessons]]의 L18641.2). 캐시 끊김은 이유별(`compaction`·`prefix`·`target`·`gap_*`·`unknown`)로 `model_response`에 기록하며 그 관측·판정은 `core/agent/cache_observation.go`가 소유해 본 요청과 refresh 응답이 같은 함수를 쓴다 ([[feature-owned-files]]).

## 위치 정리

- 프롬프트·packet 조립: `core/agent/packet.go`, `core/engine/*_packet.go`
- 역할별 run 설정: `core/engine/compare.go`의 `attemptRole`, 설정 판본은 [[engine-process]]
- 계약 문구 검사 테스트: `RoleFiles`, `RoleInstructions` ([[gate-and-quality-rules]])
