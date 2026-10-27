# 구현 명령을 승인 없이 실행하게 바꾼다 (free-commands)

구현자는 명령 허용 목록과 Task 명령 승인 없이 작업을 진행하고, 엔진은 직접적인 Git 오조작을 예방하며 무출력 명령과 잘못된 후보 생성을 중단한다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 8번 free-commands를 검토·수정해 등록하는 것이다. 사용자는 원래 목적과 방향을 유지한다면 초안 작성과 등록을 요청했다. 이는 기존 기능 결함의 복원이 아닌 실행 정책 변경이므로 defect_of는 없다.

사용자 결정:
- tools.run_allow와 Task 명령 승인 흐름을 제거한다. SSH 사용과 신뢰하는 스크립트 실행은 유지하고 악의적 우회를 막는 sandbox는 만들지 않는다.
- 보호는 사고 예방으로 한정한다. 정상 스크립트의 named remote SSH·로컬 bare push도 놓칠 수 있음을 수용한다. 원격 추적 ref 변화로 push 성공을 확정하거나, 공유 ref 변화를 구현자에게 귀속해 자동 원복하지 않는다.
- 구현 명령은 기본 30분 무출력 한도로 종료하며 실행 설정에서 바꾼다. 출력이 이어지는 명령을 고정 15분 때문에 끝내지 않는다.
- 설계 대화의 PC 명령 승인과 착륙 확인의 별도 명령 허용 목록은 유지한다.

관찰할 결과:
1. 구현자·위임 작업·비교의 구현 run은 일반 argv를 허용 목록 대조·사람 승인 없이 실행한다. 직접 위험 Git·gh·theora 호출에는 이유와 대안을 돌려주며 그 거부를 누적 권한 거부 종료로 바꾸지 않는다. 동일 호출 반복의 무진전 검사는 유지한다.
2. stdout 또는 stderr가 수신되면 무출력 시간을 갱신한다. 캡처 상한 이후 출력도 활동이다. 무출력 만료·사용자 정지 때 프로세스 트리를 종료하고 합류한다.
3. 자기 Task의 HEAD·소유 브랜치 연결·Git 작업 상태가 엔진이 기록한 기대값에서 벗어나면 capture하지 않는다. 변경 파일·실제 index·공유 ref를 자동 원복하지 않으며 원인과 경로를 남겨 기존 attempt 실패 흐름으로 보낸다.
4. Task 명령 승인 도구·CLI·HTTP·콘솔·Telegram·실행 슬롯은 없어지고, 저장된 옛 승인 note는 이력으로만 남아 재기동 후 실행되지 않는다. 비서의 PC 승인은 계속 동작한다.

확인 방법과 시점:
- 검토 전: 구현자가 attempt worktree에서 아래 Task별 계약 검사를 구현한다. 전체 검사는 기존 theora.gate.json의 후보 gate가 한다. gate에 추가할 별도 checks는 모두 []이며, 검토자는 후보에 묶인 Gate results와 테스트 소스를 확인한다. 이번 설계 작성 중 테스트를 실행하거나 통과했다고 주장하지 않는다.
- 핵심 사례: 일반 명령, 옵션 앞의 위험 Git 명령, 거부 뒤 정상 실행·제출, lane·비교 run, 2a 검사 권한, stdout/stderr·잘린 출력·무출력·취소, detached HEAD·직접 commit·중단 뒤 재진입·정상 엔진 merge, 다른 Task·사용자의 공유 ref 변경, 옛 미결/승인 note가 있는 DB, 비서 승인 수명이다.
- 착륙 뒤: 기존 착륙 확인은 격리된 uicheck serve와 브라우저 MCP로 설정 변경·재조회·오류 입력·PC 승인 유지 여부를 확인한다. 운영 세션은 REVIEW-PROTOCOL §8에 따라 새 UI의 1440×900·1024×768·390×844, 라이트·다크를 검수하고 .theora/evidence/free-commands/에 캡처와 확인·미확인 항목을 남긴다. 실제 터치·IME·보조기기 입력은 검토 전 필수가 아니다. 운영 DB·자격을 테스트에 사용하지 않는다.

