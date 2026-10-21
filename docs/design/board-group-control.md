# 상태별 헤더에서 Task를 일괄 제어한다 (board-group-control)

태스크보드의 상태별 보기에서 현재 필터에 맞는 Task를 헤더의 정지·시작 버튼으로 일괄 제어한다.

## 0. 결과

- 원래 요청: 태스크보드 > 상태별의 실행 중 헤더에는 정지, 대기 헤더에는 시작 버튼을 둔다.
- 사용자 결정: 프로젝트·검색·Goal 열 필터·상태 칩에 맞는 Task만 대상으로 한다. 접힘은 대상에 영향을 주지 않는다. 정지는 엔진 종료가 아닌 Task 일시정지이며, 시작은 필터 밖이라도 필요한 미완료 선행을 포함한다. 사용자가 승인한 결과와 기능 범위는 유지한다.
- 관찰 가능한 결과: 사용자는 상태별 보드의 실행 중 헤더에서 정지, 대기 헤더에서 시작을 눌러 현재 필터에 맞는 해당 그룹의 Task를 일괄 제어할 수 있고, 필요한 시작 선행 외의 숨겨진 Task는 바뀌지 않는다.
- 리뷰 전 필수: `TestConsoleExecution/executionBrowser`가 실제 화면 이벤트와 요청 경계에서 필터 범위·접힘 독립·취소·중복 방지·부분 접수·SSE 관측을 검사한다. `TestConsoleExecution/ConsoleExecutionScope`는 임시 DB의 선택 집합으로 시작 선행 포함·정지 범위·출처 격리를 확인한다. 담당은 구현자와 엔진이며 환경은 attempt worktree의 Go/Node fixture다. 리뷰 증거는 후보 revision에 묶인 affected 패키지 gate 원문과 그 안의 완료 조건 테스트다. 전체 검사는 gate가 한다.
- 등록 전 실행 가능성 확인 완료: 2026-10-21 이 대화에서 설계자가 `I:\project\igor-theora`에서 `git status --short --branch`를 실행하여 `## main...origin/main`만 출력되고 exit 0임을 확인했다. 이어 `go test ./cmd/theora -run ^TestConsoleExecution$ -count=1`을 그대로 실행하여 `ok  github.com/almightie0214/igor-theora/cmd/theora  6.636s`, exit 0을 확인했다. 원문은 이 대화의 도구 실행 기록에 남는다. 이는 현재 main의 기존 계약 실행 가능성 근거이며, 아직 구현하지 않은 헤더 동작이나 미래 후보의 gate 통과 근거가 아니다.
- 착륙 뒤 운영 관찰: 운영 세션이 Goal done 뒤 새 UI 판본과 격리된 테스트 프로젝트에서 headless Chromium/Edge로 버튼 배치·확인창·키보드 동작·필터와 접힘 유지·실제 시작/정지 상태 반영을 확인한다. [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 1440×900, 1024×768, 390×844 × 라이트·다크 캡처와 revision·환경·확인/미확인 항목을 `.theora/evidence/board-group-control/`에 남겨 사용자에게 전달한다. 운영 Task를 검사용으로 조작하지 않는다. 실제 터치·IME·보조기기 확인은 자동 검사가 보장하지 않으며 미확인으로 구분한다.
- 환경 관측의 한계: 이번 packet에도 `Base: 확인 실패 (worktree must be a direct child of .theora/worktrees)`가 표시됐지만 위 두 명령은 지정 checkout에서 실제 성공했다. 따라서 기존의 명령 미실행 차단 사항은 해소한다. packet의 Base 표시 문제 자체가 해결됐다거나 이전 차단 원인이 Jev였다고 단정하지 않는다. 그 진단·수정은 이 기능의 구현 범위가 아니다.

## 1. 부족한 것

1-1. 상태별 헤더는 접기와 상태 칩만 만든다. 정지·시작 버튼은 없다(`cmd/theora/console/views.js:381-384`). 작은 라벨 버튼과 기존 그룹 틀을 재사용한다. → `group-actions`.

1-2. 프로젝트·검색은 `rebuildBoard`에서, Goal 열 필터·그룹·상태 칩은 `board`에서 적용한다(`cmd/theora/console/console.js:158-172`, `cmd/theora/console/console.js:944-973`). 화면 상태는 active를 우선하고 ready를 pending으로 합친다(`cmd/theora/console/views.js:310`). 헤더 동작도 같은 데이터 결과를 써야 하며 접힌 DOM 행으로 범위를 수집하면 안 된다. → `group-actions`.

1-3. 기존 묶음 확인과 실행은 프로젝트/Goal 전체 범위다(`cmd/theora/console/console.js:89-117`, `cmd/theora/console/views.js:420-426`). Task별 동작과 선행 안내는 이미 있다(`cmd/theora/console/views.js:407-418`). 필터 범위는 전체 명령이 아니라 출처가 명시된 Task 명령들로 연결해야 한다. → `group-actions`.

1-4. `execution.js`가 출처별 큐·generation·행별 요청 잠금을 소유하지만, 전송 전 차단과 성공은 모두 반환값이 없을 수 있다(`cmd/theora/console/execution.js:2-50`). 여러 대상의 잠금과 접수 집계 계약이 없다. 서버는 선택 저장 뒤 `accepted=true`를 기록한 다음 상태 읽기·wake 오류를 반환할 수도 있다(`cmd/theora/console_execution.go:164-185`). HTTP 오류를 모두 미접수로 세거나 Promise 완료를 접수로 세면 거짓 결과가 된다. → `group-requests`.

1-5. 기존 Go 계약은 Node 동작 검사와 HTTP/DB 검사를 함께 실행한다(`cmd/theora/contracts_test.go:127-131`, `cmd/theora/browser_contract_test.go:25-26`). 보드 fixture는 실제 필터와 행 동작을 검사하며(`cmd/theora/console_board_columns_test.mjs:18-59`, `cmd/theora/console_board_columns_test.mjs:83-100`), HTTP fixture는 저장 선택과 다른 프로젝트 DB 불변을 확인한다(`cmd/theora/console_execution_contract_test.go:25-67`). 새 경계는 이 계약 안에 추가한다. 현재 DESIGN은 프로젝트/Goal 전체 범위와 행별 요청만 설명한다(`docs/core/design/18-console.md:73-86`, `docs/core/design/18-console.md:133-143`); 계약 목록도 이를 따른다(`docs/core/TESTS.md:275`). → 요청 결과·잠금 검사는 `group-requests`, 헤더·필터·문서 검사는 `group-actions`.

1-6. packet의 Base 확인 경고는 이번 턴에도 남아 있다. 같은 오류 문구는 worktree 경로 제한에서 발생한다(`core/gitops/worktree.go:14-24`). 이것만으로 packet 생성 실패의 호출 경로나 이전 정책 차단 원인을 확정할 수 없다. 위 두 명령의 성공과 별개인 환경 문제로 구분한다. → §5에서 제외하며 이 기능의 구현 Task로 넘기지 않는다.

소스 근거는 이번 턴에 재확인했다. §0의 명령 원문 외에 전체 gate·실제 화면·새 기능 실행을 통과했다고 주장하지 않는다. Task 줄 수는 분할을 위한 추정이다.

## 2. 대상과 화면

### 2.1 하나의 필터 결과

프로젝트·검색이 적용된 보드 데이터에 Goal 열 필터·화면 상태 그룹·실행 중 상태 칩을 적용한 결과를 행 표시와 헤더 동작이 함께 사용한다. 접힘·정렬·DOM의 hidden은 대상 포함 여부를 바꾸지 않는다.

- 대기: 화면 상태 pending인 일반 pending·ready Task에 start를 보낸다. 이미 선택된 대기 Task의 명시적 시작도 기존 서버 의미를 유지한다.
- 실행 중: running·paused 중 해당 칩에 맞고 selected 또는 active인 일반 Task에 stop을 보낸다. 미선택·비활성 paused는 변경할 것이 없어 제외한다. paused 칩만 골랐으면 숨겨진 running은 조작하지 않는다.
- done·닫힌 Goal·예약 Goal·비교 Task는 일반 실행 대상에서 제외한다. 실행 계약 1이 없거나 출처 제어가 불가능하면 일부를 몰래 실행하지 않고 이유와 출처를 표시한다.
- 대상 0개는 비활성이다. 대상이 stopping이거나 같은 Task 요청이 진행 중이면 겹치는 일괄 요청을 막는다. 지원 여부 판단은 기존 행 제어 자료를 사용하고 서버 거부 규칙을 바꾸지 않는다.
- 전체 프로젝트 보기도 지원하되 모든 대상에 정확한 project ID를 유지한다. 이름이 같은 Goal/Task를 합치지 않는다.

### 2.2 헤더와 확인

실행 중 헤더 오른쪽에는 `정지`, 대기 헤더 오른쪽에는 `시작` 작은 라벨 버튼을 둔다. 접기·칩의 형제 요소로 두어 중첩 버튼과 이벤트 전파에 따른 접기를 만들지 않는다. 클릭·Enter·Space는 확인창만 열고 칩·접힘·상세 선택을 바꾸지 않는다.

기존 `dialogShell`과 확인 취소·포커스 반환 경로를 재사용한다. 헤더를 누른 시점의 중복 없는 대상 키 목록을 고정하고 프로젝트별 개수와 식별 가능한 Task 목록을 보여준다. 시작은 필터 밖 필요한 미완료 선행도 포함한다는 안내, 정지는 Task 일시정지이며 엔진·자동시작을 끄지 않는다는 안내를 둔다. 취소·Esc는 요청 0건이다.

확인창이 열린 동안 새 행이 들어와도 목록을 넓히지 않는다. 확정할 때 고정 대상 각각의 최신 존재·지원·종료·stopping·요청 잠금을 검사하고 달라져 실행할 수 없으면 전송 전에 중단한다. 필터를 다시 읽어 다른 대상 목록으로 바꾸지 않는다. 전송 시작 뒤에도 다음 대상이 사라지거나 제어 불가이면 남은 목록을 중단한다. 서버 상태 경합은 기존 generation 검증과 거부가 최종 판단한다.

모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.7·§5.5, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 원칙 5·7·9·11·12를 따른다. 기존 CSS 토큰과 작은 라벨 버튼으로 필요한 그룹 정렬만 수정한다. 재렌더링 시 포커스는 같은 버튼, 그것이 사라졌으면 같은 그룹 접기 버튼, 다음 보이는 그룹 접기 버튼, 표 스크롤 영역 순으로 반환한다. 요청 중에도 라벨과 자리는 유지하고 비활성·aria-busy·요청 중 접근 가능한 이름을 사용한다.

## 3. 요청과 실패의 소유권

### 3.1 기존 실행 소유자를 확장한다

`console.js`는 필터 대상 계산·확인·최신 행 조회·화면 연결을, `views.js`는 표현을 맡는다. `execution.js`는 기존 큐와 pending을 통해 일괄 전송의 대상 잠금·진행·결과를 소유한다. 별도 서버 API·DB·전송 큐를 만들지 않는다.

기존 `command`는 접수 여부(참·거짓·미확인), 전송 여부, generation, 오류를 구분하는 결과를 돌려주도록 한다. 기존 개별/전체 호출부는 새 결과의 오류를 읽도록 함께 맞춰 성공을 오류로 표시하지 않는다. 출처가 맞고 유효한 응답에서 받은 accepted를 HTTP 성공 여부와 분리해 보존한다. accepted=true와 오류가 함께 있으면 접수됐지만 후속 확인에 실패한 것이다. 응답 유실·파싱 실패·출처 불일치는 접수 미확인이지 미접수나 성공이 아니다. 전송 전 차단은 미전송이다.

일괄 진입점 `commandGroup`은 확정된 Task 목록과 action, 고정 키의 최신 행을 조회하는 함수를 받아 기존 command/send 경로를 사용한다. 첫 비동기 전송 전에 전체 고정 대상 키를 같은 요청 소유자에 예약한다. 이 예약은 아직 보내지 않은 대상에 대한 개별 클릭과 다른 그룹 요청도 막는다. 자기 예약만으로 자기 전송을 차단하지 않는다. 기존 출처별 직렬 큐와 generation 공유를 그대로 사용한다. 프로젝트 ID·Task seq·Goal/Task ID 순으로 안정 정렬하여 하나씩 전송한다.

요청은 `/execution?project=<id>`에 `{project,scope:"task",action:"start"|"stop",target:"<goal>/<task>",expected_generation}`이다. 최신 generation은 기존 출처 큐에서 사용한다. 시작 선행 확장은 서버가 맡고 브라우저가 선행을 별도 요청 목록에 복제하지 않는다.

### 3.2 실패와 관측

- 첫 오류·409·접수 거부·접수 미확인·전송 전 제어 불가에서 뒤의 목록을 중단한다. 접수된 앞선 요청은 되돌리지 않는다. 미전송 대상의 예약은 풀고 전송한 대상은 기존 행별 pending/오류 규칙을 따른다. 자동 재시도는 없다.
- 결과는 고정 전체 수와 접수 확인·미접수 실패·접수 미확인·미전송을 구분한다. accepted=true인 오류는 접수 수에 포함하고 오류 원인을 별도로 알린다. 첫 실패 대상은 프로젝트와 Task로 식별한다. HTTP 요청 종료를 실제 실행/정지 완료로 표현하지 않는다.
- 응답은 요청 결과만 갱신한다. 실제 active·stopping·paused·waiting은 해당 출처 SSE로만 갱신한다. 정상 접수 뒤 그 행의 generation이 응답 generation에 닿기 전에는 기존 pending이 유지된다. 상세의 최신 generation으로 낡은 보드 행 잠금을 풀지 않는다.
- 접힘·필터·SPA 이동·행 교체가 일괄 요청 소유권을 없애지 않는다. 집계는 고정 키 기준이며 행이 다른 그룹으로 이동했다고 완료로 세지 않는다. 숨겨진 그룹의 오류도 보드 결과 영역에 남기고 보드로 돌아오면 다시 표시한다. DOM 요소 참조 자체를 진행 상태로 쓰지 않는다.
- 이 동작은 원자적인 서버 배치가 아니다. 다른 브라우저·프로젝트/Goal 전체 조작과의 전역 배타 실행을 추가하지 않는다. 기존 서버 generation 충돌과 첫 실패 중단으로 경합을 드러낸다.
- 페이지 종료·재로딩 뒤 미전송 목록을 이어 보내지 않는다. 메모리 목록이 사라져도 이미 접수된 서버 선택은 남는다. 다음 방문은 SSE 관측을 기준으로 다시 조작하며 완료나 되돌림을 가정하지 않는다.

## 4. 검증과 현행 문서

### 4.1 요청 계약

`TestConsoleExecution/executionBrowser`의 기존 fixture 안에서 제공되는 실행 모듈을 사용하여 아래 요청 경계를 검사한다. 새 top-level 계약·Node runner·테스트 전용 production export는 만들지 않는다.

- 유효한 accepted=true, 전송 전 차단, accepted=false 거부, accepted=true와 오류, 응답 유실을 구별한다. 이를 동일 성공/실패 값으로 바꾸면 단언이 실패해야 한다.
- 지연된 첫 요청 동안 두 번째 고정 대상의 개별 클릭과 같은 일괄 요청 재클릭이 중복 전송하지 못한다. 뒤 대상도 첫 전송 전에 예약되었는지 요청 기록으로 검사한다.
- 같은 출처의 후속 요청은 최신 generation을 쓰며 다른 출처와 섞이지 않는다. 중간 409·접수 뒤 오류·응답 유실은 뒤 전송을 중단하고 접수/미확인/미전송 집계와 미전송 예약 해제를 확인한다.
- 정상 응답만으로 실제 행 상태를 바꾸지 않고 SSE와 행 generation으로 pending을 해제한다. 기존 개별·프로젝트/Goal 동작의 오류 표시도 유지한다.

### 4.2 헤더 계약

같은 `executionBrowser`의 `console_board_columns_test.mjs`에서 실제 헤더 이벤트→확인창 확정→요청/DOM 관측을 검사한다.

- 프로젝트·검색·Goal 열 필터·상태 칩 뒤 대상만 요청하며 접힌 그룹도 동일하다. 전체 프로젝트에서 동명 Goal/Task는 서로 다른 project로 요청한다. paused만 보이고 선택된 대상이 없으면 숨겨진 running에 요청하지 않는다.
- 대기는 pending·ready의 Task start, 실행 중은 해당 selected/active의 Task stop이다. 프로젝트/Goal 전체 scope로 대체하면 실패하는 요청 본문 단언을 둔다.
- 취소·Esc·빈 대상·출처 미지원·확인 중 대상 소멸은 전송 0건이다. SSE 신규 Task는 확인 목록에 더하지 않는다. 버튼과 키보드 조작이 접힘·칩·상세 선택을 바꾸지 않는다.
- 재렌더링·필터/보기 이동 중에도 요청 잠금과 부분 실패 결과가 유지되고 돌아왔을 때 확인된다. 그룹 이동을 실제 완료로 오인하지 않는다. 포커스 반환을 확인한다.

선행 포함·정지의 영속 결과·출처 격리는 기존 `ConsoleExecutionScope` 임시 DB 단언으로 확인한다. 응답 문자열만으로 저장 성공을 주장하거나 같은 서버 계약을 브라우저에 다시 구현하지 않는다. 이미 있는 같은 경계의 사례는 확장하고 중복 표 줄은 더하지 않는다. 모양·px·색·소스 문자열 sweep은 만들지 않는다.

### 4.3 실행과 문서 경계

설계자는 §0의 현재 main에서 `go test ./cmd/theora -run ^TestConsoleExecution$ -count=1`의 exit 0을 직접 확인했다. 등록 전 명령 실행 가능성 조건은 충족했으며 두 Task의 해당 검사를 리뷰 전 필수로 확정한다. 기존 검사 통과는 아직 작성하지 않은 새 단언의 통과를 뜻하지 않는다.

구현자의 검사는 attempt worktree에서 이루어지고, 리뷰어에게 도달하는 근거는 엔진의 candidate gate 원문이다. `theora.gate.json`은 build·vet·affected 검사·structurecheck·uicheck를 정의한다(`theora.gate.json:2-8`). 콘솔 자산은 cmd/theora의 affected 검사에 포함된다(DESIGN §6.2). 전체 검사는 gate가 한다. 설계자의 이번 실행이나 구현자의 별도 출력은 후보 gate 증거를 대체하지 않는다. uicheck의 SKIPPED를 동작 통과나 착륙 뒤 화면 검수로 바꾸지 않는다. gate 파일은 변경하지 않는다.

`group-requests`는 DESIGN §18.7의 요청 소유권·접수와 오류 구분을 현재 동작으로 고친다. `group-actions`는 §18.5의 헤더·필터·접힘과 §18.7의 상태별 묶음 범위·확인·부분 결과 연결을 고친다. 각 Task가 `docs/core/TESTS.md`의 ConsoleExecution 설명도 해당 경계만 갱신한다. DESIGN에는 날짜·결정 이력·Goal 설계 링크를 추가하지 않는다. §18.4의 출처 불명 일괄 실행 금지와 기존 프로젝트/Goal 전체 범위는 유지한다.

## 5. 하지 않는 것

- 엔진 종료·자동시작 변경, 프로젝트/Goal 전체 시작·일시정지 범위 변경.
- 새 서버 배치 API·scope·DB 표·설정·역할·외부 의존, 페이지 종료 뒤 목록 영속화.
- 서버 선행 계산·admission·스케줄러·중단 전이·재시도 규칙 변경.
- 막힘·Goal별·그래프 헤더에 새 버튼 추가, paused 위치 변경, 비교 실행 확대.
- 전역 표 통합 등 다른 Goal 선행 구현이나 그 완료 가정.
- Jev 기준·하네스 worktree 검증·운영 DB·설정 수정. 부족한 것 1-6은 이 기능의 구현 Task가 아니다. packet Base 경고 원인이나 이전 정책 차단 원인을 추정해서 고치지 않는다.

## 6. Task

1. **`group-requests` — 일괄 요청의 접수와 잠금을 구분한다** (약 220줄) — 이 설계 §0·§3·§4.1·§4.3·§5, DESIGN §3·§4.10·§6.1-6.3·§14.1-14.4·§18.3·§18.7. 부족한 것: 1-4, 1-5의 요청 경계. 완료 조건 테스트: `TestConsoleExecution/executionBrowser`에서 §4.1의 접수/차단/거부/접수 뒤 오류/응답 유실 구분, 전체 고정 키 선예약과 개별 클릭 중복 방지, 출처별 generation, 첫 실패 뒤 미전송과 예약 해제, 정상 접수 뒤 행 generation/SSE 대기를 검증한다. 기존 `TestConsoleExecution/ConsoleExecutionScope`의 저장 선택과 출처 격리는 유지한다. 리뷰 전 필수: `go test ./cmd/theora -run ^TestConsoleExecution$ -count=1`에 포함되는 위 계약을 구현자와 엔진이 attempt worktree에서 검증하며, 리뷰 근거는 후보 revision에 연결된 affected gate 원문이다. 설계자의 현재 main 실행 가능성 확인은 §0·§4.3에 기록했다. 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/console/execution.js`, `cmd/theora/console/console.js`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/execution.js`, `cmd/theora/console/console.js`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: 없음.

brief — 왜: 현재 반환값만으로는 차단·접수·실패를 구분할 수 없고 아직 보내지 않은 대상의 중복 조작을 막지 못한다. 무엇을: 기존 실행 소유자에서 일괄 대상 잠금과 정확한 접수/미확인/미전송 결과를 제공한다. 어떻게: 기존 pending·출처별 큐·generation을 확장하고 기존 호출부의 오류 해석을 맞추며 DESIGN §18.7과 기존 실행 계약을 함께 고친다.

2. **`group-actions` — 상태별 헤더에 일괄 실행을 연결한다** (약 300줄) — 이 설계 §0·§2·§3·§4.2-4.3·§5, DESIGN §3·§4.10·§6.1-6.3·§14.1-14.4·§18.3-18.5·§18.7. 부족한 것: 1-1, 1-2, 1-3, 1-5의 화면 경계. 완료 조건 테스트: `TestConsoleExecution/executionBrowser`에서 §4.2의 실제 헤더 클릭/키보드와 확인창을 거쳐 필터/출처별 정확한 Task 요청, 접힘 독립, 확인 취소/고정 목록, 빈 대상/지원 불가/대상 소멸, 재렌더링·보기 이동 중 잠금과 부분 실패 유지, SSE 상태와 포커스 보존을 검증한다. 기존 `TestConsoleExecution/ConsoleExecutionScope`는 임시 DB의 시작 선행 포함·정지 대상 한정·출처 격리를 계속 검증한다. 리뷰 전 필수: `go test ./cmd/theora -run ^TestConsoleExecution$ -count=1`에 포함되는 위 계약을 구현자와 엔진이 attempt worktree에서 검증하며, 리뷰 근거는 후보 revision에 연결된 affected gate 원문이다. 설계자의 현재 main 실행 가능성 확인은 §0·§4.3에 기록했다. 전체 검사는 gate가 한다. 착륙 뒤 화면 검수는 §0의 운영 세션 관찰이며 구현자의 수동 사전 의무가 아니다. 변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: `group-requests`.

brief — 왜: 필터로 좁힌 Task를 하나씩 조작해야 하며 기존 전체 명령은 숨겨진 Task도 포함한다. 무엇을: 상태별 헤더에서 현재 필터 대상만 확인 후 시작·정지하고 부분 결과와 관측 대기를 표시한다. 어떻게: 기존 보드 필터·확인창·행 갱신을 요청 소유자의 일괄 진입점에 연결하고 DESIGN §18.5·§18.7과 실행 계약을 함께 고친다.
