# 설계 채팅의 입력과 화면을 유지한다 (chat-input-stability)

새 대화의 첫 전송에도 화면이 비지 않고, 설계 채팅에서 한글을 입력하는 동안 서버 갱신이 와도 조합·커서·포커스가 끊기지 않는다.

## 0. 결과

- 원래 요청: 새 대화에서 첫 메시지를 보내면 화면 전체가 다시 그려지는 이유를 확인하고 고친다.
- 사용자 결정: 첫 전송의 화면 초기화뿐 아니라 입력 중 한글 자음·모음이 분리되는 문제를 함께 고친다. 2026-10-14 대화에서 확장한 결과와 확인 방법을 제시했고 사용자가 초안 작성을 승인했다.
- 관측 가능한 결과: 새 대화의 첫 전송에도 화면이 비지 않고, 설계 채팅에서 한글을 입력하는 동안 서버 갱신이 와도 조합·커서·포커스가 끊기지 않는다.
- 확인: 첫 전송 전후 화면 틀과 입력창의 DOM 동일성·연결 상태, 서버 알림 중 실제 한글 IME 조합 및 커서·선택 영역, 전송 오류의 입력·첨부 보존, 다른 대화로 이동한 뒤 늦은 응답의 비간섭을 검사한다. 주소·메시지·진행·초안은 계속 최신 상태로 갱신되어야 한다.
- 정상적인 다른 대화 이동, 화면 이탈, 등록 완료에 따른 읽기 전용 전환은 입력 수명이 끝나는 명시적 경계다. 같은 편집 중 대화의 갱신과 첫 전송의 ID 부여는 이 경계가 아니다.
- 현재 확인한 것은 main 6f9012d50086 기준 코드와 설계다. 실제 브라우저 재현·IME 검사·테스트 실행은 하지 않았다. 한글 분리의 원인으로 DOM 교체가 유력하지만 재현 없이 확정하거나 수정 효과를 측정했다고 보고하지 않는다.

## 1. 부족한 것

1-1. **첫 전송이 화면 이동으로 처리된다.** 새 대화의 전송 성공은 `navigate('/design/'+result.chat)`를 호출한다(`cmd/theora/console/design.js:381–400`). `navigate`는 history를 추가하고 `applyRoute`를 부르며, `applyRoute`는 본문을 먼저 비운다(`cmd/theora/console/console.js:8–23`, `:35–39`). 이어 `view`가 설계 데이터를 읽고 그린다(`cmd/theora/console/console.js:349–352`, `cmd/theora/console/design.js:126–146`). 따라서 첫 ID 부여를 기존 화면의 연속으로 처리하는 경계가 없다. 주소/history 소유권은 기존 console에 남겨 재사용한다.

1-2. **입력 문자열 복원은 편집 세션 보존이 아니다.** 서버 `changed`·`engine` 알림은 refresh와 view를 거친다(`cmd/theora/console/console.js:1188`, `:719–730`). `draw`는 같은 대화에서도 입력 문자열·포커스를 캡처하고 전체 `root.innerHTML`을 교체한 뒤 값과 포커스를 복원한다(`cmd/theora/console/design.js:132–166`). textarea와 조상이 실제로 제거되며, 선택 영역과 IME 조합을 유지하는 계약이 없다. Ctrl+Enter도 조합 중인지 확인하지 않는다(`cmd/theora/console/design.js:153–161`). 입력을 포함한 틀을 연결된 상태로 유지하고 갱신 대상을 나누어야 한다.

1-3. **늦은 전송 응답이 새 입력을 지울 수 있다.** `send`는 서버 오류에는 입력을 남기지만, 성공하면 연결된 원래 input의 값을 무조건 비우고 이후 경로 문자열로 갱신 여부를 판정한다(`cmd/theora/console/design.js:390–403`). 요청 대기 중 수정한 값과 떠났다가 같은 경로로 돌아온 새 편집 세션을 구별해야 한다. 첨부 queue도 chat ID를 기준으로 늦은 결과를 거른다(`cmd/theora/console/design.js:298–317`); 같은 ID 재진입에는 입력 노드의 수명도 확인해야 한다. 서버의 성공 응답에는 이미 저장한 chat·turn ID가 있으므로 새 API 없이 ID를 승계할 수 있다(`cmd/theora/console_design.go:193–206`).