## 1. 부족한 것

1. 구현 run은 접두 불일치를 tool_denied로 돌려주고 고정 총시간을 실행기에 전달한다(core/agent/tools.go:485–501). 설정도 두 키를 노출한다(core/config/config.go:96–99). 위키의 명령 경계도 이 구조다(docs/wiki/roles-and-agent-loop.md:46–48). 자유 실행·고정 거부·새 설정과 packet/계약 동기화가 필요하다. 담당: free-task-run.
2. 하위 실행기는 총시간 context와 닫힌 환경 목록을 쓰고 stdout·stderr를 별도로 캡처한다(core/gate/gate.go:307–345). 무출력 종료와 구현 명령 전용 자격 축소를 이 실행기에 추가해야 한다. 담당: command-lifetime.
3. 소유 검사는 branch 불일치를 거부한다(core/gitops/worktree.go:158–186). 그러나 이 검사만으로 엔진이 기대한 HEAD가 명령 중 바뀌지 않았음을 보장하지 못한다. 기존 이어받기는 여러 attempt의 소유 tree를 찾고(core/engine/inherit.go:119–149), 실패 자료는 현재 tree에서 patch를 만든다(core/engine/reset.go:131–143). 이상 tree를 다시 후보로 쓰지 않도록 상태 검증·실패·재진입을 함께 닫아야 한다. 담당: task-git-state.
4. 제출하는 2a 검사도 run_allow를 대조한다(core/agent/finish.go:16–24). 실행 도구만 자유롭게 바꾸면 제출이 계속 막힌다. 담당: free-task-run.
5. 실행 설정 저장 요청은 병렬 수와 압축 비율만 받는다(cmd/theora/console_write.go:480–498). 무출력 한도의 표시·검증·원자 저장·다음 run 적용이 필요하다. 담당: command-setting.
6. admission 뒤 승인 명령을 별도 시작한다(core/engine/scheduler.go:71–78). 승인 진입면과 기동을 먼저 함께 닫고, 다음 Task에서 실행 코드를 제거해야 중간 판본도 옛 승인 명령을 실행하지 않는다. 담당: drop-task-approval, drop-command-job.
7. Task 승인 transaction 함수는 비서 승인 writer에서도 사용한다(core/store/assistant_asks.go:120–126, core/store/run_requests.go:66–85). Task 기록 코드를 지우면서 비서 승인을 깨뜨리지 않고 옛 이력도 그대로 열어야 한다. 담당: drop-command-records.

위치·코드에 관한 위 사실은 직접 읽은 checkout 기준이다. 아래 줄 수는 구현 크기의 추정이며 성능 측정이 아니다. 기존 argv 실행기·프로세스 그룹·Clock·설정 writer·events·실패 전이·gate를 재사용하고 새 패키지·표·역할·도구는 추가하지 않는다.

## 2. 명령 실행과 설정

### 2.1 실행기

core/gate에 IdleTimeout을 추가한다. RunCommand에서 양수 IdleTimeout과 총시간 0을 주면 총시간 기본값을 자동으로 붙이지 않는다. 그 밖의 기존 gate·비서·착륙 확인 호출의 총시간 기본 동작은 유지한다. 기존 gate.Run의 전체 deadline은 변경하지 않는다. stdout·stderr의 0보다 큰 수신을 같은 활동 시각으로 모으고 저장 상한 적용 전에 갱신한다. 출력이 없는 시작 시점도 한도의 기준이며, 빈 Write는 갱신하지 않는다. 타이머 만료와 출력 경합은 최신 활동 시각을 재검사하여 판정한다. 종료 후 타이머·drain 작업을 취소·합류하고 기존 프로세스 그룹 종료를 사용한다. Clock 경계는 소비자인 gate가 필요한 최소 형태로 정의하고 실제 구현 run에는 주입 Clock을 전달한다. 전역 타이머나 테스트에서만 쓰는 공개 API는 만들지 않는다.

