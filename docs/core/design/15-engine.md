## 15. 엔진 프로세스

프로세스 수명은 실행 선택과 다르다. 엔진이 켜져 있어도 Task를 선택하지 않으면 대기하며, Task 종료 요청은 부모·UI 종료 요청이 아니다. 실행 의도·단계·재진입의 정본은 [§4](04-execution.md), 명령 표와 status 출력은 [§10](10-cli.md), 설정 키는 [§11](11-config.md)이다. 이 장은 그 작업을 담는 부모·자식·UI, 깨우기, 바이너리 교체와 설정 다시 읽기를 정한다.

### 15.1 부모·자식과 냉기동

`theora run`은 foreground 감독 부모다. 부모는 자식 띄우기·기다리기·재기동·교체·빠른 실패 복귀·정상 종료와 자기 관찰 기록만 맡고 프로젝트 Store·worktree·Maestro는 만지지 않는다. 같은 바이너리를 `run --child <같은 인자>`로 띄워 기다리며 engine·냉기동·DB 실행 계약 지원 확인·수정 Goal 등록·Reset·attempt 재진입과 `run.lock`은 자식이 소유한다. 내부 `--child`는 사용자가 직접 실행하는 명령이 아니다. 자식은 보통의 `os/exec`로 같은 콘솔·프로세스 그룹에서 실행하고 stdin·stdout은 상속한다. stderr는 launch마다 비우고 그대로 부모 stderr에 쓰면서 마지막 64 KiB를 메모리에 둔다. 부모는 실행기의 별도 그룹/Job을 만들거나 자식에게 신호를 전달하지 않는다. 터미널 Ctrl+C가 부모·자식에 함께 닿고 부모는 자식이 끝나길 기다리며 다시 띄우지 않는다 (`cmd/theora/parent.go`의 `launchChild`, `childStderr`).

**냉기동 권한.** 사람이 켠 감독 부모는 부모·자식 중복을 확인하고 자기 신원을 발행한 뒤 내부 자식 인자로 냉기동 표시를 넘긴다. 환경 변수로 넘기지 않는다. 자식은 표시가 있으면 `execution-control.lock`과 `run.lock` 아래 공유 UI 지원 확인·필요한 백업·전환·실행 선택 초기화를 하고 `run.state.cold_done`에 그 부모 pid를 기록한다. 부모는 그 완료를 확인한 뒤 launch에는 표시를 넘기지 않는다. 첫 자식이 완료 전에 끝나면 다음 자식이 표시를 받아 절차를 마치며, 완료 뒤 자동 교체·실패 재시도는 선택·자동시작·세대를 유지한다. 기존 부모나 살아 있는 자식이 있거나 pid를 확인할 수 없으면 거부한다.

공유 UI 포트에 bind할 수 있으면 UI가 없는 것으로 본다. bind가 안 되면 `/run`의 200과 `Theora-Execution-Control: 1`을 확인해야 한다. 응답 없음·알 수 없는 서비스·미지원 UI는 백업·활성화·엔진 작업 전에 자식이 거부하고 지원 바이너리로 UI를 다시 띄우도록 안내한다. 단순히 포트를 사용 중이라는 이유로 지원하는 UI라고 보지 않는다 (`cmd/theora/parent_ui.go`의 `checkParentUIExecution`).

자식의 `checkChildExecution`은 시작 때 DB 실행 계약 지원과 별도 부모 기록의 `protocol`을 함께 확인한다. 같은 경로 교체를 지원하는 부모의 protocol은 2다. 어느 쪽이든 부족하면 아무 작업도 시작하지 않고 `run.state.parent_restart_required`를 남긴 뒤 exit 0한다. 부모는 이를 정상 종료로 처리하므로 빠른 실패 복귀나 수정 Goal 등록 없이 끝난다. 자식도 살아 있는 지원 부모를 확인하며, 부모는 프로젝트 DB를 읽어 launch를 허가하지 않는다. 실행 파일 내부 `__execution-contract`의 parent·child·activate 응답은 인자 해석·설정 읽기 전에 응답한다. `__rebuild-skip`도 exit 0과 `1`로 응답하여 그 조회를 요구하는 부모가 새 자식을 실행하고 자식의 protocol 검사에서 정상 종료할 수 있게 한다. 같은 경로 교체 부모는 이 조회를 호출하지 않으며 부모 지원 판정은 자식의 시작 검사 하나가 소유한다 (`cmd/theora/execution_contract.go`).

계약 0 DB는 새 부모의 냉기동 표시를 받은 자식에서 `.theora/backups/execution-0-*.sqlite3`의 일관된 독립 백업 뒤 원자적으로 계약 1로 바뀐다. 백업·DB 전환 규칙은 [§5](05-storage.md)다. 계약 1 냉기동은 선택·자동시작을 비우고 generation을 올리되 요청 순서·paused·attempt·run 자료를 유지한다. `--start`는 초기화 뒤 별도 프로젝트 전체 시작 명령이다. `--until`은 전환·선택 변경 전에 안내와 exit 2로 거부한다. 남은 `runtime/halt`는 지운다. store·백업·전환 실패는 exit 1이며 엔진 작업을 시작하지 않고 자료를 남긴다. 냉기동 완료 기록이 있는 자동 자식 교체·실패 재시도는 초기화를 하지 않는다.

`.theora/data/run.lock`은 O_EXCL 생성과 pid 기록으로 소유한다. 프로젝트 냉기동과 엔진 실행은 자식 pid를 기록한다. 부모는 신원 발행의 중복 검사 중에만 같은 잠금을 잠깐 잡아 부모 pid를 쓰고 첫 자식 실행 전에 놓는다. 이미 있으면 기록된 pid가 살아 있거나 읽을 수 없을 때 거부하며, 죽은 pid이면 stale 파일을 지우고 한 번 다시 잡는다. 종료 때 지운다. pid 재사용과 stale 파일을 동시에 지우는 경합은 이 방식의 한계다 (`cmd/theora/run.go`의 `acquireLock`).

