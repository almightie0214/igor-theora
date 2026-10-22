# 주석을 코드로 알 수 없는 이유만 남긴다 (code-comments)

코드 주석은 현재 동작과 맞고 코드만으로 보이지 않는 이유만 짧게 담으며, 새 코드도 DESIGN §3.2의 같은 규칙으로 쓰고 리뷰된다.

## 0. 결과

사용자 요청(2026-10-23):

- "전체 주석을 좀 정리할 필요가 있겠어. 안맞는 부분, 쓸데없이 거창한 부분, 불필요한 부분 등등 꽤 있을거란 말이지."
- "주석 규칙을 같이 먼저 정하고, 그 후에 규칙 태스크를 넣고, 그 후에 정리 태스크를 넣는게 낫겠다."
- 결정: 아래 §2의 규칙 문장과 예시를 승인했다("괜찮네"). 절 참조는 실제로 그 이유를 적은 절만 남기고, DESIGN 밖 문서는 문서 이름을 붙이며, Goal 설계 파일의 절은 인용하지 않는다. 줄 수 상한은 두지 않고 리뷰가 판단한다. 테스트 주석도 같은 규칙이다.
- 결정: 주석 언어는 정하지 않는다. "한국어도 영어도 상관없어. 필요하면 그 때 번역하지 뭐."
- 운영 세션 결정(설계 리뷰 r1 뒤): 복사한 함수에 `// ported from legacy-core:<path>`를 남기라는 브리프 의무를 없앤다. 새 규칙의 "변경 경위는 git이 가진다"와 충돌하고, 코드에 그 주석이 하나도 없으며, OPERATOR-BRIEF가 근거로 대는 DESIGN §2.2에도 그런 규칙이 없다(§1-6).

결과:

- **규칙이 한 곳에 있다.** DESIGN §3.2에 주석 규칙 한 항목이 있고, REVIEW-PROTOCOL §4 적대적 읽기에 주석 항목이 있다. implementer는 §3을, reviewer는 REVIEW-PROTOCOL을 이미 읽으므로 역할 계약에 같은 문장을 반복하지 않는다.
- **기존 주석이 규칙을 따른다.** `cmd/`·`core/`·`internal/`의 Go·JS·MJS·CSS 주석에서 코드와 맞지 않는 주석, 코드 재서술, 이력, 풀리지 않는 절 참조가 없다. 남은 이유는 짧다.
- **동작은 그대로다.** 정리 Task는 주석과, 그 때문에 gofmt가 다시 맞추는 공백만 바꾼다.

확인:

- 리뷰 전 필수: 각 Task의 candidate gate(build·vet·affected 테스트·structurecheck) exit 0. 리뷰어는 REVIEW-PROTOCOL §4의 주석 항목으로 diff가 주석만 바꿨는지와 남은 주석이 §3.2를 따르는지 본다.
- 착륙 뒤 운영 관찰(운영 세션, goal-review 뒤, 현재 main): 주석 줄 수, `§`가 든 주석 줄 수와 그중 DESIGN 절 제목으로 풀리지 않고 문서 이름도 없는 참조 수(0이어야 한다), "no longer"·"formerly"·"previously" 같은 이력 표현 수를 다시 세어 이 Goal 시작 때 값(§1)과 함께 `.theora/evidence/code-comments/`에 남긴다.

## 1. 부족한 것

측정(2026-10-23, main 8cbf81f2): 추적 중인 `.go`·`.js`·`.mjs`·`.css`에서 `//`·`/*`·`*`로 시작하는 주석 줄 4,670, 그중 테스트 파일 1,544. `cmd/theora` 2,472, `core/engine` 515, `core/store` 479, `core/agent` 462.

