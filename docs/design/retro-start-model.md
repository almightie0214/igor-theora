# retro 알림에서 모델·추론을 골라 설계를 시작한다 (retro-start-model)

받은편지함의 자가개선(retro) 카드를 누르면 바로 보내지 않고 모델·추론 선택 창이 열리며, `설계 시작`을 누르면 고른 모델·추론으로 첫 메시지를 보내고 그 대화로 이동한다.

## 0. 결과

- 요청: "알림에서 바로 대화창을 열 때, 모델과 추론을 선택할 수 없는게 좀 많이 아쉽네."
- 사람의 결정: "알림을 누르면 모델/추론 선택할 수 있게 하고, 거기서 '설계 시작' 버튼을 누르면 대화로 이동." 입력창에 채워 두는 방식이나 설정 기본값만 바꾸는 방식은 고르지 않았다.
- 결과 상태:
  - retro 카드를 눌러도 `/design/send`는 나가지 않는다. 받은편지함이 닫히고 선택 창이 열린다. 창에는 모델과 추론이 새 설계 대화와 같은 초기값(reviewer 역할 첫 항목)으로 채워져 있다.
  - 모델·추론을 바꾸고 `설계 시작`을 누르면 지금과 같은 첫 메시지·첨부에 고른 `model`(provider·model·effort)을 실어 보낸다. 성공하면 창이 닫히고 `/design/<chat>`으로 간다. 첫 답은 고른 모델·추론으로 나온다.
  - 아무것도 바꾸지 않고 시작하면 지금과 같은 모델·추론으로 시작한다.
  - `취소`·Esc를 누르면 아무것도 보내지 않고 포커스가 종으로 돌아간다. 전송이 실패하면 창이 그대로 남아 오류를 보이고, 고른 값도 남는다.
- 확인 방법:
  - 리뷰 전 필수: `TestConsoleInbox`의 새 하위 검사 `ConsoleRetroStart`. 구현자가 attempt worktree에서 돌리고 엔진 candidate gate의 `cmd/theora` 묶음에 그 결과가 담긴다. 명령은 `go test ./cmd/theora -run '^TestConsoleInbox$' -count=1`이다. 설계자가 현재 main(`72db673e`)에서 돌렸고 exit 0이었다.
  - 착륙 뒤 운영 관찰: 운영자가 실제 콘솔에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 화면을 검수한다. 넓은 화면과 휴대폰 폭에서 retro 카드 → 선택 창 → `설계 시작` → 대화 이동을 해 보고, 첫 턴의 모델 표시가 고른 모델·추론인지 본다. 증거는 검수 메모와 화면 캡처다.

## 1. 부족한 것

1-1. retro 카드를 누르면 모델 정보 없이 바로 보낸다. 카드 행은 `data-action="design-chat"` 버튼이고(`cmd/theora/console/console.js:984`), 처리 코드는 `/design/send`에 `chat:0`·본문·첨부만 보낸 뒤 이동한다(`cmd/theora/console/console.js:3035-3041`). 그래서 새 방은 늘 초기값(reviewer 첫 항목)으로 첫 턴을 받는다(`docs/core/design/20-design-chat.md:43`).

1-2. 받은편지함 흐름에는 모델·추론을 고를 곳이 없다. 모델·추론 선택은 설계 대화 입력부 안에만 있다(`cmd/theora/console/design.js:25`, `:1329-1332`). 그 코드는 design.js의 대화 화면 closure 안에 있어서 받은편지함에서 부를 수 없다(`cmd/theora/console/design.js:145`, `:907-949`).

1-3. DESIGN §19.2는 지금의 즉시 전송을 현재 규칙으로 적고 있다. 근거는 받은편지함 닫기 규칙(`docs/core/design/19-notify.md:18`), 행 표(`:27`), 클릭 절차(`:33`)다.

1-4. 받은편지함 브라우저 검사는 retro 행의 이름만 보고 누를 때의 동작은 보지 않는다(`cmd/theora/console_project_route_test.mjs:1113-1118`). 계약 문장도 회고를 "보여 준다"고만 적는다(`docs/core/TESTS.md:269`). `TestConsoleInbox`의 하위 검사 묶음은 `cmd/theora/contracts_test.go:179-184`에 있다.