`.theora/data/execution-control.lock`은 냉기동과 계약 0 제어의 쓰기·신호·기동을 직렬화한다. 파일은 유지하고 열린 파일의 OS 배타 잠금으로 소유하며 프로세스 사망 때 OS가 해제한다. 지우고 다시 만들면 소유권이 다른 파일로 갈라질 수 있고 Windows의 열린 핸들과도 충돌하므로 삭제하지 않는다. 경합은 `codex.LockFile`의 100 ms 간격·취소 가능한 대기다. 이 잠금은 요청 ctx에 5초 상한을 씌운 뒤 busy 오류로 끝난다. 잠금 안에서 DB 계약을 다시 확인한다. 자식이 계속 소유하는 run.lock과 달리 이 잠금은 살아 있는 자식에 대한 제어 요청에도 쓸 수 있다 (플랫폼 예외는 §3, `core/codex/auth.go`의 `codex.LockFile`을 엔진이 자기 timeout으로 부른다).

**자식 시작 검사.** 저장소·하네스 계약·gate 정의·역할 context를 검사한다. gate 부재는 INFO `gate: none`으로 허용하고 head에 알려진 표지가 있으면 gate 정의 안내를 WARN으로 남긴다. 존재하지만 잘못된 gate는 exit 2다 (§6). implementer·reviewer·maestro·briefer 각각 목록 provider 중 하나라도 client를 만들면 시작하며 `ErrAccountExhausted`도 통과한다. 빠진 provider는 INFO `role provider unavailable at start`이고 역할 전체에 사용할 client가 없으면 시작 실패다 (§8).

hosting은 프로젝트 브랜치에 upstream이 있고 `gh auth status`가 0일 때만 on이며 아니면 off로 시작한다. INFO `upstream: <remote>|none; hosting: on|off`를 한 번 남긴다. gh 확인은 `GH_PROMPT_DISABLED=1`·`GH_NO_UPDATE_NOTIFIER=1`로 수행한다. hosting 판정은 자식 시작 때 한 번이며 status·usage·ui·gate는 이를 요구하지 않는다. upstream 모드는 자식 안에서 캐시하고 재시작 때 다시 판정한다. 로컬 모드의 ref 초기화·게시와 checkout 전진은 [§9](09-git.md)다 (`cmd/theora/run.go`의 `assembleRunDeps`, `runHosting`, `core/engine/goal_branch.go`).

### 15.2 감독·종료·재진입

| 자식 종료 | 부모 동작 |
| --- | --- |
| 0 | 부모도 exit 0 |
| 2 (인자·설정 오류) | 부모도 exit 2. 재시작 없음. 교체 직후 실패 검사는 아래 경계를 먼저 적용 |
| 3 (교체 요청) | 시작 때 고정한 `<bin>`의 후보를 이름 바꾸기로 설치하고 같은 `<bin>`으로 다시 시작. 후보가 없으면 그대로 다시 시작 |
| 그 밖 (panic·오류) | 10초 뒤 같은 바이너리로 계속 재시도. 10분 안의 실패가 3회 모이면 반복 실패를 기록하고 알림 |

`<bin>`은 부모 시작 때 `os.Executable()`의 symlink를 해소해 한 번 정한 진입 경로이며 내부 자식 인자 `--binary`로 넘긴다. 부모는 exit 3에서 `<bin>.lock`을 기다려 잡고 `<bin>.new version`의 전체 revision을 확인한다. `<bin>`을 `<bin>.old-<옛 revision 12자>`, `.new`를 `<bin>`으로 옮긴 뒤 같은 경로로 자식을 띄우고 `parent.state.installed`를 새 revision으로 기록한다. `.new`가 없으면 같은 경로를 그대로 띄운다. 중간 실패는 이미 옮긴 것을 되돌리고 WARN 후 옛 바이너리를 다시 띄운다. 정체는 실행한 바이너리의 version으로 확인하며 옆 파일이나 runtime의 다음 경로 파일은 쓰지 않는다.

수용한 교체 바이너리가 빠른 실패 구간에 0·3 이외의 코드로 끝나면 DB 계약과 무관하게 직전 바이너리로 되돌리고 WARN을 남긴다. 복귀 자식도 자기 시작 경계에서 DB 계약과 부모 protocol 지원을 확인하며 부족하면 `parent_restart_required`와 exit 0으로 끝난다. 저장 변경이 이전 판독기의 의미를 깨지 않는 전제는 §5.2가 정한다. 복귀는 실패한 `<bin>`을 `<bin>.failed-<새 revision 12자>`로 옮기고 `.old-*`를 `<bin>`으로 되돌리는 이름 바꾸기다. installed도 옛 revision으로 되돌린다. 실패 revision을 메모리에 두고 복귀 launch·재시도에만 `THEORA_REBUILD_SKIP`을 붙이며 다음 교체 자식에는 넘기지 않는다. 복귀 자식이 그 head를 마지막 빌드 시도로 삼아 같은 head의 재교체를 막는다. 부모 재시작은 이 메모리를 비우지만 수정 Goal은 id로 중복을 막는다 (`cmd/theora/parent.go`의 `parentExit`, `replacementFailed`, `parentReplacement`).

