# Maestro가 감시하는 개발 runtime

운영 기동은 Maestro → Bridge → Flow/Crew/Studio 경로를 사용한다. Bridge는 exclusive data lease와
owner runtime을 한 번 열고, 그 runtime에 loopback UI/API와 설정된 프로젝트 개발 loop를 연결한다.
API 시작과 비공개 session 전달이 끝난 뒤 `ready`를 내보낸다. UI 요청과 모델 실행 중에도 기존
heartbeat·matching shutdown·exact child Wait·restart backoff가 유지된다.

## 기동

정식 Windows PowerShell 5.1 진입점은 tracked launcher다. Git과 Go가 `PATH`에 있는 fresh Theora clone의 루트에서 실행하면 자체 checkout을 target으로 setup하고 아래 Maestro 감시 경로를 build·시작한다.

```powershell
powershell.exe -NoProfile -File .\scripts\start-theora.ps1
```

다른 물리적 top-level checkout을 target으로 사용하려면 `-ProjectRoot <absolute checkout> -Project <identity>`를 함께 준다. launcher는 `.theora/config/api-config.json`이 없을 때만 setup을 실행해 별도 bare `.theora/data/integration.git`와 pin을 생성한다. 설정은 한 번만 생성하고, setup은 기존 설정·target 잔여·detached 또는 unborn `HEAD`를 덮어쓰거나 자동 복구하지 않고 중단한다. 생성된 `RoleContractRepository`는 target과 별개인 Theora checkout이며 provider·account·model·effort·tier를 선택하지 않는다. 일반 target은 bootstrap할 수 있지만 후속 개발 실행에는 현재 `cmd/structurecheck`가 필요하다.

아래는 설정·data 경로를 이미 관리하는 host의 수동 동등 기동이다.

```powershell
go build -o <runtime>/IgorTheoraMaestro.exe ./cmd/maestro
go build -o <runtime>/IgorTheora.exe ./cmd/bridge
<runtime>/IgorTheoraMaestro.exe --bridge-bin <runtime>/IgorTheora.exe --data-dir <data> `
  --api-config <trusted-api.json> --port 4173 --local-no-auth `
  --peer-request-timeout 30s
```

`--local-no-auth`는 기존의 명시적인 로컬 개발 모드다. loopback peer, Host/Origin, Project,
mutation/admin 권한과 owner의 scope·Crew·process 승인은 그대로 검사한다. 이를 생략하는 기본
인증 모드는 `--session-channel <inherited-private-pipe>`를 요구한다. 표준 stream·일반 파일은
허용하지 않으며 두 전달 모드를 함께 선택할 수 없다. `--port 0`은 세대마다 OS가 포트를 선택한다.