1-4. **검사가 전체 교체 구현을 요구하고 있다.** `TestConsoleDesignWiring`은 `root.innerHTML` 뒤 값 복원과 첫 전송 navigate를, `TestConsoleDesignReading`은 매번 observer를 닫고 다시 여는 순서를 요구한다(`cmd/theora/console_design_test.go:850–870`, `cmd/theora/console_design_reading_test.go:54–62`). 기존 검사는 정적 자원의 배선 검사이며 실제 DOM 실행은 별도 확인한다(`cmd/theora/console_nav_test.go:11–12`, `cmd/theora/console_design_reading_test.go:92–96`). 교체를 요구하는 단언만 새 계약으로 바꾸고, DOM 동일성과 실제 IME를 별도로 확인해야 한다.

1-5. **유지해야 할 표시·정본 경계가 있다.** 최신 composer는 입력 상자와 외부 도구 줄, canvas 첨부 미리보기를 이미 제공한다(`cmd/theora/console/design.js:26–27`, `:291–295`). 읽기 위치·observer는 `captureReading`·`restoreReading`·`watchReading`, 진행 node와 로그 커서는 기존 map이 소유한다(`cmd/theora/console/design.js:63–104`, `:171–194`). 이것을 재사용해야 하며 별도 렌더러나 폴링을 만들 필요가 없다. 현재 정본은 입력/스크롤 보존 및 외형을 연결하지만 연결된 textarea 수명을 명시하지 않는다(`docs/core/design/17-11-console.md:61`, `docs/design/design-chat-controls.md:51–65`, `docs/design/design-chat-ui.md:75–77`). 해당 현재 계약에 이 설계 참조를 더해야 한다. G-144의 완료 제목을 동작 증거로 쓰지 않고 위 코드를 기준으로 재사용한다.

## 2. 연결된 입력창을 유지한다

### 2.1 소유권과 갱신 단위

- `console.js`는 기존대로 route·history·navigation/serial을 소유한다. `design.js`는 대화 데이터·입력·첨부·진행 표시·읽기 위치를 소유한다. 서버·store·engine·HTTP 데이터 형식은 바꾸지 않는다.
- 설계 화면 진입 때 틀과 composer를 한 번 만들고 이벤트를 연결한다. 같은 대화의 SSE/수동 갱신, 초안 탭 변경, 첫 전송의 ID 승계에서는 `.design-layout`, `.design-conversation`, `#design-thread`, `.design-input`, textarea와 입력 도구를 연결된 상태로 유지한다. 기존 textarea를 뽑아 두었다가 새 틀에 다시 붙이는 방식도 금지한다.
- 머리·목록 내용·메시지 내용·초안 내용·진행/정지 상태만 각각의 기존 영역에서 갱신한다. 변하지 않은 영역은 쓰지 않고, 메시지/초안 내용이 바뀌면 해당 내용 영역만 교체할 수 있다. 메시지별 범용 diff 엔진은 만들지 않는다. 목록/초안의 스크롤은 기존처럼 보존한다.
- 같은 대화 갱신은 textarea의 `value`, selection, focus를 쓰지 않는다. 입력값을 복사해서 다시 대입하는 것으로 대체하지 않는다. 높이 조정은 기존 `resizeText`를 쓰되 조합 중 값이나 포커스를 만지지 않는다.
- 모델/effort의 사용자 선택은 유지하고 실제 후보/설정이 달라질 때 필요한 option만 갱신한다. 매 서버 알림마다 실시간 모델 조회를 시작하지 않는다. 첨부 preview와 선택 UI는 G-144의 현재 계약을 유지한다.
- 읽기 보정은 기존 하단/anchor 계약을 재사용한다. 메시지 내용 변경 전에 위치를 캡처하고 뒤에 보정한다. 진행 node·커서·펼침·내부 스크롤을 재사용하며 마지막 run 조회와 정리 중 표시를 잃지 않는다. observer는 유지하거나 중복 없이 다시 연결하되 화면 이탈 때 반드시 해제한다. 입력 node를 유지하려고 진행 알림 자체를 멈추지 않는다.

### 2.2 조합과 편집 수명

