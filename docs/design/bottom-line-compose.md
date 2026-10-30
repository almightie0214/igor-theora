# 마지막 작성 줄을 입력창 아래에 유지한다 (bottom-line-compose)

PC 대화에서 마지막 작성 줄은 원래 하단 자리에, 앞선 글은 같은 입력창의 위쪽 전체 폭에 둔다. 글과 입력 기능은 그대로이고 배치만 달라진다.

## 0. 처음 방향과 완료 조건

### 사용자 요청·결정
- 처음 요청은 하단을 표시 전용으로 사용하던 방향을 바꾸어, 원래 줄에서 작성하고 개행하거나 길어진 앞선 글은 위쪽 전체 폭을 사용하는 것이다. 사용자는 제시한 한 줄 → 두 줄 → 여러 줄 시안을 수용했다.
- 위쪽도 같은 입력 내용이다. 사용자는 “클릭한 자리에서 그대로 수정 — 그냥 위로 올라가있을 뿐이야”라고 확정했다. 읽기 전용 미리보기, 별도 상·하 문서, 커서 줄을 하단으로 끌어오는 동작은 아니다.
- 사용자는 타이핑 위치와 표시 변경을 위해 전 기기의 입력기를 교체하거나 별도 휴대폰 검수 일을 배정하는 방향을 거부하고, 기존 입력 기능을 최대한 유지하는 PC 최소 변경으로 초안을 다시 잡도록 지시했다.
- 이 Goal은 선호 변경이다. 기존 완료 Task의 결함으로 분류하거나 defect_of를 지정하지 않는다.

### 완료 조건
1. 빈 입력과 짧은 한 줄은 원래 하단 줄에서 시작한다. 한 글자를 입력했다고 전체 글을 윗행으로 옮기고 하단을 빈 조작 줄로 만들지 않는다.
2. 개행하거나 한 줄 폭을 넘기면 앞선 글은 위쪽 전체 폭을 사용한다. 글의 마지막 시각 줄은 왼쪽 프로젝트·첨부·수정 닫기와 오른쪽 모델·동작 자리 사이에 남는다. 상자는 위로 늘어나며 내부 구분선은 없다.
3. 위쪽을 클릭하면 그 자리에서 수정한다. 위·아래를 가로질러 선택·복사·삭제할 수 있고, 글 끝으로 돌아오면 하단에서 이어 쓴다. 표시 변경이 원문 개행·공백·문자 순서나 선택 의미를 바꾸지 않는다.
4. 저장·전송·대기 글 수정·전송 거절·수용 뒤 새 글·첨부·잠금·한글 조합 중 무전송 등 기존 계약을 유지한다. 서버 payload·IndexedDB·저장키·request_id·32 KiB 제한은 그대로다.
5. 비PC에서는 기존 textarea를 그대로 사용한다. 휴대폰 작성기·모델 패널·키보드/내비 동작은 개편하지 않는다. PC/비PC 전환에서 작성값·선택·포커스·첨부를 잃지 않는다.