구현 명령 전용 환경 선택을 Options와 명령별 CommandOptions에 둔다. 기존 gate.Environment의 일반 허용 목록을 넓히지 않고, 해당 선택에만 엔진이 만든 값으로 GIT_TERMINAL_PROMPT=0, GIT_CONFIG_COUNT/KEY_0/VALUE_0로 credential.helper 빈 값, GH_CONFIG_DIR을 run 임시 영역 안의 빈 폴더로 지정한다. GH_TOKEN·GITHUB_TOKEN 등은 기존 닫힌 환경에서 상속하지 않는다. 부모의 GIT_* 설정을 가져오지 않는다. 사용자 홈·SSH 접근을 새로 차단하지 않으며 이 설정을 모든 HTTPS 인증의 차단 보장이라고 쓰지 않는다. 임시 폴더 생성 실패는 실행 전 오류다. 일반 gate 정의 명령·엔진 gitops·호스팅 CLI·비서 PC 명령에는 이 선택을 적용하지 않는다.

### 2.2 구현자 정책

일반 구현자·lane·비교 구현자의 run에서 tools.run_allow 대조를 제거한다. {tmp}는 인자 검증 뒤 확장하고, 확장된 argv의 실행 파일·Git 하위 명령을 검사한 뒤 기존 commandExecutor로 실행한다. 실행 파일은 경로의 마지막 이름을 대소문자 무시·.exe 접미 제거로 비교하며 gh와 theora는 전체 거부한다. Git은 -c/-C의 분리·붙임 값, --git-dir/--work-tree/--namespace/--config-env의 값 형식 등 전역 옵션을 해석한 첫 하위 명령으로 판정한다. 모르는 전역 옵션·빠진 값은 실행하지 않고 수정 가능한 인자 오류를 돌려준다. --version/--help 같은 명령 없는 조회는 별도로 해석한다.

고정 거부 하위 명령은 commit, push, checkout, switch, reset, rebase, merge, cherry-pick, am, update-ref, symbolic-ref, branch, tag, worktree, stash, fetch, pull, bisect, revert다. 목록은 모델이 확장하지 않는다. 거부에는 capture·엔진 동기화·파일 수정 후 submit 등 목적에 맞는 대안을 적고 권한 거부 누적에는 세지 않는다. 같은 요청 반복에 대한 기존 무진전 감지는 유지한다. 실행 파일 이름 변경·별칭·스크립트 내부 호출의 효과까지 추적하지 않는다.

같은 판정 함수를 submit의 2a argv 검증과 실제 gateBaseCommands 실행 준비에서도 사용한다. 2a 명령은 명령별 구현 환경 선택을 적용하되 기존 gate 전체 deadline과 base/candidate 비교 계약은 유지한다. 저장소의 gate 정의·Task checks는 사용자가 정한 검증 계약이므로 자유 실행 도구의 고정 거부를 전역 gate 정책으로 확장하지 않는다.

tools.run_allow·tools.run_timeout의 설정 필드와 구현 packet의 목록·주입을 제거하고 tools.run_idle_timeout 양수 duration, 기본 30m를 추가한다. 제거된 키가 남은 파일은 기존 unknown-key 처리로 경고 후 버리고, 통상 설정 저장이 아는 키만 쓸 때 제거한다. 운영 파일을 개발 중 수정하지 않는다. RunAllow는 착륙 확인 Spec/정의에만 남긴다. 비서·착륙 확인의 내부 RunTimeout과 기본 15분은 유지하며 삭제한 홈 키를 계속 읽는 분기는 만들지 않는다. 토큰·역할 전체 run 시간 제한은 이 Goal에서 제거하지 않는다.

### 2.3 설정 화면