- 조합 시작/종료 상태를 composer 인스턴스 안에서 추적한다. Ctrl+Enter의 조합 이벤트(`isComposing` 또는 아직 조합 중인 상태)는 전송으로 처리하지 않는다. `send` 진입도 조합 중이면 요청을 만들지 않으며 조합 종료 후 자동 전송을 예약하지 않는다. 조합이 끝난 평상시 Ctrl+Enter와 보내기 버튼 계약은 유지한다.
- 같은 대화 갱신에는 composer 이벤트를 다시 중복 등록하지 않는다. 다른 대화 이동/화면 이탈은 해당 인스턴스의 끝이다. 처음과 같은 URL로 돌아와도 이전 인스턴스가 되살아난 것으로 보지 않는다.
- 늦은 파일 준비 결과는 chat ID뿐 아니라 준비를 시작한 composer가 아직 현재 연결된 인스턴스인지 확인한 뒤 적용한다. 잘못된 파일, 용량/형식 오류, preview 오류의 기존 처리와 한도는 바꾸지 않는다.
- 등록 완료가 관측되면 기존 읽기 전용 표시로 전환하고 전송을 막는다. 이것은 의도된 편집 종료이며 일반 SSE 입력 갱신과 구별한다. 등록 절차나 메시지를 새로 만들지 않는다.

## 3. 첫 전송과 응답을 현재 편집에 연결한다

### 3.1 첫 ID 부여

- 기존 `navigate`/`applyRoute` 안에 첫 전송의 ID 승계를 위한 좁은 분기를 둔다. 현재 route가 `/design`이고, 그 화면의 연결된 composer에서 보낸 요청이 성공했으며, 응답의 양수 chat ID가 목적 경로와 일치할 때만 본문 초기화를 생략한다. 다른 대화 링크·새 대화 버튼·popstate는 기존 명시적 이동 경로를 쓴다. 범용 DOM 보존 옵션이나 별도 라우터를 만들지 않는다.
- 기존 `pushState` 동작은 유지한다. 뒤로 가기는 빈 새 대화 화면으로, 앞으로 가기는 생성된 대화로 간다. URL/route/home/screen과 유효성 serial을 함께 갱신하고 `/design` 시절에 시작한 GET이 뒤늦게 데이터를 적용하지 못하게 한다. navigation 도중 다른 이동이 시작되면 기존 navigation 순서 검사를 따른다.
- `design.js`는 기존 composer를 그대로 그 chat ID의 편집 세션으로 승계한다. 이 승계를 다른 대화 진입으로 보아 files·모델 선택·새 입력을 초기화하지 않는다. 상세를 읽기 전에 확정된 chat ID를 반영하며 후속 전송에 다시 chat 0을 쓰지 않는다.
- 성공 응답에 있는 chat·turn만 확정 사실로 사용한다. 상세가 오기 전에는 해당 전송의 수락 상태를 보관해 추가 전송을 막고 기존 버튼 비활성 표현을 쓴다. 상세가 오면 실제 pending/완료/정지 상태로 교체한다. 아직 조회하지 않은 시각·토큰·run ID는 꾸미지 않는다.
- 성공 뒤 상세 GET이 실패해도 화면·확정 ID·그 사이 작성한 입력은 남는다. 기존 오류 경로로 알리고, 다음 기존 SSE/refresh에서 상세가 오면 수락 대기를 해제한다. POST를 다시 보내거나 별도 재시도 타이머를 추가하지 않는다. 등록된 대화의 읽기 전용 전환도 동일한 최신 상세를 따른다.

### 3.2 요청 중 편집과 늦은 결과

