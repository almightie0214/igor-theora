# 원인 수정의 기존 exported 동작 변경을 Maestro가 승인한다 (cause-fix-behavior)

Maestro가 사람에게 넘길지 판단하는 "공개 API" 정의에서 "기존 exported 식별자의 동작 변경"을 뺀다. 저장소 안의 동작 변경은 식별자가 exported인지가 아니라 그 변경이 바꾸는 것(Goal 결과·저장소 밖 계약·화면·비용·환경·권한)으로 판단한다. 기존 exported 식별자의 시그니처 변경·삭제, 저장소 밖에서 쓰는 계약, §3.2 예외, 설계 밖 새 패키지는 지금처럼 사람에게 넘긴다.

## 0. 결과

사용자 요청(2026-10-25): "같은 상황이 발생하면 지금도 멈추게 돼있나?"에 대한 보고 뒤 "(iii) 원인 수정과 '기존 exported 식별자 동작 변경 = 공개 API' 문장이 충돌하는 부분을 고치는 초안을 쓰고 설계 리뷰까지 진행해줘."

관측:

- 2026-10-24~25(KST) Maestro escalate 11건 중 run 11483(`one-engine/host-core`)은 리뷰 지적의 원인이 `core/engine`의 기존 `Engine.CanSwitch`(`core/engine/rebuild.go`)에 종료 상태 검사가 없는 것이었다. 실제로 착륙한 수정도 `CanSwitch` 첫머리에 `e.stopping` 검사를 더한 것이다. 이 escalate는 self-grant 이전 계약으로 판정됐다.
- 지금 계약(`roles/maestro/agent.md`의 Decide yourself (d)(iii)와 escalate 단락, DESIGN §12.4)으로 다시 판정하면 경로는 (iii)로 승인되지만, 같은 계약의 공개 API 정의가 "any change to the signature or behavior of an existing exported identifier"를 공개 API 변경으로 두고 "This applies to the change itself whichever case approved its path"라 적어서, 기존 exported 메서드의 동작을 바꾸는 이 수정은 여전히 사람 결정이 된다.
- run 11641(`landing-check/look-tool`)도 원인이 `core/engine`의 대화 이벤트 복원에 있었다. 새 `core/agent` 메서드는 이제 (iv)로 승인되지만, 엔진 복원 수정이 기존 exported 식별자의 동작을 바꾸면 같은 정의에 걸린다.
- (iii)이 승인하는 "다른 기존 패키지의 원인 자리 수정"은 대개 그 패키지의 어떤 exported 함수의 동작을 바꾼다. 같은 패키지 안의 계획된 변경과 §3.5 딸린 변경도 exported 함수의 동작을 늘 바꾸며 사람에게 묻지 않는다. 그래서 이 정의를 글자대로 읽으면 (iii) 대부분이 다시 사람 넘김이 된다.
- grant-declarations 착륙(2026-10-25 12:28 KST) 뒤 이 정의로 판정된 escalate는 아직 없다. 위 판정은 문장 대조로 얻었다.

결과:

- **공개 API 정의.** Maestro가 사람에게 넘길지 판단할 때 공개 API·공개 계약은 저장소 밖에서 쓰는 계약(CLI 명령·플래그, HTTP 경로·요청·응답, 설정 키, 저장 파일·DB 형식, 저장소 밖 소비자가 import하는 라이브러리 API)과 기존 exported 식별자의 시그니처 변경·삭제다. 같은 저장소의 다른 패키지만 쓸 새 exported 식별자 추가와 기존 exported 식별자의 동작 변경은 공개 API 변경이 아니다.
- **동작 변경의 판단 기준.** 저장소 안의 동작 변경은 식별자가 exported인지로 가르지 않고, 그 변경이 Goal 결과·저장소 밖 계약·화면·비용·환경·권한을 바꾸는지로 판단한다. 바꾸면 경로 승인과 무관하게 escalate한다. 이 기준은 지금처럼 어떤 경우로 경로를 승인했든 변경 내용에 적용된다.
- 그래서 run 11483 같은 원인 수정은 (iii)로 경로를 승인하고 answer한다. 기존 exported 식별자의 시그니처 변경·삭제는 지금처럼 사람에게 넘긴다.

확인:

- 리뷰 전 필수: `go test ./core/agent -run '^TestRoleFiles$' -count=1`. 설계자가 origin/main 3798a869에서 exit 0을 확인했다. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영자): Maestro 요청에 새 정의 문장이 실렸는지 DB에서 확인한 뒤, 다른 패키지 원인 수정을 묻는 넘김이 Maestro answer(첫 줄에 경로와 원인 위치)로 끝나고 사람 넘김으로 오지 않는지 본다.

## 1. 부족한 것

