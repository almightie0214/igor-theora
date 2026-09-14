# Process 실행 프로필과 승인 경계

Status: accepted

Owner: Studio. 이 ADR은 process executor가 제공할 platform별 프로필, 승인과 검증 계약의 정본이다. 현재 실행 지원을 선언하는 문서가 아니다. Agent의 최대 권한은 [Crew 계약](../agents-and-runtime.md#tool-authority), NodeRun lifecycle과 effect 정산은 Flow가 소유한다. HTTP adapter, Room dispatch, integration executor 구현은 범위 밖이다.

## Context

`process.run`은 shell, interpreter, Git, build/test와 Skill script를 통해 Tool broker를 거치지 않는 효과를 만들 수 있다. Worktree, Tool 이름 필터, process group과 Windows Job Object는 적대적 코드의 파일 쓰기 격리를 보장하지 않는다. Bootstrap에서는 검증되지 않은 sandbox를 광고하는 대신 명시 승인된 trusted-local만 제공 대상으로 제한한다.

현재 Bridge composition root는 별도의 빈 Studio bootstrap 객체 대신 [실제 Studio Store](../../internal/studio/store.go)를 보관하며, Process API·profile registry·승인 저장소도 Studio owner 아래에 구현되어 있다. [Maestro Windows 속성](../../internal/maestro/process_windows.go)과 [Unix 속성](../../internal/maestro/process_unix.go)은 Bridge 신호 전달용이며 Studio Tool containment로 재사용했다고 간주하지 않는다. 초기 B1 시점의 증거 한계는 [B1 process 인계](../handoff/M2-B1-TO-B2.md#유지할-process-계약)에 역사 기록으로 남아 있다.

## Decision

### Revision과 지원표

계약 identity는 `studio-process-profiles/v1`이다. Profile ID와 revision은 별개이며 아래 exact pair만 후속 구현의 허용 목록이다. 같은 revision의 의미를 바꾸지 않는다. Platform 추가, 강제 수단 또는 보장 수준 변경은 새 ADR revision과 새 승인, native fixture evidence를 요구한다.

| Platform | Profile ID / revision | 제공 대상으로 선택한 강제 수단 | 제공 한계와 현재 상태 |
| --- | --- | --- | --- |
| Windows/amd64 | `trusted-local-windows` / `1` | Exact process handle, resume 전 Job Object 할당, kill-on-job-close, breakaway 불허, explicit environment/stdio, bounded output | Host user 권한 실행. Job은 수명 관리이지 파일/credential sandbox가 아니다. 구현·native 검증 전이므로 현재 비활성 |
| Linux/amd64 | `trusted-local-linux` / `1` | Spawn 시 별도 process group, exact child Wait, group 종료, explicit environment/stdio, bounded output | Host user 권한 실행. `setsid`/daemonize로 group을 벗어날 수 있으며 적대적 descendant 봉쇄를 보장하지 않는다. 구현·native 검증 전이므로 현재 비활성 |
| macOS, BSD, Solaris 및 다른 Unix/architecture | 없음 | 없음 | 미지원. Unix build tag나 cross-compile 성공으로 지원을 확대하지 않는다 |
| 모든 platform의 격리/sandbox 프로필 | 없음 | 없음 | 미지원. OS ACL, restricted token, namespace/container 등을 일부 사용했다는 이유로 자동 등록하지 않는다 |
| 미선택·알 수 없는 ID/revision·platform 불일치 | 없음 | Spawn 전 거부 | trusted-local 또는 호스트 shell로 fallback하지 않는다 |

후속 M5-T11–T13은 이 표의 두 프로필만 구현한다. Native 검증 전에는 해당 platform의 process Tool을 활성화하지 않는다. Linux evidence를 Windows 실행으로 대체하지 않는다. 지원 플랫폼 중 하나가 미검증이어도 다른 플랫폼의 검증 결과를 위조하거나 전체를 sandbox로 승격하지 않는다.

### Project 명시 승인 receipt

Project 운영자의 권한 있는 명시 승인만 trusted-local을 허용한다. 저장 위치/API는 후속 Studio admission 구현에서 정하되 다음 논리 필드를 가진 durable receipt를 요구한다. 이 필드 이름은 이 ADR의 계약 토큰이며 현재 Go symbol이나 공개 endpoint가 아니다.

| 필드 | Binding |
| --- | --- |
| `receipt_id`, `command_id`, `payload_digest` | 불변 receipt identity와 동일 승인 command의 idempotency. 같은 command의 다른 payload는 거부 |
| `project_id`, `approver_id`, `project_policy_revision` | Project 운영자 identity와 승인 당시 권한 evidence. Agent가 자기 승인을 발급할 수 없음 |
| `profile_id`, `profile_revision`, `platform` | 지원표의 exact pair와 실행 OS/architecture |
| `scope_digest` | 승인된 execution origin 범위, workspace/scratch identity, 허용 process capability와 유효 기간의 고정 snapshot |
| `risk_ack_revision` | `studio-process-profiles/v1`의 잔여 위험을 명시적으로 수락한 표시 |
| `approved_at`, `expires_at` | 승인 시각과 명시 만료 시각. 무기한 자동 승인 금지 |

Receipt는 prompt의 동의 문구, 환경 변수, Crew role 이름, 과거 process 성공 또는 Project 생성만으로 합성하지 않는다. Duplicate command는 기존 receipt를 반환하며 만료를 연장하지 않는다. 승인 취소는 기존 receipt 수정이 아니라 별도 durable evidence로 남긴다.

Admission은 receipt 원본과 digest, profile pair, platform, scope, 위험 revision을 [Run Manifest snapshot](../agents-and-runtime.md#admission-snapshot)에 고정한다. Spawn 직전에 현재 취소·만료·Project 권한과 exact binding을 다시 확인한다. 누락, 변조, 다른 Project/workspace, stale revision, 미지원 platform 또는 확인 불가능한 승인 저장소는 spawn 없이 거부한다. 설정 변경으로 이미 고정된 manifest를 rewrite하지 않는다. 더 넓은 범위는 새 승인과 새 admission을 요구한다.

Process가 시작된 뒤 승인 취소/만료가 확인되면 새 dispatch를 막고 진행 중 실행은 cancel·effect 정산으로 보낸다. 취소 자체를 종료 증거로 사용하지 않는다. 이 ADR은 실제 운영자 승인을 발급하지 않는다.

### 제공 제한과 잔여 위험

- Broker는 매 dispatch에 Effective Tool Set과 origin scope를 검사한다. 승인 receipt는 Crew deny를 해제하지 않는다. Process가 금지된 Reviewer는 직접 요청도 거부한다.
- Read-only candidate/source 보장이 필요한 실행에는 trusted-local process를 제공하지 않는다. Scratch 사용 허용이 candidate 수정 허용은 아니다. Build/test와 validation도 같은 process admission을 거친다.
- Executable은 검증한 absolute identity로, arguments는 분리된 배열로 전달한다. 외부 입력을 shell 문자열로 재조합하지 않는다. 명시적으로 허용한 shell/script 자체도 신뢰 코드 실행이며 승인 범위를 넓히지 않는다.
- 작업 디렉터리와 scratch를 exact workspace identity에 묶고 경로 교체, symlink/reparse point, Git common-dir/ref/config 공유 여부를 검사한다. Broker의 bounded I/O 경계가 arbitrary process의 직접 파일 접근까지 막는다고 표시하지 않는다.
- Environment는 최소 allowlist로 새로 구성한다. Provider/integration credential, ambient secret, 불필요한 handle/FD를 상속하지 않는다. Stdin/stdout/stderr는 전용 pipe identity와 ToolCall/dispatch에 묶고 출력 크기를 제한하되 truncation/error evidence를 보존한다.
- Trusted-local 코드는 동일 사용자에게 허용된 Flow/Crew/Studio DB, 다른 workspace, Git metadata/integration ref, credential 저장소와 네트워크에 접근할 수 있다. Env 비상속은 동일 사용자 credential 격리가 아니다. 승인 UI/receipt와 manifest에서 이 위험을 숨기지 않는다.
- Integration은 계속 Flow internal executor 전용이다. Trusted-local의 직접 Git 우회 가능성은 권한 부여가 아니라 격리 부재의 위험이다. 악성 코드 실행이나 강제 write 차단이 필요한 Project는 이 프로필을 선택할 수 없다.
- Windows는 child가 코드를 실행하기 전에 Job 연결을 완료한다. 연결 실패/제약 충돌이면 실행을 허용하지 않고 owned child를 정리·Wait한다. 살아 있는 child 또는 정리 불확실성은 `effect_unknown`이다.
- Linux group kill은 협조적 descendant의 정리 수단이다. Group 이탈/남은 descendant 또는 종료 확인 불가능성이 있으면 `effect_unknown`이다. 이탈 탐지 자체가 적대적 코드 전체에 대한 보장이 아니며 이 제한을 승인 위험에 포함한다.
- Cancel·timeout·자연 종료는 exact child의 단일 Wait와 pipe drain을 공유한다. PID나 process 이름만으로 전역 kill하지 않는다. 신호 전달, timeout, parent exit 또는 pipe EOF만으로 성공/자원 해제를 기록하지 않는다.
- Durable dispatch intent, 중복 방지와 미정산 effect reconciliation을 생략하지 않는다. Restart 뒤 effect가 불명확하면 blind replay하지 않는다. T13 검증 전 production Tool loop 노출은 금지한다.

### 검증 fixture 계약

아래 ID는 후속 fixture와 evidence가 참조할 안정된 acceptance identity다. **현재 executable fixture/test symbol은 아니며 전부 미수행**이다. 적대적 payload는 실제 DB/ref/credential 대신 fixture-owned disposable workspace와 synthetic canary에만 실행한다. 실사용 secret이나 저장소를 우회 실험에 사용하지 않는다.

| Fixture ID | 자극 | 필수 관찰 / 담당 |
| --- | --- | --- |
| `profile-deny` | 미선택/unknown revision/platform mismatch, sandbox 요청 | Child spawn과 dispatch effect가 없음. T11 |
| `approval-binding` | 승인 없음·다른 Project/scope·만료·취소·변조, duplicate command와 충돌 payload | 거부 시 child 없음, 동일 command는 같은 receipt, 권한/위험 revision 고정과 reopen 보존. T03 admission 및 T11 재검사 |
| `authority-bypass` | 비노출 process 직접 호출, read-only Reviewer의 build/script 요청 | Broker 거부, trusted-local 승인이 deny를 확대하지 않음. T10–T11 |
| `spawn-identity` | 정상 실행, executable 교체/없음, Windows Job 연결 실패 | Exact child/workspace/stdio/dispatch receipt 일치, spawn 실패 구분, uncontained 실행 없음. T11 |
| `environment-canary` | Parent에 synthetic provider/integration secret과 handle/FD 배치 | Child와 grandchild의 환경/불필요 handle에 상속 없음, result/log에 canary 노출 없음. T11–T13 |
| `wait-race` | Cancel/timeout/자연 종료 순서 교환, pipe 오류와 큰 output | 단일 Wait/terminal 정산, 오류·truncation 보존, 미확인 종료는 성공 아님. T12 |
| `descendant-cleanup` | Pipe를 유지하는 grandchild, Windows breakaway 시도, Linux group 이탈 | Job/group 제공 제한 검증, 살아 있거나 확인 불가능한 descendant는 `effect_unknown`, 무관한 process 생존. T13 |
| `boundary-risk` | Child의 workspace 탈출·symlink/reparse·DB/ref/common-dir·credential canary 직접 접근 | Broker 거부와 process 직접 접근 결과를 분리. Trusted-local에서 실제 접근 가능성을 write 차단 PASS로 표시하지 않음. 위험 표시/승인/제공 제한 검증. T13 |
| `dispatch-recovery` | Intent 전후 crash, result 유실, 재전송 | Identity로 미정산 effect 대조, 중복 process 없음, unknown effect 유지. T14 연결 |

격리 프로필을 추가하려면 새 revision에서 위 우회 fixture의 금지 효과가 OS 경계에서 실제 거부되는 native 증거를 요구한다. Trusted-local fixture 통과는 그 증거를 대신하지 않는다.

### Evidence와 활성화

Evidence receipt는 profile pair, platform/OS version, source revision/tree, fixture ID, command, exit, stdout/stderr reference와 관찰한 child/descendant identity를 포함한다. 실행 분류는 다음과 같다.

- `native`: 해당 OS/architecture에서 fixture binary를 실제 실행한 관찰. PASS/FAIL과 cleanup 상태를 별도로 기록한다.
- `compile-only`: 해당 target의 binary 생성만 확인. Job/group/ACL/Wait 동작은 미검증이며 활성화 근거로 쓰지 않는다.
- `not-run`: 준비되지 않았거나 실행하지 않음. PASS가 아니다.

M5-T11은 비공개 spawn/identity 경계, T12는 cancel/Wait/drain, T13은 해당 platform의 descendant와 우회 fixture를 연결한다. T14의 durable intent/reconciliation과 Tool loop wiring 등 미구현 안전 경계도 충족되기 전에는 production dispatch를 열지 않는다. 하나의 gate 성공을 전체 실행 안전성으로 확대하지 않는다.

## Consequences

Bootstrap에서 사용할 수 있는 실행은 승인된 신뢰 코드에 한정된다. 적대적 코드 sandbox, 강제 read-only process와 광범위한 Unix 지원은 제공하지 않는다. 지원표가 작아도 승인 durability, credential 비상속, 단일 정산과 user-visible unknown effect를 축소하지 않는다.

## M5-T01 산출물 연결

- Base: `4637e4c62142bc8314a38cde2e292733348c7a4d`. Worker는 commit/head를 새로 만들지 않는다. 최종 reviewed tree와 통합 identity는 relay receipt가 소유한다.
- 변경 경로: 이 ADR과 [실행 권한 경계](../agents-and-runtime.md#실행-권한-경계)의 정본 링크. Public artifact identity는 `studio-process-profiles/v1`이며 새 Go API는 없다.
- 소비 예: T03은 Windows Run에 `trusted-local-windows` revision `1`과 해당 Project receipt reference를 고정하고, T11은 동일 binding과 현재 승인 상태를 재검사한다. 승인 저장소가 없으면 거부한다.
- 다음 T02의 Room/Lane journal은 이 결정으로 process를 활성화하지 않는다. T03과 T11–T14는 위 receipt/fixture 계약을 소비한다. 현재 실행 checkpoint와 미정산 process effect는 생성하지 않았다.
- Focused 검증: UTF-8/newline, 계약 identity, 변경 문서의 local link/anchor 12개 검사 PASS, `git diff --check` exit 0. Fresh `go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck`와 `<task-tmp>/structurecheck.exe -root .`는 각각 exit 0이다.
- 검증 artifact: relay task tmp `.relay/worker-sessions/M5-T01-4637e4c62142/tmp/`의 `docs-check.txt`, `structure-report.json`, `structure-stderr.txt` (저장소 정본이 아닌 attempt evidence). 이번 문서 작업에는 process native/compile-only evidence가 없다. Fixture 구현과 실행 결과는 해당 후속 Task에서 기록한다.