부모는 빠른 실패 복귀 때 `parent.state.replace_failed`에 실패 revision·종료 코드·stderr 끝 8 KiB·시각을 남긴다. 복귀해 뜬 빌드 엔진은 시작 때 이 기록을 읽어 자기 프로젝트에 정해진 수정 Goal을 등록·선택한다. 자식은 부모 기록을 지우지 않으며 부모가 다음 교체의 빠른 실패 구간이 지나면 비운다. id는 `replace-<head 12자>`, Task는 `startup-fix`이며 design은 없다. Goal·Task spec은 시작 실패 원인 수정과 재현 테스트 추가를 요구하고, 리뷰 전 필수 검사는 추가한 재현 테스트의 `go test` 명령만 둔다. build·vet·전체 검사는 gate가 맡아 작업 루트에 실행 파일을 만들지 않는다. touches·allowed는 `core`·`cmd/theora`·`docs/core`·`roles`로 원인 위치를 조사할 수 있게 한다. JSON은 `graph.ParseGoalSpec`으로 검증한 뒤 `Store.AddGoal`로 등록하고 `ExecutionControl`의 generation으로 Goal 시작을 선택한다. 같은 id가 있으면 등록·시작 모두 건너뛴다. 검증·DB 열기·조회·등록·선택·닫기의 실패는 단계와 오류를 WARN으로 남기고 엔진 기동을 계속한다. 계약 비활성 DB도 선택 실패를 이 경로로 처리한다. 복귀를 모델·네트워크 가용성에 묶지 않으므로 issue 사본 생성이나 모델 호출을 하지 않는다 (`addStartupGoal`).

wake 포트 점유는 같은 바이너리 재시도로 풀 수 없으므로 부모는 exit 1로 끝낸다. 그 밖의 반복 실패는 모델 판단 없이 10초 간격으로 계속 재시도한다. 10분 안에 세 번 실패하면 부모가 `restart_failing`에 시작 시각·횟수·마지막 종료 코드·stderr 끝을 남긴다. 그 뒤 자식이 10초 빠른 실패 구간을 넘겨 돌면 `restart_failing`을 지우고 `restart_steady`에 시각을 남긴다. UI는 실패·정상화 사건마다 받은편지함과 Telegram으로 한 번 알리며 정상화되면 실패 행은 빠진다 (§19). 재기동을 프로젝트 Store·모델·네트워크 가용성에 묶지 않기 위해 부모 Maestro 호출·일회 실행·Engine failure packet·restart 도구는 두지 않는다.

프로세스 종료와 자동 교체는 engine context를 취소하여 진행 중 요청·도구 프로세스를 멈춘다. stage·백그라운드 작업·빌드를 취소하고 하나의 30초 상한 안에서 기다린 뒤 마지막 완료 수집으로 결과를 기록한다. 열린 run은 interrupted로 닫고 진행 중 Task·worktree는 다음 시작 절차에 맡긴다 (§4). 프로젝트 이탈의 `Engine.Leave(ctx)`는 같은 취소·합류·마지막 수집 단계를 쓰되 30초 상한과 호출자 취소로 합류를 끊지 않는다. Run의 취소 함수·완료 채널·이탈 의도는 외부 작업 중 잡지 않는 수명 잠금으로 발행한다. Leave는 그 잠금 아래 Run에 먼저 취소를 보내고 나서 tick 잠금 아래 새 시작을 막는다. 설계 발행 등의 네트워크 대기가 tick 잠금을 쥐고 있더라도 취소 전달을 막지 않기 위해서다. 이후 Run 반환과 모든 worker 종료를 기다린 뒤 마지막 기록 결과를 돌려준다. Store는 Leave가 반환한 뒤에만 닫을 수 있다. 프로세스 종료는 프로세스 자체가 남은 일을 끝낼 수 있지만, 프로젝트 이탈은 같은 프로세스 안의 다른 프로젝트가 계속 돌기 때문에 worker 합류를 생략할 수 없다. 자동 교체에서는 정리가 성공해야 경로 없는 `ErrRestartInto{}`를 반환하고 자식이 run.lock을 놓은 뒤 exit 3한다. 새 자식은 Reset과 실행 기록 기반 재진입을 한다. 부모가 attempt를 복원하거나 새 저장 상태를 만들지 않는다 (`core/engine/scheduler.go`의 `Run`, `stop`, `cmd/theora/parent.go`의 `runChild`).

부모는 교체돼도 옛 바이너리로 남는다. 부모 코드 변경은 사람이 부모를 재시작해야 하며 CLI가 필요한 경우만 표시한다 (§10.5). 자식을 바꿀 수 있는 경계와 부모를 바꾸는 경계를 섞지 않기 위해서다.

### 15.3 사건과 wake

엔진은 시작 때 한 번 tick한 뒤 버퍼 1의 `wake chan struct{}` 또는 context 취소만 기다린다. 중복 wake는 한 비트로 합친다. stage·Maestro·빌드 등 작업은 결과를 done 채널에 넣은 직후, 엔진 store Actions는 성공한 커밋 뒤 깨운다. 점유 attempt가 implement run을 열 때도 추적 상태를 공개한 뒤 깨워 우선 후보의 자리 양보를 다시 판단한다. 이 사건은 첫 진입과 fix·충돌 등 모든 구현 재진입에 적용하여, 멈출 수 없는 단계 때문에 기다리던 후보가 attempt 전체 종료까지 밀리지 않게 한다. 주기 tick·안전망 polling은 두지 않는다. 직접 고친 설정은 다음 wake에서 읽고, 엔진 밖 upstream 변경은 보통 Task의 `attemptHead`가 fetch하여 다음 base에 반영한다 (§4.3-1). 수동 다시 확인도 upstream을 갱신한다 (`core/engine/wake.go`, `scheduler.go`).

시각이 정해진 일은 스스로 wake를 예약한다. provider backoff 만료, 카드별 실패 5분, Goal 설계 발행 실패 1분, 로컬 main 전진·재빌드 판정 git 오류의 종류별 1분, 최초 교체 대기 뒤 3분 상한, retroPlan의 다음 일정이다. 기한 전 다른 wake가 와도 그 재시도는 하지 않는다. retro 설정이 바뀌면 재계산하고 off면 예약하지 않는다. 예약은 worker가 아닌 Run context에 속해 엔진 종료 때 취소된다. 빌드 명령 실패는 시간 재시도가 아니라 다음 head에서만 다시 시도한다. 모든 merge 잠금 해제는 잠금을 놓은 뒤 wake하여 미룬 설계 발행·curator 시작도 다시 판정하게 한다.

