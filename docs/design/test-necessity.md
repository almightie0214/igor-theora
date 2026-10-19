# 테스트 줄 수 상한을 없애고 필요한 테스트만 들이는 기준을 엄격히 한다 (test-necessity)

## 0. 결과

**사용자 결정 (2026-10-19).** "상한을 없애고, 꼭 필요한 테스트인지에 대한 기준을 더 엄격하게 가져가는게 좋겠어. 최근에 테스트 정리하면서 세운 기준과 원칙을 확인하고 적용했으면 좋겠네." 앞선 대화: 판단 기준은 줄 수가 아니라 "꼭 필요한 테스트인가"다. 상한은 사람에게 묻는 일이 아니다.

**관측 (설계 세션, 2026-10-19, main 509a18f0).**
- G-215 test-contract가 끝난 뒤 같은 날 `core/policy/tests_test.go`의 상한이 일곱 번 올랐다(f003d7c5, 99f9e7d0, e502d344, 46763ae4, 6e5c37f9, c25c0e7d, a2e43405). 97bf906e의 제목은 "상담 제거와 보일 모델 계약의 테스트 상한 충돌을 해결한다"이다. T-668 assistant-profile-server는 사진 경로처럼 필요한 테스트를 넣다가 `cmd/theora: 10321 test token lines > 10215`로 막혀 사람에게 질문이 왔다. 상한은 패키지 합계라서 그 숫자를 넘긴 Task가 막히며, 테스트가 필요한지는 판단하지 않는다.
- 지금 `core/**`·`cmd/**`의 최상위 `Test<X>(t *testing.T)`는 206개이고 `docs/core/TESTS.md`의 패키지별 계약도 206개이며, 이름이 패키지마다 정확히 1:1로 맞는다(설계 세션이 Go 선언과 TESTS.md를 대조해 측정).
- `MeasureTests`(`core/policy/tests.go`)는 상한 검사 테스트에서만 부른다.

**최근 테스트 정리에서 세운 기준 (출처).**
- 계약 하나에 테스트 하나: 계약은 한 문장, DESIGN 절 번호가 있는 외부 관찰 약속이다. 실패 입력도 계약이다. 구현 분기(오류 문구·필드 유무·내부 전이 순서·같은 경로의 다른 입력)는 계약이 아니다. 입력 변형은 표 한 줄이다 — G-215 test-contract §2.
- 세 층과 프로세스 예외: 순수 로직 표 테스트, 가짜 Git·실행기·provider의 엔진·명령 계약, 다섯 파일만 실제 실행. sleep·polling 대신 신호 동기화 — G-215, DESIGN §3.3.
- 같은 동작을 같은 방식으로 두 번 확인하지 않는다(최상위 테스트 재호출 `t.Run("…", TestX)`, 같은 helper 같은 인자, 다른 테스트에 다 들어 있는 단언). 지워진 흐름의 부재만 확인하는 테스트와 테스트에서만 부르는 production 코드는 없앤다 — G-203 test-prune.
- 콘솔 소스·자산 글자 단언 대신 실제 모듈을 실행해 동작을 본다. 글자 검사는 금지·보안 확인만 — G-210 console-behavior-checks.
- UI 모양(색·px·배치·폭·글꼴·뷰포트 매트릭스·스타일 sweep)과 측정 근거 없는 시간 제한은 gate 테스트로 두지 않는다. 동작만 본다 — 사용자 2026-10-17, G-209 console-read-scope.
- 비용은 throttle이 아니라 테스트를 고쳐서 줄인다 — 사용자 2026-10-11.
- 줄 수와 상관없이 늘 더 적은 코드, 있는 것 재사용, 필요한 것만 — G-199 lean-code-rule.