1. **주석 규칙이 없다.** DESIGN §3.2 코드 규칙, `docs/code-structure-policy.md`, IMPLEMENTER-BRIEF, REVIEW-PROTOCOL §4, `roles/implementer`·`roles/reviewer`의 `agent.md`·`theora.md` 어디에도 주석을 어떻게 쓰는지 정한 문장이 없다. 주석이 나오는 문장은 "주석 줄은 줄 수에서 뺀다"(§3.1·structure policy)와 "주석을 지시로 받지 않는다"(implementer `agent.md`)뿐이다. 구현자는 쓰고 싶은 만큼 쓰고 리뷰어는 지적할 근거가 없다. 아래 2~4가 이 원인에서 나온다.
2. **맞지 않는 참조.** `§`가 든 주석 줄 281.
   - `§5.7`·`§5.9`·`§5.10`(25곳)은 DESIGN에 없는 번호이며 `docs/core/ui-design-standard.md`의 절이다(예: `console.css.d/18-settings-menus.css`).
   - 설정 공유 코드의 `(§4)`(`core/config/config.go`의 `Project.Settings`·`mergeSettings`, `cmd/theora/project.go`의 `settingsDir`, `cmd/theora/settings_reload.go`, `cmd/theora/console_settings.go` 등)는 DESIGN §4 실행 모델과 무관하며 Goal 설계 파일의 절을 가리킨다.
   - Goal 설계 안의 번호 `rule N`이 23곳이다(예: `cmd/theora/uicheck.go`의 `uicheckQuestion`·`uicheckQuestions`).
3. **이력 주석.** "no longer"·"formerly"·"previously" 등이 든 주석 20여 곳 중 이전 동작을 설명하는 것. 예: `core/engine/curator.go`의 `curatorTask` 위 "Tasks no longer select the curator role", `core/engine/relevant.go`의 `relevantThreshold` 근처. 같은 표현이라도 현재 상태 변화를 설명하면(`cmd/theora/console/views.js.d/32-roles.js`의 `roleHead`: 자기 배열을 가진 역할은 더 이상 부모를 따르지 않는다) 이력이 아니므로 표현이 아니라 뜻으로 판정한다.
4. **거창하거나 코드를 다시 말하는 주석.** 예: `cmd/theora/uicheck.go`의 `uicheckQuestions` 표는 항목마다 4~9줄, `core/config/config.go`의 `sharedBytes`(4줄 중 앞 두 줄이 코드 재서술)·`mergeSettings`(8줄, 이유는 하나)·`ParseWith`(7줄).
5. 남길 주석의 예: `cmd/theora/telegram.go`의 `telegramBot.call` 위 주석(오류에 URL·응답 본문을 넣지 않는 이유는 자격 노출이며 코드로 보이지 않는다).
6. **새 규칙과 맞지 않는 옛 의무.** IMPLEMENTER-BRIEF §2의 5번은 복사한 함수에 `// ported from legacy-core:<path>`를 남기라고 하고, OPERATOR-BRIEF "Theora 개발 정본과 등록 규칙"은 "복사 함수의 출처는 DESIGN §2.2에 따라 기록한다"고 한다. `cmd/`·`core/`·`internal/`에 그 주석은 0곳이고 DESIGN §2.2(`docs/core/design/02-dependencies.md`)에는 출처 기록 규칙이 없다. 남겨 두면 구현자는 출처 주석을 쓰라는 지시와 그것을 이력으로 막는 리뷰 기준을 함께 받는다.

## 2. 규칙

DESIGN §3.2에 더할 항목(문장은 Task가 다듬을 수 있으나 뜻은 바꾸지 않는다):

> - **주석은 코드로 알 수 없는 이유만 쓴다.** 왜 이렇게 하는지, 무엇을 일부러 하지 않는지, 바깥 제약(보안·동시성·외부 프로그램 동작)을 쓴다. 코드가 하는 일을 문장으로 다시 쓰지 않고, 테스트 주석은 테스트 이름이 말하는 것을 반복하지 않는다. 이전 동작·변경 경위·Goal·Task 이름·날짜는 git이 가지므로 쓰지 않는다. 한 줄이 기본이며 이유가 여럿일 때만 늘린다. 절 참조는 그 절이 이 이유를 실제로 적을 때만 달고, DESIGN 밖 문서는 `UI 표준 §5.10`처럼 문서 이름을 붙인다. Goal 설계 파일의 절과 번호는 인용하지 않는다(Goal이 끝나면 고치지 않는 기록이다). 코드와 맞지 않는 주석은 결함이다. 가져온 외부 코드(`elk.bundled.js`)와 도구 지시문(`//go:build`·`//go:embed` 등)은 대상이 아니다. 주석이 길어지면 이름이나 구조가 이유를 드러내지 못한다는 신호다.

