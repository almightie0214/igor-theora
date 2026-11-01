# Theora 규칙을 다시 넣고 금지 어휘 검사를 지운다 (repo-rules)

Theora 저장소에서 도는 구현자·검토자·설계자 run이 저장소 규칙(roles/<role>/theora.md)과 runtime packet을 다시 받는다. 효과 없이 비용만 드는 금지 어휘 검사와 그 규칙 문장은 지운다.

## 0. 결과

사용자는 2026-11-01 DeepSeek 구현자의 두 Task가 1라운드 gate에서 같은 이유(`t.Helper()`가 금지 식별자에 걸림)로 실패한 원인 조사를 요청했다. 진단 결과 금지 목록은 원래 구현자에게 전달되고 있었다. 저장소 판정 표식 문서가 지워지면서 전달이 끊겼다(§1-1). 사용자는 금지 어휘 검사 자체도 통째로 지우기로 결정하고 초안에 넣으라고 했다(사용자 원문: "초안에 넣기"). 이 문서는 미등록 Goal 초안이다. 등록은 독립 설계 검토 PASS와 사람의 등록 요청 뒤에 한다.

사용자 결정:

- 금지 어휘 검사(DESIGN §3의 recover…common 목록, 대소문자 무시 부분 일치)는 범위를 좁히지 않고 통째로 지운다. 호환 코드 없음과 잡동사니 패키지 금지는 AGENTS.md·code-structure-policy의 원칙으로 남기고 리뷰가 판정한다.

완료 후 관찰 가능한 결과:

1. Theora 저장소 판정은 통합 head `go.mod`의 module이 Theora 모듈인지로 정한다. 문서 파일이 있는지는 보지 않는다. 판정이 참이면 implementer·reviewer·designer run의 instructions에 `# Theora repository rules`가 들어가고, implementer·reviewer packet에 Engine revision 절이 들어간다.
2. `core/policy`에는 금지 어휘 검사가 없다. 역할 계약·DESIGN·구조 정책·위키·운영 브리프에는 금지 어휘 목록, `t.Helper` 금지, 그 목록을 피하는 명명 지시가 없다.
3. 다른 policy 검사(import 방향, 직접 의존, OS 전용 테스트, 시계 직접 호출, os/exec 허용 파일, git 실행 위치)와 구조 하드 상한은 그대로다.

검증 담당:

- 리뷰 전: 각 Task checks와 gate(전체 검사는 gate가 한다), 독립 리뷰.
- 착륙 뒤 운영 관찰(사람 또는 운영 세션): 엔진 재빌드·재시작 뒤 첫 Theora implementer run의 model_request Instructions에 `# Theora repository rules`가 있는지 확인하고 `.theora/evidence/repo-rules/`에 남긴다.

## 1. 부족한 것

1-1. `cmd/theora/line_budget.go`의 `attachLineBudget`은 통합 head 트리에 `docs/core/REVIEW-PROTOCOL.md`가 있을 때만 `deps.TheoraRules`와 `deps.MeasureLines`를 켠다. 그 문서는 2026-11-01 05:49 KST 커밋 03c36a533에서 reviewer 계약에 합쳐지며 지워졌다. 그 뒤 판정이 조용히 거짓이 됐다. 그래서 `core/agent/skills.go`의 `addTheoraRules`가 theora.md를 붙이지 않고, `core/engine/runtime_packet.go`의 `runtimePacket`이 빈 문자열을 낸다. retro의 줄 수 측정도 빠진다.

근거(운영 DB 읽기 전용 조회): 2026-10-31 07:37Z run 18181까지 implementer 첫 요청 Instructions에는 이 절이 있었다. 2026-10-31 21:08Z run 18196부터는 모델과 상관없이 모두 없다. run 18268과 18401의 gate 원문은 각각 `core/gitops/contract_wiki_test.go: forbidden identifier Helper`, `core/store/usage_test.go: forbidden identifier Helper`다.