/api/settings의 tools.run_idle_timeout을 실행 설정의 ‘명령 무출력 한도’ duration 입력으로 표시한다. 기본 30m, 양수 duration만 허용하며 임의의 새 최댓값은 두지 않는다. 설명은 ‘출력이 없는 동안만 셉니다. 다음 구현 run부터 적용됩니다.’를 뜻하도록 번역한다. 새 키는 settings 영역에 둔다. 기존 /settings/limits 요청·응답에 run_idle_timeout을 더하고 병렬 수·압축 비율과 함께 한 설정 잠금·검증·임시 파일·rename으로 원자 저장한다. 일부 저장 후 실패하는 두 번의 writer 호출은 금지다. 잘못된 duration·누락·null·0·음수는 400이며 파일·wake를 바꾸지 않는다. JS의 초안·직렬 자동 저장·revision 충돌·늦은 응답·포커스 보존을 확장한다. 열린 구현 run은 시작 값을 유지하고 다음 run부터 새 값을 쓴다.

외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다. 기존 섹션/입력 구조를 재사용하며 새 화면·모달·별도 저장 버튼은 만들지 않는다.

## 3. 자기 Task의 Git 상태

공유 heads/tags/remotes 전체를 스냅샷·원복하지 않으며 원격 조회로 대체하지도 않는다. 정상 동시 변경을 잘못 귀속하지 않고, 정상 스크립트의 원격 쓰기 감지·원복을 보장하지 않는다.

검사 소유자는 engine, 읽기 구현은 gitops다. 소유 경로·owner·실제 checkout·등록 브랜치, HEAD commit, 진행 중인 merge/bisect/rebase/cherry-pick/am 상태를 읽는 최소 API를 기존 Git 어댑터에 추가한다. 엔진이 구현 단계 진입 전에 확정한 기대값을 기존 run note task_git_state로 기록하고 기록 성공 뒤에만 모델을 부른다. 처음 base, 이전 capture 후보, 엔진의 merged/conflict 이동 등 기존 엔진 기록으로 정당화된 상태를 사용한다. MERGE_HEAD가 있는 정상 충돌 해소도 허용하며 구현자가 파일만 고치는 동안 기대된 작업 상태를 유지한다.

구현 반환 뒤와 부모 submit의 Join 뒤 SubmitTree 이전, capture가 add를 하기 전에 검증한다. lane은 부모와 같은 worktree를 쓰므로 부모의 Join 뒤 검증이 최종 경계다. 같은 attempt/round의 재진입은 기록한 기대값을 이어 쓰며 디스크의 바뀐 HEAD를 새 기준으로 삼지 않는다. 명령 후 검증 전에 중단된 경우도 다음 구현 시작 전에 검사한다. 기록·조회 실패를 정상 상태로 취급하지 않는다.

불일치는 expected/actual·경로·원인을 run에 남겨 기존 internal_error attempt 실패로 처리한다. 자동 branch 재연결·reset·index 복원·carry commit을 하지 않는다. 이상 tree는 task_git_changed note로 표시해 salvage 생성·다음 attempt의 이어받기·자동 삭제 대상에서 제외하고 현장 파일을 남긴다. 실패 분류·attempt 상한·조율자의 기존 처리 체계는 바꾸지 않는다. 정상 엔진 이동은 기대값을 해당 기록과 함께 갱신하며 모델이 남긴 commit을 엔진 동기화로 채택하지 않는다. 완료 조건은 오류 문구뿐 아니라 capture/push 미발생과 파일·index·HEAD·다른 ref 불변, 중단 뒤에도 같은 판정이 유지되는 것이다.

## 4. Task 명령 승인 제거와 중간 착륙

free-task-run이 먼저 착륙한다. 이어 drop-task-approval이 request_run 도구·CLI task approve·/task/approve_run·콘솔 카드·Telegram Task 명령 승인 분기와 scheduler 기동을 같은 Task에서 닫는다. 저장된 미결·승인 note가 있어도 새 판본은 실행을 시작하지 않는다. 비서 승인 분기는 유지한다. 이전 Telegram Task 승인 메시지에 대한 답은 저장된 전송 기록으로 과거 Task 카드임만 확인하고 폐지 안내로 끝내며 비서 승인·질문 답·브리핑으로 오인하지 않는다. 새 안내는 notice 영역에 둔다.

