# 대화 모델 작성부 연결

공개 진입점은 `index.ts`다. route·읽기 요청·SSE 연결을 만들지 않는다.

- 작성부가 `useChatModelState({chat, source, settings, room, editing, startRead})`를 한 번 호출하고, 그 결과를 `ChatModelPicker.state`에 전달한다. 대화·설정 투영은 작성부의 기존 data context/구독에서 받는다. picker와 state에는 같은 settings snapshot을 전달한다.
- `composeRef`는 textarea만이 아니라 조작 줄을 포함하는 **입력 상자 전체**다. PC의 두 표면은 그 상단을 공통 하단 기준으로 사용한다.
- `conversationRef`는 대화 머리를 뺀 가용 영역, `inputRef`는 교체하지 않는 textarea다. 터치 패널은 키보드 높이를 blur 전에 기억하고 이 영역에 작성 공간을 남긴다. 기존 셸의 `.shell-bottom-nav`가 보이면 그 높이 위에 붙는다. 작성 상자에 부여하는 `data-chat-model-docked`·`--chat-model-panel`은 picker가 수명과 정리를 소유한다. 작성부의 높이 예산·overflow CSS는 이 padding을 포함해야 한다.
- `scope`는 출처/대화 신원이다. 목록·초안으로 전환해 작성부가 보이지 않으면 `visible=false`를 반드시 전달한다. 상태 hook과 textarea를 unmount하거나 새 key로 바꾸지 않는다. 숨김은 열린 표면과 트리거의 복귀 신원만 폐기한다. 다시 보였다고 표면을 열거나 이전 포커스를 복원하지 않는다.
- 모델 확정은 즉시 한 번 저장하고 두 표면을 닫는다. 강도·Fast는 저장하면서 표면·검색·목록 DOM을 유지한다. 오류와 보정 안내는 모델 버튼 아래, 저장 진행은 같은 자리의 회전 아이콘으로 표시한다.
- 전송/편집 직전 `await state.waitForWrites()`로 추가로 들어온 선택까지 기다린다. 실패·탐색이면 전송 여부를 작성부가 처리한다. `state.dirty`인 경우 현재 모델을 전송/편집 본문에 포함한다(새 대화는 항상 dirty). 새 대화 시작의 비동기 설정 읽기는 hook의 `startRead` 주석을 따른다. 모델 선택만으로 대화를 만들지 않는다.
- PC 보내기/중지 공통 자리의 컨텍스트는 `ChatContextGauge`로 감싼다. picker는 비PC에서 같은 계산의 게이지를 모델 버튼 둘레에 표시한다. `ContextDisplay`는 설정 안의 읽기 블록이다.

## 표면 조립

React Aria Popover가 배치·충돌·바깥 누름·blur를, Autocomplete가 검색·활성 후보를 소유한다. PC의 설정/오른쪽 목록은 하나의 overlay 안에 두 개의 독립된 모양 표면으로 배치한다. 목록을 감추거나 모드를 바꾸어도 검색·결과의 DOM은 이동하지 않는다. 열림·검색·닫기는 쓰기를 만들지 않는다.

모드 commit 직전 `ModelReading`이 sticky provider 머리 아래에서 읽던 모델 option과 실제 읽기 영역에 대한 상대 위치를 잡는다. 터치의 전체 패널 스크롤과 정밀 포인터의 결과 스크롤 사이를 전환한 뒤 새 소유자에 그 항목을 인계한다. 같은 DOM의 `scrollTop` 값만 남기는 방식은 쓰지 않는다. 설정 블록은 공용 `LayoutFocus`로 능력/표현 변경 전 포커스를 잡고, 같은 제어가 남으면 그대로 두며 추론 표현이 교체되면 새 제어로, 제거되면 모델명 또는 검색으로 인계한다. 이미 바깥에 있는 포커스는 가로채지 않는다.

공용 `SurfacePopover`는 실제 요소의 ref를 제공하지 않으므로 같은 React Aria Popover와 공용 `surface-popover` skin을 직접 사용한다. 이 요소와 내부 툴팁만 native manual popover top layer로 올린다. native light-dismiss·script toggle을 별도 실행하지 않는다. Fast도 공용 IconToggle의 tooltip ref가 없어 같은 control skin·Lucide·React Aria ToggleButton으로 조립했다. Esc는 목록을 먼저, 설정은 툴팁보다 먼저 처리한다.

## 옛 정본 대응표

| 옛 기능 | 새 소유자 / 검사 |
| --- | --- |
| `currentModel`, `modelCapability`, `chooseModel`, `paintModels` 후보/보정 | 선행 `model-calc.ts`, `model-calc.test.ts` |
| `setRoomModel`, `saveModel`, 초기값/실패/출처/직렬 쓰기 | 선행 `useChatModelState.ts`와 동명 테스트. 이번 `ChatModelPicker.test.tsx`는 조작 → state → 정확한 `/design/model?project=…` 본문 → 성공/실패 표시를 연결한다 |
| `paintEffort`, 강도/Fast 조작 | 선행 `EffortSlider`, `effortDisplay` 및 해당 테스트. picker 통합 검사는 저장 중·성공 후 포커스와 열림 유지, 재선택 복구를 확인한다 |
| `paintModelList`, `markModelOption`, 검색·IME·키보드·접근 이름 | 선행 `ModelListPanel` 및 해당 테스트. 이번 통합 검사는 모드/SSE/viewport·저장 중 query·활성 후보·스크롤·작성 DOM 보존을 확인한다 |
| `modelMenu`, `modelSide`, `syncModelMode`, `bindModels`의 표면·복귀 | `ChatModelPicker`, `PickerSurface`, `ModelReading` 및 공용 `LayoutFocus`. PC 두 표면 / 좁은 정밀 포인터 단일 표면 / 터치 붙은 패널, 목록/설정 Esc·바깥 포커스·textarea 복귀·숨김/재노출·능력 갱신의 제어 교체/제거를 통합 검사한다 |
| 키보드 높이, 내비 여백, 붙은 패널 정리 | `useModelKeyboard`, `useModelDock`. 설치된 Chromium의 격리된 임시 작성부로 native top layer와 세 입력 모드도 확인한다(검사 실행 기록 참조). `surface.browser.test.ts`는 실제 Chromium과 넘치는 80개 항목으로 양방향 소유권 전환의 읽던 항목/상대 위치, 능력 실패의 추론·Fast 포커스 인계를 검사한다. 실패 trace·스크린샷·콘솔은 `web/test-results/chat-models`에 남는다. 실제 휴대폰 OS 키보드는 운영 관찰이다 |
| 컨텍스트 값·출처·게이지 접근 경로 | 선행 `contextDisplay`, 이번 `ContextDisplay`, `ChatContextGauge` 및 접근/전송 분리 테스트 |
| `resizeText`·전송/편집·카드 답의 모델 snapshot | `web-chat-compose`가 이어받는다. 이 부품은 현재 선택·dirty·waitForWrites만 제공한다 |

`console_design_models_test.go`의 reviewer 시작값·last pick·저장 실패·기존 room 우선·출처 분리 중 클라이언트 부분은 선행 state/calculation 검사와 picker 통합 검사에 대응한다. 서버의 저장 파일·DB·admission·거부 status 계약은 기존 Go 테스트가 계속 소유한다. 전송과 카드 답의 snapshot 연결은 `web-chat-compose`, 여러 화면/프로젝트 통합과 화면 parity는 `web-parity` 몫이다. 옛 정본과 서버는 변경하지 않는다.