**프로젝트별 접속.** 계약 1 자식은 `127.0.0.1:0`에 bind하고 run.lock을 가진 채 `.theora/runtime/execution.json`에 정규화한 절대 project 경로·자식 pid·실제 address를 temp+rename으로 함께 발행하며 종료 때 정리한다. CLI·Telegram·provider·quota의 단발 wake는 매번 대상 DB 계약을 확인하고 계약 1의 endpoint를 검증한다. 콘솔 요청 뒤의 단발 wake와 UI의 지속 감시는 DB 계약과 무관하게 endpoint 검증 경로만 쓴다. 새 계약 0 프로젝트에는 아직 엔진이 없을 수 있으므로 CLI의 계약 0 고정 포트로 대신 보내지 않는다. 파일은 regular file이어야 하고 경로가 목표 프로젝트와 같아야 하며 pid는 살아 있는 현재 run.lock pid, 주소는 숫자 loopback IP와 유효 포트여야 한다. 없음·오류·다른 프로젝트·stale pid·비loopback이면 접속하지 않으며 7471이나 시작 프로젝트로 대신 보내지 않는다. 내부 테스트 주소 주입만 따로 있으며 공개 wake 주소 플래그는 없다 (`cmd/theora/execution_endpoint.go`).

접속 한 건은 읽으라는 wake 한 번이다. 커밋된 일반 쓰기 뒤 단발 접속 실패는 명령을 실패로 되돌리지 않는다. 실행 선택 명령은 의도 저장 뒤 wake 오류를 접수 여부와 함께 알린다 (§10.1). UI가 유지하는 지속 연결은 엔진 접속·해제 확인용이며 등록 프로젝트마다 하나다. UI 감시는 CLI의 계약 0 고정 포트·주소 주입 경로를 쓰지 않고 해당 프로젝트·run.lock pid·주소를 검증한 endpoint에만 접속한다. 아직 endpoint가 없는 계약 0 프로젝트는 연결 없이 대기하고 냉기동 뒤 발행된 endpoint로 접속한다. SSE 스트림 수와 무관하고 목록 변경 신호에서 감시 집합을 조정한다. tick마다 바이트를 보내지 않으며 UI는 받은 tick 바이트도 버린다. 자식은 연결마다 읽기를 두고 EOF·오류 때 닫아 목록에서 빼고, 종료 때 지속 연결을 닫고 읽기를 join한다. 포트 사용 중에는 실제 포트 번호로 종료 안내와 exit 1이다 (`cmd/theora/wake.go`, `console_events.go`).

**화면 변경 신호.** wake는 DB 전달이나 화면 변경 payload가 아니다. 공유 UI는 별도 `127.0.0.1:0` TCP 포트를 열고 홈 `.theora/ui-changes.addr`에 실제 주소를 0600 temp+rename으로 쓴다. 각 theora 프로세스는 Store 커밋 뒤 `{"project":"<절대 경로>","tables":["tasks"]}` 한 줄(64 KiB 이하)을 보내고 UI 자기 쓰기는 허브로 바로 들어간다. tables는 그 커밋이 바꾼 표 이름 목록이며 projects·run.state·inbox.hidden·login은 특수 이름이다. 주소 없음·접속 실패·잘못된 줄은 명령 결과를 바꾸지 않는다. 종료 때 자기 주소인 경우만 주소 파일을 지운다. UI는 허브에서 출처별 화면 변경으로 바꾸고 엔진 접속·해제는 해당 출처 run.state 변경으로 알리고 engine 관측은 그 출처 SSE rows로 전달한다. 브라우저 SSE·행 push·재접속의 정본은 [§18](18-console.md)이다 (`cmd/theora/change_hub.go`, `core/store/changes.go`).

### 15.4 재빌드와 교체 시점

자동 재빌드는 초기 기준 revision이 프로젝트 저장소에 있을 때만 켠다. `Deps.Switch`를 주입하면 호스트가 `BuildEnabled()`로 빌드 소스 프로젝트 하나를 고른다. 소스가 아닌 프로젝트는 빌드 판정·설치 파일 정리를 하지 않는다. nil이면 프로젝트 엔진이 자기 재빌드와 교체 결정을 소유한다. 기본 기준인 실행 바이너리 revision은 링크 시점 `core/engine.BuildRevision` 값이며, 사람이 직접 빌드해 그 값이 없으면 내장 VCS 표시를 쓴다. 프로세스가 실행 중인 경로의 파일이 바뀌어도 자기 revision은 변하지 않는다. 자기 revision이 없거나 프로젝트에 없으면 복귀 skip과 관계없이 INFO 후 꺼진다. `BinaryRevision`은 실행 파일이나 옆 파일을 읽지 않는다 (`core/engine/rebuild.go`의 `BinaryRevision`, `initRebuild`).

판정 head는 Task base·병합과 같은 goalHead다. upstream이면 remote-tracking `<remote>/<project.branch>`, 없으면 `refs/theora/<branch>`다 (§9). 재빌드 판정 자체는 fetch하지 않는다. upstream 모드의 로컬 main에만 있는 commit은 빌드 대상이 아니다. head 조회 실패·빈 head면 그 tick은 판정하지 않는다. head가 바뀌면 마지막 빌드 시도 revision과 비교한다. 초기 기준은 자식 revision이지만, 부모가 복귀 launch에 준 `THEORA_REBUILD_SKIP`이 전체 commit id이고 `CommitExists`가 참이면 첫 판정 전에 그 실패 head를 기준으로 둔다. 표시용 바이너리 revision은 바꾸지 않는다. 값이 없거나 형식·존재 확인에 실패하면 WARN 후 자기 revision을 쓴다. 첫 판정 head가 이미 움직였어도 실패 head와의 diff로 판단해야 같은 실패의 반복을 막으면서 후속 제품 변경은 빌드할 수 있다.
- head가 그 revision의 엄격한 조상이면 건너뛰며 `rebuild skipped: head is not a descendant` WARN을 같은 head에 한 번 남긴다.
- 자손이거나 서로 갈라졌으면 `core`·`cmd/theora`·`go.mod`·`go.sum` diff로 빌드 대상 변경을 본다. docs만 바뀌었으면 빌드하지 않는다. 갈라진 head로 빌드를 시작할 때 INFO `rebuild from diverged revision`을 남긴다.
- 빌드 시작 때 마지막 시도 revision을 head로 바꾸고 건너뜀 기록을 비운다. 명령 실패 head를 같은 자식이 반복 빌드하지 않는다. git 조회·diff 오류는 §15.3의 예약 재시도다.