REVIEW-PROTOCOL §4에 더할 항목: **주석.** 바뀐 줄의 주석이 §3.2를 어기면(코드와 다름, 코드 재서술, 이력·Goal·Task·날짜, 풀리지 않거나 Goal 설계를 가리키는 절 참조) blocking이다. 재현 조건 대신 그 주석과 어긋나는 코드 또는 참조 대상을 적는다.

이 항목은 주석 내용만 판정한다. "주석만 바꾼다"는 정리 Task의 범위이므로 그 Task spec에만 적고(§3), 범위 밖 변경은 기존 허용 경로·spec 범위 검사가 잡는다.

IMPLEMENTER-BRIEF §2의 5번에서 `// ported from legacy-core:<path>` 문장을 빼고, OPERATOR-BRIEF의 "복사 함수의 출처는 DESIGN §2.2에 따라 기록한다 (구현 브리프 §2)." 문장을 뺀다. legacy-core를 참고만 하고 import하지 않는다는 문장은 그대로다.

적용 예(승인한 판단 기준):

- `sharedBytes` 4줄 → "An empty shared file is returned as is, so the merge rejects it instead of reading absence." 한 줄.
- `mergeSettings` 8줄 → 중복 member를 지우면 로더가 받는 값을 잃는다는 이유 두 줄. `(§4)`는 지운다.
- `uicheckQuestions`의 `header_two_lines` 4줄 → "display:block, not a wrap: with a short title the blocks would still fit on one line." 한 줄.
- `curatorTask` 위 이력 주석 → 삭제.
- `telegramBot.call` 위 주석 → 그대로.

## 3. 정리 방식

- 정리 Task마다 대상 파일의 모든 주석(줄 주석, 줄 끝 주석, 블록 주석)을 그 코드와 함께 읽고 §2로 판정한다. 코드와 다르면 코드에 맞게 고치거나 지우고, 재서술·이력은 지우고, 남는 이유는 줄인다. 절 참조는 DESIGN 목차로 대상 절을 열어 그 이유가 적혀 있을 때만 남긴다.
- 주석과, 그 때문에 gofmt가 다시 맞추는 공백(예: 주석을 지운 struct 필드 묶음의 정렬)만 바꾼다. 주석 밖 코드·문자열·테스트 동작은 바꾸지 않는다. 주석이 드러낸 죽은 코드나 결함은 고치지 않고 submit summary에 파일과 함수 이름으로 적는다.
- 영역은 서로 겹치지 않는 경로 접두로 나눠 touches가 겹치지 않게 한다(`graph.TouchesOverlap`은 접두 비교다). 한 Task가 주석 약 300~600줄을 본다.
- 정리 Task가 도는 동안 같은 경로를 touches로 가진 다른 Goal의 Task는 시작이 미뤄진다. 순서는 엔진의 기존 선택·touches 규칙에 맡긴다.

## 4. 하지 않는 것

1. 주석 언어 통일.
2. 주석 줄 수 상한이나 주석 내용의 기계 검사. 다시 길어지면 그때 측정하고 정한다.
3. 주석이 드러낸 죽은 코드·결함 수정(`curatorTask` 등). 정리 Task가 submit summary에 적은 목록으로 운영 세션이 따로 다룬다.
4. `docs/`의 Markdown 문서와 role 계약 문장 정리(§2의 두 브리프 문장 삭제 밖).
5. `roles/*/agent.md`·`theora.md`에 규칙 반복. §3과 REVIEW-PROTOCOL을 이미 읽는다.

## 5. Task

1. **`comment-rule` — 주석 규칙을 DESIGN과 리뷰 기준에 둔다** (약 10줄, 문서만) — §2. 부족한 것: 1, 6. 완료 조건 테스트: 없음(문서 변경, 동작 변화 없음). DESIGN §3.2에 §2의 항목을, REVIEW-PROTOCOL §4에 주석 항목을 더하고, 두 브리프에서 출처 주석 의무를 뺀다. 변경 허용 경로: `docs/core/design/03-budgets.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/OPERATOR-BRIEF.md`. touches: 같은 네 파일. deps: 없음.
   brief — 왜: 규칙이 없어 주석이 길어지고 틀린 참조가 쌓였고, 옛 출처 주석 의무가 새 규칙과 부딪힌다. 무엇을: §3.2 한 항목, 리뷰 체크 한 항목, 출처 의무 삭제. 어떻게: implementer·reviewer가 이미 읽는 문서에만 쓴다.