### 검증 책임과 시점
- **독립 검토 전, 구현자:** 기존 `TestConsoleChat/ChatDOM`에 PC 표시부와 기존 작성값의 일치, 위쪽 직접 수정 결과, 선택·복사·삭제의 원문 의미, 명시/표시 개행 구분, 복원/거절/대기 수정/새 글/첨부 보존, 합성 composition 중 무전송, 비PC 기존 입력 및 양방향 모드 전환을 추가한다. 일반 DOM 검사는 스타일·좌표·줄 수를 단언하지 않는다. 전체 검사는 기존 gate가 하며 같은 전체 검사를 Task checks에 중복 등록하지 않는다.
- **착륙 뒤, 운영 세션:** [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 새 UI 판본의 Chromium/Edge로 1440×900·1024×768·390×844 × 라이트·다크를 확인한다. 짧은 한 줄/자동 줄바꿈/명시 개행/마지막 빈 줄/한글·영문·이모지/긴 URL/새 대화 프로젝트/긴 모델명/수정 닫기/높이 상한에서 표시와 조작 겹침을 검수하고, 실제 브라우저의 위쪽 누름·선택·수정·되돌리기와 다시 실행을 확인한다. 판본·환경·절차·결과·캡처·미확인 항목은 `.theora/evidence/bottom-line-compose/`에 남긴다. 390px 확인은 비PC를 바꾸라는 요구가 아니라 기존 배치 보존 확인이다.
- **사용자에게 별도의 실제 IME·휴대폰 수동 검사 배정을 등록 조건으로 요구하지 않는다.** 전 기기 입력기 교체와 그에 딸린 사용자 검수 배정을 철회하고, 이번 변경의 소유 검사 및 통상 착륙 뒤 화면 검수로 범위를 맞춘다. 실제 OS IME·실제 터치 등 확인하지 못한 항목은 위 프로토콜대로 미확인으로 기록하며 합성 이벤트 통과를 실제 기기 성공으로 꾸미지 않는다. 필수 기계 검사를 생략하거나 미실행을 통과로 처리하지 않는다.
- 이 초안은 소스와 문서 확인에 근거한다. 브라우저 구현 실험·gate·실제 OS IME 확인을 실행한 것은 아니다.

## 1. 현재와 요청 사이의 부족한 것

1. **글이 있으면 무조건 위로 옮긴다.** `cmd/theora/console/design.js.d/24-models.js:1-5`는 value가 빈 문자열이 아니면 data-writing을 켠다. `cmd/theora/console/console.css.d/38-design.css:271-288`은 글을 전폭 윗행에, 조작을 별도 아랫행에 놓는다. 원인은 이 글 유무 판정과 grid 배치의 결합이다. 한 글자/공백 예외를 더하지 말고 소유 판정과 배치를 함께 바꾼다. 담당: bottom-flow.
2. **현재 textarea 상자의 이동만으로는 줄별 다른 폭을 표현하지 않는다.** `cmd/theora/console/design.js.d/00-templates.js:54-57`은 단일 textarea와 기존 버튼을 만들고 `cmd/theora/console/console.css.d/38-design.css:282-288`은 textarea 전체의 grid 칸만 바꾼다. 원문 전체를 textarea에 그대로 두는 CSS만으로 시안을 구현했다는 근거는 없다. 따라서 CSS만으로 된다고 약속하지 않고, 필요한 표현 차이를 PC 전용 표시·편집부에 한정한다. 담당: plain-entry·bottom-flow.
3. **보존할 원문·저장·전송 경계가 이미 있다.** `cmd/theora/console/design.js.d/10-compose.js:54-82`는 textarea.value를 저장·이탈 보호·복원에 사용하고, `cmd/theora/console/design.js.d/30-send.js:159-182`는 같은 value를 검증·snapshot·전송 뒤 비움에 사용한다. 이 코드를 새 범용 원문 API로 전면 이관할 필요는 없다. 원문 저장소로서 기존 textarea.value와 controller를 유지하고 PC 표시부를 그 경계에 연결한다. 담당: plain-entry.
4. **입력 이벤트·잠금·포커스도 같은 소유자를 유지해야 한다.** `cmd/theora/console/design.js.d/14-draw.js:162-181`은 composition·Ctrl+Enter·저장·이미지 붙여넣기를 바인딩한다. `cmd/theora/console/design.js.d/30-send.js:19-32`는 결정 카드 잠금과 placeholder를 정한다. `cmd/theora/console/design.js.d/12-panels.js:31`은 기존 textarea 정체성으로 editor 유효성을 확인한다. PC 표면을 추가해도 이 상태를 둘로 나누면 안 된다. `cmd/theora/console/design.js.d/26-files.js:1-10`의 paintFiles도 resizeText에 이어지므로 복원·수정·첨부 뒤 표시 갱신에 재사용할 수 있다. 담당: plain-entry.
5. **정본과 검사는 표현 변경을 따라가야 한다.** `docs/core/design/20-design-chat.md:271-273`, `docs/core/ui-design-standard.md:328`, `docs/core/uiux-principles.md:240`은 기존 두 행 전환을 명시한다. `docs/core/design/18-console.md:92`의 모델 표면은 작성 상자 전체 윗선을 기준으로 하므로 이 기준은 유지한다. `cmd/theora/console_chat_test.mjs:39-46`은 DOM·기하 대역이므로 실제 줄 위치·OS IME를 증명하지 못한다. 담당: 두 Task의 정본·동작 검사 및 §0의 통상 화면 검수.

## 2. 변경의 경계: 기존 작성값과 비PC 입력은 유지

### 2.1 유지하는 것
- 기존 `#design-text` textarea와 `editor.input` 정체성, 원문인 textarea.value를 유지한다. value를 읽는 저장·이탈 보호·첨부·전송 코드를 새로운 편집기 API로 전면 교체하지 않는다.
- 저장 schema, 작성키·전송 기록, 서버 검증·payload, e.change와 e.composing, 모델·첨부·전송 소유권은 현재 controller가 계속 맡는다.
- 비PC의 활성 편집 요소는 기존 textarea다. 휴대폰 전용 contenteditable, 새 키보드 처리기, 전 기기 공용 편집기, 새 undo 체계를 만들지 않는다.

### 2.2 PC 전용 표시·편집 접점
- 줄별 폭 차이를 표현하기 위해 PC에서만 활성화하는 plain-text 편집 표면 `#design-pc-text`를 같은 작성 상자에 둔다. 위쪽 글을 직접 고칠 수 있어야 하므로 단순 읽기 전용 복사본으로 만들지 않는다. 이 PC 표현 접점은 필요한 내부 변경이며, 기존 textarea의 저장/전송 역할까지 대체하는 전 기기 입력기 교체가 아니다.
- 새 `cmd/theora/console/design.js.d/13-pc-entry.js`가 PC 표면 바인딩·기존 value와의 동기화·선택 offset 대응·활성 입력 포커스를 소유한다. 범용 에디터/문서 모델/플러그인 API를 만들지 않는다. 기존 controller가 한 원문을 소유하고 PC DOM은 그 표현이다.
- PC native input에서 원문을 읽어 textarea.value를 먼저 갱신한 다음 기존 변경 시각·높이 갱신·저장 경계를 실행한다. PC 표면만 새 글을 가지고 기존 value가 뒤처진 채 저장/전송되지 않게 한다. 별도 저장 큐·POST·합성 input 재발행으로 두 writer를 만들지 않는다.
- 프로그램 복원·거절 복원·대기 수정·전송 뒤 비움은 현재 value를 바꾸는 경로를 유지하고 기존 resizeText/paintFiles 경계에서 PC 표시에 반영한다. 원문이 같으면 PC DOM을 다시 쓰지 않는다. 사용자 입력 때마다 전체 innerHTML/textContent를 대입하지 않는다.
- plain-text contenteditable는 PC 표면에만 사용한다. 접근 이름·role=textbox·aria-multiline과 잠금 이유를 제공한다. 평상시 편집은 브라우저의 선택·붙여넣기·이력을 사용하며 가짜 커서나 투명 입력 오버레이를 만들지 않는다. 서식은 가져오지 않고 기존 이미지 붙여넣기는 첨부로 처리한다.
- 원문 읽기는 공백·탭·명시 개행·마지막/연속 빈 줄·Unicode를 보존하고 표시 래퍼를 문자로 직렬화하지 않는다. layout block과 사용자의 명시 개행을 구분한다. 표시를 맞추려고 원문을 자르거나 개행을 삽입하지 않는다.
- `paintSend`의 잠금 결과를 PC 표면에도 적용한다. 숨은 textarea로 포커스를 보내던 직접 호출은 활성 입력을 고르는 작은 포커스 함수로만 연결한다. 잠금 시 PC 입력·붙여넣기도 막으며 작성값은 보존한다. 새 번역 문구는 만들지 않는다.

### 2.3 모드·조합·수명
- textarea와 PC 표면은 같은 editor 수명 동안 노드를 유지한다. 한 시점에 보이고 조작 가능한 입력은 하나뿐이며, 비활성 표면은 탭 순서와 접근 트리에서도 제외한다. 두 문서를 동시에 편집하거나 두 값을 따로 저장하지 않는다.
- PC/비PC 전환은 현재 원문·문자열 offset과 방향·포커스를 활성 표면에 잇는다. viewport 변화로 저장·전송·다시 읽기나 글 끝 강제 이동을 만들지 않는다.
- composition 중에는 조합 노드·조상·활성 표면을 숨기거나 옮겨 바꾸지 않는다. 모드 전환은 조합 종료까지 보류하고 그 뒤 같은 원문·선택으로 적용한다. 조합 중 Ctrl+Enter/보내기 금지와 종료 뒤 무자동전송은 유지한다.
- 같은 대화 갱신은 두 노드를 재생성하지 않는다. editor가 떠나면 이 표시부의 listener·관찰도 해제한다. 뒤늦은 이벤트는 currentEditor와 기존 출처/대화 정체성으로 거른다.

## 3. 같은 글의 마지막 줄만 하단에 배치

- 새 `cmd/theora/console/design.js.d/15-entry-flow.js`가 PC 표면 안의 표시 분할만 소유한다. PC 표면이 현재 원문·선택을 보존한다는 plain-entry의 계약을 소비한다. 원문·저장·전송을 소유하지 않는다.
- 짧은 한 줄은 하단 조작 사이에 그대로 둔다. 명시 개행 앞의 문단은 위쪽 전폭을 쓰고 마지막 문단만 하단 줄 폭에 맞춘다. 마지막 문단이 길면 하단에 들어가는 마지막 부분을 남기고 앞부분을 위쪽 전폭에서 줄바꿈한다. 원문이 명시 개행으로 끝나면 마지막 빈 작성 줄이 하단이다.
- 위쪽 prefix와 하단 마지막 부분은 단일 PC editable의 연속 텍스트다. 표시 경계를 넘는 선택·복사·삭제·Backspace가 원문에 없는 개행을 보거나 별도 입력으로 넘어가지 않는다. 위쪽 클릭은 그 자리에서 수정하며 커서 줄을 하단으로 끌어오지 않는다.
- 가용 폭은 상자 안쪽 전체 폭과 현재 왼쪽 프로젝트·첨부·수정 닫기, 오른쪽 모델·동작 자리의 실제 경계를 사용한다. 글꼴·Unicode grapheme 경계를 고려한 DOM 측정으로 나눈다. 글자 수 추정, 한글/영문별 폭 상수, 특정 모델명 예외는 두지 않는다. 필요 측정 노드는 편집·저장 소유자가 아니다.
- 표시 갱신은 원문·선택·포커스·편집 이력에 의미 없는 편집을 추가하지 않는다. 조합 노드/조상을 나누거나 이동하지 않으며 조합 종료에 확정 표시를 적용한다. 성립하지 않는 방법으로 이력이나 조합을 포기하지 말고 원인을 해당 소유 지점에서 고친다.
- 기존 resizeText/changeReading에서 호출하며 입력·복원·수정·비움·프로젝트 선택기 제거·모델/조작 폭·가용 폭/글자 확대 변화에 같은 함수를 사용한다. 필요한 크기 관찰은 PC 작성 상자와 조작부에 한정하고 이탈 시 해제한다. 주기 타이머·무한 재측정을 만들지 않는다.
- 기존 880px 작성 프레임·버튼·고리·padding·색·모서리·높이 상한을 유지한다. 상한 전에는 상자가 위로 늘어나고, 상한 뒤에는 내용 안에서 스크롤한다. 앞선 글을 읽거나 수정하는 스크롤을 글 끝으로 빼앗지 않는다. 글 끝으로 돌아오면 하단 마지막 줄과 조작부를 함께 본다.
- 모델 설정과 오른쪽 목록의 기준은 `.design-compose-row` 전체 윗선이다. 마지막 줄 기준으로 바꾸지 않는다. 별도 구분선·새 상시 안내 줄은 추가하지 않는다.

## 4. 정본과 검증의 정합성

- 외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §5.7·§5.10, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 맥락 유지·키보드·여러 줄 입력을 따른다.
- 바꾸는 DESIGN 절은 **§20.9**다. plain-entry는 기존 원문 textarea와 PC 표현 접점·활성 입력/조합의 계약을, bottom-flow는 마지막 줄/전폭 앞글·직접 수정·표시 경계·스크롤 규칙을 같은 Task에서 직접 다시 쓴다. §18.4는 바꾸지 않고 읽어 유지한다. DESIGN에 이 Goal 파일을 가리키거나 과거 동작·관찰 이력을 넣지 않는다.
- UI 표준 §5.7과 UI/UX 원칙의 여러 줄 입력도 같은 Task가 현재 계약으로 고친다. 비PC textarea·터치 모델 패널의 요소명과 동작은 유지한다.
- 기존 TestConsoleChat/ChatDOM과 TESTS.md ConsoleChat 안에서 원문·선택·요청·저장 결과를 검사한다. DOM 대역에 필요한 plain-text·Range 이벤트 기능만 추가하며 브라우저 줄 기하를 흉내 내어 같은 계산을 다시 검사하지 않는다. class·스타일 문자열·좌표·고정 줄 수 단언은 두지 않는다.
- 기존 gate를 유지하고 checks는 빈 목록이다. 전체 검사는 gate가 한다. 테스트를 실행하거나 통과한 것으로 미리 보고하지 않는다.
- 원문 직렬화의 HTML/공백/끝 개행, 표시 경계의 삭제·복사, 잠금 중 붙여넣기, 조합 중 모드 전환, 늦은 복원, 거절 후 후속 작성값, 저장 실패가 주요 경계다. 해당 입력만 막거나 별도 우선순위·특수 분기로 우회하지 않는다.
- PC 표현부 자체가 일반 편집·이력을 깨뜨린다면 사용자에게 같은 결과라고 주장하지 않는다. 원문·조합 보존과 시안을 동시에 충족할 수 없는 구조적 이유가 드러나면 원인과 필요한 방향 변경을 질문한다. 비PC까지 확장하거나 읽기 전용 위쪽으로 자동 대체하지 않는다.

## 5. 제외와 검토 지적 처리

- 전 기기 contenteditable 교체, 새 범용 원문 API로 전체 소비자 이관, 새 편집기/이력 프레임워크, 휴대폰 입력 개편, 사용자 대상 필수 실기 검수 배정은 제외한다.
- 다른 작성창·결정 카드·Task 상세·모델 패널·서버 API·DB·설정·저장 형식·제한·번역 키·외부 라이브러리·예산 파일을 바꾸지 않는다.
- r2 지적 1의 원인은 요청 밖의 전 기기 교체와 그에 딸린 미확정 사용자 검수 배정을 등록 조건에 넣은 것이다. 사용자가 초기 방향 복원을 지시한 데 따라 그 구현 범위와 조건을 함께 교체했다. 검수 배정을 임의 동의 처리하거나 같은 전 기기 교체를 유지한 채 조건만 지운 것이 아니다. 합성 composition 회귀와 통상 착륙 뒤 검수는 유지한다.
- 네이티브 textarea의 내부 줄마다 다른 폭을 CSS만으로 지정할 수 있다고 검증한 것은 아니다. 그래서 PC에 필요한 표현 접점은 명시하되 기존 원문·비PC 입력과 서버/저장 경계는 유지한다. 실제 브라우저 구현 가능성과 검증 결과는 아직 미실행이다. 아래 production 줄 수는 작업 분할 추정이지 측정값이 아니다.

## 6. Task

width: tasks 2 chain 2 start 1 review-deps 0

1. **`plain-entry` — 기존 작성값에 PC 표시부만 연결한다** (production 약 300줄) — 읽을 절: 이 설계 §0·§1·§2·§4·§5, DESIGN §3·§18.4·§20.9, UI 표준 §5.7·§5.10, UI/UX 원칙의 맥락 유지·키보드·여러 줄 입력. 부족한 것: 2·3·4·5의 표현 접점 부분. 기존 textarea와 editor.input/value·저장/전송 소유권을 유지하고 PC에서만 활성화하는 plain-text 표시·편집부를 연결한다. 이 Task에서는 PC의 기존 두 행 외형을 유지한다. PC input은 기존 value를 먼저 갱신하고 기존 변경/조합/저장 경계를 한 번 실행한다. 프로그램 쓰기는 기존 resizeText/paintFiles 경계에서 반영한다. 비PC textarea는 교체하지 않는다. 잠금·포커스·이미지 붙여넣기·모드 전환을 같은 editor에 연결하고 composition 중 표면 전환은 종료까지 보류한다. 완료 조건 검사: `TestConsoleChat/ChatDOM`에서 PC 편집의 원문과 저장/전송 payload 일치, 끝 개행·공백·Unicode 보존, 위쪽 직접 수정/연속 선택의 원문 의미, IndexedDB 재진입·거절 복원·대기 수정·수용 뒤 새 글/Blob 보존, 잠금 중 무입력, 합성 composition 무전송과 전환 뒤 원문/선택/포커스, 비PC 기존 textarea 사용을 검사한다. 실제 OS IME 성공으로 보고하지 않는다. DESIGN §20.9의 기존 원문과 PC 접점 계약, UI 표준 §5.7, UI/UX 원칙의 해당 작성부 계약, TESTS.md를 함께 현재형으로 고친다. 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/13-pc-entry.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/28-choice.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/13-pc-entry.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/28-choice.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. deps: 없음. checks: `[]`. 전체 검사는 gate가 한다.

   요약 — 이유: 줄별 표시를 위해 원문 저장과 전 기기 입력을 교체할 필요는 없다. 결과: 기존 작성값과 비PC 입력을 유지하는 PC 표현 접점. 방법: 기존 bindEditor·resizeText·paintSend와 포커스 경계에만 연결하고 payload/IndexedDB 경로는 유지한다.

2. **`bottom-flow` — 마지막 줄은 아래에 두고 앞글만 펼친다** (production 약 300줄) — 읽을 절: 이 설계 §0~§5, DESIGN §3·§18.4·§20.9, UI 표준 §5.7·§5.10, UI/UX 원칙의 맥락 유지·키보드·여러 줄 입력. 부족한 것: 1·2·5의 배치 부분 및 4의 재배치 회귀. plain-entry가 제공하는 기존 value와 동기화된 PC 편집 표면 및 원문/선택 대응 계약을 소비한다. 짧은 한 줄은 원래 하단에, 마지막 시각 줄 앞의 글은 위쪽 전폭에 둔다. 표시 경계는 원문 개행이 아니며 위쪽 직접 수정·선택·삭제·복사·기존 편집 이력을 유지한다. 폭/조작 변화·마지막 빈 줄·긴 문장/URL·Unicode·높이 상한/스크롤·조합 종료를 처리하고 data-writing 기반 두 행 전환의 로직과 CSS를 교체한다. 비PC textarea와 모델 표면의 상자 전체 기준은 유지한다. 완료 조건 검사: `TestConsoleChat/ChatDOM`에서 표시 분할 전후와 경계 삭제/복사의 원문·선택 의미, 위쪽 수정의 저장/전송 반영, 같은 대화 갱신/양방향 모드 전환/조합 종료/복원에서 원문·선택 방향·Blob·전송 횟수가 유지됨을 검사한다. 줄 기하·색·좌표는 자동 단언하지 않고 §0과 REVIEW-PROTOCOL §8의 착륙 뒤 화면 검수에서 확인한다. DESIGN §20.9의 마지막 줄/전폭 앞글·스크롤 계약, UI 표준 §5.7, UI/UX 원칙의 여러 줄 입력, TESTS.md를 같은 Task에서 현재형으로 고친다. 변경 허용 경로: `cmd/theora/console/design.js.d/13-pc-entry.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/15-entry-flow.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/13-pc-entry.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/15-entry-flow.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. deps: `plain-entry` — 13-pc-entry.js가 main에 넣는 PC 편집 표면·기존 value 동기화·선택 offset 계약을 실제로 소비한다. checks: `[]`. 전체 검사는 gate가 한다.

   요약 — 이유: 글이 있다는 이유로 작성 자리를 비우는 배치가 처음 요청과 다르다. 결과: 마지막 줄은 하단에 있고 앞선 글은 위쪽 전폭에서 바로 수정한다. 방법: PC 표면의 표시 분할만 바꾸고 기존 원문·비PC·모델/첨부/전송 소유권을 유지한다.

두 Task의 선후 관계는 파일 겹침 때문이 아니라 PC 표현 접점 계약의 소비 때문이다. goal-review는 다중 Task 등록 때 엔진이 덧붙인다.