빌드 job 하나가 tick mutex 밖에서 다음 절차를 수행한다. 빌드 중에도 기존 완료 수집·병합·Maestro action·admission은 계속된다.
1. 판정 head의 detached `.theora/worktrees/build`를 만들고 부모가 넘긴 고정 `<bin>.build`를 산출 경로로 정한다.
2. 프로젝트 실행기(§6의 환경·프로세스 경계)로 `go build -ldflags "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision=<head>" -o <bin>.build ./cmd/theora`와 `<bin>.build version`을 실행한다. 두 명령은 10분 context를 공유하며 exit 0과 version의 빌드 head를 확인한다.
3. 빌드 worktree를 정리한 뒤 `<bin>.lock` 아래 `.build`를 `.new`로 이름 바꿔 게시한다. 실패는 `.build`만 지우고 마지막 성공 후보 `.new`를 유지한다.
4. 성공을 수집하면 head·최초 대기 시각을 메모리에 두고 INFO `rebuild ready; waiting`(head, 기다리는 run id 목록)으로 교체 대기에 든다. 실패는 WARN이며 계속 운영한다.

실행 revision이 자기 소스 저장소에 있어 재빌드가 켜지는 엔진만 빌드 엔진이다. 이 엔진은 시작할 때 남은 `.build`·`.new`를 잠금 아래 지우며, 교체를 요청하지 않고 끝날 때(halt 재시작 포함) `.new`를 지운다. 자식의 시작·종료 정리는 `codex.TryLockFile`로 한 번만 시도한다. 설치 잠금은 부모가 자식의 빠른 실패를 관찰할 때까지 소유하므로 자식이 그 해제를 기다려서는 안 된다. 경합은 정리 실패로 반환한다. 시작 정리는 기존 재빌드 판정의 1분 재시도로 미루고, 성공 전에는 재빌드를 켜지 않으며 나머지 Tick은 진행한다. 종료 정리 실패는 원래 종료 원인을 진단에 남기고 즉시 실패 종료하므로 부모가 10초 안의 실패를 복귀로 처리할 수 있다. 다른 엔진·부모·UI는 이 두 파일을 지우지 않는다. 부모의 `.new` 설치 rename은 교체 요청의 처리다. 게시·설치·복귀·정리는 모두 `<bin>.lock` 하나로 직렬화한다. 교체 부모는 빠른 실패 구간이 끝나거나 복귀를 마칠 때까지 잠금을 유지한다. 부모 시작과 교체·복귀 완료 때의 정리는 `codex.TryLockFile`로 기다리지 않고 잡아 모든 `.old-*`·`.failed-*` 삭제를 시도한다. 잠금 경합은 건너뛰고, OS가 삭제를 거절한 이미지는 남겨 다음 정리 때 다시 시도한다. 버전별 바이너리 보관 목록은 두지 않는다. `codex.LockFile`은 같은 한 번 시도 함수 위의 취소 가능한 대기 루프다.

**호스트 교체 경계.** `Deps.Switch`가 있으면 성공 빌드 수집은 `Ready(head)`로 알리고 프로젝트 엔진은 자체 교체 deadline·결정을 만들지 않는다. 호스트가 최초 대기 시각과 3분 상한을 하나로 소유하고 `Pending()`을 모든 프로젝트에 공유한다. 호스트는 등록 순서대로 `LockSwitch`(admission mutex → stage mutex)를 모두 잡은 채 `CanSwitch`로 판정하고, 모두 안전하거나 상한에 닿았을 때만 모든 엔진의 `CancelSwitch`로 엔진 종료 상태와 job 교체 표시를 함께 확정하고 취소한 다음 `UnlockSwitch`한다. 잠금 해제와 Leave 사이의 완료 wake도 interrupted attempt를 보통 실패로 수집하거나 새 작업을 시작하지 않는다. 마지막 수집은 running을 유지하여 다음 엔진이 같은 attempt·round·대화를 복원한다. 소스 엔진의 안전 판정은 새 head의 처리 안 한 빌드 변경·빌드 중 상태도 확인한다. 취소 뒤 합류·마지막 기록은 Leave가 맡는다. callback은 엔진 잠금 안에서 호출되므로 호스트는 그 callback이 쓰는 잠금을 쥔 채 엔진 잠금을 얻지 않는다.

**교체 대기.** 대기 중 새 attempt·재기동 재진입 attempt·Maestro·Goal review·brief·retro·승인 명령의 시작은 보류한다. 이미 시작한 attempt의 capture→gate→review→merge와 fix round는 계속한다. 설계 턴은 사용자가 기다리는 대화이므로 대기 중에도 시작한다. card sync·curator 확인은 switching 분기 앞에서 계속한다. 각 tick은 새 설계 run 시작보다 교체를 먼저 판정한다 (`core/engine/scheduler.go`).