- `roles/maestro/agent.md`의 escalate 단락 정의 문장("... and any change to the signature or behavior of an existing exported identifier, or its removal.")이 (d)(iii)의 원인 수정과 충돌한다. (iii)은 다른 패키지의 기존 production 파일 수정을 승인하지만, 정의는 그 파일의 기존 exported 식별자 동작이 바뀌면 사람 결정으로 되돌린다.
- DESIGN §12.4(`docs/core/design/12-roles.md`) Maestro 경로 단락의 같은 정의("기존 exported 식별자의 시그니처·동작 변경·삭제"), (iv)의 제외 문장("(iv)는 기존 exported 식별자의 변경·삭제를 포함하지 않는다"), 이유 문장("기존 식별자 변경은 Task 밖 호출자의 동작을 바꿀 수 있어 사람에게 남긴다")도 같은 원인이다. 동작 변경을 exported 여부로 가르는 정의가 세 자리에 있으므로 세 자리를 함께 고친다.
- `core/agent/contract_role_files_test.go`의 `TestRoleFiles` maestro 필수 구절(`maestroFileTexts`)이 옛 정의 문장을 그대로 고정한다.

## 2. 설계

### 2.1 Maestro 계약 (`roles/maestro/agent.md`)

escalate 단락의 정의를 다음 뜻으로 바꾼다. 영어 문장 예시(구현자는 뜻을 지키며 다듬을 수 있다):

- "For escalation, public API means contracts used outside this repository (CLI commands and flags, HTTP routes, requests and responses, configuration keys, stored file and database formats, and exported APIs that code outside this repository imports) and changing the signature of an existing exported identifier or removing it."
- "Adding a new exported identifier used only by other packages of this repository, or changing the behavior of an existing exported identifier, is not a public API change."
- "Judge a behavior change inside this repository by what it changes (Goal outcomes, external contracts, screens, cost, environment, authorization), not by whether the identifier is exported."
- "This applies to the change itself whichever case approved its path."는 그대로 둔다.

(d)(iii)의 조건 문장("only if the fix does not change Goal outcomes, public API, CLI or HTTP contracts, screens, cost, environment or authorization")은 그대로 둔다. "public API"가 위 정의를 따르므로 바꿀 필요가 없다.

### 2.2 DESIGN §12.4 (`docs/core/design/12-roles.md`)

「스스로 판단하고 사람에게 넘기기」의 Maestro 경로 단락을 현재 동작과 이유로 맞춘다.

- 정의 문장: "공개 API·공개 계약은 저장소 밖에서 쓰는 계약(…)과 기존 exported 식별자의 시그니처 변경·삭제이며, 같은 저장소의 다른 패키지만 쓸 새 exported 식별자 추가와 기존 exported 식별자의 동작 변경은 아니다." 뒤에 "저장소 안의 동작 변경은 식별자가 exported인지가 아니라 그 변경이 바꾸는 것(결과·저장소 밖 계약·화면·비용·환경·권한)으로 판단한다."를 둔다.
- (iv) 제외 문장은 "(iv)는 기존 exported 식별자의 시그니처 변경·삭제를 포함하지 않는다"로 맞춘다.
- 이유 문장은 다음 뜻으로 바꾼다: 기존 식별자의 시그니처 변경·삭제는 Task 밖 호출자를 함께 고치게 해 변경을 승인한 경로 밖으로 넓히므로 사람에게 남긴다. 동작 변경은 같은 패키지 작업과 원인 수정에서 늘 일어나므로 exported 여부가 아니라 바꾸는 것으로 판단한다.

### 2.3 테스트 (`core/agent/contract_role_files_test.go`)

`maestroFileTexts`의 정의 필수 구절을 §2.1의 새 문장들과 같게 바꾼다. 옛 구절 "signature or behavior of an existing exported identifier"는 금지 구절(`!`)로 둔다. 문장을 다듬으면 필수 구절도 실제 문장과 같게 맞춘다.

## 3. 하지 않는 것

- 기존 exported 식별자의 시그니처 변경·삭제는 계속 사람에게 넘긴다. 이 요청은 동작 변경과 (iii)의 충돌만 다룬다.
- DESIGN §3.5-3과 implementer·reviewer 계약의 딸린 변경 제한("새 공개 API", "새 exported 식별자 포함")은 바꾸지 않는다. 그 자리는 묻지 않고 하는 딸린 변경의 제한이고, 이 Goal은 Maestro가 사람에게 넘길지 판단하는 정의만 바꾼다.
- (d)의 경로 경우 (i)–(v)와 (iii)의 조건 문장은 바꾸지 않는다.
- DESIGN §3.2 예외와 설계에 없는 새 패키지·디렉터리는 계속 사람에게 넘긴다.
- 엔진이 Maestro 판단을 기계적으로 검증하는 장치를 더하지 않는다.

## 4. Task

### maestro-behavior

제목: 원인 수정의 기존 exported 동작 변경을 공개 API에서 뺀다.

§2.1–§2.3을 구현한다. 읽을 DESIGN 절: §3.5, §12.4. 리뷰 전 필수 검사: `go test ./core/agent -run '^TestRoleFiles$' -count=1`. 전체 검사는 gate가 한다.

허용 경로: `roles/maestro/agent.md`, `docs/core/design/12-roles.md`, `core/agent/contract_role_files_test.go`.
