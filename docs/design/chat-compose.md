# 설계 입력창과 첨부 표시를 정돈한다 (chat-compose)

설계 채팅에서 입력 영역의 강조선과 선택 화살표를 없애고, 전송할 이미지를 썸네일로 확인하며 하단 도구를 입력 테두리 밖에서 사용한다.

## 0. 결과

- 원래 요청: 입력칸 테두리 강조와 모델·추론 선택의 `∨`는 불필요하고 공간을 차지하므로 없앤다. 첨부 이미지를 작은 썸네일로 미리 보고, 하단 버튼을 입력 테두리 밖으로 뺀다.
- 사용자 결정: 2026-10-14 제안한 결과와 배치에 동의하고 초안 작성을 요청했다. 얇은 바깥 테두리는 유지한다. 클립·모델·추론 선택만 밖의 아래 줄로 옮기고 전송/정지는 입력칸 안 오른쪽에 남긴다. 버튼·선택 항목의 키보드 포커스 표시는 유지한다.
- 관측 가능한 결과: 설계 채팅 사용자는 강조선과 선택 화살표 없이 글을 입력하고, 전송할 이미지를 작은 썸네일로 확인하며, 입력 테두리 밖의 하단 도구로 첨부·모델·추론을 조작한다.
- 판정: 밝은/어두운 테마와 좁은 화면에서 배치·테두리·썸네일을 직접 확인한다. 파일 선택과 붙여넣기 모두 실제 전송할 이미지와 같은 내용이 보이고, 제거·모델 선택·전송/정지·전송 실패 시 입력과 첨부 보존이 유지되어야 한다. §4의 정적 회귀 테스트와 브라우저 시나리오를 모두 완료 조건으로 삼는다.
- 이 초안은 코드 읽기에 근거한다. 브라우저 확인이나 테스트를 실행하지 않았으며, 현재 화면의 실제 CSS 계산값·브라우저별 표시와 변경 후 결과는 구현 때 확인해야 한다.

## 1. 부족한 것

1-1. 입력 중 강조 테두리가 남는다. `cmd/theora/console/console.css:28`은 textarea 테두리를 없애지만 `#design-text:focus-visible`에 accent outline을 적용한다. 같은 줄의 버튼·select 포커스 규칙은 재사용하고 textarea만 분리해야 한다. `cmd/theora/console_design_controls_test.go:37`도 현재 강조선을 요구하므로 새 결과에 맞춰 단언을 바꿔야 한다.

1-2. 하단 도구가 입력 테두리 안에 있다. `cmd/theora/console/design.js:27`에서 `.design-compose-tools`가 `.design-compose`의 자식이며, `cmd/theora/console/console.css:28`의 부모에 테두리가 있다. select는 네이티브 요소이고 같은 CSS에 화살표를 숨기는 규칙이 없다. 첨부 스크린샷에는 두 `∨`가 보인다. 도구 줄을 형제 노드로 옮기고 화살표와 전용 여백을 없애야 한다. 기존 선택 배선은 `cmd/theora/console/design.js:158-161,279-284`에 있으므로 새 선택기를 만들 필요가 없다.

1-3. 전송 전 첨부는 이름·크기·제거 버튼만 그려 이미지 내용을 알 수 없다(`cmd/theora/console/design.js:291-296`). 전송 후 이미지는 이미 높이 96px의 썸네일을 제공한다(`cmd/theora/console/design.js:23-24`). 입력 전 미리보기에도 이 크기 관례를 재사용하되, 전송 후 표시를 바꾸지 않는다. `readFile`은 PNG/JPEG 디코딩·긴 변 2,000px 축소·크기/UTF-8 검사를 마친 뒤 실제 전송할 bytes와 base64를 반환한다(`cmd/theora/console/design.js:317-342`). 썸네일은 원본 파일이 아니라 이 최종 이미지 바이트에서 만들어야 한다. 이미지 URL을 새로 넣으면 현재 `default-src 'self'` 정책(`cmd/theora/ui.go:54`)을 검토해야 하므로, 이 Goal은 이미 사용하는 canvas/bitmap 경계를 재사용하고 CSP를 넓히지 않는다.