안전 교체는 store의 running 행이 아니라 추적하는 작업 상태로 판정한다. 모든 attempt가 **열린 implement** 안에 있고, 그 run이 continued_from 없는 round 1이거나 model_request를 하나 이상 남겨야 한다. stage를 닫고 다음 run을 열기 전의 틈도 안전하지 않다. 이 조건과 함께 Maestro·승인 명령 실행·Goal review·brief·설계자·retro·card sync가 없어야 한다(curator는 기다리지 않음). 빌드 중이 아니고 마지막 빌드 시도 뒤의 판정 head에 처리 안 한 빌드 대상 변경도 없어야 한다. 안전한 snapshot을 stage mutex 아래 유지하여 판정과 취소 사이에 capture가 시작하지 않게 한다. implement는 대화를 이어 갈 수 있지만 그 밖의 stage를 끊으면 같은 검사를 다시 해야 하므로 이 경계에서 교체한다 (`canSwitchAttempt`, `readWorkersActive`, `switchAttempts`).

대기 중 head에 빌드 대상 변경이 더 생기면 새 head를 빌드하고 대기는 유지한다. 성공하면 들고 있는 바이너리를 바꾸고, 실패하면 마지막 성공 바이너리를 유지한다. 실패한 head도 마지막 시도로 세므로 옛 성공 바이너리로 교체할 수 있다. 새 자식은 자기 revision 기준으로 다시 판정한다. 빌드 경로를 바꾸지 않은 head 이동은 빌드하지 않는다.

최초 대기 시각부터 **3분**이면 작업 상태·빌드 중 여부와 무관하게 WARN 후 교체를 결정한다. 다음 빌드나 설계 run이 deadline을 늘리지 않는다. 이 3분은 결정까지이며 뒤에 작업 정리(최대 30초)와 자식 기동 시간이 더해진다. 정상 대기 중에는 완료·구현 첫 요청 등 사건과 상한 예약으로 다시 판정하고 주기 tick을 기다리지 않는다. Ctrl+C·엔진 끄기는 교체 대신 종료한다. 교체 결정은 메모리만 사용하며 후보 파일·run.state는 이를 대신하는 실행 권한이 아니다.

### 15.5 설정 다시 읽기와 수동 확인

Tick 첫머리는 수동 Reload 요청을 한 번 소비하여 upstream fetch(로컬 모드는 따라잡기)를 한 뒤 설정을 다시 읽는다. fetch 실패는 WARN `engine reload fetch failed`이며 나머지 확인은 계속한다. 이 두 동작은 tick mutex를 잡기 전이다. 설정·catalog 조회 동안 Actions가 같은 mutex를 기다리지 않게 하되 tick 자체의 완료 수집·admission은 조회 뒤 진행한다 (`core/engine/scheduler.go`).

`cmd/theora/settings_reload.go`는 자기·공용 설정 파일을 읽고 각 원문 바이트의 sha256을 합친 값으로 마지막 버전을 비교한다. 공용 파일만 바뀌어도 다시 읽어야 하기 때문이다. 파싱은 hash를 계산한 같은 바이트를 쓴다. 첫 tick은 시작과 같은 파일도 검증한다. Parse 성공 뒤 버린 모르는 키 경로마다 WARN `config unknown key`(path)를 남기며, 같은 버전의 경고는 한 번이다(§11.1). 같은 hash면 마지막 성공 `Settings`와 같은 판본 번호를 돌려주고, 다르면 parse 전에 hash를 기억하므로 같은 잘못된 파일의 오류는 한 번만 낸다. 성공 때만 판본을 올린다. 성공판이 아직 없으면 판본 0이며 적용하지 않는다. 거부된 판본도 마지막 성공 값을 잃지 않으므로 나중에 참가한 소비자에게 같은 성공판을 전달할 수 있다. 읽기 실패는 hash를 바꾸지 않아 다음 wake 때 다시 읽는다. 역할 해석은 시작과 같은 catalog/context 계산을 쓰되 시작의 client 가용성 검사는 다시 하지 않는다. 대화 실행 모델은 입력 snapshot만 쓴다. 모든 대화는 designer 경로 하나를 쓰고 PC 행동을 할 수 있으므로 run이 연결된 미완료 일반 턴은 재시작 뒤 기록된 대화에서 이어 간다(§20.3). 외부 행동이 없는 review 턴은 다시 실행하고 run 연결 전 입력은 그대로 처리한다. 대화는 worktree를 만들지 않지만 활성 설계 job 집계와 교체 대기는 유지한다(§20.3).

설정 검증·역할 해석이 성공하면 `cache.keep_alive`도 provider에 다시 적용한다. 엔진에 넘기는 적용 단위는 `Settings{Roles, Retro, Limits, RunAllow}`이며 Limits에는 `tools.run_timeout`도 들어간다. `Deps.Reload`는 `(Settings, uint64 판본, error)`를 돌려주며 각 엔진이 마지막 적용 판본을 따로 비교한다. 같은 판본은 재적용하지 않는다. 빈 Briefer는 Maestro로 채우고 설정 검증 뒤 mutex 아래 slice를 통째 바꾼다. 오류면 WARN `settings reload rejected`로 현재 값을 유지하며 종료 중 취소 오류는 로그를 남기지 않는다. 바뀐 묶음만 INFO `settings reloaded`의 roles·limits·run_allow·retro 목록에 남긴다. project·judge가 시작 값과 다르면 WARN `settings change needs restart`(key)이며 그 값은 바꾸지 않고 다른 묶음을 적용한다. 키별 적용 시점은 §11이다 (`core/engine/settings.go`).

