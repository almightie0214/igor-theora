# 엔진 재시작 대기를 상태에 표시한다 (engine-restart-wait)

엔진 교체를 기다리는 동안 기존 엔진 상태 자리에 `엔진 재시작 대기 중`을 계속 표시하고 빌드 완료 토스트는 띄우지 않는다.

## 0. 결과와 확인

- 원래 요청: 재시작이 언제 될지 모르므로 `재시작 대기 중`이라고 남겨 두고 싶으며, `엔진 실행 중`의 이름을 상태에 따라 바꾸는 편이 적당하다.
- 사용자 결정: 평소 `엔진 실행 중` → 교체 대기 `엔진 재시작 대기 중` → 실제 재시작 `엔진 재시작 중` → 교체 완료 뒤 `엔진 실행 중`으로 돌아간다. 첨부 사진의 빌드 완료 토스트는 중복으로 띄우지 않는다. 사용자가 초안 작성과 문제 없을 때 독립 검토 뒤 등록을 요청했다.
- 관찰 가능한 결과: 헤더와 프로젝트 화면에서 현재 교체 대기를 계속 읽을 수 있다. 대기 상태로 처음 접속하거나 SSE 재접속을 해도 같은 상태를 표시한다. 오류·꺼짐·실제 재시작·켜기/끄기 요청 중 표시는 대기보다 우선한다. 자동 교체 조건과 시점은 변하지 않는다.
- 사양 변경이며 기존 done Task의 약속 위반 수리는 아니므로 `defect_of`는 지정하지 않는다.
- 리뷰 전 필수: 구현자가 임시 홈과 기존 Node DOM fixture에서 `TestConsoleEngine/ConsoleEngineMenuJS`, `TestUILifecycle/restartBrowser`, `TestLanguageDetail`의 기존 소유 시나리오를 수정하여 상태 전환·재접속·토스트 수명·번역을 확인한다. 전체 검사는 gate가 한다. gate가 이미 실행하는 Go 검사에 포함되므로 별도 `checks`는 두지 않는다. 후보 revision에 묶인 gate 원문과 항목별 결과를 검토자에게 전달한다. 설계 대화에서는 검사를 실행하지 않았으며 통과 결과를 주장하지 않는다.
- 착륙 뒤 운영 관찰: 운영 세션이 Goal done 후 새 UI 판본을 적용하고 headless Chromium/Edge에서 1440×900, 1024×768, 390×844 × 라이트·다크를 확인한다. 격리 fixture의 대기/재시작/실행/오류 상태로 헤더와 프로젝트 화면의 라벨, 좁은 화면의 읽는 길, 메뉴 조작·포커스와 중복 알림 유무를 본다. [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 캡처·판본·확인/미확인을 `.theora/evidence/engine-restart-wait/`에 남겨 사용자에게 전달한다. 실제 터치·보조기기 등 미실행 항목은 분리하며 자동 DOM 검사 통과로 대신하지 않는다. 운영 DB나 실제 엔진을 테스트 목적으로 조작하지 않는다.

## 1. 현재 부족한 것

1. 공용 `engineLabel`은 꺼짐·재시작 중·실행 중만 구분하고 `rebuild.stage`를 읽지 않는다. 프로젝트 표는 이 함수를 쓰지만 프로젝트 상세 머리의 상태는 별도 분기여서 같은 원인이 남는다(`cmd/theora/console/views.js.d/24-projects.js:4–6,12–13,24`). 헤더는 공용 라벨을 소비하며 요청 중 표시는 이미 우선한다(`cmd/theora/console/console.js.d/22-header.js:47–55`). 공용 표시 판정과 상세의 소비를 함께 맞춘다.
2. 빌드 성공 대기는 `ready` 안내 토스트로만 전달된다. 이전 빌드 토스트는 `rebuild`가 없어질 때만 자동으로 닫으므로 `ready` 생성만 제거하면 빌드 중 토스트가 남을 수 있다(`cmd/theora/console/console.js.d/18-toast.js:67–75`). 토스트의 생성과 종료를 함께 고쳐야 한다. 빌드 실패와 실제 재시작·교체 완료 안내는 재사용한다(`cmd/theora/console/console.js.d/18-toast.js:77–85`).
3. 필요한 데이터는 이미 있다. 호스트가 교체 대기 중 홈 관측의 `rebuild.stage=ready`를 발행한다(`cmd/theora/engine_host.go:478–480`). 콘솔은 실행 중이고 재시작 중이 아니며 writer와 pid가 맞는 관측에만 rebuild를 전달한다(`cmd/theora/console_snapshot.go:570–577`). 새 서버 상태나 저장값 없이 이 관측을 사용한다.
4. 기존 DOM 검사는 빌드 완료 토스트를 기대한다(`cmd/theora/console_restart_test.mjs:24–28`, `cmd/theora/console_language_detail_test.mjs:84–94`). 엔진 메뉴 검사는 대기 없는 상태 표만 갖는다(`cmd/theora/console_engine_menu_test.mjs:29–35`). 새 표시 계약에 맞게 해당 소유 시나리오를 수정한다. 관련 번역은 `detail.json` 영역에 있다(`core/lang/en/detail.json:41–49`). 현행 DESIGN §18.4도 빌드 완료 토스트를 요구하므로 함께 고쳐야 한다(`docs/core/design/18-console.md:119–125`).

## 2. 표시 판정과 화면 소유권

- 입력은 기존 `engine` 관측의 `error`, `state`, `restarting`, `rebuild.stage`다. 엔진 교체 대기의 정본이나 별도 클라이언트 기억값을 만들지 않는다.
- 공용 `engineLabel`이 정상 실행 관측에서 `rebuild.stage==='ready'`이면 `엔진 재시작 대기 중`을 반환한다. 기존 오류/미확인, 꺼짐 및 부모 재시작 필요, 실제 재시작 중은 대기보다 우선한다. `building`, `failed`, rebuild 없음은 대기로 오인하지 않는다.
- 헤더의 켜기/끄기 요청 중 표시는 기존 호출부 우선권을 유지한다. 교체 대기 중에도 엔진은 살아 있으므로 기존 실행 점과 `엔진 끄기` 동작을 유지하고, 라벨만 바뀌었다고 시작 버튼을 보이거나 재시작을 직접 요청하지 않는다.
- 헤더와 프로젝트 표는 공용 라벨을 그대로 소비한다. 프로젝트 상세 머리의 직접 상태 분기도 같은 라벨 판정을 소비하게 맞추되 기존 상태 배지의 시각 구조를 유지한다. 프로젝트 표의 `맡지 못함`·`내보내는 중`과 사유는 덮지 않는다.
- 처음 받은 base, rows 변경, 재접속 base를 모두 현재 관측만으로 그린다. 교체 뒤 ready가 사라지면 대기 표시도 즉시 사라진다. 별도 타이머·polling·추정 완료 시간·localStorage를 추가하지 않는다.
- 외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §2·§3.2 및 해당 공용 상태 컴포넌트를, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 원칙 4·5·6·7을 따른다. 새 색·점·버튼·배너·애니메이션을 만들지 않는다. 헤더 접근 이름은 표시 라벨과 함께 갱신하며 좁은 화면에서도 기존 읽는 길을 유지한다.

## 3. 토스트·번역·문서

- `restartToasts`는 ready 상태의 빌드 완료 안내를 생성하지 않는다. building→ready에서는 이전 빌드 중 토스트를 닫는다. failed→ready는 성공 후보가 준비됐다는 새 관측이므로 이전 rebuild 오류 토스트도 대체하여 닫는다. ready의 head 변경이나 같은 관측 반복으로 토스트를 만들지 않는다.
- 빌드 중 안내, 빌드 실패의 alert·수동 닫기·동일 상태 재생성 방지, 실패 뒤 rebuild가 없어져도 남기는 기존 오류 수명은 유지한다. 실제 엔진 재시작 중, 교체 완료, 엔진 오류, UI 교체 토스트는 바꾸지 않는다.
- 새 문구 `엔진 재시작 대기 중`은 `detail` 영역에 넣고 기존 `t` 경계를 쓴다. `ko` 외 모든 언어의 `detail.json`에 번역한다. 제거한 빌드 완료 문구의 언어 키도 실제 사용이 없어지면 같은 영역에서 정리한다.
- 같은 Task에서 `docs/core/design/18-console.md` §18.4의 엔진 상태와 빌드/재시작 알림 문장을 현행 규칙으로 고쳐 쓴다. 이 문서에 초안 링크나 변경 이력을 추가하지 않는다. §15의 안전 교체 동작은 변경하지 않는다. `docs/core/TESTS.md`의 기존 소유 계약 설명도 새 관찰 약속에 맞춘다.

## 4. 검증 경계와 제외

- 엔진 메뉴 DOM 시나리오가 ready 상태의 헤더·접근 이름, 프로젝트 표와 상세, 대기 중 기존 끄기 메뉴를 확인한다. 실행→ready→재시작→실행 전환과 ready에서 시작한 첫 base/재접속, ready와 오류/꺼짐/실제 재시작이 함께 온 입력의 우선권을 표로 검사한다. 요청 중 라벨과 프로젝트 참가 실패 표시는 기존 검사를 유지한다.
- 재시작 토스트 DOM 시나리오는 building 안내→ready에서 닫힘, failed→ready에서 오류 대체, ready 반복/후보 변경에서 중복 토스트 없음과 대기 라벨 유지, 실패/실제 재시작/교체 완료의 기존 수명을 구분하여 검사한다. 삭제된 문구의 소스 부재가 아니라 실제 이벤트 뒤 DOM 결과를 단언한다.
- 언어 DOM 시나리오는 기존 한국어·영어 fixture에서 ready의 상시 상태 번역과 토스트 전환을 확인한다. 나머지 지원 언어는 기존 언어 표 검사로 누락을 잡는다. 같은 동작을 별도 최상위 테스트로 복제하지 않는다.
- 제외: 엔진 교체 시점·안전 조건·대기 상한, 빌드 정책, 서버/API/DB/관측 schema, 부모 수동 재시작, 설정·예산·새 역할·새 패키지·알림 이력·push 변경, 헤더나 프로젝트 화면의 전면 재배치. 필요한 새 production 식별자·파일·테스트 이름은 DESIGN §3.2 금지 부분 문자열을 포함하지 않아야 한다.

## 5. Task

width: tasks 1 chain 1 start 1 review-deps 0

1. **`restart-status` — 재시작 대기를 상시 상태로 바꾼다** (production 약 60줄 및 기존 DOM 검사·번역·문서 수정) — 읽을 절: 이 Goal 설계 §0–§5, DESIGN §3 전체·§14.2–§14.4·§15.4·§18.2–§18.4, UI 디자인 표준 §2·§3.2, UI/UX 원칙 4·5·6·7. 부족한 것: 1–4. 공용 엔진 라벨에 정상 실행+ready의 `엔진 재시작 대기 중`을 더하고, 헤더·프로젝트 표와 프로젝트 상세가 같은 판정을 소비하게 한다. 오류·꺼짐·실제 재시작·요청 중 우선권과 참가 실패/이탈 사유·끄기 동작은 유지한다. ready 토스트 생성 대신 기존 rebuild 토스트를 닫아 building/failed 안내가 성공 준비 뒤 남지 않게 하며, 다른 알림 수명은 유지한다. `detail` 영역 번역과 DESIGN §18.4 및 기존 테스트 계약 설명을 같은 Task에서 고친다. 완료 조건 검사: `TestConsoleEngine/ConsoleEngineMenuJS`의 상태 전환·첫 base/재접속·우선권·프로젝트 표/상세·대기 중 끄기; `TestUILifecycle/restartBrowser`의 building/failed→ready 토스트 종료·ready 반복 무중복·다른 알림 수명; `TestLanguageDetail`의 한국어/영어 상시 라벨 번역 및 기존 언어 표 검사의 전체 지원 언어 키 검증. 구현자는 기존 Node fixture와 임시 홈에서 검사하고 후보 gate 원문 및 항목별 결과를 검토자에게 전달한다. 전체 검사는 gate가 한다. 별도 checks: 없음 (`checks: []`). 허용 경로: `cmd/theora/console/views.js.d/24-projects.js`, `cmd/theora/console/console.js.d/18-toast.js`, `cmd/theora/console_engine_menu_test.mjs`, `cmd/theora/console_restart_test.mjs`, `cmd/theora/console_language_detail_test.mjs`, `core/lang/`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/views.js.d/24-projects.js`, `cmd/theora/console/console.js.d/18-toast.js`, `core/lang/en/detail.json`, `core/lang/ja/detail.json`, `core/lang/zh-Hans/detail.json`, `core/lang/zh-Hant/detail.json`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: 없음.

   요약 — 이유: 시점이 정해지지 않은 재시작 대기를 토스트로만 알리면 현재 엔진 상태에서 읽을 수 없다. 결과: 교체 대기 동안 상시 상태에 대기 문구가 남고 중복 빌드 완료 알림이 사라진다. 방법: 기존 ready 관측·공용 라벨·토스트 key 수명과 SSE 갱신 경계를 재사용한다.