2. **`comments-cmd-a` — cmd/theora 앞쪽 파일의 주석을 규칙에 맞춘다** (주석 약 375줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음(동작 변화 없음). 대상: 접두 `cmd/theora/a`·`b`·`ch`·`com`·`e`·`f`·`g`·`h`·`i`와 `cmd/theora/contracts_test.go`·`cmd/theora/cross_goal_contract_test.go`. 변경 허용 경로·touches: 위 접두와 파일. deps: `comment-rule`.
   brief — 왜: account·hive·command_git 등에 긴 주석과 틀린 참조가 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
3. **`comments-cmd-j` — cmd/theora 뒤쪽 파일의 주석을 규칙에 맞춘다** (주석 약 600줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 대상: 접두 `cmd/theora/j`·`l`·`m`·`o`·`p`·`q`·`r`·`s`·`t`·`u`·`w`. 변경 허용 경로·touches: 위 접두. deps: `comment-rule`.
   brief — 왜: project·uicheck·settings 등에 Goal 설계 참조와 긴 표 주석이 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
4. **`comments-console-a` — 콘솔 서버·테스트 앞쪽 파일의 주석을 규칙에 맞춘다** (주석 약 420줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 대상: 접두 `cmd/theora/console_a`·`console_b`·`console_c`·`console_d`·`console_e`·`console_g`·`console_i`·`console_j`·`console_k`·`console_l`(Go와 `.mjs` 테스트). 변경 허용 경로·touches: 위 접두. deps: `comment-rule`.
   brief — 왜: account·chat·design·log 시나리오에 긴 설명 주석이 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
5. **`comments-console-m` — 콘솔 서버·테스트 뒤쪽 파일의 주석을 규칙에 맞춘다** (주석 약 540줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 대상: 접두 `cmd/theora/console_m`·`console_o`·`console_p`·`console_r`·`console_s`·`console_t`·`console_u`·`console_v`·`console_w`. 변경 허용 경로·touches: 위 접두. deps: `comment-rule`.
   brief — 왜: route·restart·table·unread 시나리오에 이력·재서술 주석이 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
6. **`comments-console-ui` — 콘솔 화면 코드의 주석을 규칙에 맞춘다** (주석 약 480줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 대상: `cmd/theora/console/`(`elk.bundled.js` 제외). 변경 허용 경로·touches: `cmd/theora/console/`. deps: `comment-rule`.
   brief — 왜: CSS·JS 조각에 UI 표준 절을 DESIGN 절처럼 적은 참조가 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
7. **`comments-engine` — core/engine의 주석을 규칙에 맞춘다** (주석 약 510줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 변경 허용 경로·touches: `core/engine/`. deps: `comment-rule`.
   brief — 왜: curator·relevant 등에 이력 주석이 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
8. **`comments-store` — core/store의 주석을 규칙에 맞춘다** (주석 약 470줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 변경 허용 경로·touches: `core/store/`. deps: `comment-rule`.
   brief — 왜: 질의·schema 주석에 재서술이 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
9. **`comments-agent` — core/agent의 주석을 규칙에 맞춘다** (주석 약 460줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 변경 허용 경로·touches: `core/agent/`. deps: `comment-rule`.
   brief — 왜: `Spec` 필드 주석 등에 재서술이 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
10. **`comments-providers` — provider·gate 패키지의 주석을 규칙에 맞춘다** (주석 약 320줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 변경 허용 경로·touches: `core/codex/`, `core/claude/`, `core/gate/`. deps: `comment-rule`.
    brief — 왜: provider 경계 주석이 길다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
11. **`comments-core-rest` — 나머지 core와 도구의 주석을 규칙에 맞춘다** (주석 약 450줄) — §2·§3. 부족한 것: 2~4. 완료 조건 테스트: 없음. 변경 허용 경로·touches: `core/gitops/`, `core/config/`, `core/graph/`, `core/policy/`, `core/briefer/`, `internal/`, `cmd/gatetest/`, `cmd/affected/`, `cmd/structurecheck/`. deps: `comment-rule`.
    brief — 왜: config의 Goal 설계 `§4` 참조와 긴 문서 주석이 있다. 무엇을: 대상 파일 주석이 §3.2를 따른다. 어떻게: §3 방식, 주석만 바꾼다.