다시 쓰는 것(관찰):
- 서버는 이미 새 대화(`chat` 생략/0) 전송에 명시 `model`을 받아 검증하고, 그 턴의 snapshot과 방 선택으로 저장한다(`cmd/theora/console_design_contract_test.go:570-597`, `docs/core/design/20-design-chat.md:43`). 확인된 단계 목록 밖이어도 같은 모델 역할에 저장된 effort는 받는다(`docs/core/design/20-design-chat.md:170`). 서버 변경은 필요 없다.
- 모델 후보·추론 규칙은 설계 대화의 규칙이 정본이다. 후보는 `/api/settings`의 저장된 보일 모델이고, 현재 선택은 목록 밖이어도 남긴다. 강도 단계는 저장 능력 순서를 따르고, 미확인·미지원·목록 밖 값은 `지원 미확인`·`강도 미지원`·`지원 목록에 없음`과 함께 보존한다(`docs/core/design/20-design-chat.md:170`). 모델을 바꿀 때의 effort 결정은 `cmd/theora/console/design.js:934-947`에 있다. 같은 provider·model 역할 항목(없으면 같은 모델인 직전 선택)의 저장 effort를 먼저 쓰고, 그 저장 effort가 없을 때만 목록 밖 값을 `high` 또는 첫 단계로 고친다(`:937-940`, `:945`).
- 강도 슬라이더 조각 `V.roleEffortInner`, `V.modelLevels`, `V.effortNote`는 이미 export되어 있다(`cmd/theora/console/views.js:815`, `:821`, `:834-838`).
- 대화상자를 만들고 `/api/settings`를 읽고 전송 중 Esc를 막는 틀은 비교 만들기에 있다(`cmd/theora/console/console.js:2724-2744`).

## 2. 흐름

1. 사람이 retro 카드를 누른다. `/design/send`는 보내지 않는다. 받은편지함을 닫고(종의 `aria-expanded`도 함께 바뀌는 기존 여닫기 함수 사용) 선택 창을 연다.
2. 창은 `/api/settings`를 한 번 읽는다. 읽는 동안 `설계 시작`은 비활성이다. 읽기가 실패하면 창 안 오류 줄에 오류를 보이고 `설계 시작`은 비활성으로 남는다. `취소`는 늘 쓸 수 있다.
3. 초기값은 그 응답의 `roles.reviewer[0]`이다. 새 설계 대화의 초기값과 같다(§20.2). 그 항목이 없으면 모델이 선택되지 않은 상태로 두고, 모델을 고를 때까지 `설계 시작`은 비활성이다.
4. 사람이 모델·추론을 바꾼다. 이 선택은 창 안에서만 쓰며 `/design/model`이나 설정을 저장하지 않는다.
5. `설계 시작`을 누르면 현재 snapshot에서 그 카드(kind `retro`, 같은 id)를 다시 찾는다. 없으면 창 안에 `카드가 더 이상 열려 있지 않습니다.`를 보이고 보내지 않는다. 있으면 지금과 같은 본문 `retro 카드 <id>를 상담하자`와 `<id>.md` 첨부(`text/plain`, 카드 원문)에 `model`을 더해 `/design/send`로 보낸다. 보낼 프로젝트는 지금 retro 카드 전송이 쓰는 출처 규칙을 그대로 따른다.
6. 응답이 200이면 창을 닫고 `/design/<chat>`으로 간다. 200이 아니거나 요청이 실패하면 창을 그대로 두고 응답 오류(없으면 `설계 상담을 열지 못했습니다.`)를 오류 줄에 보인다. 고른 값은 남기고 `설계 시작`을 다시 누를 수 있게 한다.

## 3. 창의 구성과 선택 규칙

화면 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §5.11 대화상자와 §5.10 선택 목록, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 7(지금 할 수 있는 동작만), 8(작성은 확정), 11(맥락), 12(키보드·보조기기)를 따른다.