**결과.**
1. 테스트 줄 수 상한이 없다. `core/policy/tests_test.go`에 패키지별·합계 상한 표와 "테스트 줄 ≤ 제품 줄" 검사가 없고, `MeasureTests`와 그 테스트도 없다. `os/exec` 허용 다섯 파일 검사(`TestExecAllowedFiles`)는 그대로다.
2. 기계 검사는 줄 수 대신 계약 목록 대응을 본다: `core/**`·`cmd/**`의 각 디렉터리에서 최상위 `Test<X>(t *testing.T)`(`TestMain` 제외) 이름 집합과 TESTS.md의 그 디렉터리 절(`## <dir>`, `## 계약이 아닌 것` 앞)의 `- <X> — …` 항목 집합이 같다. 목록에 없는 테스트, 테스트 없는 계약, 다른 디렉터리 절에 적힌 계약은 실패다. 새 테스트는 반드시 TESTS.md 한 줄과 함께 diff에 나타나 리뷰가 필요성을 판단한다.
3. DESIGN §3.3의 Ratchet 단락이 아래 **필요한 테스트** 기준으로 바뀐다(정본은 §3.3 한 곳, 다른 문서는 가리키기만 한다). 리뷰는 diff에 더해진 테스트 함수·TESTS.md 계약 줄·표 줄 하나하나를 이 기준으로 보고, 어긋난 것은 기준을 짚어 blocking으로 낸다.
   > **필요한 테스트.** 테스트·표 줄은 다음을 모두 만족할 때만 둔다. (1) 계약의 약속을 지킨다: DESIGN 절 번호가 있는 외부 관찰 약속 한 문장이며 실패 입력도 약속이다. (2) 그 약속이 깨지면 실패한다: 요구 동작을 빼거나 바꾼 구현에서 이 단언이 실패해야 한다. (3) 중복이 아니다: 같은 동작을 같은 층에서 이미 보는 테스트·표 줄이 없다. 새 입력은 다른 결과·경계·실패를 내는 경우에만 기존 계약의 표에 한 줄로 더하고, 같은 분기를 다른 값으로 반복하지 않는다. 새 계약은 새 외부 약속일 때만이며 기존 계약의 입력 변형이면 그 계약의 표에 넣는다.
   > 오류 문구·필드 유무·내부 전이 순서·같은 경로의 다른 입력은 지금처럼 별도 계약·별도 최상위 테스트가 아니라 해당 계약 표의 한 줄이며, 그 줄도 위 (2)(3)을 만족할 때만 둔다. 다음은 두지 않는다: 요구가 아니라 구현을 다시 적은 단언(외부에서 관찰되지 않는 내부 호출 횟수·순서·모양), 소스·자산 글자 단언(금지·보안 확인 제외), UI 모양(색·px·배치·폭·글꼴·뷰포트 매트릭스·스타일 sweep)과 측정 근거 없는 시간 제한, 지워진 흐름·기능의 부재 확인(운영 DB에 남은 옛 행 읽기는 제외), 테스트에서만 부르는 production 코드·export, 최상위 테스트 재호출과 같은 helper·같은 인자 반복, 다섯 파일 밖 실제 프로세스, sleep·polling 동기화.
   > 테스트 양은 상한으로 제한하지 않는다. 계약 목록 대응(§3.4)이 새 테스트를 diff에 드러내고 리뷰가 이 기준으로 판단한다.
4. 역할 계약이 같은 기준을 쓴다.
   - implementer: 테스트를 더하기 전에 그 패키지의 TESTS.md와 기존 테스트에서 같은 약속을 찾고, 있으면 그 표에 다른 결과를 내는 입력만 더한다. 새 계약은 새 외부 약속일 때만 TESTS.md 한 줄과 함께 더한다. submit summary에 더한 계약·표 줄마다 지키는 약속과, 그것이 없으면 실패하는 이유를 한 줄로 적는다.
   - reviewer: 더해진 테스트 함수·계약 줄·표 줄마다 DESIGN §3.3 필요한 테스트 기준을 확인하고, 어긋나면 기준을 짚어 blocking이다. 필요한 테스트가 빠진 것도 지금처럼 blocking이다.
   - designer: 완료 조건 테스트는 DESIGN §3.3 기준을 따른다. 새 외부 약속에 새 계약을 막는 문장을 쓰지 않는다.
