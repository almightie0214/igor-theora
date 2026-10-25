# 계약 목록 줄과 내부 exported 선언을 Maestro가 승인한다 (grant-declarations)

새 계약 테스트에 따라오는 `docs/core/TESTS.md` 한 줄과, 이 Task가 부르는 같은 저장소 안 다른 패키지의 새 exported 식별자는 Maestro가 경로를 승인한다. 새 내부 exported 식별자 추가는 공개 API 변경으로 보지 않는다. 기존 exported 식별자의 변경·삭제, 저장소 밖에서 쓰는 API, 결과·화면·비용·환경·권한·§3.2 예외·설계 밖 새 패키지는 지금처럼 사람에게 넘긴다.

## 0. 결과

사용자 요청(2026-10-25): "G-378 이 들어갔는데도 자꾸 나한테 물어보고 있어. 확인해봐." 원인 보고 뒤: "TESTS.md 계약 줄과 내부 패키지 exported 메서드를 Maestro 판단 범위로 넣는 후속 Goal 초안을 써서 Codex 리뷰까지 진행해."

관측(운영 DB, self-grant 병합 뒤 Maestro escalate 4건 전부):

- 4건 모두 Maestro 요청의 역할 계약이 self-grant 이전 문장("Never quietly broaden paths beyond case (d) or §3.5")이었다. 두 프로젝트 설정의 `project.role_contracts`·`harness_contract`가 사용자 checkout을 가리켰고 그 checkout이 self-grant 이전 브랜치였기 때문이다. 이 설정은 운영자가 2026-10-25에 지웠으며(build-keep의 운영 단계) 이 Goal의 범위가 아니다.
- 그래서 4건을 self-grant 계약(`origin/main`의 `roles/maestro/agent.md`)으로 다시 판정했다.
  - run 11619(`landing-check/check-start`): 테스트의 Windows 분기 허용 요청. DESIGN §3.2 예외라 지금 계약에서도 사람 결정이다. 바꾸지 않는다.
  - run 11641(`landing-check/look-tool`): 리뷰 지적의 원인이 `core/engine`의 대화 이벤트 복원에 있고, live 루프와 엔진 복원이 공유할 `core/agent` Conversation 메서드 하나가 필요했다. 경로는 self-grant (d)(iii)·(ii)로 승인되지만, Maestro는 새 exported 메서드를 "새 공개 API"로 읽어 사람에게 넘겼다.
  - run 11765(`pr-landing/pr-merge`): Goal 설계 §2.3의 저장소 대조를 구현하려면 `core/gitops`의 `GitHub`에 `Repository()` 읽기 메서드가 필요했다(구현자 제안 경로 `core/gitops/hosting.go`, `core/gitops/command_contract_test.go`). Task 경로 밖 기존 패키지의 새 exported 메서드이며 gate 실패·리뷰 지적의 원인 자리가 아니어서 (d)의 어느 경우에도 들지 않는다. Maestro는 "다른 패키지의 새 공개 메서드"라 넘겼다.
  - run 11865(`review-current-task/current-task`): Task가 요구한 새 최상위 테스트 `TestReviewCurrentTask`에는 DESIGN §3.3·§3.4(`TestContractList`)대로 TESTS.md `## core/engine` 절의 계약 한 줄이 반드시 따라오는데, TESTS.md가 allowed에 없었다. (d)의 어느 경우에도, §3.5에도 들지 않아 넘겼다.

결과:

- **공개 API를 정의한다.** Maestro 계약과 DESIGN §12.4가 쓰는 "public API·공개 API·공개 계약"은 저장소 밖에서 쓰는 계약(CLI 명령·플래그, HTTP 경로·요청·응답, 설정 키, 저장 파일·DB 형식, 저장소 밖 소비자가 import하는 라이브러리 API)과 기존 exported 식별자의 시그니처·동작 변경·삭제다. 같은 저장소의 다른 패키지만 쓸 새 exported 식별자를 더하는 것은 공개 API 변경이 아니다. 이 정의는 (ii)·(iii)·(iv) 어느 경로로 승인했든 변경 내용에 똑같이 적용된다: 경로 승인은 경로만 승인하고, 공개 API 변경이 들면 escalate한다.
- **(d)(iv) 다른 패키지의 새 exported 선언.** 이 Task의 spec·Goal 설계가 정한 변경, 또는 (iii)의 원인 수정이 같은 저장소의 다른 기존 패키지에 새 exported 식별자(함수·메서드·타입·필드·상수) 하나 이상을 필요로 하면, 그 식별자를 둘 기존 production 파일과 그 패키지의 기존 테스트 파일을 승인한다. 새 패키지·디렉터리는 지금처럼 escalate한다. 기존 식별자의 변경·삭제는 위 정의대로 공개 API 변경이라 이 경우가 아니다.
- **(d)(v) 계약 목록 줄.** 이 Task가 DESIGN §3.3의 최상위 계약 테스트를 더하거나 spec이 요구한 개명·삭제를 하면 `docs/core/TESTS.md`를 승인한다. Task는 그 테스트 패키지 절의 해당 계약 줄만 고친다. 계약을 새로 둘지 기존 표에 넣을지는 지금처럼 §3.3과 리뷰가 판단한다.
- 두 경우도 (a)·(i)–(iii)과 같이 경로만 승인하고, `update_goal`로 allowed·touches에 더한 뒤 answer 첫 줄에 경로와 근거(필요한 식별자와 그것을 부르는 설계 절·원인 위치, 또는 더할 계약 이름)를 쓴다. 기록은 DESIGN §3.5-5를 따른다.

확인:

- 리뷰 전 필수: `go test ./core/agent -run '^TestRoleFiles$' -count=1`. 설계자가 origin/main aee8aa34에서 exit 0을 확인했다. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영자): 엔진이 Task 병합 뒤의 역할 계약을 읽는지(Maestro 요청에 새 (iv)·(v) 문장이 있는지) DB에서 확인한 뒤, 넘김 10건에서 TESTS.md 계약 줄과 내부 exported 식별자 요청이 사람 넘김으로 오지 않고 Maestro answer 첫 줄에 경로와 근거가 있는지 본다.

## 1. 부족한 것

- `roles/maestro/agent.md`는 사람 결정 목록과 (d)(iii)의 조건에 "public API, CLI or HTTP contracts"를 나란히 쓰고 public API를 정의하지 않는다. Maestro는 새 내부 exported 식별자 추가도 public API로 읽었다(run 11641·11765의 escalate 이유). DESIGN §12.4 Maestro 경로 단락의 "공개 API·공개 계약"도 같다. 같은 원인(정의 없는 용어)이 이 두 자리에 있으므로 정의는 개별 경우가 아니라 두 자리의 공통 규칙에 둔다.
- 같은 계약의 (d)는 (i) 설계 Task 단락의 경로, (ii) touches 패키지 안의 파일, (iii) 다른 기존 패키지의 원인 자리만 덮는다. Task가 정한 변경이 부르는 다른 패키지의 선언 자리와, §3.3이 기계적으로 요구하는 TESTS.md 계약 줄을 승인할 자리가 없다.
- `core/agent/contract_role_files_test.go`의 `TestRoleFiles` maestro 필수 구절은 (a)·(i)–(iii)만 고정한다.

## 2. 설계

### 2.1 Maestro 계약 (`roles/maestro/agent.md`)

- (d)(iii)의 문장은 그대로 둔다("public API"는 아래 정의를 따른다).
- (d)에 (iv)·(v)를 §0 결과의 뜻으로 더한다. 영어 문장 예시(구현자는 뜻을 지키며 다듬을 수 있다):
  - "(iv) this Task's specified change or a (iii) cause fix needs new exported identifiers (functions, methods, types, fields, constants) in an existing production file of another existing package of this repository — approve that file and existing test files in its package"
  - "(v) this Task adds a top-level contract test under DESIGN §3.3, or renames or removes one as its spec requires — approve docs/core/TESTS.md; the Task edits only those contract lines in that test package's section"
- "Cases (a) and (i)–(iii) decide the path question ..."는 "(a) and (i)–(v)"로 맞춘다. answer 첫 줄 근거 목록에 "the required identifiers and the design section or cause that calls them, or the contract names"를 더한다.
- 사람 결정 목록의 "public API" 바로 뒤(같은 단락)에 정의를 둔다. 예시: "For escalation, public API means contracts used outside this repository (CLI commands and flags, HTTP routes, requests and responses, configuration keys, stored file and database formats, and exported APIs that code outside this repository imports) and any change to the signature or behavior of an existing exported identifier, or its removal. Adding a new exported identifier used only by other packages of this repository is not a public API change. This applies to the change itself whichever case approved its path."