- 구성: 제목 `설계 상담 시작` → 설명 `retro 카드 <id>를 상담할 모델과 추론을 고릅니다.` → `모델` 선택 → `추론` 강도 → 안내 줄 → 오류 줄(`role="alert"`) → 오른쪽 아래 [취소] [설계 시작]. `설계 시작`이 확정(accent) 버튼이다.
- 모델 선택은 기본 `<select>`다. provider마다 `<optgroup>` 하나를 두고 `V.providerIDs()` 순서를 쓴다. 항목은 `models_shown`의 모델이며 값은 `provider:model`, 글자는 모델 id다. 현재 선택이 목록 밖이면 그 provider 묶음에 남긴다(§20.9와 같은 규칙).
- 추론은 `V.roleEffortInner(현재 effort, 모델 능력)`로 그린다. 모델 능력은 설계 대화와 같이 `settings.models[provider]`에서 그 id 항목을 찾는다. provider 상태가 실패이거나 `capability_lookup_failed`이면 빈 능력으로 본다. 단계가 있으면 슬라이더로 바꾸고, 미확인·미지원·목록 밖 값이면 현재 값과 안내(`지원 미확인`·`강도 미지원`·`지원 목록에 없음`)를 함께 보인다.
- 모델을 바꿀 때의 effort는 `design.js:934-947`과 같은 규칙으로 정한다.
  - 저장 항목: 설정의 모든 역할에서 그 provider·model을 쓰는 첫 항목이다. 없고 직전 선택이 같은 모델이면 직전 선택이다.
  - 저장 항목에 비어 있지 않은 effort가 있으면 그 값을 쓴다. 확인된 단계 목록 밖이어도 바꾸지 않고 `지원 목록에 없음`과 함께 보존한다(§20.9). 서버도 같은 모델 역할의 저장 effort를 받는다.
  - 저장 effort가 없으면 직전 effort를 쓴다. 확인된 단계 목록이 있고 그 값이 목록 밖일 때만 `high`(목록에 있으면), 아니면 첫 단계로 바꾼다. 이렇게 바꿨을 때만 안내 줄에 `이 모델의 지원에 맞춰 추론을 바꿨습니다.`를 보이고, 바꾸지 않았으면 안내 줄을 비운다.
- 보내는 `model`: `{provider, model, effort}`. 초기 모델을 그대로 두었고 그 항목에 비어 있지 않은 `service_tier`가 있으면 그 값도 싣는다. 모델을 바꾸면 `service_tier`를 싣지 않는다. `context_tokens`는 싣지 않는다. 창 규칙은 서버의 수용 경계가 정한다(§20.2).
- 키보드: 창이 열리면 포커스는 모델 선택으로 간다. Esc·`취소`로 닫으면 포커스는 종으로 돌아간다. 받은편지함은 이미 닫혀 있다. 전송 중에는 두 버튼을 비활성으로 하고 Esc로 닫지 않는다(비교 만들기의 `busy` 규칙과 같음). 한 번에 창 하나만 연다.

## 4. 바꾸는 DESIGN 절

- §19.2(`docs/core/design/19-notify.md`): 받은편지함 닫기 문장, 행 표의 자가개선 줄, 클릭 절차 문단을 위 흐름으로 고쳐 쓴다. 현재 동작과 그 이유만 적는다. §20.9에는 손대지 않는다. 대화 안 모델 선택 규칙은 그대로이고, 이 창은 그 초기값·후보·강도 규칙을 참조한다.
- `docs/core/TESTS.md`의 `ConsoleInbox` 문장에 "회고 카드는 모델·추론을 고른 뒤 그 선택으로 설계 상담을 연다"를 더한다.

## 5. 하지 않는 것

5-1. Fast(service_tier) 토글을 창에 두지 않는다. 대화에 들어간 뒤 기존 Fast 버튼으로 바꾼다.
5-2. 다른 알림(등록 준비 설계, Task 질문 등)과 설계 대화의 `새 대화` 흐름은 바꾸지 않는다.
5-3. 선택 창의 마지막 선택을 기억하거나 retro 전용 기본 모델 설정을 두지 않는다.
5-4. 첫 메시지 문구를 창에서 고쳐 보내는 기능은 두지 않는다.
5-5. 서버(`/design/send` 검증·저장)와 Telegram 흐름은 바꾸지 않는다.
5-6. design.js의 `chooseModel`을 공용 모듈로 옮기지 않는다. 창은 같은 규칙을 따르되 설계 대화 코드는 바꾸지 않는다.

