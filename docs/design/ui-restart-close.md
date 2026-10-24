# UI 재시작이 강제 종료여도 새 UI를 띄운다 (ui-restart-close)

UI 재시작·자동 교체는 옛 UI의 모든 HTTP 핸들러가 끝나고 새 UI와 부딪히는 자원을 놓은 뒤 새 UI를 띄운다. HTTP 정상 종료가 5초 안에 끝나지 않아 서버를 강제로 닫았더라도 새 UI는 뜬다. 정상 종료 실패는 WARN으로만 남는다.

## 0. 결과

사용자 요청(2026-10-24): 밖에서 휴대폰으로 콘솔을 보다가 "502 에러나는것같은데", 이어서 "UI 재시작 실패 원인부터 조사해줘", 원인을 듣고 "평소대로. 978만 먼저 하고 나머지는 그이후에 할 수 있도록 해줘".

관측(2026-10-24):

- 18:49 엔진 메뉴의 "UI 재시작" 뒤 Theora 프로세스가 하나도 남지 않았고 7470에는 TIME_WAIT만 있었다. Tailscale로 들어온 요청이 502가 됐다. `runtime/ui.log`의 마지막 줄은 `{"msg":"ui","error":"context deadline exceeded"}` 하나이며, 이것은 새 UI가 아니라 종료하던 옛 UI(`theora-018ed9f12108.exe`)가 남긴 것이다.
- 옛 UI의 종료 절차(`serveConsoleControl`)는 요청·감시를 취소한 뒤 `server.Shutdown`을 5초 제한으로 부르고, 실패하면 `server.Close`로 닫는다. 그다음 Telegram·알림 goroutine을 기다리고 ui.pid를 지운 뒤 `err == nil && next != ""`일 때만 새 UI를 띄운다. 정상 종료가 실패하면 `err`가 남아 새 UI를 띄우지 않고 옛 UI도 끝난다. DESIGN §15.6도 "정상 정리를 마친 경우에만 새 UI를 띄운다"고 적는다.
- 확인된 원인은 위의 조건이다: `Shutdown`이 실패하면 `Close`로 서버를 닫고 나서도 새 UI를 띄우지 않는다. 그날 `Shutdown`을 5초 넘게 붙잡은 연결이 무엇이었는지는 로그가 없어 확정하지 못했다. 유력한 촉발 요인은 요청을 덜 보낸 연결이다. Go의 `Shutdown`은 요청 헤더를 다 읽지 않은 연결을 바로 닫지 않고, UI의 `ReadHeaderTimeout`(5초)과 `Shutdown` 제한(5초)이 경주한다. 독립 재현(go 1.26.5)에서 요청 없는 연결 하나가 5초 제한 `Shutdown`을 `context deadline exceeded`로 끝냈다. 촉발 요인이 무엇이든 정상 종료 실패가 새 UI 실행을 막지 않으면 된다.

결과:

- **새 UI는 옛 UI의 핸들러와 부딪히는 자원이 모두 끝난 뒤 띄운다.** 옛 UI는 재시작·자동 교체 요청을 받으면 요청·감시를 취소하고, `Shutdown`(5초)과 필요 시 `Close`로 HTTP 서버와 listener를 닫는다. 그다음 다음을 모두 기다린다.
  - **UI 작업 경계의 모든 작업(HTTP 핸들러와 로그인)의 종료.** `Close`는 핸들러 반환을 기다리지 않으므로 위 경계가 그 일을 한다. 그래서 설정 저장 같은 쓰기 핸들러가 새 UI와 겹치지 않는다. 작업은 취소된 컨텍스트로 끝나며 이 대기에는 제한 시간을 두지 않는다. 끝나지 않는 작업은 고칠 결함이지 새 UI를 겹쳐 띄울 이유가 아니다.
  - Telegram 수신·알림 goroutine, 프로젝트 감시(`stopWatches`), 변경 허브(`closeHub`), 그리고 ui.pid 삭제.
  새 UI 실행은 서빙 함수가 이것을 마치고 돌아온 뒤 바깥(`serveConsole`)에서 한다. `Shutdown`의 5초 제한은 요청을 보내지 않은 연결 때문에 넘길 수 있으므로, 그 실패는 연결을 끊는 일로만 끝나고 새 UI 실행을 막지 않는다.