1-4. 표현을 바꾸면서 유지할 상태·검증 경계가 있다. 파일 준비는 직렬 queue와 대화 id 확인, 개수·합계 검사 뒤에만 배열에 추가된다(`cmd/theora/console/design.js:297-315`). 전송은 파일 준비를 기다리고 `{name,mime,data}`만 보내며 실패에는 첨부를 남기고 성공에만 비운다(`cmd/theora/console/design.js:367-389`). 정지 버튼은 해당 pending 턴만 대상으로 하고 정리 중에는 비활성이다(`cmd/theora/console/design.js:344-365`). 같은 대화의 재렌더는 입력을 보존하고 읽기 위치를 다시 연결한다(`cmd/theora/console/design.js:126-166`); 높이 변화는 기존 ResizeObserver와 `changeReading`이 담당한다(`cmd/theora/console/design.js:83-104`). 이 경계를 썸네일에도 연결해 회귀를 막아야 한다. 기존 배치 정본도 안쪽 도구와 textarea 포커스를 유지하도록 적혀 있어 변경 참조가 필요하다(`docs/design/design-chat-controls.md:51-55`, `docs/design/design-chat-ui.md:75`, `docs/core/design/17-11-console.md:61`).

## 2. 배치와 소유권

소유자는 기존 `cmd/theora/console/design.js`와 `console.css`다. 서버·store·engine은 바꾸지 않는다.

