# Maestro가 감시하는 개발 runtime

운영 기동은 Maestro → Bridge → Flow/Crew/Studio 경로를 사용한다. Bridge는 exclusive data lease와
owner runtime을 한 번 열고, 그 runtime에 loopback UI/API와 설정된 프로젝트 개발 loop를 연결한다.
API 시작과 비공개 session 전달이 끝난 뒤 `ready`를 내보낸다. UI 요청과 모델 실행 중에도 기존
heartbeat·matching shutdown·exact child Wait·restart backoff가 유지된다.

## 기동

```powershell
go build -o <runtime>/maestro.exe ./cmd/maestro
go build -o <runtime>/bridge.exe ./cmd/bridge
<runtime>/maestro.exe --bridge-bin <runtime>/bridge.exe --data-dir <data> `
  --api-config <trusted-api.json> --capacity 2 --port 4173 --local-no-auth
```

`--local-no-auth`는 기존의 명시적인 로컬 개발 모드다. loopback peer, Host/Origin, Project,
mutation/admin 권한과 owner의 scope·Crew·process 승인은 그대로 검사한다. 이를 생략하는 기본
인증 모드는 `--session-channel <inherited-private-pipe>`를 요구한다. 표준 stream·일반 파일은
허용하지 않으며 두 전달 모드를 함께 선택할 수 없다. `--port 0`은 세대마다 OS가 포트를 선택한다.

`trusted-api.json`은 `bridge.LocalAPIConfig`이며 비밀을 담지 않는다. `Development`에는
[프로젝트 실행 설정](local-ui-server.md#프로젝트-실행-연결)의 source/root/target pin/toolchain을
사용한다. Watchdog는 설정 파일의 절대 경로·capacity·전달 방식을 Bridge에 넘기며 domain 설정을
해석하거나 Bridge DB를 열지 않는다. API 설정이 없는 기동은 process 제어 관측용이며 Task를 실행하지 않는다.

API 기동의 `cmd/maestro` composition은 별도의 Maestro incident store와 process peer를 함께 연다.
`data-dir/maestro`는 OS lease로 단일 writer를 유지한다. 내부 `--maestro-channel` pipe를 통해
Bridge가 만든 별도 peer bearer를 받고, 기존 Flow notification/query/analysis command를 호출한다.
UI session과 lifecycle stdout에는 이 peer credential을 넣지 않는다. 의미적 오류를 watchdog
재시작 사유로 바꾸지 않으며 [conflict peer 경계](maestro-conflict-incidents.md#process-경계와-후속-소비)를 따른다.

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
`start-theora.bat`도 이 설정을 따른다.

## 종료와 재시작

- Maestro의 정상 종료 요청은 기존 제어 pipe를 사용한다. Bridge는 새 admission을 중단하고 개발
  loop·HTTP 요청을 drain한 뒤 Studio/Crew/Flow와 DB·exclusive lease를 닫는다.
- API listener가 예기치 않게 실패하면 Bridge lifecycle도 실패한다. API가 사라진 상태에서
  heartbeat만 계속 유지하지 않으며, Maestro의 기존 restart 정책이 적용된다.
- Bridge crash 후 같은 data directory와 API 설정으로 새 세대를 연다. Flow의 현재 epoch/claim
  복구와 Studio의 기존 실행·미정산 effect 검증을 사용한다. process 재시작 자체가 업무나 호출을
  완료 처리하거나 원격 호출을 다시 보내는 근거는 아니다.
- 시작 실패, 사용 중인 port, 비공개 전달 실패는 `ready` 성공으로 보고하지 않으며 연 자원을 반환한다.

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
확인한다. 이 검증은 병렬 구현·실제 provider 호출·conflict 분석/수정·최종 Git 통합의 성공을 뜻하지
않는다. 그 후속 연결과 실행 근거는 [#248](https://github.com/almightie0214/igor-theora/issues/248)에서 추적한다.