그 뒤 drop-command-job은 사용되지 않는 실행 함수·슬롯·수집/합류·교체 대기 참조를 삭제한다. Deps.ApprovedCommand는 현재 비서 Assistant.Command 주입에도 쓰이므로 비서 경로를 삭제하지 않는다. 마지막 drop-command-records는 호출자가 사라진 Task 승인 writer·조회·타입과 TelegramRunRequest의 seq 해석을 제거한다. 비서 승인에 쓰이는 transaction 시작은 비서 writer가 직접 소유하게 옮긴다. 기존 events·Telegram 전송 기록·DB 표는 지우거나 재작성하지 않는다. 과거 request_run에 연결된 넘김은 현재 사람 대기로 되살리지 않으며 필요한 최소 읽기 전용 이력 판정만 남긴다.

삭제된 계약인 ApprovedRun·RunApproval의 전용 테스트/목록은 각각 담당 Task가 제거하고, 혼합 계약의 Task 승인 입력은 해당 부분만 제거한다. 비서 승인·일반 질문·넘김·출처 격리·엔진 종료/교체 검사는 유지한다. 지워진 기능의 부재를 새 소스 문자열 테스트로 검사하지 않는다. 옛 행이 있는 DB에서 재기동 후 외부 효과가 없고 비서 승인은 정상 처리되는 경우를 동작으로 검사한다.

## 5. 하지 않는 것

- 원격 쓰기 차단 보장, 원격 ref 변화의 행위자 추정, force push·공유 ref 자동 원복, 저장소/OS 격리, 임의 스크립트 해석, 새 명령 승인 우회 경로.
- advisor·결정 파일·새 사람 대화·실패 뒤 모델 교체·Task 분할·조율자 전체 삭제·Telegram 전체 삭제.
- 토큰/역할 총시간 한도·attempt 상한·코드 예산 폐지, theora.budget.json 변경, gate 시간·merge 기준 완화.
- 위키 편집·운영 DB/설정/자격 수정. 운영 브리프는 폐지한 Task 승인 안내만 동기화하고 전체 재작성은 하지 않는다.

## 6. Task

모든 Task는 해당 Task 단락과 지정 DESIGN 절·§3을 읽고, 같은 원인의 형제 경로를 함께 고친다. 기존 gate와 독립 검토를 거쳐 Task마다 빌드·엔진 가동을 유지한다. 새 파일명·식별자·테스트명은 §3.2 금지 어휘를 피한다. 테스트는 §3.3 계약 단위로 작성하고 TESTS.md의 해당 패키지 줄만 동기화한다. 아래 checks=[]는 별도 추가 명령이 없다는 뜻이며 전체 검사는 gate가 한다. goal-review는 엔진이 추가한다.

1. **command-lifetime — 명령 실행기에 무출력 종료를 더한다** (production 추가 약 220줄). 읽기: 이 설계 §2.1, DESIGN §3·§6.1·§6.6·§7.3·§13.1. 부족: 2. 완료 조건: 새 TestGateCommandIdle에서 stdout/stderr·상한 뒤 출력·무출력·만료 경합·취소·종료 후 합류를 검사하고 기존 TestGateProcess·TestGateEnvironment의 표를 확장한다. IdleTimeout 선택이 없는 gate/비서 환경은 유지한다. 변경 허용 경로: core/gate/gate.go, core/gate/command_idle.go, core/gate/task_env.go, core/gate/process_test.go, core/gate/contracts_test.go, docs/core/design/06-gate.md, docs/core/TESTS.md. touches: core/gate/gate.go, core/gate/command_idle.go, core/gate/task_env.go, docs/core/design/06-gate.md. deps: 없음. checks: []. brief — 이유: 총시간과 무출력을 구분하고 구현 명령 환경을 좁혀야 한다. 결과: 선택된 명령만 무출력·자격 축소를 쓴다. 방법: 기존 실행기·출력 drain·프로세스 그룹에 수명/환경 옵션을 더하고 §6.1·§6.6을 제자리 수정한다.