- 전송 시작 때 현재 composer 노드, chat ID, 입력 변경 번호, text와 모델/effort를 캡처한다. 입력/조합 이벤트는 변경 번호를 갱신한다. 파일 준비를 기다린 뒤, POST 결과를 적용하기 전, 화면 이동을 확정하기 전에 원래 composer가 여전히 현재 연결된 인스턴스인지 검사한다. 경로 문자열이나 chat ID만으로 판단하지 않는다.
- 전송 중 첨부 변경 금지는 유지한다. 성공 시 그 요청의 첨부만 비운다. textarea는 요청 이후 입력/조합 변경이 없고 현재 조합 중도 아닐 때만 비운다. 그 사이 수정했다면 현재 문자열 전체를 남긴다. 보낸 문자열의 접두사를 추측해 잘라내거나 커서를 강제로 옮기지 않는다.
- 400/409 등 서버 거부와 통신 실패는 현재 입력·첨부·미리보기·선택을 남긴다. 빈 text·32 KiB 초과의 기존 클라이언트 검증도 유지한다. 새 오류 문구·자동 재전송은 도입하지 않는다.
- 요청 중 다른 대화/화면으로 이동하거나 떠났다가 같은 경로로 돌아오면, 늦은 성공·실패·파일 준비가 새 composer의 값·첨부·오류·URL을 바꾸지 않는다. 서버에 이미 저장된 턴은 취소/삭제하지 않으며 이후 기존 목록 조회로 확인한다.
- 기존 대화에서 보내는 경우도 같은 응답 적용 규칙을 사용한다. 서버 저장의 멱등성이나 응답 유실 시 중복 저장 문제를 새로 설계하지 않는다.

## 4. 검증과 정본 연결

### 4.1 자동 회귀 검사

기존 embedded JS 배선 검사를 쓴다. 조건문이 존재하는지만 보지 않고 안전 검사와 DOM 쓰기/POST/route 변경의 순서 및 적용 범위를 확인한다.

- `TestConsoleDesignInputDOM`: 초기 생성 경로와 같은 대화 갱신 경로를 분리하며, 후자는 입력 조상의 전체 교체·분리/재부착·value/focus 복원을 하지 않는지 검사한다. 메시지/초안/목록 갱신과 읽기·진행 node 배선은 남아야 한다.
- `TestConsoleDesignComposition`: 조합 시작/종료 상태, 조합 중 단축키 및 send 차단, 평상시 Ctrl+Enter 전송, 이벤트의 중복 연결 방지와 composer 수명 검사 배선을 확인한다.
- `TestConsoleDesignFirstSend`: 첫 성공만 본문 초기화 없이 history/route/serial과 chat ID를 승계하고, 일반 이동/popstate는 그대로 초기화하는 경계를 검사한다. 상세 조회보다 먼저 ID와 수락 대기가 반영되고 상세 성공만 그 대기를 해제해야 한다.
- `TestConsoleDesignSendRace`: 요청별 composer·입력 변경 번호 검사 뒤에만 입력/첨부/route를 바꾸는지 검사한다. 새 입력/조합 중 성공은 value를 비우지 않고, 실패는 입력/첨부를 비우지 않으며, 이탈 후 늦은 결과는 현재 화면에 적용하지 않아야 한다.
- 기존 `TestConsoleDesignWiring`, `TestConsoleDesignReading`, `TestConsoleDesignReadingRoleChanges`, `TestConsoleDesignProgressFinish`, `TestConsoleDesignControls`, `TestConsoleDesignPanel`, `TestConsoleDesignPreview`, `TestConsoleNavigateInPage` 및 관련 navigation 검사에서 옛 전체 교체/복원 구현을 강제하는 부분만 새 계약으로 고친다. 정지·읽기·모델·첨부·접근성의 동작 단언을 삭제해서 통과시키지 않는다.

### 4.2 필수 브라우저 확인

정적 자원 검사는 실제 DOM·IME의 증거가 아니다. 실제 provider나 운영 데이터를 쓰지 않는 임시 콘솔과 고정 HTTP 응답으로 다음 두 확인을 별도 수행하고 결과·브라우저·OS·입력기를 기록한다. DOM 검사는 변경 전 노드 참조와 제거 이력을 비교한다. 마지막 순간에 같은 노드가 있다는 검사만으로는 분리/재부착을 놓치므로 연결 중단도 검사한다. 실제 IME 확인 없이 합성 composition 이벤트만으로 한글 PASS를 쓰지 않는다.