- **읽기만 하는 화면 작업은 옛 프로세스와 함께 끝난다.** 화면 읽기 작업(`screenSource.work`, 스트림이 끝나면 취소만 걸린다)은 읽기 전용 Store로 DB를 읽기만 하며 새 UI의 상태를 바꾸지 않는다. SQLite는 여러 프로세스의 동시 읽기를 허용하므로 이 작업은 새 UI 실행의 조건이 아니다. 브라우저는 §18대로 새 UI에 다시 붙는다.
- **UI 작업은 하나의 접수·종료 경계가 소유한다.** HTTP 핸들러 실행과 응답 뒤에도 도는 로그인 작업(OAuth·포털)은 모두 UI가 소유한 작업이다. consoleControl에 종료 표시(`closing`) 하나와 대기 그룹(`workWG`) 하나를 둔다. 작업을 시작하는 쪽은 `c.mu` 아래에서 `closing`과 `c.ctx.Err()`를 확인한 뒤에만 `workWG.Add`하고, 종료 중이면 시작하지 않는다(HTTP 요청은 처리 전에 503, 로그인 요청은 409, 문구는 `UI가 종료 중입니다`). 종료하는 쪽은 `c.mu` 아래에서 `closing`을 세운 뒤 `workWG.Wait`한다. 그래서 모든 요청과 로그인은 "등록되어 끝까지 기다려짐"과 "시작 전에 거부됨" 중 하나다. 지금 포털에만 있는 경계(`portalClosing`·`portalWG`·`joinPortalLogins`)를 이 하나로 바꾸고, OAuth 로그인과 HTTP 핸들러 진입(서버를 만들 때 `uiHandlerControl`을 감싸는 handler)이 같은 경계를 쓴다. 엔진 프로세스를 기다리는 goroutine(`startExecutionEngine`)은 엔진이 UI보다 오래 사는 것이 계약이므로 이 경계에 넣지 않는다.
- **정상 종료 실패는 WARN이다.** `Shutdown` 실패는 WARN `ui shutdown forced`(error)로 남기고 반환 오류로 삼지 않는다. 재시작이 아닌 정지(`/ui/stop`, `ui stop`)도 같은 이유로 강제 종료를 오류로 끝내지 않는다. `Close`·`Serve`의 다른 오류와 새 UI 실행 실패는 지금처럼 오류다.
- 끊긴 요청은 브라우저가 지금처럼 새 UI에 다시 붙어 이어 간다(§18의 재접속).

확인 방법:

- 리뷰 전 필수: `TestUILifecycle`(cmd/theora) 표에 행을 더한다. 정상 종료 제한 시간은 consoleControl 값으로 주입한다(운영 5초, 테스트는 짧게). 테스트 UI에 요청 헤더를 덜 보낸 연결을 열어 둔 채 재시작을 요청하면, 정상 종료가 짧은 제한 시간을 넘겨 강제로 닫히고 WARN `ui shutdown forced`가 남으며, 감시·허브가 닫히고 ui.pid가 지워진 뒤 새 UI 실행 함수가 한 번 불리고 반환은 nil이다. 취소를 받은 가짜 OAuth 로그인이 끝나지 않고 있으면 새 UI 실행 함수는 불리지 않고, 그 로그인이 끝난 뒤에 불린다. 종료 경계가 닫힌 뒤 도착한 OAuth 로그인 요청은 409를 받고 로그인 함수가 불리지 않는다. 같은 연결을 두고 정지를 요청하면 새 UI 없이 nil로 끝난다. 쓰기 핸들러(가짜 설정 저장)가 강제 종료 뒤에도 끝나지 않고 있으면 새 UI 실행 함수는 불리지 않고, 그 핸들러가 반환한 뒤에 불린다. 종료 경계가 닫힌 뒤 감싼 handler에 직접 넣은 설정 저장 요청은 503을 받고 저장 함수가 불리지 않는다. 연결이 없으면 지금처럼 정상 종료로 끝난다.
- 착륙 뒤 운영자 관측(evidence `.theora/evidence/ui-restart-close/`): 휴대폰(Tailscale)으로 콘솔을 연 채 엔진 메뉴의 "UI 재시작"을 누르면 새 UI가 떠 7470이 200을 돌려준다.

## 1. 부족한 것