## 6. Task

1. **`retro-start-dialog` — retro 알림 클릭을 모델·추론 선택 창으로 바꾼다** (약 240줄) — §2, §3, §4. 부족한 것: 1-1, 1-2, 1-3, 1-4. 완료 조건 테스트: `TestConsoleInbox`의 새 하위 검사 `ConsoleRetroStart`(`cmd/theora/console_inbox_contract_test.go`의 `caseConsoleRetroStart`가 `console_retro_start_test.mjs`를 `runConsoleBrowser`로 돌림). 실제 `console.js`를 격리 DOM·가짜 API로 실행해 다음을 단언한다. (a) retro 카드를 누르면 `/design/send` 요청이 0개이고, 받은편지함이 닫히며(`hidden`, 종 `aria-expanded="false"`) 선택 창이 열린다. 모델 선택 값과 추론 값은 가짜 `/api/settings`의 `roles.reviewer[0]`이다. (b) 모델을 다른 보일 모델로 바꾸고 추론을 바꾼 뒤 `설계 시작`을 누르면 `/design/send`가 정확히 한 번 나간다. body는 `chat:0`, 본문 `retro 카드 <id>를 상담하자`, `<id>.md` 첨부, `model:{provider,model,effort}`(고른 값, `service_tier`·`context_tokens` 없음)이다. 창이 닫히고 주소가 `/design/<chat>`이 된다. (c) 아무것도 바꾸지 않고 시작하면 `model`이 reviewer 첫 항목의 provider·model·effort(그리고 비어 있지 않은 service_tier)다. (d) `취소`와 Esc는 요청 없이 창을 닫고 포커스를 종에 둔다. (e) `/design/send`가 400 오류면 창이 남고 오류 줄에 응답 오류가 보이며, 고른 값이 유지되고 `설계 시작`이 다시 활성이다. 주소는 바뀌지 않는다. (f) 시작 전에 snapshot에서 카드가 사라지면 `카드가 더 이상 열려 있지 않습니다.`를 보이고 요청하지 않는다. (g) `/api/settings` 읽기가 실패하면 오류를 보이고 `설계 시작`이 비활성이다. (h) 저장 effort 보존: 가짜 설정에서 모델 B의 확인된 단계가 `[low, high]`이고 다른 역할 항목이 B를 effort `xhigh`로 저장했을 때, B를 고르면 추론 표시가 `xhigh · 지원 목록에 없음`이고 보정 안내가 없으며 `설계 시작`의 `model.effort`가 `xhigh`다. 반대로 역할 저장 항목이 없는 모델 C(단계 `[low, high]`)를 직전 effort `xhigh`에서 고르면 effort가 `high`로 바뀌고 안내 줄에 `이 모델의 지원에 맞춰 추론을 바꿨습니다.`가 보이며 전송값이 `high`다. 리뷰 전 필수: `go test ./cmd/theora -run '^TestConsoleInbox$' -count=1`(candidate gate의 `cmd/theora` 묶음에 포함). 변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_retro_start_test.mjs`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. deps: `console-all-projects/any-project-design-inbox`.

   brief — 왜: 알림에서 시작한 상담의 첫 답이 늘 초기 모델로 나와서, 원하는 모델·추론으로 시작하려면 대화를 새로 열어야 한다. 무엇을: retro 카드 클릭이 선택 창을 열고, `설계 시작`이 고른 모델·추론을 실어 첫 메시지를 보낸 뒤 대화로 이동한다. 어떻게: 서버는 이미 새 대화 전송의 명시 `model`을 받으므로 콘솔만 바꾼다. 창 HTML은 views.js에 두고, 강도 조각은 `V.roleEffortInner`를 다시 쓴다. 모델 변경 시 effort는 design.js `chooseModel`의 규칙(역할 저장 effort 우선·보존, 없을 때만 보정)을 그대로 따른다. console.js는 비교 만들기의 대화상자·설정 읽기·busy 틀을 따르고, 전송은 기존 `design-chat` 처리(카드 재확인·본문·첨부·출처)에 `model`만 더한다. 같은 console.js·§19를 고치는 `any-project-design-inbox` 뒤에 얹어 retro 전송의 출처 규칙을 그대로 쓴다.
