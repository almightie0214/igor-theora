# JSON 읽기 오류에 실패한 요청을 남긴다

## 0. 결과
사용자의 처음 요청은 “지금도 가만히 있으면 제이슨 에러가 떠”다. iPhone의 대화 목록 화면에서 아무 조작 없이 `JSON Parse error: Unterminated string`이 전역 토스트와 상단 오류에 다시 나타난 스크린샷을 제공했다. 최신 설치본 a06555f로 UI·부모·엔진을 재기동한 뒤에도 발생한다. 이 Task의 결과는 실제 재발 원인을 특정할 수 있도록 기존 오류에 요청/이벤트 출처를 보존하는 것이다. 원래 JSON 전송 결함을 고쳤다고 주장하지 않으며, 후속 원인 수정은 실패한 응답이 확인된 뒤 정한다.

## 1. 부족한 것
운영 세션에서 localhost와 같은 Tailscale Serve 주소로 /api/design, /api/quotas, /api/projects, /api/snapshot, /api/project-board를 직접 읽어 완전한 JSON을 확인했다. Tailscale /events의 22개 이벤트도 약 51초 동안 정상 파싱됐다. 첫 base는 약 5.4MB지만 이것이 원인이라는 증거는 없다. 느린 로컬 읽기의 /api/design도 정상이다. 실패했던 휴대폰 응답 원문은 확보하지 못했다. 최신 바이너리/Go 정책 검사 결함/전역 알림 잔존만으로 이번 재발을 설명하지 않는다.

확인된 관측 공백의 공통 원인: cmd/theora/console/console.js.d/14-panels.js get은 응답 JSON 읽기 오류에 주소 owner만 붙이고 어떤 요청이었는지는 잃는다. 70-screen.js bindScreen도 JSON.parse 또는 apply 오류를 곧바로 fail로 넘겨 /events의 어느 이벤트였는지 잃는다. 18-toast.js는 error.message만 토스트·상단에 표시한다. 따라서 JSON 텍스트가 잘린 것인지, 어느 API/이벤트인지 현재 표시로 구분할 수 없다.

## 2. 방법
기존 읽기 경계에서 오류의 출처만 보존하는 최소 변경이다. 일반 JSON GET 실패에는 GET과 query·fragment·호스트를 제거한 pathname을, 공통 SSE JSON 파싱 실패에는 /events와 실제 이벤트 이름(base/rows/log/tables)을 남긴다. 원래 오류 문구도 함께 유지해 사용자가 재발 위치를 알아볼 수 있게 한다. JSON 파싱과 파싱 후 apply/렌더 실패를 구분하여 렌더 오류를 깨진 JSON으로 오표시하지 않는다. 원본 응답·요청 본문·헤더·query·자격·사용자 대화 내용은 오류에 싣지 않는다. 외부 전송·로그 수집 endpoint·브라우저 저장소를 추가하지 않는다.

기존 취소·주소 owner·출처·serial·패널 병합과 늦은 응답 폐기를 유지한다. 취소된 읽기를 새 오류로 표시하지 않는다. 정상 데이터의 의미·조회 횟수·메시지 전송·SSE 구독과 재접속 정책·상단 알림 수명을 바꾸지 않는다. 새 polling/retry/timeout/응답 자르기나 오류 무시·일괄 성공 처리를 넣지 않는다. 공통 오류 정보가 기존 fail 경로를 통해 전역 토스트와 상단 오류 양쪽에 전달되게 하되 새 UI 영역을 만들지 않는다. 새 사용자 설명 문장이 필요하면 지원 언어 표에 반영하고 기술적 출처 이름은 원문으로 유지한다.

## 3. Task
### read-source — JSON 읽기 실패의 출처를 보존한다
읽기: 이 설계 §0~§2, DESIGN §3.2~§3.4·§18.2~§18.3. 부족한 것: §1의 두 JSON 소비 경계와 오류 표시. 위 경계에서 출처를 보존하고 기존 TestConsoleEngine의 ConsoleToastJS와 TestConsoleScreen의 rowsBrowser 소유 시나리오를 보강한다. 잘린 JSON GET 실패와 잘못된 SSE JSON의 원래 오류+출처 표시, query/fragment/본문의 비노출, 취소와 주소 변경 뒤 늦은 오류의 기존 소유권, valid JSON 뒤 apply 오류가 JSON 파싱 실패로 오표시되지 않는 것을 확인한다. 기존 fixture·실제 shipped JS를 사용하고 새 브라우저 프로세스 소유 파일이나 최상위 테스트를 만들지 않는다. 구현자가 변경한 집중 검사를 직접 실행하고 원문을 남긴다. 전체 검사는 gate가 한다. 필수 checks는 []다. gate와 독립 리뷰 뒤 엔진이 병합한다.

allowed: cmd/theora/console/console.js.d/14-panels.js, cmd/theora/console/console.js.d/18-toast.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console_toast_test.mjs, cmd/theora/console_toast_contract_test.go, cmd/theora/console_view_contract_test.go, cmd/theora/screen_rows_contract_test.go, cmd/theora/console_dom_fixture.mjs, docs/core/design/18-console.md, docs/core/TESTS.md, core/lang/.
touches: cmd/theora/console/console.js.d/14-panels.js, cmd/theora/console/console.js.d/18-toast.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console_toast_test.mjs, cmd/theora/console_view_contract_test.go, cmd/theora/screen_rows_contract_test.go, docs/core/design/18-console.md.
deps: policy-toolchain/policy-root — Go 정책 검사 실패를 고친 main에서 같은 필수 gate를 실행한다.
checks: [].

brief — 이유: JSON 오류가 실제 실패 요청·이벤트를 잃어 원인을 추적할 수 없다. 결과: 재발 알림이 원래 오류와 안전한 읽기 출처를 함께 남긴다. 방법: 두 공통 JSON 읽기 경계에서 정보를 보존해 기존 오류 표시로 전달한다.