열린 run은 시작 snapshot의 모델·fallback·예산·run_allow로 끝난다. 이후 여는 run은 같은 attempt를 잇는 run이라도 새 값을 쓴다. max_parallel_tasks·shared_paths는 다음 admission부터 적용한다. 병렬 수를 늘리면 늘어난 자리에 후보 순서대로 시작하며 양보로 paused된 선택 Task도 다시 시작할 수 있다. 낮추는 것만으로는 도는 Task를 멈추지 않고 넘친 점유는 종료하면서 줄어든다. 다만 순위 있는 후보가 기다리면 §4.5의 자리 양보 규칙으로 새 병렬 수 안에 그 후보가 들어갈 만큼만 낮은 순위의 구현 Task를 멈출 수 있다. 새 시작은 줄어든 수를 넘기지 않는다. 실패·fix 한도는 그 판정 때, backoff는 다음 계산 때, retro 일정은 새 설정으로 계산한다. packet은 다음 생성 때 새 run_allow를 쓰지만 복원한 대화에는 옛 목록이 남을 수 있다. 실제 호출 허용은 새 run의 목록으로 검사하므로 좁힌 권한 밖 호출은 tool_denied로 모델에 보인다. 설정 변경만으로 자식 재시작·교체나 auth pause 해제는 하지 않는다. 인증 대기 해제 조건은 §8이다.

설정 저장·CLI 로그인 등은 성공 뒤 대상 wake를 보내므로 다음 tick에서 반영한다. 직접 설정 파일을 고쳤으면 다음 wake에 적용하고 엔진 밖 git push는 다음 보통 attempt의 base 선택에서 fetch한다. 즉시 upstream을 확인하는 `POST /engine/reload`의 **다시 확인**도 지원한다. 엔진이 꺼져 있으면 409이며, 켜져 있으면 `runtime/reload` 파일을 쓰고 대상 wake 후 200이다. 자식은 파일을 지우고 Reload를 요청한다. 다음 tick은 fetch 뒤 평소의 설정·main·재빌드·인증을 확인한다. 사용량 조회는 별도 quota 신호이므로 다시 확인에 섞지 않는다 (`cmd/theora/console_lifecycle.go`, `child_signals.go`).

### 15.6 관찰 상태와 UI 수명

관찰 JSON은 쓰는 프로세스마다 파일을 나눈다. 부모는 `.theora/data/parent.state`만 temp+rename으로 쓰며 pid·binary_revision·protocol·installed·execution_contract·restarts·last_exit·cold_start와 선택 replace_failed·restart_failing·restart_steady·종료 관찰을 기록한다. 자식은 `.theora/data/run.state`에 writer_pid·binary_revision·auth_paused·push_failed·last_restart·touch_waits·cold_done과 선택 rebuild·local_main_diverged·judge_unauthorized·parent_restart_required를 쓴다. run.state에는 parent 키가 없으며 엔진은 부모 snapshot을 들고 다시 쓰지 않는다. `Deps.HostState`가 있으면 프로젝트 엔진은 인증 대기·판정기 401·재빌드·냉기동 완료·바이너리 revision·마지막 교체를 `HostState` callback으로 넘기고, 프로젝트 `run.state`에는 writer_pid·push_failed·touch_waits·local_main_diverged만 쓴다. 호스트는 프로젝트별 callback snapshot을 합쳐 엔진 관찰을 소유하고 새 프로세스의 판정기 401 초기화도 한 번 수행한다. callback 쓰기 실패는 WARN이며 프로젝트 관찰 쓰기를 막지 않는다. nil이면 한 프로젝트의 전체 snapshot을 쓴다. provider 요청은 `Deps.ProjectKey`가 있으면 provider 경계에서 CacheKey와 RunID 앞에 `<ProjectKey>/`를 붙여 프로젝트 간 같은 번호를 구별한다. 원래 event·run 식별자는 바꾸지 않으므로 복원·캐시 유지·자식 역할도 같은 경계를 통해 일관된 요청 키를 쓴다. 빈 키면 원래 키다. 콘솔·CLI·자식은 두 파일을 따로 읽는다. 서로의 옛 snapshot으로 갱신을 덮지 않기 위한 단일 writer 경계다. 엔진 작업 판단은 관찰 JSON이 아니라 내부 상태를 쓰되 냉기동 완료·부모 protocol·교체 실패 사실은 시작 경계에서 확인한다. 두 파일의 성공 쓰기는 화면 변경 허브에 run.state를 알린다 (`core/engine/run_state.go`, `cmd/theora/state.go`).

빌드 생성 시 rebuild는 `{stage:"building",head,at}`, 성공 수집은 `{stage:"ready",head,at,deadline}`이다. deadline은 최초 대기+3분이다. 실패 때 들고 있는 바이너리가 있으면 그 head와 같은 deadline의 ready, 없으면 `{stage:"failed",head,at,error}`(한 줄·최대 200자)다. 꺼짐·변경 없음·head 건너뜀·조회 경고는 빌드 상태를 새로 쓰지 않는다. 새 자식의 첫 전체 쓰기는 rebuild 없이 시작한다. judge_unauthorized만 지우는 쓰기는 writer_pid를 바꾸지 않으며 부모 쓰기는 run.state 자체를 건드리지 않는다. 콘솔은 살아 있는 자식 pid와 writer_pid가 같고 재시작 중이 아닐 때만 rebuild를 현재 자식의 관찰로 사용한다. next_ready는 부모의 installed와 UI 자기 revision으로 별도 계산한다. CLI의 상태 표시 필터는 §10.5다.

자동 교체의 last_restart.reason은 `rebuild: <head>`다. 부모 감독 종료 직전에는 parent.state의 stopped_at을 RFC3339Nano UTC, stop_reason을 user(취소·stop)·port(포트 점유)·exit(나머지)로 쓴다. 새 감독 시작은 종료 관찰을 비우고, 반환 때 parent.state의 pid가 자기 pid인 경우만 0으로 바꾼다. 자식이 DB 계약이나 부모 protocol 부족으로 남긴 parent_restart_required는 콘솔에서 엔진 꺼짐과 함께 `엔진을 다시 켜야 합니다`로 표시한다. 이 값의 알림 사용은 [§19](19-notify.md)다.