1. 새 UI 실행이 정상 종료 성공에 묶여 있다(`serveConsoleControl`의 `err == nil && next != ""`, `Shutdown` 실패를 `err`에 담음).
2. 새 UI 실행이 정리보다 먼저이고 정리 대상이 빠져 있다. `Close`는 실행 중인 HTTP 핸들러의 반환을 기다리지 않으므로 쓰기 핸들러가 새 UI와 겹칠 수 있다. OAuth 로그인 goroutine(`consoleControl.provider`)은 대기 그룹에 없고, 종료 시작 뒤 접수를 막는 경계(`portalClosing`)도 포털에만 있다(`portalLogin`, `joinPortalLogins`). 프로젝트 감시(`stopWatches`)와 변경 허브(`closeHub`)는 defer라서 서빙 함수 안의 새 UI 실행(`control.start`) 뒤에 닫힌다.
3. DESIGN §3.2·§15.6·§18.9와 TESTS.md `UILifecycle`이 정상 종료를 새 UI 실행의 조건으로 적거나, 로그인 대기 그룹을 HTTP 종료 전에 join한다고 적는다.

## 2. 설계

- `serveConsoleControl`은 다음 바이너리(`next`)와 오류를 돌려주기만 하고 새 UI를 띄우지 않는다. `serveConsole`이 그 함수가 모든 defer 정리를 마치고 돌아온 뒤 `err == nil && next != ""`이면 새 UI를 띄운다.
- `Shutdown` 오류는 WARN 로그로만 남기고 `Close`로 닫는다. 반환 `err`에는 `Close`와 `Serve`의 오류만 담는다.
- 정상 종료 제한 시간은 consoleControl의 값(운영 5초)이다.
- `portalClosing`·`portalWG`·`joinPortalLogins`를 UI 작업 경계(`closing`·`workWG`·`joinWork`) 하나로 바꾼다. 포털·OAuth 로그인과 `uiHandlerControl`을 감싼 handler가 모두 `c.mu` 아래에서 `closing`·`c.ctx.Err()`를 확인한 뒤 `workWG.Add`하고 끝에서 `Done`한다. 서빙 함수의 종료 순서는 하나다: ① 요청·감시 취소 ② 경계 닫기(`closing`, 이후 요청·로그인 거부) ③ `Shutdown`(5초), 넘기면 WARN 뒤 `Close` ④ `joinWork`(핸들러가 본문을 읽는 중일 수 있으므로 연결을 닫은 뒤) ⑤ Telegram·알림 goroutine, 감시, 변경 허브 정리와 ui.pid 삭제 ⑥ 돌아온 뒤 바깥에서 새 UI 실행.
- §15.6의 "HTTP 종료 대기는 5초이고 실패하면 서버를 닫으며, 정상 정리를 마친 경우에만 새 UI를 띄운다"를 "HTTP 종료 대기는 5초이고 넘기면 WARN 뒤 서버를 닫는다. 서버·listener를 닫고 모든 HTTP 핸들러의 반환, 로그인·Telegram·알림·감시·변경 허브 정리, ui.pid 삭제를 기다린 뒤 새 UI를 띄운다. 읽기만 하는 화면 읽기 작업은 옛 프로세스와 함께 끝난다"로 고친다.
- 같은 종료 순서를 적은 §3.2(UI 예외 goroutine의 join 시점: 포털 로그인을 HTTP Shutdown 전에 join)와 §18.9(로그인 대기 그룹의 join 시점)도 위 ①–⑥ 순서와 UI 작업 경계로 고친다. 세 절이 같은 순서를 말한다.

## 3. 하지 않는 것

- 5초 제한을 늘리거나 StateNew 연결을 따로 닫는 장치는 두지 않는다. 제한 시간과 관계없이 정상 종료 실패가 새 UI 실행을 막지 않으면 된다.
- UI 실행 경로(`<bin>`)·자동 교체 판정은 `in-place-binary`가 정한 그대로다.

## 4. Task

### restart-forced-close

부족한 것 1–3. `in-place-binary/same-path-replace` 뒤(같은 함수를 고친다). 변경 허용 경로:

- `cmd/theora/ui_lifecycle.go`
- `cmd/theora/ui_lifecycle_contract_test.go`
- `cmd/theora/console_write.go`
- `cmd/theora/console_provider.go`
- `cmd/theora/portal_login.go`
- `cmd/theora/portal_login_contract_test.go`
- `cmd/theora/contracts_test.go`
- `docs/core/design/03-budgets.md`
- `docs/core/design/15-engine.md`
- `docs/core/design/18-console.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §3.2, §15.6, §18.9. 완료 조건: `TestUILifecycle`이 통과한다. 생산 코드는 약 50줄로 본다. `theora ui stop`은 2xx 뒤 5초가 지나면 pid를 kill하므로 CLI 정지에서는 WARN 전에 끝날 수 있으며, 이 Goal은 그 규칙을 바꾸지 않는다.