`trusted-api.json`은 `bridge.LocalAPIConfig`이며 비밀을 담지 않는다. `Development`에는
[프로젝트 실행 설정](local-ui-server.md#프로젝트-실행-연결)의 source/root/target pin/toolchain을
사용한다. Watchdog는 설정 파일의 절대 경로와 전달 방식을 Bridge에 넘기며 domain 설정을
해석하거나 Bridge DB를 열지 않는다. API 설정이 없는 기동은 process 제어 관측용이며 Task를 실행하지 않는다.

API 기동의 `cmd/maestro` composition은 별도의 Maestro incident store와 process peer를 함께 연다.
`data-dir/maestro`는 OS lease로 단일 writer를 유지한다. 내부 `--maestro-channel` pipe를 통해
Bridge가 만든 별도 peer bearer를 받고, 기존 Flow notification/query/analysis command를 호출한다.
UI session과 lifecycle stdout에는 이 peer credential을 넣지 않는다. 의미적 오류를 watchdog
재시작 사유로 바꾸지 않으며 [conflict peer 경계](maestro-conflict-incidents.md#process-경계와-후속-소비)를 따른다.

`--peer-request-timeout`은 Maestro → Flow private HTTP 요청 한 번의 전체 제한이다. 기본값은 `30s`이며,
연결·응답 header 대기·body 읽기를 모두 포함한다. 양수 Go duration을 사용한다. 예를 들어
`--peer-request-timeout 45s`로 변경하면 `maestro.Config.PeerRequestTimeout`을 거쳐 실제 process peer의
HTTP client에 전달된다. `0s`와 음수는 기동 설정 오류다. caller의 더 이른 취소·deadline은 그대로 적용된다.
이는 provider 호출, heartbeat, restart 또는 다른 HTTP client의 timeout을 바꾸지 않는다.

Bridge는 인증·route·JSON·Project 검사를 통과한 `/internal/maestro/` command의 owner 실행 동안만
server write deadline을 해제한다. 완료 후 응답 쓰기에는 기존 `30s`를 새로 적용하므로 peer의 전체
request timeout과 같은 시점에 server write deadline이 만료되는 경쟁을 피한다. 요청 취소·연결 종료는
owner context에 전달되며 public API, 미인증 요청과 body/header 읽기 deadline은 그대로다.

기본 인증의 신뢰된 host는 상속 pipe를 Maestro의 전체 수명 동안 읽는다. 각 Bridge 세대가 새로운
`Origin`, `Project`, `Bearer` JSON 한 줄을 이 pipe에 직접 쓴다. Windows는 명시한 handle만 추가로
상속하고 Unix는 별도 descriptor로 전달한다. bearer는 stdout·stderr·설정·디스크에 기록하지 않는다.
재시작 후 host는 새 origin/session을 UI에 연결해야 하며 이전 bearer는 더 이상 유효하지 않다.
공개 origin은 구조화된 `bridge_api_listening` 로그에서도 확인할 수 있다.

## 콘솔 로그

Maestro는 터미널에서 `시각  수준  [component] 메시지  속성` 형태로 표시한다. INFO는 녹색,
WARN은 노란색, ERROR는 빨간색이며 Windows 콘솔의 ANSI 지원을 활성화할 수 없으면 색상 없이
표시한다. `NO_COLOR`가 비어 있지 않거나 `TERM=dumb`이면 색상을 끈다.
정상 heartbeat는 화면에서 생략하고 INFO의 event·pid·spawn_id·seq도 생략한다. 경고·오류의
진단 속성은 유지한다. Bridge의 내부 JSON 전달·신원 검사·heartbeat 순번 및 timeout 검사는 그대로다.

stderr를 파일이나 pipe로 보내면 전체 JSON 로그를 유지한다. `THEORA_LOG_FORMAT=text`는
리다이렉트에도 읽기 쉬운 텍스트를, `THEORA_LOG_FORMAT=json`은 터미널에도 JSON을 강제한다.
PowerShell에서는 `$env:THEORA_LOG_FORMAT='text'`, cmd에서는 `set THEORA_LOG_FORMAT=text`로 설정한다.
tracked `scripts/start-theora.ps1`도 이 설정을 따른다.

## 종료와 재시작

- Maestro의 정상 종료 요청은 기존 제어 pipe를 사용한다. Bridge는 새 admission을 중단하고 개발
  loop·HTTP 요청을 drain한 뒤 Studio/Crew/Flow와 DB·exclusive lease를 닫는다.
- API listener가 예기치 않게 실패하면 Bridge lifecycle도 실패한다. API가 사라진 상태에서
  heartbeat만 계속 유지하지 않으며, Maestro의 기존 restart 정책이 적용된다.
- Bridge crash 후 같은 data directory와 API 설정으로 새 세대를 연다. Flow의 현재 execution authority
  복구와 Studio의 기존 실행·미정산 effect 검증을 사용한다. process 재시작 자체가 업무나 호출을
  완료 처리하거나 원격 호출을 다시 보내는 근거는 아니다.
- 시작 실패, 사용 중인 port, 비공개 전달 실패는 `ready` 성공으로 보고하지 않으며 연 자원을 반환한다.
- 신뢰된 API·Project 기동 설정이 결정적으로 잘못되면 Bridge는 `invalid_configuration`으로 종료한다.
  Maestro는 이를 process crash와 구분해 첫 세대에서 `bridge_restart_deferred`를 기록하고 같은 입력을
  반복 실행하지 않는다. 로그의 `configuration_owner=bridge_configuration`과
  `reevaluate_after=configuration_change_and_maestro_restart`에 따라 설정 owner가 입력을 고친 뒤
  기존 Maestro를 정상 중지하고 같은 data directory로 다시 기동한다. DB·Run·scope·receipt와 실제
  미정산 effect는 초기화하거나 성공 처리하지 않는다.
- exact Bridge child 종료와 kill이 경합하면 Maestro는 `Wait` receipt가 실제 child 종료를 확인한 뒤에만
  kill 오류를 `bridge_kill_race_settled`로 낮춘다. `Wait`이 끝나지 않은 살아 있는 child와 Studio가
  소유한 descendant·미정산 effect 보호는 그대로 유지한다.

`StartLocalAPI`/`StartDevelopmentSession`은 library·국소 fixture host를 위한 독립 수명 API를 유지한다.
기존 `theora-ui`와 `start-local-ui.ps1`은 이 standalone host를 사용하므로 Maestro의 감시 근거로
삼지 않는다. 정식 감시가 필요한 운영 기동은 위 Maestro 명령을 사용한다.

## 확인 경계

`TestRealBridgeAPIRegistrationSurvivesCrash`는 실제 Bridge binary를 Maestro supervisor가 띄우고,
정식 HTTP 등록·실행 policy·scope 승인을 수행한다. 설정된 개발 loop의 관측, child crash 뒤 Task와
승인 보존, 새 bearer, 정상 종료와 lease 반환을 확인한다. 테스트 입력만 임시 Git/DB로 격리한다.
계정·Crew가 없는 구성에서는 그 admission 경계에서 멈추며 모델 작업의 성공으로 보고하지 않는다.

`TestSupervisedAPIListenerFailureStopsRuntime`과
`TestSupervisedAPIPreReadyFailureReleasesRuntime`은 listener 실패 및 초기화 실패의 소유권 정산을
확인한다. 이 두 테스트만으로 병렬 구현·실제 provider 호출·conflict 분석/수정·최종 Git 통합을
검증했다고 판정하지 않는다. 각 경계의 현재 수용 기준은 [단일 실행·복구 계약](execution-recovery-contract.md)을 따른다.

`TestRealMaestroProcessRestartPreservesPendingWork`는 Windows에서 실제 Maestro·Bridge binary와
격리된 Git/DB를 사용한다. 정식 HTTP owner command로 Task와 scope 승인을 만든 뒤 Maestro process를
강제 종료하고, 그 자식 Bridge의 실제 종료를 확인한다. 잘못된 trusted API 설정으로 반복 기동 실패를
관측한 다음 설정을 복원해 같은 data directory를 다시 연다. 원 Goal/Task/Graph 정의, 승인 revision과
model admission 오류가 그대로인지 비교한다. 재현 명령은 repository root에서 다음과 같다.

```text
go test ./internal/maestro -run '^TestRealMaestroProcessRestartPreservesPendingWork$' -count=1
```

이 fixture는 계정과 provider를 등록하지 않아 model 호출 전 admission 경계에서 멈춘다. 따라서 model
응답·Tool·Git 효과, unknown usage 또는 실제 운영 계정의 재개를 이 테스트의 통과로 판정하지 않는다.
그 경계는 owner별 focused 회귀와 별도 허용된 운영 근거로 각각 확인한다.

`TestProductGateReceiptSurvivesRealBridgeCrash`는 Windows의 `theora_fixture` 빌드에서 정식 authoring API와
production protocol adapter의 wire fixture로 구현·산출물 확정·Gate까지 실행한다. 완료된 Gate의
owner 영수증과 Flow 정산 사이를 제한된 DB trigger로 중단하고 실행을 일시정지한다. 같은 DB와
workspace를 실제 Maestro→Bridge process로 열어 Bridge child와 Maestro를 종료·재기동한 뒤, 원 Gate
원 ExecutionID·실행권과 미정산 operation·모델 호출 횟수·일시정지가 유지되는지 확인한다. 재기동한 supervised
Bridge가 현재 owner HTTP command로 같은 Run의 영수증을 정산하고 Gate·독립 Review·local Git target
게시와 Task 완료까지 이어간다. `theora_fixture` 빌드의 Studio network seam만 loopback fixture에
연결되며 production binary에는 이 seam이 없다.

```text
go test -tags theora_fixture ./internal/bridge -run '^TestProductGateReceiptSurvivesRealBridgeCrash$' -count=1
```

wire의 모델 응답과 local Git target은 scripted fixture다. 실제 provider 확인, 운영 계정의 usage와
외부 게시 대상에서의 결과는 이 검증의 근거가 아니다.

## main 자동 반영

`start-theora.ps1`은 기존 Maestro에 `--source-root <Theora 원본 checkout>`을 전달한다.
수동 기동도 같은 옵션으로 활성화한다. 별도 운영 clone이나 Bridge의 detached child는 만들지 않는다.
Maestro는 30초마다 원본이 clean `main`인지 확인하고, 실행 Bridge의 Go `vcs.revision`과
`cmd/bridge`, `internal`, `web`, `go.mod`, `go.sum` 변경을 비교한다. 변경이 없으면 빌드·재시작하지 않는다.
비교할 build metadata가 없거나 modified이면 clean main에서 새로 빌드한다. dirty/off-main
checkout은 수정하지 않고 대기한다. source root는 제품 source이며 Project integration target과 별개다.

기존 `go build -buildvcs=true -o <원본>/.theora/runtime/bridge-... ./cmd/bridge`로 candidate를
준비하고 빌드 전후 main과 binary metadata를 대조한다. 빌드 실패 시 현재 Bridge를 유지한다.
같은 revision의 실패는 Maestro invocation당 한 번만 시도하며 새 main 또는 명시적 Maestro
재기동이 재평가 조건이다. 준비 뒤 main이 바뀌면 해당 candidate를 교체에 사용하지 않는다.

교체는 private control pipe의 `prepare_restart` → `restart_ready` 뒤 기존 shutdown·exact Wait
경로를 따른다. Bridge의 process-local admission lock으로 모든 Project의 Flow scan·claim,
실행·결과 정산, 일반 HTTP command와 model/dispatch 활동이 없을 때만 admission을 닫는다.
활동 중이면 취소하지 않고 다음 poll을 기다린다. 읽기 전용 장기 event stream은 유휴 판정에서
제외하고 기존 HTTP shutdown으로 닫는다. 이 fence는 DB·Task 상태나 실행 epoch를 만들지 않는다.
새 Bridge는 Maestro가 직접 기동하며 원 data/config/session pipe를 그대로 사용한다.

새 세대의 ready와 heartbeat가 60초 안정 구간을 채우기 전에 기동·health가 실패하면
직전 binary로 한 번 복구한다. 이후 crash는 기존 bounded restart 정책이 처리한다.
`bridge_source_basis`, `bridge_source_build`, `bridge_source_build_failed`, `bridge_source_replace`,
`bridge_source_healthy`, `bridge_source_rollback` 로그로 source revision과 실제 binary 경로를 확인한다.
기존 binary와 candidate는 `.theora/runtime`에 남으며 source/config/DB/accounts를 복사·초기화하지 않는다.
Maestro 자체 binary 갱신은 기존 launcher/host 기동 경로의 책임이며 이 자동 경로는 Bridge를 교체한다.
