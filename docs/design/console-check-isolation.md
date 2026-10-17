# 콘솔 브라우저 검사를 viewport·화면별로 격리한다

## 0. 결과와 근거
2026-10-17 설계자 지시에 따른 tick-free-engine/no-tick의 좁은 후속 Goal이다. packet의 gate 실패 기록: TestConsoleStandard는 60.58/60.56초에 세 번째 viewport 보고서가 없었고 앞의 두 보고서는 status=pass/screens=84였다. 구현자 보고의 단독 실행은 56.405/59.348초로 통과했다. TestConsoleBulkExecution은 'previous screen error must not follow navigation: area=500 expected <goal>/<task>'로 실패했고 단독 실행은 9.477초로 통과했다. Maestro는 검사를 실행하지 않았다. 통합 소스 console_standard_test.go:45-49에서 세 viewport가 단일 60초 context를 공유함을, console_execution_test.mjs:267-271에서 비교→프로젝트 이동 뒤 오류 없음 단언을 확인했다. 부하·순서 의존 가능성을 조사하며 단순 flake로 확정하지 않는다.

결과: 각 viewport는 독립적인 실행 수명과 동일한 60초 한도를 갖는다. 늦은 응답이나 오류는 요청을 시작한 화면·프로젝트에만 귀속되고 새 화면을 덮지 않는다. 현재 화면의 실제 오류는 숨기지 않는다. 엔진 tick·wake·설정·gate·동시성 설정은 범위 밖이다. no-tick은 수정 범위를 넓히지 않고 이 Goal 착륙을 기다린다.

## 1. 원칙과 검증
읽을 것: DESIGN §3.2·3.3·3.5, §17.11, docs/core/ui-design-standard.md(특히 §9·10), docs/core/uiux-principles.md(특히 원칙 5·10·11 및 검수할 때), docs/core/REVIEW-PROTOCOL.md §8. UI 모양은 표준, 동작은 UI/UX 원칙을 따른다. 오류 은폐나 새로운 화면 선택·재설계 없이 기존 맥락 격리 계약을 지킨다. 테스트 삭제·skip·단언 약화·gate 파일 변경·timeout 증가만으로 덮기 금지. 새로운 의존성·패키지·플랫폼 분기·goroutine은 추가하지 않는다. 식별자·파일명은 DESIGN §3.2 금지어를 피하고 테스트에서 t.Helper()를 호출하지 않는다.

독립 reviewer가 수정 전 실패하는 회귀 검증과 기존 단언 보존을 확인하고 엔진이 gate·vet·전체 suite를 실행한다. 착륙 뒤 운영 세션은 새 UI에서 1440×900, 1024×768, 390×844 CSS px × 라이트·다크를 캡처하고 REVIEW-PROTOCOL §8에 따라 영향 화면의 오류 표시·이동·포커스·잘림을 검수한다. 확인/미확인 항목을 나눠 .theora/evidence/console-check-isolation/에 남기고 사용자에게 캡처를 보낸다. 이는 운영 세션의 일이며 구현자가 운영 경로를 수정하지 않는다.

## 2. Task
### isolate-checks — viewport 수명과 화면 오류를 격리한다
읽을 것: §0·1, cmd/theora/console_standard_test.go, cmd/theora/console_execution_test.go의 TestConsoleBulkExecution 실행 경로, cmd/theora/console_execution_test.mjs, cmd/theora/console/console.js의 화면 이동·비동기 응답·오류 처리, 필요하면 views.js.

구현: TestConsoleStandard의 각 viewport마다 독립된 60초 context를 만들고 해당 브라우저 실행 종료 시 취소·정리를 마친다. 앞 실행의 시간 소모·취소·보고서가 다음 실행에 영향을 주지 않아야 한다. 1440×900·1024×768·390×844 모두 정확한 크기, status=pass, 84개 화면을 계속 요구한다. TestConsoleBulkExecution은 비교→프로젝트 이동 뒤 늦은 성공·오류가 들어오는 순서를 명시적으로 제어하여 원인을 조사한다. console.js가 원인이면 기존 화면/요청 소유권에 맞게 최소 수정한다. 테스트 준비가 원인이면 제품 오류를 숨기지 않는 준비 수정과 원인 증거를 남긴다. 임의 sleep 추가나 전역 오류 제거로 덮지 않는다. views.js는 같은 원인의 표시 수정에 필요할 때만 변경한다.

완료 조건: 기존 TestConsoleStandard와 TestConsoleBulkExecution의 모든 화면·동작·접근성·프로젝트 격리 단언을 유지한다. console_standard_test.go에 TestConsoleStandardViewportDeadline을 추가하여 앞 viewport의 context 취소/소모가 다음 viewport로 전파되지 않으며 각 실행이 유한한 60초 한도를 갖는 것을 실제 실행 수명 코드에 연결해 검증한다(실제 60초 sleep 불필요). console_execution_test.mjs의 TestConsoleBulkExecution 경로에 명명된 회귀 시나리오 late-screen-success, late-screen-error, current-screen-error, invalid-screen-response를 넣는다: 이동 뒤 이전 응답·500 오류는 새 화면에 붙지 않고, 현재 화면의 500 및 잘못된 응답은 기존 오류 계약대로 표시되어야 한다. 회귀 검증은 해당 수정 없이 실패해야 하며 실패 원인과 수정 전후 증거를 제출한다.

구현자가 바꾼 Go 파일은 gofmt로 정리하고 git diff --check, go run ./cmd/structurecheck -root cmd/theora, go test ./cmd/theora -run '^TestConsoleStandard(ViewportDeadline)?$' -count=3, go test ./cmd/theora -run '^TestConsoleBulkExecution$' -count=5를 실행한다. mjs는 서버·브라우저 인자가 필요한 기존 Go harness를 통해 실행되므로 해당 Go 테스트가 변경한 mjs의 실행 검증이다. 추가/변경한 다른 테스트도 실행한다. 전체 검사는 gate가 한다. 단독 통과로 gate를 대체하지 않는다.

변경 허용 경로: cmd/theora/console_standard_test.go, cmd/theora/console_execution_test.mjs, cmd/theora/console/console.js, cmd/theora/console/views.js.
touches: cmd/theora/console_standard_test.go, cmd/theora/console_execution_test.mjs, cmd/theora/console/console.js. deps: 없음.

파일 대기: console-standard 설계의 icon-buttons·words·shell-bar·split-narrow 및 tick-free-engine/manual-reload는 console.js touches를 명시한다. 현재 live 실행 순서는 이 packet으로 확인할 수 없으므로 이 Task도 정확한 console.js touches를 등록하여 엔진의 파일 대기 판정을 받는다. 기존 실행을 취소하거나 파일 대기를 우회하지 않는다.

착륙 후: 운영 세션이 tick-free-engine/no-tick에 착륙 사실을 전달하여 보존한 attempt에서 새 main을 병합하고 기존 완료 조건으로 전체 gate를 다시 실행하게 한다. no-tick의 production·테스트를 이 결정으로 추가 수정하지 않는다. 같은 콘솔 실패가 계속되면 인과를 다시 조사하며 예외 승인하지 않는다. 기존 Task deps는 Maestro update_goal로 변경할 수 없으므로 no-tick은 착륙 확인까지 blocked로 유지한다.