2. **task-git-state — 잘못된 Task Git 상태의 후보 생성을 막는다** (production 추가 약 280줄). 읽기: 이 설계 §3, DESIGN §3·§4.3·§4.7·§9.3. 부족: 3. 완료 조건: 새 TestTaskGitState와 기존 TestOwnedWorktree·TestAttemptInheritance에서 정상 충돌 상태, detached/branch/HEAD/작업 상태 변경, 기록 전 실패, 명령 후 중단·재진입, lane 합류, capture 미발생·파일/index/ref 불변·이상 tree 미재사용을 검사한다. 변경 허용 경로: core/gitops/task_state.go, core/gitops/smoke_test.go, core/engine/task_git.go, core/engine/types.go, core/engine/stages.go, core/engine/submit_scope.go, core/engine/attempt.go, core/engine/reset.go, core/engine/inherit.go, core/engine/fake_git_test.go, core/engine/fake_git_contract_test.go, core/engine/contract_task_git_test.go, core/engine/contract_inherit_test.go, docs/core/design/04-execution.md, docs/core/design/09-git.md, docs/core/TESTS.md. touches: core/gitops/task_state.go, core/engine/task_git.go, core/engine/types.go, core/engine/stages.go, core/engine/submit_scope.go, core/engine/attempt.go, core/engine/reset.go, core/engine/inherit.go, docs/core/design/04-execution.md, docs/core/design/09-git.md. deps: 없음. checks: []. brief — 이유: worktree 소유와 기대 HEAD는 ref 목록으로 대체할 수 없다. 결과: 불일치가 잘못된 후보·이어받기로 번지지 않는다. 방법: 기존 소유 검사·run note·실패/재진입 경계를 재사용하고 §4.3·§4.7·§9.3을 제자리 수정한다.

3. **free-task-run — 구현 명령을 허용 목록에서 해방한다** (production 추가·수정 약 290줄, 목록 관련 코드는 삭제). 읽기: 이 설계 §2.2, DESIGN §3·§6.1·§7.3·§7.7·§11.1·§11.3·§11.6·§13.1·§15.5. 부족: 1·4. 완료 조건: 기존 TestRunTool·TestSubmitContract·TestSettingsReload·TestAdjacentBaseCheck와 새 TestTaskCommandPolicy에서 일반 argv, 옵션·경로·.exe 형식, 고정 거부 뒤 계속, 무진전 유지, lane/비교, 2a 제출 및 실제 실행, 열린 run snapshot, 오래된 설정 키 읽기를 검사한다. 변경 허용 경로: core/agent/task_command.go, core/agent/tools.go, core/agent/types.go, core/agent/schema.go, core/agent/finish.go, core/agent/packet.go, core/agent/contract_run_tool_test.go, core/agent/contract_submit_contract_test.go, core/agent/contract_packet_test.go, core/agent/contract_task_command_test.go, core/agent/contract_role_files_test.go, core/config/config.go, core/config/contracts_test.go, core/config/unknown_contract_test.go, core/engine/types.go, core/engine/settings.go, core/engine/compare.go, core/engine/lanes.go, core/engine/stages.go, core/engine/run_temp.go, core/engine/contract_gate_affected_test.go, cmd/theora/run.go, cmd/theora/settings_reload.go, roles/implementer/agent.md, roles/implementer/tools.md, docs/core/design/03-budgets.md, docs/core/design/06-gate.md, docs/core/design/07-agent.md, docs/core/design/11-config.md, docs/core/design/13-security.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/agent/task_command.go, core/agent/tools.go, core/agent/types.go, core/agent/schema.go, core/agent/finish.go, core/agent/packet.go, core/config/config.go, core/engine/types.go, core/engine/settings.go, core/engine/compare.go, core/engine/lanes.go, core/engine/stages.go, core/engine/run_temp.go, cmd/theora/run.go, cmd/theora/settings_reload.go, roles/implementer/agent.md, roles/implementer/tools.md, docs/core/design/03-budgets.md, docs/core/design/06-gate.md, docs/core/design/07-agent.md, docs/core/design/11-config.md, docs/core/design/13-security.md, docs/core/design/15-engine.md. deps: command-lifetime, task-git-state. checks: []. brief — 이유: 実행·제출·packet의 같은 허용 목록 의존을 함께 없애야 한다. 결과: 구현자 경로는 자유 실행·고정 거부·무출력 한도를 일관되게 쓴다. 방법: 기존 역할 분기·commandExecutor·설정 snapshot을 재사용하고 §3.5·§6.1/6.6·§7.3/7.7·§11 머리 예제/11.1/11.3/11.6·§13.1·§15.5를 제자리 수정한다.