**UI는 엔진과 별개 프로세스다.** 공유 `127.0.0.1:7470`의 HTTP·Telegram은 엔진 교체·정지 중에도 남는다. 부모는 기동 때 살아 있는 UI가 없으면 UI 하나를 띄우고 Wait만 하며 감독 재시작은 하지 않는다. 실패는 WARN 뒤 엔진을 계속한다. UI가 먼저 끝나도 엔진은 계속 돈다. pid는 시작 프로젝트의 `runtime/ui.pid`에 쓰고 종료 때 자기 pid인 경우만 지운다 (`parent_ui.go`, `ui_lifecycle.go`).

엔진 상태는 parent.state의 pid 또는 run.lock의 자식 pid가 살아 있으면 running, 부모만 있으면 restarting, 둘 다 없으면 stopped다. 자식만 확인하는 텍스트 `/run`과 구별한다. `POST /engine/stop`은 부모만 살아 있어도 받으며 둘 다 꺼졌으면 409다. runtime/stop을 쓰고 wake하면 자식은 context를 취소하고 부모는 다음 자식 시작 전마다 stop을 소비해 exit 0한다. 부모는 시작 시 자기 시작 시각보다 오래된 stop만 지워 기동 직후의 종료 요청을 잃지 않는다 (`parent_signals.go`, `console_snapshot.go`, `console_lifecycle.go`).

UI 자동 교체는 run.state 변경 알림을 구독해 시작 때 한 번과 변경 때 검사한다. next_ready는 부모의 installed가 UI 시작 때의 자기 revision과 다르고 그 자손일 때만 참이다. UI도 시작 때 진입 경로를 한 번 정해 값으로 보관하고 다시 os.Executable을 부르지 않는다. 같은 자식 pid에서 next_ready를 처음 본 뒤 15초(부모의 10초 빠른 실패 구간을 넘김)를 기다리고, 그 만료를 예약해 다시 검사한다. pid 변경·거짓이면 대기를 다시 센다. 교체 가능하면 시작 때 정한 `<bin>`의 ui를 띄우는 exit 경로를 쓴다. 수동 `POST /ui/restart`도 같은 고정 경로로 다시 띄운다. 두 요청이 겹치면 exit 채널에서 먼저 접수된 하나만 처리한다. 교체 직전 SSE ui 사건을 보내고 최대 1초 뒤 요청·감시를 취소하고 UI 작업 경계를 닫는다. HTTP 핸들러와 OAuth·포털 로그인은 같은 경계에서 접수·종료를 관리하므로, 경계가 닫힌 뒤 HTTP 요청은 503, 로그인 요청은 409 `UI가 종료 중입니다`로 시작 전에 거부한다(§3.2). HTTP Shutdown 대기는 5초이며 실패하면 WARN `ui shutdown forced`(error)를 남기고 Close로 서버·listener를 닫는다. Shutdown 실패는 반환 오류로 삼지 않아 재시작·자동 교체와 일반 정지 모두 강제 종료만으로 실패하지 않는다. Close·Serve의 다른 오류와 새 UI 실행 실패는 오류다. 연결을 닫은 뒤에는 모든 HTTP 핸들러·로그인의 반환을 제한 시간 없이 기다리고, Telegram·알림 goroutine, 프로젝트 감시·변경 허브 정리와 ui.pid 삭제를 마친다. 서빙 함수는 다음 바이너리와 오류만 반환하며, 모든 정리를 마치고 돌아온 뒤 바깥 `serveConsole`에서 오류가 없고 다음 바이너리가 있으면 새 UI를 띄운다. 읽기 전용 Store를 쓰는 화면 읽기 작업은 SQLite의 프로세스 간 동시 읽기를 허용하므로 이 대기의 조건이 아니며 옛 프로세스와 함께 끝난다. 브라우저 다시 열기와 작성 보존은 §18·[§20](20-design-chat.md)이다 (`ui_lifecycle.go`의 `consoleUIExitWait`, `consoleUIUpdate.ready`, `console_lifecycle.go`).

`theora ui stop`은 ui.pid의 살아 있는 프로세스에 `POST /ui/stop`을 보낸다. 연결 거부·non-2xx에는 kill 없이 실패하고, 연결 후 응답 timeout 또는 2xx 뒤에도 5초 안에 끝나지 않을 때만 pid를 kill한다. pid 파일은 자기 대상으로 확인한 값일 때만 지운다 (`cmd/theora/ui_stop.go`).

### 15.7 계약 0 DB의 제어 경계

전환 전 DB의 구 부모 아래 자식만 계약 0을 유지한다. 이 경로는 `controlRun`·고정 `127.0.0.1:7471` wake을 쓰며 새 부모의 냉기동 표시를 받은 자식이 §15.1의 백업·계약 1 전환을 한다. 자동 자식 교체는 전환 권한이 아니다. 계약 0의 CLI `start`는 running, 대상이 있으면 until+target, `stop`은 draining, `stop --now`는 stopped 저장 뒤 runtime/halt와 wake다. start는 until·draining도 취소한다. CLI 제어에는 살아 있는 자식이 필요하고, 성공은 `실행 상태: 정지|실행 중|여기까지 실행 중 (<target>)|종료 중` 한 줄이다. 인자 오류는 2, 엔진 꺼짐·target 없음/끝남·긴급종료 timeout은 1이다. halt를 소비한 자식은 실행을 취소·정리한 뒤 자기 바이너리로 exit 3 교체를 요청하며 CLI는 최대 60초 안에 pid 변경·엔진 재시작 완료·stopped를 확인한다. halt 재시작은 빌드 엔진의 후보를 지운 뒤 경로 없는 exit 3으로 같은 진입 경로를 다시 띄우며 runtime 경로 제한은 없다. 콘솔에는 DB 계약과 관계없이 `/run/control` 경로가 없다. `/engine/start`는 어느 등록 출처든 지원 부모의 플래그 없는 냉기동을 요청하며 계약 0 전환도 냉기동 표시를 받은 자식이 소유한다. 제어 파일 잠금은 §15.1을 공유하고, 계약 0의 admission·범위·drain은 §4를 따른다 (`cmd/theora/run_control.go`, `execution_contract.go`, `child_signals.go`).