1-2. `cmd/theora/engine_host_contract_test.go`의 `hostRulesMarker`는 가짜 트리에 표식 파일을 직접 넣는다. 그래서 실제 저장소에서 표식이 사라져도 통과한다. 판정 근거가 지워질 수 있는 문서 이름이라는 가정이 원인이다.

1-3. Theora 모듈 판정은 이미 `core/config/go_build.go`에 있다(`goModuleRoot`가 `goModuleName(data) == goModule`로 비교). 같은 판정을 새 상수나 새 파서로 다시 만들지 않는다.

1-4. 금지 어휘 검사 `core/policy/source_contract_test.go`의 `checkIdentifiers`는 저장소가 선언한 이름만 보지 않고 모든 `ast.Ident`를 검사한다. 그래서 표준 라이브러리 `t.Helper`가 걸린다. 국소 예외로 `builtinReference`·`packageDeclares`(builtin recover)와 theora.md의 "t.Helper 금지" 문장이 붙었다. 목적은 호환·전환 코드 방지였다. 그러나 오늘 정리 Goal들이 지운 호환 코드(`task_inputs_active`·`attempt_choices_active`, Store Open 이관, `ensureNoticeSchema`)는 금지 단어를 피한 이름으로 들어왔고, 그것을 잡은 것은 리뷰였다. 비용은 돌려 지은 이름, 설계·리뷰의 이름 검사, gate 라운드 낭비다.

## 2. Task

### 1. `rules-module-marker` — 저장소 규칙 판정을 go.mod 모듈로 한다

규모: production 약 20줄. 읽기: 이 설계 §0~§1, DESIGN §3.

`core/config/go_build.go`에 go.mod 내용이 Theora 모듈인지 답하는 공개 함수를 하나 두고 `goModuleRoot`도 그 함수를 쓴다. cmd/theora의 판정은 통합 head에서 `Git.FileAt(ctx, head, "go.mod")`를 읽어 그 함수로 정한다. go.mod가 없으면(`gitops.ErrFileNotFound`) 거짓이고 오류가 아니다. 그 밖의 읽기 오류와 head 오류는 그대로 돌려준다. 참일 때 `deps.TheoraRules`와 `deps.MeasureLines`를 켜는 것은 지금과 같다. 규모 예산은 폐지됐으므로 `attachLineBudget`을 `attachTheoraRules`로, 파일을 `cmd/theora/theora_rules.go`로 바꾼다. `REVIEW-PROTOCOL` 문자열은 저장소 판정 코드와 `hostRulesMarker`에서 지운다. go.mod 없음은 `FileAt`이 감싼 오류이므로 `errors.Is(err, gitops.ErrFileNotFound)`로 구분한다.

테스트: `hostRulesMarker` 표를 go.mod 내용 기준으로 바꾼다. 통합 head가 Theora module이면 참, 다른 module이면 거짓, go.mod가 없으면 거짓, local head에만 Theora go.mod가 있으면 거짓, head 오류와 go.mod 읽기 오류는 전파. 기존 `MeasureLines` 도달 확인은 유지한다. 모듈 판정 함수의 사례(따옴표 module, 다른 module, module 줄 없음)는 `core/config/go_build_test.go`의 `TestGoBuildArgs`에 더한다. 이 테스트는 이미 Theora module과 다른 module의 go.mod를 준비한다. 전체 검사는 gate가 한다.

checks: `go test ./cmd/theora -run TestEngineHost -count=1`, `go test ./core/config -count=1`.

allowed: `cmd/theora/line_budget.go`, `cmd/theora/theora_rules.go`, `cmd/theora/run.go`, `cmd/theora/engine_host_contract_test.go`, `core/config/go_build.go`, `core/config/go_build_test.go`.

touches: `cmd/theora/line_budget.go`, `cmd/theora/theora_rules.go`, `cmd/theora/run.go`, `core/config/go_build.go`.

deps: 없음.

### 2. `drop-vocab-check` — 금지 어휘 검사와 규칙 문장을 지운다

규모: production 0줄(테스트·문서 삭제). 읽기: 이 설계 §0·§1-4, DESIGN §3.