5. 상한·ratchet을 말하는 문장이 없다: DESIGN §3.3·§3.4(8번)·§14.1, TESTS.md 규칙 절과 core/policy 항목, REVIEW-PROTOCOL 테스트 품질 항목, IMPLEMENTER-BRIEF 4번. OPERATOR-BRIEF §2에 "완료 조건 테스트는 DESIGN §3.3 필요한 테스트 기준을 따르고, 새 외부 약속의 새 계약을 막지 않는다" 한 줄이 생긴다.

**범위 밖.** 기존 206개 테스트를 새 기준으로 다시 정리하는 일(필요하면 측정 뒤 별도 Goal), `os/exec` 다섯 파일 규칙, `theora.budget.json`·§3.1 코드 줄 수 예산, 45분/60분 테스트 시간 상한, 콘솔 `.mjs` 동작 검사의 구성.

**확인 방법.** Task 완료 조건, gate exit 0, 독립 리뷰. 착륙 뒤 운영 세션이 이후 Task 리뷰 몇 건에서 필요한 테스트 기준의 지적이 나오는지, 테스트 때문에 사람에게 오는 질문이 없는지 읽어 남긴다.

## 1. 부족한 것

1. `core/policy/tests_test.go`의 `testLineCeilings`·`checkTestLines`, `contracts_test.go`의 `TestTestLineCeiling`(테스트 줄 ≤ 제품 줄 포함), `tests.go`의 `MeasureTests`가 줄 수로 Task를 막는다.
2. 최상위 테스트와 TESTS.md 계약의 1:1 대응을 기계로 확인하지 않는다.
3. 필요한 테스트 기준이 G-215·G-203·G-210·사용자 결정에 흩어져 있고 DESIGN §3.3에는 계약·세 층·ratchet만 있다. REVIEW-PROTOCOL 79행은 "계약 없는 구현 분기"만 blocking으로 본다.
4. implementer·reviewer·designer 계약과 IMPLEMENTER-BRIEF·OPERATOR-BRIEF가 새 기준을 가리키지 않거나 상한을 말한다.

## 2. Task

### necessity-rule — 테스트 줄 수 상한을 계약 목록 대응 검사와 필요한 테스트 기준으로 바꾼다

읽을 것: 이 문서 §0~2, DESIGN §3.3·§3.4·§3.5(`docs/core/design/03-budgets.md`), §14.1(`docs/core/design/14-checks.md`), `docs/core/TESTS.md` 규칙 절과 core/policy 절, `docs/core/REVIEW-PROTOCOL.md` 52·79행, docs/core/IMPLEMENTER-BRIEF.md.