1. **`설계 입력 유지`**: 새 대화와 기존 대화에서 textarea에 커서/선택을 두고 서버 changed/engine 갱신, 답 도착, 초안 갱신·탭 전환, 진행 로그 갱신을 겹친다. 입력/조상 노드가 한 번도 분리되지 않고 값·커서·선택·포커스가 유지되어야 한다. 실제 한글 입력기로 `한글을 작성합니다`를 조합 중에 갱신해 자모 분리·중복·누락이 없어야 한다. 조합 확정 키는 요청을 만들지 않고 조합 후 Ctrl+Enter는 한 번 전송한다. 진행/초안 갱신은 조합 중에도 보인다. 첨부 준비 중 다른 대화 및 같은 ID 재진입에서 이전 파일이 붙지 않는다. 하단/위쪽 읽기 위치, 진행 node·로그 커서·펼침·내부 스크롤, 썸네일·모델 선택, 등록 후 읽기 전용과 observer 해제를 함께 확인한다.
2. **`설계 첫 전송 유지`**: POST와 후속 GET을 각각 붙잡아 첫 전송의 전 구간에 화면이 비지 않고 기존 textarea/틀이 계속 연결되는지 확인한다. 첫 성공 후 URL과 조회 대상은 생성 ID이며 뒤로/앞으로와 직접 주소 진입도 정상이다. 요청 뒤 추가 입력·조합은 성공해도 남고, 입력 변화 없는 성공만 text·전송 첨부를 비운다. 빈/초과 입력, 400/409, 통신 실패에는 입력·첨부가 남는다. 성공 후 GET 실패에도 확정 ID·화면·새 입력이 유지되고 다음 기존 갱신으로 정상화되며 POST가 추가 발생하지 않는다. 요청 중 다른 화면 이동 및 `/design` 이탈 후 재진입에서 늦은 성공/실패가 URL·현재 입력·첨부·오류를 바꾸지 않는다. 오래된 GET이 새 ID의 화면을 덮지 않는 응답 순서 역전도 확인한다.

최종 확인은 기존 UI 검증 폭인 데스크톱/375px, 밝은/어두운 테마를 포함한다. 새 성능 상한이나 지연 목표는 제시하지 않는다. 아직 위 검사는 실행하지 않았다. 실행할 수 없는 실제 IME 검사는 미확인 완료 조건으로 남기며 정적 검사만으로 대체하지 않는다. agent 환경에서 실제 OS 한글 입력기는 조작할 수 없으므로 이 확인은 운영자가 착륙 뒤 실제 콘솔에서 수행하며(2026-10-15 운영자 결정), 그 밖의 항목은 실제 console.js와 고정 HTTP·SSE 응답 서버로 headless 브라우저에서 확인한다.

### 4.3 정본

DESIGN §17.11-2 설계 화면 문장에 이 설계 §2–4를 입력 DOM 수명과 첫 전송의 정본으로 연결한다. `design-chat-controls` §4·§5.1 및 `design-chat-ui` §4 현재 계약도 같은 참조를 두어 문자열 복원만으로 충분하다는 해석을 없앤다. 기존 외형은 `chat-compose` §2–4, 읽기 위치 수치는 `design-chat-controls` §5.1, 등록은 `design-chat-flow`가 계속 소유한다. 과거 Task와 실행 증거는 고치지 않는다. DESIGN §3 예산·규칙은 변경하지 않는다.

## 5. 하지 않는 것

- 다른 화면의 입력창, 전체 콘솔 렌더러/라우터 교체, 프레임워크·새 모듈·새 API·표·열·역할·도구 도입.
- 메시지 전체의 범용 keyed diff, 스트리밍 UI, 알림 억제/debounce로 조합 문제를 숨기기, 새 polling/자동 재시도.
- 명시적으로 다른 대화로 이동할 때 미전송 문장을 보관하는 기능, 페이지 재접속 후 미전송 입력 저장, 서버 POST 멱등성 변경.
- G-144 입력 외형·썸네일 재구현, 용량/개수/높이/스크롤 기준·모델 정책 변경, 등록 절차·엔진 실행/정지 정책 변경.
- 모든 운영체제·입력기의 문제를 한 번에 해결했다고 주장하기. 확인 환경과 남은 미확인을 구분한다.

## 6. Task

크기는 테스트·문서의 예상 변경량을 포함한 설계 추정이며 측정값이 아니다. 같은 `design.js`를 다루지만 연결된 입력 DOM의 수명과 전송/route 응답 경계로 나누고 순서대로 진행한다. 모든 부족한 것을 아래 Task에 배정한다.