### 2.2 DESIGN §12.4 (`docs/core/design/12-roles.md`)

「스스로 판단하고 사람에게 넘기기」의 Maestro 경로 단락을 현재 동작과 이유로 맞춘다.

- 대상 목록에 (iv)·(v)를 더한다: 이 Task의 spec·설계 변경이나 원인 수정이 부르는 다른 기존 패키지의 새 exported 식별자 자리(기존 식별자 변경·삭제는 공개 API 변경으로 제외)와 그 패키지의 기존 테스트, 이 Task가 더하거나 spec대로 개명·삭제하는 §3.3 계약 테스트의 TESTS.md 줄.
- Maestro가 사람에게 넘길지 판단할 때의 "공개 API·공개 계약" 정의 한 문장을 둔다(§0의 정의와 같다): 저장소 밖에서 쓰는 계약과 기존 exported 식별자의 시그니처·동작 변경·삭제이며, 같은 저장소의 다른 패키지만 쓸 새 exported 식별자 추가는 아니다. 정의는 경로 승인 경우와 무관하게 변경 내용에 적용된다.
- 이유 한 문장: 새 내부 exported 선언과 계약 목록 줄은 Goal이 정한 변경에 기계적으로 따라오며 사람이 소유한 결정이 아니다. 기존 식별자 변경은 Task 밖 호출자의 동작을 바꿀 수 있어 사람에게 남긴다.

### 2.3 테스트 (`core/agent/contract_role_files_test.go`)

- `TestRoleFiles` maestro 필수 구절에 (iv)·(v)의 핵심 구절, "(a) and (i)–(v)", public API 정의의 핵심 구절(새 내부 exported 식별자는 아님, 기존 식별자 변경·삭제는 public API, 승인 경우와 무관하게 적용)을 더하고 "(a) and (i)–(iii) decide"를 "(a) and (i)–(v) decide"로 바꾼다. 옛 구절 "(a) and (i)–(iii) decide"는 금지 구절(`!`)로 둔다. 문장을 다듬으면 필수 구절도 실제 문장과 같게 맞춘다.

## 3. 하지 않는 것

- DESIGN §3.5와 implementer·reviewer 계약은 바꾸지 않는다. 구현자는 지금처럼 다른 패키지 production이나 allowed 밖 TESTS.md를 needs_input으로 묻고, 그 질문은 Maestro가 승인한다. TESTS.md 줄을 §3.5 딸린 변경으로 만들면 submit `adjacent`의 rule 값과 reviewer packet 분류를 바꾸는 엔진 변경이 필요해 이 요청보다 크다.
- §3.5-3과 implementer·reviewer 계약의 딸린 변경 제한("새 공개 API")은 그대로 두며, 그 자리에서는 새 exported 식별자도 포함한다. 묻지 않고 하는 딸린 변경으로는 exported 식별자를 더하지 않고, 그런 추가는 구현자가 묻고 Maestro가 (iv)로 경로를 승인한 뒤 계획한 변경으로 한다. 그래서 §2.1·§2.2의 정의는 "Maestro가 사람에게 넘길지 판단할 때"로 범위를 밝혀 적고, §3.5-3에는 "(새 exported 식별자 포함)"을 덧붙여 두 자리의 뜻을 문장으로 구별한다.
- DESIGN §3.2 예외(플랫폼 분기·goroutine·의존성)와 설계에 없는 새 패키지·디렉터리는 계속 사람에게 넘긴다(run 11619는 그대로 사람 결정이다).
- 엔진이 Maestro 승인을 기계적으로 검증하는 장치를 더하지 않는다.

## 4. Task

### maestro-declarations

제목: 계약 목록 줄과 다른 패키지의 새 exported 선언 경로를 Maestro가 승인하게 한다.

§2.1–§2.3과 §3의 §3.5-3 한 구절을 구현한다. 읽을 DESIGN 절: §3.3, §3.5, §12.1, §12.4. 리뷰 전 필수 검사: `go test ./core/agent -run '^TestRoleFiles$' -count=1`. 전체 검사는 gate가 한다.

허용 경로: `roles/maestro/agent.md`, `docs/core/design/12-roles.md`, `docs/core/design/03-budgets.md`, `core/agent/contract_role_files_test.go`, `docs/core/TESTS.md`.