구현:
- `core/policy`: `testLineCeilings`·`checkTestLines`·`MeasureTests`와 `TestTestLineCeiling`을 지운다. 같은 자리에 계약 목록 대응 검사(§0 결과 2)를 두고 TESTS.md의 `TestLineCeiling` 항목을 `ContractList — core/**·cmd/**의 디렉터리별 최상위 Test 이름과 TESTS.md 그 디렉터리 절의 계약 이름은 서로 같은 집합이다. — DESIGN §3.3·§3.4`로 바꾼다. 테스트 이름은 `TestContractList`. 파싱은 `go/parser`(함수 선언, 수신자 없음, 파라미터 `*testing.T` 하나)와 TESTS.md 줄 형식 `## <dir>`·`- <Name> — `만 쓴다. 이미 있는 측정 함수(`logicalLines` 등)는 다른 곳이 쓰면 둔다.
- DESIGN §3.3 Ratchet 단락을 §0 결과 3의 문단으로 바꾸되 `os/exec` 다섯 파일 규칙 문장은 남긴다. §3.4 8번을 계약 목록 대응 검사로 바꾼다. §14.1의 "ratchet"·"테스트 줄 상한" 표현을 고친다.
- TESTS.md 규칙 절의 상한 문장을 지우고 "테스트 필요 기준은 DESIGN §3.3, 이 목록과 최상위 Test 이름의 대응은 `TestContractList`가 검사한다"로 가리킨다. "계약이 아닌 것" 표의 core/policy 행에서 TestLineCeiling을 ContractList로 바꾼다.
- REVIEW-PROTOCOL 79행: 상한 문장을 지우고 "더해진 테스트 함수·TESTS.md 계약 줄·표 줄마다 DESIGN §3.3 필요한 테스트 기준을 확인하고 어긋나면 기준을 짚어 blocking"으로 바꾼다. 나머지 문장과 절 번호는 그대로 둔다.
- IMPLEMENTER-BRIEF 4번의 상한 문장을 §0 결과 4의 implementer 문장(한국어)으로 바꾼다. OPERATOR-BRIEF §2에 §0 결과 5의 한 줄을 더한다.
- `roles/implementer/agent.md` 21행 단락, `roles/reviewer/agent.md` 41행의 Test quality 항목 또는 47행 단락, `roles/designer/agent.md`의 완료 조건 테스트 문장 근처에 §0 결과 4를 영어로 각각 한두 문장 합친다(같은 규칙은 한 곳에, 기존 문장에 합친다). implementer·reviewer는 `agent.md`+`theora.md` 합 20,000자 이하를 지키고 base·결과 길이를 summary에 적는다.
- 생산 변경은 대부분 삭제다(`MeasureTests` 약 50줄 삭제, 검사 약 40줄 추가). 새 package·dependency·환경변수를 만들지 않는다. 전체 검사는 gate가 한다.

완료 조건:
- `TestContractList`가 실제 저장소에서 통과하고, 표 입력으로 목록에 없는 테스트, 테스트 없는 계약, 다른 디렉터리 절의 계약, `TestMain`·수신자 있는 함수·`*testing.B` 함수 무시, `## 계약이 아닌 것` 뒤 항목 무시를 확인한다.
- `git grep -nE 'testLineCeilings|checkTestLines|MeasureTests|TestLineCeiling' -- core cmd docs/core roles`가 0줄이다(설계 기록 `docs/design/`은 대상이 아니다). `TestExecAllowedFiles`는 그대로 통과한다.
- `git grep -nE '테스트 (토큰 )?줄 상한|ratchet|Ratchet' -- docs/core roles`가 0줄이다.
- `go test ./core/agent -run 'TestRoleFiles/RoleContractsLengthAndContent' -count=1`이 통과한다.

변경 허용 경로:
- `core/policy/tests_test.go`
- `core/policy/tests.go`
- `core/policy/contracts_test.go`
- `docs/core/TESTS.md`
- `docs/core/design/03-budgets.md`
- `docs/core/design/14-checks.md`
- `docs/core/REVIEW-PROTOCOL.md`
- `docs/core/IMPLEMENTER-BRIEF.md`
- `docs/core/OPERATOR-BRIEF.md`
- `roles/implementer/agent.md`
- `roles/reviewer/agent.md`
- `roles/designer/agent.md`
- `core/agent/contract_role_files_test.go`

touches: `core/policy/tests_test.go`, `core/policy/tests.go`, `core/policy/contracts_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`, `docs/core/design/14-checks.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/OPERATOR-BRIEF.md`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `roles/designer/agent.md`. deps: 없음.

brief — 왜: 줄 수 상한은 필요한 테스트도 막고 불필요한 테스트는 거르지 못한다. 무엇을: 상한을 없애고, 최상위 테스트와 TESTS.md 계약의 1:1 대응을 기계로 확인하고, 최근 정리에서 세운 "필요한 테스트" 기준을 DESIGN §3.3에 모아 구현·리뷰·설계 계약이 그것을 쓰게 한다. 어떻게: policy 검사 교체, 문서·역할 계약 문장 교체, 실제 저장소와 표 입력으로 검증.