- `core/policy/source_contract_test.go`에서 `checkPolicyForbiddenIdentifiers`(표 사례 포함), `forbiddenName`, `checkIdentifiers`, `builtinReference`, `packageDeclares`를 지운다. 그 결과 쓰이지 않는 import도 지운다. `core/policy/contracts_test.go`의 검사 목록에서 `PolicyForbiddenIdentifiers` 등록을 지운다.
- `roles/implementer/theora.md`: 금지 목록·t.Helper·reset/parent 명명 지시 항목, 첫 문단의 "identifier restrictions", 마지막 문단 "The policy tests in core/policy cover the identifier and import rules"의 "identifier and"를 지운다.
- `roles/designer/theora.md`: 금지 목록·t.Helper·이름 검사 문단을 지운다. `roles/designer/agent.md`: "forbidden vocabulary"를 지운다.
- `roles/reviewer/agent.md`: Task 점검 목록의 "test names free of forbidden identifiers"를 지우고, 다른 프로젝트 문단을 "Do not apply Theora's DESIGN to it."로 줄인다. `roles/reviewer/theora.md`: "identifier restrictions"와 괄호 안 "forbidden identifiers;"를 지운다. 구조 상한 문장은 남긴다.
- `roles/implementer/skills/gate-failure.md`: `TestPolicyForbiddenIdentifiers` 대응 항목을 지운다.
- `docs/core/DESIGN.md` §3: 금지 어휘 항목을 지우고, `core/policy` 기계 검사 목록에서 "금지 어휘"를 뺀다.
- `docs/code-structure-policy.md`: 금지 어휘 문장을 지운다. 잡동사니 package 금지 문장은 남긴다.
- `docs/wiki/gate-and-quality-rules.md`: 금지 어휘 문장을 지운다.
- `docs/core/OPERATOR-BRIEF.md` §2 "이름과 테스트": "금지어 없는 식별자와"를 지우고 구조 하드 상한만 남긴다.

위 목록은 확인된 위치다. allowed 파일 안에서 금지 어휘나 식별자 검사를 가리키는 다른 문장을 찾으면 그것도 지운다. 문서·소스 글자 단언 테스트는 만들지 않는다. 남은 문장이 없는지는 리뷰가 위 파일에서 확인한다. 전체 검사는 gate가 한다.

checks: `go test ./core/policy -count=1`.

allowed: `core/policy/source_contract_test.go`, `core/policy/contracts_test.go`, `roles/implementer/theora.md`, `roles/implementer/skills/gate-failure.md`, `roles/designer/theora.md`, `roles/designer/agent.md`, `roles/reviewer/agent.md`, `roles/reviewer/theora.md`, `docs/core/DESIGN.md`, `docs/code-structure-policy.md`, `docs/wiki/gate-and-quality-rules.md`, `docs/core/OPERATOR-BRIEF.md`.

touches: `core/policy/source_contract_test.go`, `core/policy/contracts_test.go`, `roles/implementer/theora.md`, `roles/implementer/skills/gate-failure.md`, `roles/designer/theora.md`, `roles/designer/agent.md`, `roles/reviewer/agent.md`, `roles/reviewer/theora.md`, `docs/core/DESIGN.md`.

deps: 없음. Task 1과 파일이 겹치지 않는다. 두 Task는 서로의 결과를 소비하지 않는다. Task 1이 먼저 착륙하면 지워지기 전의 theora.md가 잠시 다시 들어가지만, 그 판본도 지금 gate와 일치하므로 해가 없다.

## 3. 제외

- 다른 policy 검사와 구조 하드 상한 변경.
- 운영 DB의 lesson·finding 문장 정리.
- `core/engine`의 별도 go.mod module 파서(`gateModule`) 통합. 후속 후보로만 남긴다.
- `core/engine/design_review.go` `designReviewPacket`과 그 테스트에 남은 `REVIEW-PROTOCOL 0절` 문구 정리. 후속 후보로만 남긴다.