- 현재 배치 정본은 [chat-experience §2·§12](chat-experience.md#2-화면과-사용자-동작)다. `.design-compose`에는 첨부 줄과 `.design-compose-entry`만 둔다. 얇은 중립 테두리·둥근 모서리를 유지하고 entry 안에 왼쪽 + 첨부, 가운데 textarea, 오른쪽 조건부 전송/정지를 둔다. 한 줄과 여러 줄 모두 버튼은 textarea 아래 가장자리에 정렬한다.
- `.design-compose-tools`는 같은 `.design-input` 안에서 compose 바로 다음 형제 노드로 둔다. 모델·추론은 오른쪽이다. 왼쪽 queue/steer와 오른쪽 Fast/모델 검색·추론 바는 chat-experience의 후속 UI Task에서 연결하며 이 배치 변경에서 동작 없는 버튼을 만들지 않는다. 숨긴 파일 input과 기존 id·이벤트 배선을 유지하고 도구 줄에는 테두리를 새로 두르지 않는다.
- 빈 값/공백만 있고 첨부가 없으면 전송을 숨긴다. 첨부만 있으면 표시하며 원문 text와 검증된 첨부를 그대로 보내고 임의 문장을 만들지 않는다. 생성 중 정지와 정리 중 비활성 버튼은 입력 유무와 무관하게 유지한다.
- textarea의 focus/focus-visible outline·강조 그림자를 제거한다. 상자에 focus-within 강조를 새로 만들지 않는다. 커서·선택 영역은 그대로이며 버튼과 select의 focus-visible·hover·접근 가능한 이름은 유지한다. 다른 화면의 입력 CSS에는 적용하지 않는다.
- 설계 입력창의 두 네이티브 select에만 화살표를 숨기는 appearance 규칙을 적용하고 화살표 전용 배경·오른쪽 여백이 있으면 제거한다. 값 표시·클릭으로 목록 열기·키보드 선택·기본 모델에서 effort 비활성은 유지한다. 기존 모델 폭 제한과 말줄임을 재사용하며 남는 화살표 자리만 없앤다. 새로운 메뉴나 선택 컴포넌트는 만들지 않는다.
- 좁은 화면에서는 기존 도구 줄 wrap을 유지하고 파일명·모델명이 길어도 가로 넘침이 없어야 한다. 입력 높이와 스크롤 보정은 기존 구현을 쓴다.

정본 연결: DESIGN §17.11-2의 설계 화면 문장에서 입력 외형·전송 전 썸네일은 이 설계 §2–4를 가리키게 한다. `design-chat-controls` §4와 `design-chat-ui` §4의 현재 계약도 이 설계를 가리키도록 바꾼다. 정지·패널·읽기 위치 등 나머지 계약은 그대로다. 과거 Task 단락과 실행 증거는 고치지 않는다. DESIGN §3의 규칙·예산은 변경하지 않는다.

## 3. 전송할 이미지의 미리보기

### 3.1 데이터와 수명

- 이미지의 기존 축소·검증·base64 생성 흐름을 유지한다. 최종 blob/bytes를 디코딩해 작은 canvas 미리보기를 만들고 파일 항목의 UI 전용 `preview`로 보관한다. 최종 JPEG 재인코딩이 있다면 그 결과를 디코딩하므로 미리보기와 전송 대상이 다르지 않다.
- 미리보기는 최대 96px의 작은 영역에서 가로세로 비율을 유지하고 자르지 않는다. 96px은 기존 전송 후 썸네일의 크기 관례를 재사용한 표시값이지 성능 측정이나 새 업로드 상한이 아니다. 파일명·크기·× 제거는 함께 남긴다. canvas에는 파일명 기반의 접근 가능한 이름을 둔다. text 첨부에는 미리보기를 만들지 않는다.
- bitmap은 그리기가 끝나면 성공·실패 모두 닫는다. 파일 배열에는 작은 canvas만 남기고 원본 크기 bitmap을 보관하지 않는다. `paintFiles`가 새 DOM을 그릴 때 이 canvas를 해당 파일 칩으로 옮겨 붙이거나 그 내용을 복사한다. 그리기는 동기적으로 끝내고 재렌더마다 비동기 디코딩을 시작하지 않는다.
- UI 전용 preview는 전송·저장하지 않는다. 기존 전송 map의 `{name,mime,data}`만 서버로 보낸다. data URL·object URL·외부 요청·서버 썸네일 API 없이 canvas를 사용해 CSP와 HTTP 계약을 유지한다.

### 3.2 실패와 경쟁

- 미리보기 준비까지 `readFile`/기존 파일 queue 안에서 완료한 뒤 항목을 추가한다. 디코딩·canvas 생성 실패는 기존 첨부 오류 경로로 표시하고 해당 파일을 추가하지 않는다. 이미 추가한 정상 첨부와 작성 text는 남는다. 자동 재시도나 미리보기 없는 이미지로의 우회 전송은 넣지 않는다.
- 처리 중 대화가 바뀌면 기존 chat id 검사에 따라 결과를 버린다. 삭제된 첨부가 늦게 다시 생기거나 다른 대화에 썸네일이 붙는 경로를 만들지 않는다.
- 제거·전송 성공·대화 전환에서 기존 files 배열과 함께 preview 참조가 사라진다. 전송 실패·정지 요청 실패에는 작성 중인 text·첨부·preview가 남는다. 전송 중 첨부 변경 금지, Ctrl+Enter 전송 전용, 정리 중 버튼 비활성도 유지한다.
- `paintFiles`의 `changeReading`과 `.design-input` 크기 관측을 재사용한다. 썸네일 표시/제거·도구 줄 wrap 뒤에도 하단을 보던 사용자는 하단, 위를 읽던 사용자는 같은 메시지 위치를 유지한다.

## 4. 검증

### 4.1 자동 회귀 검사

- `TestConsoleDesignComposer`: composer의 실제 태그 구조에서 도구 줄이 테두리 상자의 자식이 아니라 다음 형제임을 단언한다. 전송 버튼은 entry 안에 남는다. CSS는 textarea 강조 제거, 두 select의 화살표 제거와 여백 정리, 버튼/select 포커스 유지, 좁은 화면 wrap을 각각 검사한다. 단순 id 존재나 순서만으로 외부 배치를 판정하지 않는다.
- `TestConsoleDesignPreview`: 이미지에만 최종 바이트 기반 preview를 준비하고 파일 추가 전에 준비가 끝나는 배선, bitmap 해제, preview를 붙이는 렌더링, `{name,mime,data}`만 보내는 배선을 검사한다. 파일 queue의 오류·대화 전환 검사와 전송 실패 보존·성공 초기화도 검사한다. canvas가 없거나 원본 파일만으로 썸네일을 만들면 실패해야 한다.
- 기존 `TestConsoleDesignControls`에서 옛 textarea 강조선 요구만 새 계약으로 바꾸며 정지 대상·중복 방지·전송 전용 단축키·실패 보존 단언은 유지한다. `TestConsoleDesignWiring`, `TestConsoleDesignReading`, `TestConsoleDesignPanel`도 회귀 확인한다.
- 위 Go 정적 자원 검사는 DOM 실행이나 실제 픽셀의 증거가 아니다. 다음 브라우저 확인을 별도 필수 완료 조건으로 둔다.

### 4.2 브라우저 확인 `설계 입력창과 이미지 미리보기`

실제 provider나 운영 데이터를 쓰지 않는 임시 콘솔/고정 응답 환경에서 수행한다. 밝은/어두운 테마, 일반 데스크톱 폭과 기존 UI 검증 폭 375px을 확인하고 관측 결과를 기록한다.

1. textarea 클릭·타이핑·Tab 진입 모두 파란 강조선이 없고 얇은 외곽선은 남는다. 전송/정지는 안쪽, 클립·두 select는 밖이다. 두 `∨`와 전용 빈자리가 없으며 긴 이름에도 가로 스크롤이 생기지 않는다. 버튼/select의 키보드 포커스와 키보드 선택은 작동한다.
2. 서로 구별되는 PNG/JPEG를 파일 선택과 붙여넣기로 추가한다. 세로·가로 이미지, 기존 2,000px 축소 조건을 넘는 이미지를 포함한다. 썸네일이 찌그러지거나 잘리지 않고 파일과 대응한다. `/design/send` 요청의 base64를 디코딩한 이미지와 미리보기의 내용·방향이 일치하며 요청에 preview 필드가 없는지 확인한다. text 첨부에는 썸네일이 없다.
3. 첨부 하나 제거 후 그 썸네일과 전송 항목만 사라진다. 잘못된 이미지·크기/개수 초과·UTF-8 오류와 canvas 준비 실패를 주입하면 해당 항목은 추가되지 않고 오류가 보이며 기존 text·정상 첨부는 남는다. canvas 실패는 브라우저의 테스트 대역으로 주입하고 production에 시험용 API를 만들지 않는다.
4. `/design/send` 오류 응답과 통신 실패를 각각 주입하면 text·썸네일·선택값이 남고, 성공이면 작성 첨부와 입력만 비워진다. 같은 대화 SSE 재렌더 뒤에도 썸네일·작성 text가 유지된다. 파일 처리 도중 다른 대화로 이동하면 이전 결과가 새 대화에 나타나지 않는다.
5. 생성 중 클릭은 해당 턴 정지, 정리 중은 비활성, 완료 뒤 전송 상태다. 정지 실패로 작성 첨부가 사라지지 않는다. 입력 확대·썸네일 추가/제거·도구 줄 wrap·패널 토글 뒤에도 하단/위쪽 읽기 위치가 보존된다.

아직 이 검사는 실행하지 않았다. 수행하지 못한 항목은 미확인으로 남기고 PASS로 보고하지 않는다.

## 5. 하지 않는 것

- 전송/정지 버튼의 외부 이동, 바깥 테두리 전체 제거, 버튼/select 키보드 포커스 제거.
- 전송 후 첨부 표시 변경, 원본 확대 모달, 이미지 편집·순서 변경·추가 형식 지원.
- 모델 목록·기본 모델·effort 정책, 첨부 개수/용량/축소 기준 변경.
- CSP 완화, 새 API·저장소 필드·패키지·의존성·역할·재시도 도입.
- 다른 화면 입력창, 초안 등록 흐름, 엔진 정지 계약, 기존 읽기 위치 결함의 별도 재설계.

## 6. Task

크기는 예상 변경량이며 측정값이 아니다. 같은 composer/첨부 표시 경계의 변경이므로 하나의 Task로 묶는다. 기존 완료 Goal의 기능은 재구현하지 않는다.

1. **`compose-view` — 입력 도구와 이미지 미리보기를 정돈한다** (약 240줄) — 이 설계 §2–4 및 §5, DESIGN §3·§17.11-2, `design-chat-controls` §4와 §7의 `chat-layout`, `design-chat-ui` §4의 현재 계약. 부족한 것: 1-1, 1-2, 1-3, 1-4. 완료 조건 테스트: `TestConsoleDesignComposer`(도구가 테두리 밖 형제·전송은 안쪽·textarea 강조 제거·선택 화살표/여백 제거·버튼/select 포커스 유지), `TestConsoleDesignPreview`(최종 이미지 바이트의 canvas 미리보기·추가 전 준비·bitmap 해제·전송 필드 제한·오류/대화 전환 경계), `TestConsoleDesignControls`·`TestConsoleDesignWiring`·`TestConsoleDesignReading`·`TestConsoleDesignPanel`(기존 정지·전송·선택·읽기·패널 배선 유지), 브라우저 확인 `설계 입력창과 이미지 미리보기`(§4.2 전체: 테마/375px·실제 요청 이미지 대조·첨부 제거·잘못된 파일/canvas 실패·전송 오류/성공·SSE/대화 전환·정지·읽기 위치). 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_design_compose_test.go`, `cmd/theora/console_design_controls_test.go`, `cmd/theora/console_design_test.go`, `docs/core/design/17-11-console.md`, `docs/design/design-chat-controls.md`, `docs/design/design-chat-ui.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/17-11-console.md`, `docs/design/design-chat-controls.md`, `docs/design/design-chat-ui.md`. deps: 없음.

brief — 왜: 불필요한 입력 강조와 선택 화살표가 공간을 차지하고 전송할 이미지를 식별할 수 없다. 무엇을: 차분한 입력창·외부 도구 줄·전송 전 이미지 썸네일을 제공한다. 어떻게: 기존 composer와 네이티브 select, 파일 검증 queue·canvas·전송 map·읽기 보정을 재사용하고 표시 계약만 연결한다.