1. **`input-dom` — 갱신 중 입력창과 한글 조합을 유지한다** (약 290줄) — 이 설계 §0–2, §4.1의 InputDOM/Composition 및 기존 표시 검사, §4.2의 `설계 입력 유지`, §4.3, §5. 부족한 것: 1-2, 1-4의 갱신 검사, 1-5. 완료 조건 테스트: `TestConsoleDesignInputDOM`(같은 대화 갱신이 연결된 입력/조상을 교체하지 않고 value/focus를 쓰지 않음), `TestConsoleDesignComposition`(조합 중 전송 없음·조합 뒤 정상 단축키·중복 연결 없음·파일 준비의 composer 수명 검사), 기존 `TestConsoleDesignReading`·`TestConsoleDesignReadingRoleChanges`·`TestConsoleDesignProgressFinish`·`TestConsoleDesignControls`·`TestConsoleDesignPanel`·`TestConsoleDesignPreview`·`TestConsoleDesignWiring`(읽기·진행·선택·첨부·정지 계약 유지), 브라우저 확인 `설계 입력 유지`(§4.2.1 전체: DOM의 지속 연결·값/선택/포커스·실제 한글 IME·갱신 지속·이탈/재진입 파일 결과 무효·읽기/진행·등록/observer). 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console_design_input_test.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console_design_reading_test.go`, `cmd/theora/console_design_controls_test.go`, `cmd/theora/console_design_compose_test.go`, `docs/core/design/17-11-console.md`, `docs/design/design-chat-controls.md`, `docs/design/design-chat-ui.md`. touches: `cmd/theora/console/design.js`, `docs/core/design/17-11-console.md`, `docs/design/design-chat-controls.md`, `docs/design/design-chat-ui.md`. deps: `chat-compose/compose-view`.

brief — 왜: 문자열과 포커스 복원만으로는 한글 조합과 선택을 유지할 수 없다. 무엇을: 같은 편집 세션의 입력 DOM을 계속 연결하고 내용 영역만 갱신한다. 어떻게: 기존 composer·읽기 보정·진행 map·첨부 queue를 재사용하고 초기 생성과 갱신의 경계를 나눈다.

2. **`first-send` — 첫 전송을 현재 입력 화면에 이어 붙인다** (약 280줄) — 이 설계 §0–1, §2의 유지 계약, §3, §4.1의 FirstSend/SendRace 및 navigation 검사, §4.2의 `설계 첫 전송 유지`, §4.3, §5. 부족한 것: 1-1, 1-3, 1-4의 전송/이동 검사, 1-5의 첫 전송 연결. 완료 조건 테스트: `TestConsoleDesignFirstSend`(성공한 현재 새 대화만 DOM 유지·history/route/serial/ID 승계·상세 전 수락 대기·GET 실패 뒤 동일 ID), `TestConsoleDesignSendRace`(요청 중 새 입력/조합 보존·무변경 성공만 초기화·실패 입력/첨부 유지·이탈/같은 경로 재진입의 늦은 결과 무효), `TestConsoleDesignWiring`·`TestConsoleDesignControls`·`TestConsoleDesignPreview`·`TestConsoleNavigateInPage`와 관련 navigation 검사(기존 전송 payload·정지·일반 이동/history 유지), 브라우저 확인 `설계 첫 전송 유지`(§4.2.2 전체: POST/GET 대기 중 DOM 지속 연결·주소/뒤로/앞으로·성공 후 편집 보존·빈/초과/400/409/통신 실패·GET 실패 후 기존 갱신·다른 화면/동일 경로 재진입·응답 역전). 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.js`, `cmd/theora/console_design_first_send_test.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console_design_controls_test.go`, `cmd/theora/console_design_compose_test.go`, `cmd/theora/console_nav_test.go`, `docs/core/design/17-11-console.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.js`, `docs/core/design/17-11-console.md`. deps: `input-dom`.

brief — 왜: 첫 ID 부여가 본문을 비우고 늦은 성공이 요청 이후의 입력을 지울 수 있다. 무엇을: 첫 전송을 같은 화면에 연결하며 요청에 속한 상태만 안전하게 갱신한다. 어떻게: 선행 Task의 연결된 composer와 기존 navigation/serial·서버 chat/turn 응답을 사용하고 입력 변경 번호와 노드 수명으로 적용을 제한한다.