4. **command-setting — 실행 설정에 무출력 한도를 넣는다** (production 약 160줄). 읽기: 이 설계 §2.3, DESIGN §3·§11.3·§11.6·§18.9·§18.11, UI 디자인 표준과 UI/UX 원칙. 부족: 5. 완료 조건: 기존 설정 저장/ConsoleSettings 계약에 기본 30m, 양수 duration 저장·재조회·다음 run 반영, 잘못된 값/누락의 파일·wake 불변, 병렬·압축과 원자 저장, 409·늦은 응답·입력/포커스 보존을 넣는다. 변경 허용 경로: core/config/limits.go, core/config/contracts_test.go, core/config/settings_contract_test.go, cmd/theora/console_settings.go, cmd/theora/console_write.go, cmd/theora/console_write_contract_test.go, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/56-settings-save.js, cmd/theora/console/views.js.d/36-compare.js, cmd/theora/console_account_command_test.mjs, core/lang/, docs/core/design/11-config.md, docs/core/design/18-console.md, docs/core/TESTS.md. touches: core/config/limits.go, cmd/theora/console_settings.go, cmd/theora/console_write.go, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/56-settings-save.js, cmd/theora/console/views.js.d/36-compare.js, core/lang/en/settings.json, core/lang/ja/settings.json, core/lang/zh-Hans/settings.json, core/lang/zh-Hant/settings.json, docs/core/design/11-config.md, docs/core/design/18-console.md. deps: free-task-run. checks: []. brief — 이유: 남기는 한도는 사람이 화면에서 바꿀 수 있어야 한다. 결과: 무출력 한도가 저장·표시에 일치한다. 방법: settings 영역 번역과 기존 limits 자동 저장을 확장하고 §11.3·§11.6·§18.9·§18.11을 제자리 수정한다. 착륙 뒤 §0의 화면 검수를 수행한다.

5. **drop-task-approval — Task 명령 승인 진입을 없앤다** (production 삭제 약 280줄, 안내·연결 수정 약 60줄). 읽기: 이 설계 §4, DESIGN §3·§4.5·§7.3·§7.8·§10.1·§10.4·§12.4·§12.6·§13.1·§13.3·§18.2·§18.11·§19.2·§19.4·§19.5. 부족: 6의 진입/기동. 완료 조건: Task 승인 입력만 기존 TaskCommands·ConsoleInbox·Telegram 계약에서 제거하고, 옛 승인 note/전송 기록 fixture가 실행을 만들지 않으며 비서 승인·일반 답·출처 격리는 유지되는 동작을 검사한다. 변경 허용 경로: core/agent/maestro.go, core/agent/types.go, core/agent/loop.go, core/agent/contract_role_tools_test.go, core/agent/contract_role_files_test.go, core/engine/scheduler.go, core/engine/contract_approved_test.go, core/engine/contract_approved_run_test.go, core/engine/contract_task_command_history_test.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/console_write.go, cmd/theora/console_project_detail.go, cmd/theora/console_inbox.go, cmd/theora/telegram_notices.go, cmd/theora/telegram_poll.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/views.js.d/14-base.js, cmd/theora/tasks_contract_test.go, cmd/theora/console_inbox_contract_test.go, cmd/theora/console_route_inbox_test.mjs, cmd/theora/language_notice_contract_test.go, cmd/theora/telegram_project_contract_test.go, cmd/theora/contracts_test.go, core/store/telegram.go, core/lang/, roles/maestro/agent.md, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/OPERATOR-BRIEF.md, docs/core/TESTS.md. touches: core/agent/maestro.go, core/agent/types.go, core/agent/loop.go, core/engine/scheduler.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/console_write.go, cmd/theora/console_project_detail.go, cmd/theora/console_inbox.go, cmd/theora/telegram_notices.go, cmd/theora/telegram_poll.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/views.js.d/14-base.js, core/store/telegram.go, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json, roles/maestro/agent.md, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/OPERATOR-BRIEF.md. deps: free-task-run. checks: []. brief — 이유: 명령이 자유로워진 뒤에도 옛 승인 실행이 살아나면 안 된다. 결과: 모든 Task 승인 진입과 scheduler 기동이 동시에 닫힌다. 방법: 기존 경로에서 해당 분기만 제거하고 과거 Telegram 카드는 notice 영역의 폐지 안내로 끝낸다. §4.5의 시작 규칙·§7.3/7.8·§10.1/10.4·§12.4·§13.1/13.3·§18.2/18.11·§19.2/19.4/19.5와 운영 브리프의 Task 승인 안내를 제자리 동기화한다. 비서 승인 분기는 유지하며 착륙 뒤 §0의 화면 검수를 수행한다.

6. **drop-command-job — 승인 명령 실행 슬롯을 걷어낸다** (production 삭제 약 170줄). 읽기: 이 설계 §4, DESIGN §3·§4.5·§15.4·§12.6. 부족: 6의 실행 코드. 완료 조건: ApprovedRun 전용 테스트·목록을 삭제하고 기존 엔진 종료/교체·비서 명령 검사에서 비서 Command 주입, 종료 합류, 교체 대기가 정상 동작함을 유지한다. 변경 허용 경로: core/engine/approved_run.go, core/engine/types.go, core/engine/maestro_actions.go, core/engine/contract_approved_test.go, core/engine/contract_approved_run_test.go, core/engine/contract_assistant_handover_test.go, core/engine/fixture_test.go, docs/core/design/04-execution.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/approved_run.go, core/engine/types.go, core/engine/maestro_actions.go, docs/core/design/04-execution.md, docs/core/design/15-engine.md. deps: drop-task-approval. checks: []. brief — 이유: 기동을 닫은 뒤 사용되지 않는 실행 소유권도 없애야 한다. 결과: Task 승인 실행 함수·approved 슬롯이 사라지고 비서 실행은 남는다. 방법: backgroundSlots의 수집/합류/교체 참조와 RequestRun action을 제거하고 §4.5·§15.4를 제자리 수정한다. 비서가 사용하는 Deps.ApprovedCommand는 삭제하지 않는다.

7. **drop-command-records — Task 승인 저장 코드를 걷어낸다** (production 삭제 약 280줄, 비서 transaction 이동·이력 판정 약 40줄). 읽기: 이 설계 §4, DESIGN §3·§5.1·§12.4·§12.6·§19.2·§19.5. 부족: 7. 완료 조건: RunApproval 전용 계약을 제거하고 새 TestTaskCommandHistory에서 과거 미결/승인/완료 note와 Telegram 기록을 가진 DB를 다시 열어 이력 원문 유지·현재 승인/넘김 비활성·외부 실행 없음, 기존 TestAssistantDecisions에서 비서 승인 결정의 원자성과 수명을 검사한다. 변경 허용 경로: core/store/run_requests.go, core/store/assistant_asks.go, core/store/telegram.go, core/store/maestro_status.go, core/store/contract_run_approval_test.go, core/store/contract_assistant_decisions_test.go, core/store/contract_task_command_history_test.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: core/store/run_requests.go, core/store/assistant_asks.go, core/store/telegram.go, core/store/maestro_status.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/19-notify.md. deps: drop-command-job. checks: []. brief — 이유: Task 승인 삭제가 공유 transaction과 과거 기록을 깨뜨리면 안 된다. 결과: 활성 Task 승인 저장 API 없이 비서 승인과 이력 열기가 유지된다. 방법: 비서 writer가 transaction을 소유하고 과거 기록은 읽기 전용으로만 판정하며 §5.1의 관련 설명·§12.4/12.6·§19.2/19.5를 제자리 수정한다. DB 표/행과 운영 데이터는 바꾸지 않는다.
