# 설계 문서가 현행 동작과 근거만 담는다 (docs-current)

DESIGN을 Goal별 장(§16·§17.x)이 아니라 하위 시스템별 장으로 다시 쓴다. 각 장에는 지금 코드의 동작과 그 이유만 적고, 날짜 붙은 관측·지난 Task 문단·결정 기록·없어진 구조 서술은 지운다. 끝난 Goal의 설계 파일과 기록 파일은 보존하되 DESIGN·계약·코드가 그것을 현행 규칙의 출처로 인용하지 않게 한다. 앞으로는 동작을 바꾸는 Task가 해당 장을 같은 Task에서 고친다. 그러면 새 설계가 낡은 문장을 규칙으로 복사하지 않고, 한 동작의 현행 규칙이 한 곳에 있다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (설계 세션, main de925113 기준).**
- DESIGN(`docs/core/design/*.md`)은 약 1 MB다. §17은 Goal마다 장이 하나씩인 48개 파일이며, 장마다 "관측 (날짜)…", "Task (Goal …) 지금 등록한다", 지난 완료 조건 테스트 목록이 현행 규칙과 섞여 있다. §17.25~§17.48만 해도 1,070줄 중 약 600줄이 이력이다.
- 조사(장별 체크리스트 §4)에서 DESIGN 문장과 지금 코드가 다른 곳이 약 280건 나왔다. 예: 없는 `core/release` 패키지가 §2·§3에 남음, §7.3 tool 표의 없어진 `ok`/`nudge`, 설정 자동 저장 300 ms(코드 500 ms), Telegram `/halt`, 상세 탭 둘(코드 셋), 교훈 루트 `theora.lessons.md`(코드는 로컬 digest).
- 콘솔 테스트를 글자 단언으로 쓰게 만든 "Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정)"가 7개 장에 복사돼 규칙처럼 굳었다.
- `docs/design/`의 Goal 설계 106개 가운데 열린 Goal 것은 7개다. 81개는 DESIGN·역할 계약·브리프·코드가 정본으로 인용하거나 DESIGN에 없는 현행 규칙(약 300줄)을 담고, 18개는 순수 기록이다.
- 기록만 남은 파일: `docs/core/TASKS.md`(595줄), `docs/core/goals/*.json`(66), `docs/core/acceptance/*`(9), `docs/legacy.md`, `docs/README.md`, `docs/evaluation/*`(gate가 돌리지 않는 Python 포함).
- 엔진은 done Goal의 설계 파일을 읽지 않는다. Goal review·Maestro·issue·콘솔은 DB의 design 본문을 쓰고, 파일은 그 Goal의 Task가 남아 있을 때만 implementer·reviewer가 읽는다(`core/engine/stages.go:31-33`, `goal_review.go:106-110`).

**사용자 결정 (2026-10-17).**
- 문서에는 현행이 어떤지와 그 근거만 적는다. "그때는 그랬다"를 남기지 않는다. 기록은 git이 갖고 있으며 archive는 방해만 된다.
- 문서와 코드가 다르면 문서를 고친다(코드가 결함이면 후속 Goal).
- 현행 규칙의 정본은 DESIGN 하나이고 하위 시스템별로 다시 짠다. Goal 설계 파일(`docs/design/<goal>.md`)은 그 Goal 결정의 정본으로 done 뒤에도 파일로 남는다(AGENTS.md: 로컬 Goal 카드가 정본, issue는 사본). 다만 DESIGN·역할 계약·브리프·코드는 끝난 Goal 설계 파일을 현행 규칙의 출처로 인용하지 않고, 그 규칙을 DESIGN 본문에 적는다. 기록 파일(`docs/core/TASKS.md` 등)도 지우지 않는다. 역할 계약·브리프에 이 규칙을 넣는다. (2026-10-19 사용자: 설계서는 파일로 남긴다. 10-17 초안의 삭제 항목은 철회.)

**결과.**
1. DESIGN 장 구성이 다음과 같다(파일): §0 원칙 `00-principles.md`, §1 범위 `01-scope.md`, §2 의존·패키지 `02-dependencies.md`, §3 예산·코드 구조 `03-budgets.md`, §4 실행 `04-execution.md`, §5 저장 `05-storage.md`, §6 Gate `06-gate.md`, §7 에이전트 `07-agent.md`, §8 Provider·모델·계정 `08-providers.md`, §9 Git `09-git.md`, §10 CLI `10-cli.md`, §11 설정 `11-config.md`, §12 역할 `12-roles.md`, §13 보안 `13-security.md`, §14 확인 방법 `14-checks.md`, §15 엔진 프로세스 `15-engine.md`, §18 콘솔 `18-console.md`, §19 알림·받은편지함 `19-notify.md`, §20 설계 대화 `20-design-chat.md`. §16·§17 번호는 쓰지 않는다(옛 §16.x·§17.x 인용이 새 장을 잘못 가리키지 않게). `docs/core/DESIGN.md`는 이 목차와 지위 문단만 갖는다.
2. 각 장은 지금 코드의 동작과 그 이유만 담는다. 날짜·관측·"당시"·"지금 등록한다"·지난 완료 조건 테스트 목록·없어진 구조(Goal 브랜치, 착륙 worker, release 브랜치·흐름, babysitter, `land_gate`, Goal PR, sync Task, `core/p1`·`core/p2`)의 서술이 없다. §4 체크리스트의 어긋남이 모두 고쳐져 있다.
3. 옛 장 파일(`00-decisions.md`, `08-codex.md`, `14-acceptance.md`, `15-questions.md`, `16-phase2-first.md`, `17-*.md` 전부)이 없다. 저장소 안의 인용(Go 주석·문자열, 역할 계약, 브리프, README, AGENTS.md, 테스트, `role-contract-map.json`)은 새 장을 가리키고, 끝난 Goal 설계 파일을 규칙의 출처로 가리키지 않는다. `docs/design/*.md`와 기록 파일은 그대로 남는다.
4. 역할 계약·브리프가 "DESIGN에는 현행과 근거만, 동작을 바꾸는 Task가 같은 Task에서 그 장을 고친다, DESIGN은 Goal 설계 파일을 인용하지 않는다"를 적는다. reviewer는 DESIGN을 고치지 않은 동작 변경과 DESIGN의 날짜·이력 문장을 blocking으로 본다.

**범위 밖.**
- 코드 쪽 후속(문서는 지금 코드대로 쓰고 코드는 따로): 실행 계약 0 코드 경로 제거, `cmd/theora/run.go:27`의 `theora init` 안내, `core/policy` 테스트의 `core/release` 항목, `core/engine/lessons.go:22` 상수(G-203이 지움), 콘솔 죽은 코드(`views.js:574` `goal/<goal>` 표시, `console.js:723` release 라벨, `goalIssueWait`, 끝난 Goal 지연 조회), `theora gate --affected`의 upstream 없는 브랜치 실패, `store.SetDesignTurnRun`. 각 장 체크리스트의 "코드 후속" 줄이 목록이다.
- `docs/core/ui-design-standard.md`·`uiux-principles.md`·`docs/code-structure-policy.md`의 지위(남는다. 이 Goal은 그 안의 이력·어긋남만 고친다).

**확인 방법.** Task별 완료 조건, Task gate exit 0, goal-review. 착륙 뒤 운영 세션이 `git grep -nE '[0-9]{4}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(' -- docs/core/design`의 남은 줄이 현행 규칙의 값(예: 날짜 형식 설명)뿐인지 본다.


**갱신 (2026-10-19).** 위 관측은 main de925113(2026-10-17) 기준이다. 그 뒤 G-200~G-216이 착륙해 수치·파일 목록·문장은 달라졌다. 각 Task는 자기 attempt의 base commit을 기준으로 §4 체크리스트를 적용하며, 이미 고쳐졌거나 사라진 항목은 건너뛰고 `submit.summary`에 목록으로 적는다. deps는 등록 시점에 열린 Goal만 남겼다(닫힌 G-204·G-206 제거, G-210 console-behavior-checks로 교체, G-215 test-contract의 goal-review 추가: doc-rules·ch-gate-checks·ch-agent-roles·doc-switch). `docs/core/TESTS.md`는 test-contract(G-215)의 정본이라 이 Goal은 읽기만 하고 고치지 않는다. 2026-10-19 사용자 결정으로 설계 파일·기록 파일 삭제와 `design-file-removal` Task는 뺐다. test-contract가 바꾼 §3.3~§3.5·REVIEW-PROTOCOL·IMPLEMENTER-BRIEF의 테스트 규칙은 현행 규칙으로 그대로 옮긴다. G-209 console-read-scope 이후 콘솔 UI 기준 전수 브라우저 검사는 없다.

## 1. 부족한 것

1. DESIGN이 Goal 순서로 쌓여 한 동작의 규칙이 여러 장(옛 장 + §17.x + `docs/design/*`)에 흩어지고 뒤 장이 앞 장을 뒤집는다. 어느 문장이 현행인지 코드를 봐야 안다.
2. 이력 문장이 규칙처럼 읽혀 새 설계가 복사한다.
3. DESIGN이 끝난 Goal 설계 파일을 현행 규칙의 출처로 인용해, 규칙 하나를 알려면 DESIGN과 그 Goal 시점의 설계 파일 여러 개를 같이 읽어야 하고 그 뒤 바뀐 것이 반영돼 있지 않다.
4. 동작을 바꾸는 Task가 DESIGN을 고친다는 규칙이 없어, Goal 설계 파일과 §17.x 장이 새로 쌓인다.

## 2. Task

공통 규칙(장 Task 모두):
- **쓰는 법.** 장마다 그 하위 시스템이 지금 어떻게 동작하는지와 왜 그런지를 적는다. 근거는 이유 문장(제약, 실패 사례의 일반화, 사용자 원칙)으로 쓰고 날짜·사람·Goal 이름·run 번호를 쓰지 않는다. 한 동작은 한 장에만 쓰고 다른 장은 "§n 참고"로 가리킨다. 다른 장 파일은 고치지 않는다.
- **쓰는 곳.** 새 장은 `docs/core/design-next/<결과 1의 파일 이름>`에 쓴다. `docs/core/design/`의 지금 장과 `docs/design/`은 `doc-switch` 전까지 그대로이므로, 장 Task끼리 서로의 원본을 덮어쓰지 않고 착륙 순서도 상관없다. `docs/core/design-next/`는 테스트·gate·다른 Goal이 읽지 않는다.
- **원본.** §4 해당 절의 "원본"을 그대로 읽는다(읽기만 한다). 원본 문장이 현행인지는 코드를 열어 확인하고, §4의 "고칠 어긋남"을 모두 반영한다. §4가 틀렸다고 판단하면 코드 근거와 함께 summary에 적고 코드대로 쓴다.
- **다른 파일을 가리키는 체크리스트 줄.** §4 각 절에는 그 장 Task의 쓸 파일 밖(다른 장 파일, 브리프, REVIEW-PROTOCOL, 역할 계약)을 고치라는 줄도 있다. 장 Task는 §4 **전체**에서 자기 쓸 파일 이름(예: `03-budgets.md`)이 나오는 어긋남 줄을 찾아 반영하고, 자기 파일 밖을 가리키는 줄은 고치지 않는다(그 파일 담당 Task 몫: 다른 장 파일은 그 장 Task, 브리프·REVIEW-PROTOCOL·역할 계약·README는 `doc-switch`).
- **번호 유지.** 코드·역할 계약·테스트가 인용하는 번호는 그대로 둔다: §1.2, §1.3, §2.2, §3.1~§3.6, §4.1~§4.6(§4.3-6 포함), §5, §6, §7.1~§7.7, §8.1~§8.3, §11, §12. 그 밖의 소절 번호는 자유다.
- **파싱 블록.** `design-next/05-storage.md`의 `## 5. 저장소 (SQLite)` 제목과 `## 6.` 앞 첫 ```sql 블록, `design-next/11-config.md`의 `## 11.` 제목과 그 뒤 첫 ```json 블록은 지금 `docs/core/design/05-storage.md`·`11-config.md`의 것과 글자 그대로 같게 둔다(전환 뒤 `TestSchemaMatchesDesign`, `TestConfigDefaultsMatchDesign`이 읽는다). 그 앞에 다른 sql·json 블록을 두지 않는다.
- **열린 Goal 설계 파일**(`docs/design/<열린 Goal>.md`)은 읽지도 고치지도 않는다.
- 전체 검사는 gate가 한다. implementer는 링크 확인(쓴 장 파일의 상대 링크가 `design-next/` 형제 파일이나 남는 파일을 가리키는지)과, 05·11을 쓴 Task는 파싱 블록 대조(`git diff --no-index` 또는 두 파일을 읽어 비교)만 한다.
- 크기: 장 하나가 줄 수 제한은 없지만 한 동작을 한 번만 쓴다. §4 "크기" 추정의 두 배를 넘으면 summary에 이유를 적는다.

### doc-rules — 역할 계약과 브리프에 문서 규칙을 넣는다

읽을 것: 본 설계 §0·§1, `roles/designer/theora.md`, `roles/designer/skills/sketch-review.md:155`, `roles/implementer/theora.md`, `roles/reviewer/theora.md`, `roles/maestro/agent.md:9·23·49`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`, `core/agent/contract_map_test.go`·`testdata/role-contract-map.json`(문장 대응표), `core/agent/theora_rules_test.go:196-198`.
구현:
- `roles/designer/theora.md:5`를 다음 뜻으로 바꾼다: DESIGN에는 현재 동작과 이유만 쓴다. 이 Goal이 바꾸는 DESIGN 장을 적고, 그 동작을 바꾸는 Task가 같은 Task에서 그 장을 제자리 고친다(그 장을 allowed·touches에). DESIGN이 Goal 설계 파일을 가리키게 하지 않으며(그 파일은 그 Goal의 결정 기록으로 남고, 현행 규칙은 DESIGN 본문에 있다), DESIGN에 날짜·관측·결정 기록·옛 동작을 쓰지 않는다.
- `roles/designer/skills/sketch-review.md:155`의 질문을 "어느 DESIGN 장을 제자리 고치며, 그 고침이 그 동작을 바꾸는 Task 안에 있는가. DESIGN이 이 Goal 설계 파일을 가리키지 않는가"로 바꾼다.
- `roles/implementer/theora.md` 끝에 한 문장: 이 Task가 DESIGN 장이 설명하는 동작을 바꾸면 그 장 문장을 이 Task에서 새 동작과 이유로 고쳐 쓴다. 날짜·이력·Goal 설계 링크를 넣지 않는다. 그 장이 허용 경로 밖이면 ask_user.
- `roles/reviewer/theora.md` 끝에 한 문장: 동작을 바꾼 Task가 그 DESIGN 장을 같은 Task에서 고치지 않았거나, DESIGN에 날짜·이력 서술이나 `docs/design/<goal>.md` 링크를 넣었으면 blocking이다.
- `roles/maestro/agent.md:9`: "Goal 설계 파일은 그 Goal이 done이 될 때까지 그 Goal을 정한다", `docs/core/TASKS.md` 언급을 "Task의 spec"으로. `:23`·`:49`의 "DESIGN or TASKS"를 "DESIGN"으로.
- 날짜·이력 문장을 지운다: `roles/implementer/theora.md:7`("In the 2026-10-06 operation…"), `roles/implementer/skills/gate-failure.md:12`(2026-10-12 관측), `roles/briefer/skills/explain-stuck.md:33`(2026-10-12 관측과 과거 실패 횟수). `roles/implementer/theora.md:1`·`roles/designer/theora.md:1`의 "Phase 1"과 줄 수 수치를 지운다.
- 브리프: OPERATOR-BRIEF·IMPLEMENTER-BRIEF의 "충돌하면 Phase 1에서는 DESIGN이 우선한다"→"충돌하면 DESIGN이 우선한다". IMPLEMENTER-BRIEF:18을 "열린 Goal의 설계는 `docs/design/<goal-id>.md`, 현행 규칙은 DESIGN. 동작을 바꾸는 Task가 해당 장을 같은 Task에서 현재 동작과 이유로 고쳐 쓴다"로. OPERATOR-BRIEF 설계 등록 문단에 "Goal 설계 파일은 그 Goal 결정의 정본으로 done 뒤에도 남는다. 현행 규칙은 그 동작을 바꾸는 Task가 DESIGN 장에 쓰고 DESIGN은 설계 파일을 인용하지 않는다"를, 2절 체크리스트에 "동작을 바꾸는 Task의 allowed·touches에 그 DESIGN 장을 넣는다"를 더한다. "DESIGN·TASKS"를 "DESIGN"으로. REVIEW-PROTOCOL:59(DESIGN 분할 전환 문장)를 지우고 설계 대조 항목에 reviewer 문장과 같은 blocking 조건을 더한다.
- 날짜·전환 이력 문장을 지운다: OPERATOR-BRIEF의 "사용자 병합 상시 위임 2026-10-07"·"(2026-10-07 결정)"·"task-to-main Goal 자체만 … 전환 예외다"·"약 995줄·10만 자"·`core/p1`·`core/p2` 이력, IMPLEMENTER-BRIEF의 P1-T<nn>·TASKS.md·Phase 2 문장. 규칙 자체(사람이 main에 직접 push하지 않는다 등)는 날짜 없이 남긴다.
- OPERATOR-BRIEF의 증거 파일 경로 `docs/core/acceptance/<goal>-evidence.md`를 `.theora/evidence/<goal>/`로 바꾼다(AGENTS.md "검증 evidence는 `.theora/` 아래").
- Goal 설계 링크·§16·§17 인용을 다시 가리키는 일은 하지 않는다(`doc-switch`).
- 바꾸거나 지운 역할 문장은 `role-contract-map.json`의 `new`를 같은 Task에서 맞춘다(더한 문장은 맵에 없어도 된다). `theora_rules_test.go`가 단언하는 글자("DESIGN is the Phase 1 authority" 등)를 바꾸면 그 단언도 맞춘다.
완료 조건:
- `go test ./core/agent -run 'RoleContractMap|TheoraRules|Packet' -count=1` 통과.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}' -- roles docs/core/OPERATOR-BRIEF.md docs/core/IMPLEMENTER-BRIEF.md docs/core/REVIEW-PROTOCOL.md`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- designer·implementer·reviewer 계약과 브리프에 위 규칙 문장이 있다.
변경 허용 경로: `roles/designer/theora.md`, `roles/designer/skills/sketch-review.md`, `roles/implementer/theora.md`, `roles/implementer/skills/gate-failure.md`, `roles/briefer/skills/explain-stuck.md`, `roles/reviewer/theora.md`, `roles/maestro/agent.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`, `core/agent/testdata/role-contract-map.json`, `core/agent/theora_rules_test.go`, `core/agent/packet_test.go`.
touches: `roles/designer/theora.md`, `roles/implementer/theora.md`, `roles/reviewer/theora.md`, `roles/maestro/agent.md`, `roles/briefer/skills/explain-stuck.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`, `core/agent/testdata/role-contract-map.json`. deps: `prerequisite-add/prerequisite-edges`, `design-visuals/chat-visuals`, `test-contract/goal-review`.
brief — 왜: DESIGN을 현행만으로 다시 써도 동작을 바꾸는 Task가 DESIGN을 고친다는 규칙이 없으면 끝난 Goal 설계 파일을 가리키는 인용과 이력 문장이 다시 쌓인다. 무엇을: designer·implementer·reviewer·Maestro 계약과 브리프에 규칙 문장을 넣고 날짜·전환 이력 문장을 지운다. 어떻게: 문장 단위로 고치고 대응표를 같은 Task에서 맞춘다.

### ch-foundation — §0~§3 장을 현행과 근거로 다시 쓴다

범위: §0 원칙, §1 범위, §2 의존·패키지, §3 예산·코드 구조.
읽을 것: 본 설계 §2 공통 규칙, §4.1와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/00-principles.md`, `docs/core/design-next/01-scope.md`, `docs/core/design-next/02-dependencies.md`, `docs/core/design-next/03-budgets.md`, `docs/code-structure-policy.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). §0에 문서 규칙을 한 문단으로 둔다: DESIGN은 현재 동작과 그 이유만 적는다. 동작을 바꾸는 Task가 해당 장을 같은 Task에서 고쳐 쓴다. 날짜·관측·결정 기록은 git과 Goal 설계 파일에 있고, DESIGN은 Goal 설계 파일을 인용하지 않는다. `00-decisions.md`의 현행 원칙은 이유와 함께 `00-principles.md`로 옮긴다. `docs/code-structure-policy.md`는 남기고 그 안의 이력·어긋남만 고친다(구조 검사 계약은 이 파일, 파일·함수 상한 수치는 §3.1에만).
완료 조건:
- §4.1의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다.
변경 허용 경로: `docs/core/design-next/00-principles.md`, `docs/core/design-next/01-scope.md`, `docs/core/design-next/02-dependencies.md`, `docs/core/design-next/03-budgets.md`, `docs/code-structure-policy.md`.
touches: `docs/core/design-next/00-principles.md`, `docs/core/design-next/01-scope.md`, `docs/core/design-next/02-dependencies.md`, `docs/core/design-next/03-budgets.md`, `docs/code-structure-policy.md`. deps: `mcp-connect/goal-review`, `tick-free-engine/goal-review`, `screen-push/goal-review`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-execution — §4 실행 장을 현행과 근거로 다시 쓴다

범위: §4 실행(스케줄러, attempt 단계, round, 충돌 round, goal-review, cross-goal deps, 실행 제어 계약 1과 계약 0 소절).
읽을 것: 본 설계 §2 공통 규칙, §4.2와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/04-execution.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). 계약 0(구 부모 경로)은 코드가 아직 있으므로 §4 안 한 소절로만 쓴다. gate 출력 요약 규칙은 §6에 두고 §4는 가리킨다.
완료 조건:
- §4.2의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다.
변경 허용 경로: `docs/core/design-next/04-execution.md`.
touches: `docs/core/design-next/04-execution.md`. deps: `tick-free-engine/goal-review`, `prerequisite-add/prerequisite-edges`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-storage-git — §5 저장·§9 Git 장을 현행과 근거로 다시 쓴다

범위: §5 저장(schema와 열 추가 예외), §9 Git.
읽을 것: 본 설계 §2 공통 규칙, §4.3와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/05-storage.md`, `docs/core/design-next/09-git.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). schema 열 추가 예외는 표 하나로 쓰고, 그 표의 SQL은 파싱 블록 뒤에 둔다.
완료 조건:
- §4.3의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다. 파싱 블록이 지금 장의 블록과 글자 그대로 같다.
변경 허용 경로: `docs/core/design-next/05-storage.md`, `docs/core/design-next/09-git.md`.
touches: `docs/core/design-next/05-storage.md`, `docs/core/design-next/09-git.md`. deps: `screen-push/goal-review`, `test-prune/goal-review`, `prerequisite-add/prerequisite-edges`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-gate-checks — §6 Gate·§14 확인 방법 장을 쓴다

범위: §6 Gate, §14 확인 방법(테스트·검사 방식, 콘솔 검사 규칙, 착륙 뒤 운영 확인).
읽을 것: 본 설계 §2 공통 규칙, §4.4와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/06-gate.md`, `docs/core/design-next/14-checks.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). §14에 콘솔 검사 규칙을 쓴다: 콘솔 화면 동작은 Node `cmd/theora/*_test.mjs` fixture와 헤드리스 Edge 동작 검사(`TestConsoleShellDOM`, `console_table_test.mjs`, `console_execution_test.mjs`)가 검사하고 node·브라우저가 없으면 skip이 아니라 실패한다. UI 기준(모양·치수·뷰포트)은 gate가 전수 검사하지 않고 리뷰가 본다(REVIEW-PROTOCOL 79행). 제공 정적 파일의 글자를 단언하는 Go 검사는 금지·보안 확인(외부 주소, 금지 API, CSP)에만 쓴다.
완료 조건:
- §4.4의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다.
변경 허용 경로: `docs/core/design-next/06-gate.md`, `docs/core/design-next/14-checks.md`.
touches: `docs/core/design-next/06-gate.md`, `docs/core/design-next/14-checks.md`. deps: `console-behavior-checks/goal-review`, `test-prune/goal-review`, `test-contract/goal-review`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-agent-roles — §7 에이전트·§12 역할 장을 현행과 근거로 다시 쓴다

범위: §7 에이전트(루프, 도구, packet, compaction, 입력 상한, 출력 참조, 교훈 주입, 규칙 알림), §12 역할(implementer, reviewer, maestro, briefer, designer, curator·교훈, retro, Jev).
읽을 것: 본 설계 §2 공통 규칙, §4.5와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/07-agent.md`, `docs/core/design-next/12-roles.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다).
완료 조건:
- §4.5의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다.
변경 허용 경로: `docs/core/design-next/07-agent.md`, `docs/core/design-next/12-roles.md`.
touches: `docs/core/design-next/07-agent.md`, `docs/core/design-next/12-roles.md`. deps: `test-prune/goal-review`, `mcp-connect/goal-review`, `prerequisite-add/prerequisite-edges`, `tick-free-engine/goal-review`, `test-contract/goal-review`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-provider-config — §8 Provider·§11 설정·§13 보안 장을 현행과 근거로 다시 쓴다

범위: §8 Provider·모델·계정(codex·claude·xai, 로그인, 계정, 모델 사슬, 사용량·크레딧, provider 실패), §11 설정, §13 보안.
읽을 것: 본 설계 §2 공통 규칙, §4.6와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/08-providers.md`, `docs/core/design-next/11-config.md`, `docs/core/design-next/13-security.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). `08-codex.md`의 현행 내용은 `08-providers.md`로 옮긴다.
완료 조건:
- §4.6의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다. 파싱 블록이 지금 장의 블록과 글자 그대로 같다.
변경 허용 경로: `docs/core/design-next/08-providers.md`, `docs/core/design-next/11-config.md`, `docs/core/design-next/13-security.md`.
touches: `docs/core/design-next/08-providers.md`, `docs/core/design-next/11-config.md`, `docs/core/design-next/13-security.md`. deps: `tick-free-engine/goal-review`, `mcp-connect/goal-review`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-cli-engine — §10 CLI·§15 엔진 프로세스 장을 현행과 근거로 다시 쓴다

범위: §10 CLI, §15 엔진 프로세스(run 부모·자식, wake, 재빌드, 재시작, 설정 다시 읽기).
읽을 것: 본 설계 §2 공통 규칙, §4.7와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/10-cli.md`, `docs/core/design-next/15-engine.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). `15-questions.md`의 남은 현행 두 줄은 §8·§0 담당 Task 몫이다(§4 체크리스트 참고).
완료 조건:
- §4.7의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다.
변경 허용 경로: `docs/core/design-next/10-cli.md`, `docs/core/design-next/15-engine.md`.
touches: `docs/core/design-next/10-cli.md`, `docs/core/design-next/15-engine.md`. deps: `tick-free-engine/goal-review`, `screen-push/goal-review`, `prerequisite-add/prerequisite-edges`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-console — §18 콘솔 장을 현행과 근거로 쓴다

범위: §18 콘솔(화면, 경로, HTTP 표, 갱신, 쓰기 동작). 모양 수치는 `docs/core/ui-design-standard.md`를 가리킨다.
읽을 것: 본 설계 §2 공통 규칙, §4.8와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/18-console.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). HTTP 표에서 설계 대화·알림 경로는 §19·§20을 가리킨다.
완료 조건:
- §4.8의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다.
변경 허용 경로: `docs/core/design-next/18-console.md`.
touches: `docs/core/design-next/18-console.md`. deps: `screen-push/goal-review`, `tick-free-engine/goal-review`, `design-visuals/chat-visuals`, `mcp-connect/goal-review`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### ch-notify-design — §19 알림·§20 설계 대화 장을 현행과 근거로 쓴다

범위: §19 알림·받은편지함(Telegram, inbox, GitHub issue 사본), §20 설계 대화(저장 동작, designer run, 등록 리뷰, `/api/design*`·`/design/*` 경로, 화면 동작).
읽을 것: 본 설계 §2 공통 규칙, §4.9와 그 "원본", 원본 문장이 가리키는 코드.
쓸 것: `docs/core/design-next/19-notify.md`, `docs/core/design-next/20-design-chat.md`. `docs/core/design-next/` 아래 파일은 새로 만든다(`docs/core/design/`의 지금 장은 고치지 않는다). `FinishDesignDecision`이라는 이름을 쓰지 않는다(G-203이 지운 함수).
완료 조건:
- §4.9의 "현행 규칙"이 장에 있고 "고칠 어긋남"이 모두 반영됐다. 반영하지 않은 항목은 코드 근거와 함께 summary에 적는다.
- `git grep -nE '20[0-9]{2}-[0-9]{2}-[0-9]{2}|당시|지금 등록한다|관측 \(|Task \(Goal|Phase [12]' -- <쓴 파일>`의 남은 줄이 값 형식 설명뿐이다(summary에 목록).
- 쓴 파일 안의 상대 링크가 `design-next/`의 형제 파일(전환 뒤 이름)이나 남는 파일을 가리킨다(옛 장·`docs/design` 링크 없음).
- 번호 유지 목록(공통 규칙)의 번호가 그대로 있다.
변경 허용 경로: `docs/core/design-next/19-notify.md`, `docs/core/design-next/20-design-chat.md`.
touches: `docs/core/design-next/19-notify.md`, `docs/core/design-next/20-design-chat.md`. deps: `screen-push/goal-review`, `tick-free-engine/goal-review`, `test-prune/goal-review`, `design-visuals/chat-visuals`, `mcp-connect/goal-review`.
brief — 왜: 이 하위 시스템의 규칙이 옛 장·§17.x·끝난 Goal 설계에 흩어져 있고 이력과 코드와 다른 문장이 섞여 있다. 무엇을: 이 장을 지금 코드의 동작과 그 이유만으로 다시 쓴다. 어떻게: 체크리스트의 원본을 읽고 문장마다 코드를 확인해 현행만 `design-next/`에 쓴다. 지금 장과 원본은 건드리지 않는다.

### doc-switch — 새 장으로 바꾸고 옛 장을 지우며 인용을 맞춘다

읽을 것: 본 설계 §0 결과 1·3, `docs/core/design-next/*.md`, `docs/core/DESIGN.md`, `core/agent/contract_map_test.go`·`testdata/role-contract-map.json`, `core/agent/implementer_skills_test.go:40`, `core/agent/packet_test.go:254·266`, `cmd/affected/main_test.go:170-185`.
구현(한 Task 안에서 차례로):
1. 이 Goal 설계 commit(`git log -1 --format=%H --grep='^Design docs-current$'`, 이하 D) 뒤 다른 Goal이 옛 장에 더한 문장을 찾는다: `git log --oneline D..HEAD -- docs/core/design`에서 이 Goal의 Task가 아닌 commit을 `git diff`로 보고, 그 현행 규칙을 `design-next/`의 해당 장에 옮긴다(summary에 목록).
2. 바꾸기: `design-next/`의 19개 파일을 `docs/core/design/`의 같은 이름으로 옮기고(같은 이름은 덮어씀) `design-next/`를 지운다. `docs/core/design/`의 `00-decisions.md`, `08-codex.md`, `14-acceptance.md`, `15-questions.md`, `16-phase2-first.md`, `17-*.md` 전부를 지운다.
3. 지우지 않는 것: `docs/design/*.md`(끝난 Goal 것 포함)와 기록 파일(`docs/core/TASKS.md`, `docs/core/goals/`, `docs/core/acceptance/`, `docs/legacy.md`, `docs/README.md`, `docs/evaluation/`)은 그대로 둔다. 설계 파일은 Goal 결정의 정본이고 기록 파일은 git의 기록이다. 이 Task는 그것을 현행 규칙의 출처로 가리키는 인용만 DESIGN으로 돌린다(5·6·7). `core/graph/seq_test.go`·`core/engine/jev_selection_test.go`는 바꾸지 않는다.
4. `docs/core/DESIGN.md`를 §0 결과 1의 목차와 지위 문단만으로 다시 쓴다(지위 문단: DESIGN이 `core/**`·`cmd/theora/**`의 유일한 설계 정본이고 현재 동작과 이유만 적으며, 동작을 바꾸는 Task가 그 장을 고친다. "Phase 1" 표현 없음).
5. 인용 맞추기: `git grep -nE '§1[67](\.[0-9]+)*|docs/design/[a-z0-9-]+\.md|docs/core/design/(00-decisions|08-codex|14-acceptance|15-questions|16-phase2-first|17-)' -- . ':!docs/design' ':!docs/core/TASKS.md' ':!docs/core/goals' ':!docs/core/acceptance' ':!docs/legacy.md' ':!docs/README.md' ':!docs/evaluation' ':!core/agent/testdata/role-contract-map.json'`(이하 인용 grep. 보존하는 설계·기록 파일 안의 인용은 역사이므로 바꾸지 않는다)과, 끝난 Goal의 `docs/design` 파일 이름(확장자 없이)의 단어 grep(같은 경로 제외; 예: `roles/reviewer/agent.md:31`의 `(task-to-main §4)`, `core/agent/contract_map_test.go:33`의 `DESIGN role-contracts-trim §0-6`)이 내는 줄을 새 장(§ 번호와 파일)으로 바꾼다. 테스트 fixture의 가짜 설계 경로(`docs/design/g1.md` 같은 메커니즘 경로)와 엔진 메커니즘 경로(`stages.go`·`goal_review.go`·gitops)는 그대로 둔다. Go 주석은 새 § 번호로 바꾸거나, 그 주석이 이유를 이미 적었으면 인용을 지운다. 모델이 보는 문자열·테스트 단언은 남는 번호(§3.5 등)면 그대로 둔다.
6. 테스트가 글자를 단언하는 인용을 함께 고친다: `roles/implementer/skills/store-and-config.md`의 "§17.46"과 `implementer_skills_test.go:40`, `roles/designer/agent.md:25`의 "DESIGN §16.6 table"과 `packet_test.go:254`(gate 명령 표는 §6), `role-contract-map.json`에서 목적지(`where`)가 끝난 Goal 설계 `docs/design/submit-scope.md`인 두 항목(새 장의 같은 문장으로 `new`·`where`), `contract_map_test.go:266-269`가 읽는 `docs/design/role-contracts-trim.md`(남는 DESIGN 장과 그 제목으로), `roles/implementer/skills/engine-tests.md`·`gate-failure.md:36`의 Goal 설계 인용. `role-contract-map.json`은 `new`와 `where`만 고치고 `old`·`base`와 `contract_map_test.go`의 고정 해시는 그대로 둔다.
7. 남는 문서의 나머지: `README.md`의 DESIGN 링크, `AGENTS.md`의 § 인용, 브리프·REVIEW-PROTOCOL의 Goal 설계 링크와 § 인용, `core/engine/real_git_cases_test.go`의 카탈로그 라벨(slow-tests·task-to-main 인용 → 새 §14 문장), `docs/code-structure-policy.md`·`ui-design-standard.md`·`uiux-principles.md`의 옛 장 인용과 두 UI 문서의 판 이력 줄(`ui-design-standard.md:3`·`:10`, `uiux-principles.md:3`). §4 전체에서 브리프·REVIEW-PROTOCOL·`roles/`·README를 고치라는 어긋남 줄(예: REVIEW-PROTOCOL의 affected gate 설명, OPERATOR-BRIEF의 PR 증거 문구)을 지금 코드에 맞게 반영하고, `doc-rules`가 이미 고친 줄은 건너뛴다. `core/config/config.go`의 옛 키 거부 오류 문구(:168·:207·:336)에 든 Goal 이름("Goal 착륙(p2-goal-branch)", "task-to-main")을 지금 규칙 설명(예: "Task는 project.branch에 바로 병합된다")으로 바꾸고, 그 문구를 단언하는 `core/config/release_test.go`·`land_gate_test.go`를 맞춘다(거부 동작은 그대로). `roles/maestro/agent.md`의 `main checkout dirty:` 질문 항목을 지운다(G-203이 그 오류를 내는 gitops 코드를 지운 뒤다. `git grep -n main_checkout_dirty -- core cmd`가 production에서 0줄인지 확인한다).
완료 조건:
- `docs/core/design/`에 §0 결과 1의 19개 파일만 있고 `docs/core/design-next/`가 없다. `docs/design/`과 기록 파일은 그대로다.
- 인용 grep과 이름 단어 grep(둘 다 `docs/design`과 기록 파일 제외)의 남은 줄이 열린 Goal을 가리키는 설계 경로·엔진 메커니즘 경로·테스트 fixture뿐이다(summary에 목록. 일반 단어로 우연히 맞는 줄은 이유와 함께). 보존하는 설계·기록 파일 안의 옛 인용은 변경 대상이 아니다.
- `role-contract-map.json`의 `new`·`where` 값에 옛 § 번호·지운 파일 경로가 없다(두 필드만 검사한 결과를 summary에).
- `go test ./core/agent -count=1`, `go test ./core/store -run SchemaMatchesDesign -count=1`, `go test ./core/config -count=1`, `go test ./cmd/affected -count=1`, `go test ./core/engine -run RealGit -count=1` 통과.
변경 허용 경로: `docs/`, `core/`, `cmd/`, `internal/`, `roles/`, `README.md`, `AGENTS.md`.
touches: `docs/core/DESIGN.md`, `docs/core/design/`, `docs/core/design-next/`, `core/agent/testdata/role-contract-map.json`, `roles/designer/agent.md`, `README.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`. deps: `ch-foundation`, `ch-execution`, `ch-storage-git`, `ch-gate-checks`, `ch-agent-roles`, `ch-provider-config`, `ch-cli-engine`, `ch-console`, `ch-notify-design`, `doc-rules`, `screen-push/goal-review`, `tick-free-engine/goal-review`, `test-prune/goal-review`, `console-behavior-checks/goal-review`, `mcp-connect/goal-review`, `prerequisite-add/prerequisite-edges`, `design-visuals/chat-visuals`, `test-contract/goal-review`.
brief — 왜: 새 장이 준비돼도 옛 장과 끝난 Goal 설계를 가리키는 인용이 남으면 현행 규칙의 출처가 둘이 되고 기록이 다시 규칙처럼 읽힌다. 무엇을: 새 장으로 바꾸고 옛 장을 지우며 저장소 안의 인용과 그것을 단언하는 테스트를 새 장에 맞춘다. 어떻게: 등록 뒤 다른 Goal이 더한 문장을 먼저 옮기고, 바꾸기·지우기·인용 grep을 한 Task에서 차례로 해 중간에 끊긴 인용이 없게 한다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 사람이 읽는 문서 구조가 `doc-switch` 한 번에 바뀐다. 그 전까지 다른 Goal은 지금 DESIGN을 그대로 읽고 고친다. 다른 Goal의 설계가 옛 장 파일을 읽을 것으로 적었다면 그 Goal이 끝난 뒤 바꾼다(`doc-switch`의 deps). 이 Goal 등록 뒤 생긴 Goal이 옛 장에 문장을 더하면 `doc-switch`가 그 문장을 새 장으로 옮긴다.
2. 엔진 자기 수정: 장 Task와 `doc-rules`는 문서·역할 계약만 바꾼다. `doc-switch`는 Go 주석·문자열·테스트를 바꾸지만 동작은 같다. 엔진 동작을 바꾸는 Task는 없다.
3. 전환: DB·설정 형식은 그대로다.
4. 다른 Goal: 장 Task는 그 장의 원본을 고치는 열린 Goal의 마지막 Task 뒤다(각 Task deps). `doc-switch`는 옛 장·Goal 설계를 인용하는 열린 Goal(특히 G-204 console-behavior-tests, G-202 prerequisite-add) 뒤다. G-193 console-standard의 남은 Task는 blocked인 goal-review뿐이고 그 allowed는 콘솔 코드뿐이라 deps로 두지 않는다(`ch-console`은 그때의 통합 코드 기준으로 쓴다).

## 4. 장별 체크리스트

체크리스트는 조사 메모를 장 Task 단위로 모은 것이다. 장 번호 표기: 체크리스트의 §16(콘솔)은 §18, §17(알림)은 §19, §18(설계 대화)은 §20으로 읽는다(옛 §16.x·§17.x 인용과 겹치지 않게 결과 1에서 번호를 옮겼다). "원본"·"현행 규칙"·"고칠 어긋남"·"지울 이력 종류"를 장 Task가 쓴다. 인용은 `doc-switch`가 grep으로 전부 찾는다. 줄 번호는 main de925113 기준이며 열린 Goal 착륙으로 밀릴 수 있다(문장으로 찾는다).

### 4.1 ch-foundation

대상: `docs/core/design/00-principles.md`(새, 00-decisions 대체), `01-scope.md`·`02-dependencies.md`·`03-budgets.md`(같은 이름으로 다시 씀), `docs/core/DESIGN.md`(지위 문단 1–3과 §0·§17·§17.43·§17.45·§17.48 행만), `docs/code-structure-policy.md`(§3 부속 정본으로 남기고 고침). 기준 main 9fb06eec. 읽기·grep과 DB 읽기 전용 조회만 했고 테스트는 돌리지 않았다.

**번호 유지 (필수):** 코드 문자열·역할 계약이 §1.2·§1.3·§2.2·§3·§3.1·§3.2·§3.3·§3.4·§3.5를 인용하고 테스트가 그중 일부를 단언한다(아래 테스트·인용). 그래서 소절 번호와 뜻을 그대로 둔다. 제안 두 가지:
- §3.3 테스트 규칙은 §14로 옮기지 않고 §3에 둔다. `roles/implementer/skills/engine-tests.md:6`, `role-contract-map.json:3507`, G-206 읽기 목록이 "DESIGN §3.3"을 가리키기 때문이다. §14(ch-gate-checks)는 이 절을 가리킨다.
- §3.6(토큰·시간 한도 승인 기준)도 §3에 둔다. §12 maestro가 §3.1·§3.6을 가리킨다.

- 원본:
  - `docs/core/DESIGN.md:1-3`(지위)
  - `docs/core/design/00-decisions.md` 전체
  - `01-scope.md` 전체
  - `02-dependencies.md` 전체
  - `03-budgets.md` 전체
  - `14-acceptance.md:7`(문서·코드 일치) → §0
  - `15-questions.md:5`(Windows 서명: 사용자가 로컬에서 빌드) → §1.3, `:6` 끝(확장점 금지) → §0
  - `16-phase2-first.md:18`("HTML은 logical line에 세지 않는다"), `:149`(gofmt는 structurecheck가 검사) → §3.1·§3.4
  - `17-00-intro.md` 전체 → §0·§1.3
  - `17-05-maestro.md`의 (b) 표·패키지 판단 기준 → §3.1 한 줄
  - `17-11-console.md` L3(콘솔 모양·동작 정본 = UI 두 문서) → §0, L43·L47(goroutine 예외) → §3.2
  - `17-43-engine-brief-release.md` §2(core/briefer, gate.Text, 패키지 11) → §2.1
  - `17-45-release-flow.md:116`(패키지 수 규칙) → §2.1
  - `17-48-goal-branch.md`(Goal 설계 파일 규칙) → §0
  - docs/design 파일:
    - `graph-compact.md` §2(elk 고정값) → §2.2
    - `p2-design-split.md` §1-1·1-2(budget.json 키) → §3.1
    - `submit-scope.md` §3.2·§3.3·§4 → §3.5
    - `M1-B0-REPOSITORY-STRUCTURE-GATE.md` §3·§4.2·§5·§7·§8 → code-structure-policy §7·§9
    - `babysitter-remove.md` §0·§2-1 이유 → §1.2
    - `lean-code-rule.md` §0 결과1 → §0 한 줄
  - `docs/code-structure-policy.md` 전체
- 현행 규칙(docs/design에서 옮김):
  - §0 Goal 설계 파일 규칙: "새 Goal 설계는 `docs/design/<goal>.md`(초안 `.theora/drafts/<goal>.md`, 엔진이 등록본을 발행)이며 그 Goal 결정의 정본으로 done 뒤에도 남는다(발행은 §4 설계 발행 절). DESIGN에는 현재 동작과 이유만 적고 Goal 설계 파일을 인용하지 않으며, 동작을 바꾸는 Task가 같은 Task에서 해당 장을 고친다. 날짜·관측·결정 기록은 git과 Goal 설계 파일에 있다."
  - §0 적은 코드: "구현·리뷰는 예산 숫자와 무관하게 같은 결과면 더 적은 코드·재사용을 고르고 spec 밖 추가를 막는다(역할 규칙은 §12)" — `lean-code-rule.md` §0 결과1 (`roles/implementer/agent.md:19`, `roles/reviewer/agent.md:43`)
  - §1.2 방향 감독 없음: "LLM 방향 감독(babysitter)은 두지 않는다. 비용이 implement 청구의 약 1/3인데 알림이 리뷰 finding·절차 규칙과 겹쳤다. 절차 규칙 둘만 엔진이 기계적으로 알린다(§7)" — `babysitter-remove.md` §0·§2-1 (`core/agent/rules.go`, watch.go 없음)
  - §2.2 elk 고정값: "`cmd/theora/console/elk.bundled.js` = elkjs 0.12.0 `lib/elk.bundled.js` 무수정 사본(SHA256 `1222e44f953ce7746af23801e723708f8e6f436b8b377a6a5fc7552f34a307b3`, 1,609,707 bytes, 원본 `https://cdn.jsdelivr.net/npm/elkjs@0.12.0/lib/elk.bundled.js`), 라이선스 사본 `elk-license.txt`(EPL-2.0)" — `graph-compact.md` §2 (해시·크기 실측 일치, D4 batch-03:33). 02:33의 "graph-compact §2에 고정" 인용을 이 줄로 바꾼다.
  - §2.1 패키지: "`core/briefer`는 briefer packet·읽기 tool·로그 요약을 둔다. engine에는 run 수명(`brief.go`)과 `briefPacket` 어댑터만 남는다. gate 출력 64 KiB 자르기는 `core/gate.Text`·`TextLimit`이다. core 패키지는 11개이며 새 패키지는 설계가 경계를 정한 뒤 `core_packages`(Maestro 승인 §3.1)로 늘린다" — 17-43 §2, 17-45:116 (코드 `core/briefer/*.go`, `core/gate/text.go`, `theora.budget.json` core_packages 11)
  - §3.1 budget 파일 형식: "`theora.budget.json`은 다섯 키(`core_lines`·`core_package_lines`·`cmd_theora_lines`·`core_packages`·`sqlite_tables`)의 객체다. 모르는 키·중복 키·빠진 키와 0 이하 값은 오류다. 읽기·측정은 `core/policy`의 `ReadBudget`·`MeasureBudget` 하나를 gate 검사와 콘솔이 함께 쓴다" — `p2-design-split.md` §1-1·1-2 (`core/policy/budget.go:20-63`, `cmd/theora/console_settings.go:87-92`)
  - §3.1 측정 범위: "줄 수는 `core/**`·`cmd/theora/**`의 production `.go`만 센다(`_test.go` 제외, 테스트만 있는 디렉터리도 패키지 수에 든다). 콘솔 HTML·JS·CSS는 세지 않는다" — 16-phase2-first:18 (`core/policy/budget.go:140-182`)
  - §3.1 표·패키지 판단: "`sqlite_tables`·`core_packages` 초과는 Maestro가 판단한다. 새 표·패키지가 Goal 설계에 있고 기존 것으로 대신할 수 없으면 `grant_budget`, 대신할 수 있으면 `retry`, 방향이 설계와 다르면 `escalate`. 숫자 기준은 두지 않는다" — 17-05 (b) (`roles/maestro/agent.md:23`)
  - §3.5 누락 판정: "누락은 제출 tree(`SubmitTree`)의 실제 파일 중 `graph.CoversPath(allowed)` 밖이면서 `adjacent.File`이 정확히 같은 항목이 없는 파일뿐이다. 구현자가 주장한 변경 목록은 쓰지 않는다" — `submit-scope.md` §3.2 (`core/engine/submit_scope.go:16-30`, `stages.go:136-138`)
  - §3.5 반복 안내 억제: "반복 안내 억제 키는 `{Base, Tree, 정렬한 Allowed, 정렬한 Missing}` JSON의 SHA-256이다. 근거는 같은 attempt implement run events 중 Name=`submit`이고 Output 첫 줄이 `submit scope notice: <key>`인 tool_result뿐이다(summary·notes·tool_call은 근거가 아니며, 저장 전에 끊기면 다시 안내한다)" — `submit-scope.md` §3.3·§4 (`core/engine/submit_scope.go:34-45,66-93`)
  - code-structure-policy §9 CLI: "플래그는 `-root`(기본 `.`)·`-files`뿐이고 위치 인자는 invocation 실패다. stdout은 canonical JSON 하나, 진단은 stderr이며 읽기 전용이다" — M1-B0 §3 (`cmd/structurecheck/main.go:16-43`)
  - code-structure-policy §9 exit: "exit 0 = 예외 아닌 hard finding 없음(soft만 있으면 0), 1 = parse·gofmt·hard metric·무효/낡은 예외, 2 = invocation·root/manifest 읽기·내부 실패(2 > 1 > 0). gate는 `go run ./cmd/structurecheck -root .`로 0/비0만 본다" — M1-B0 §3 (`internal/structurecheck/check.go:117-130`)
  - code-structure-policy §9 출력: "JSON top-level은 `policy_digest`·`root`·`summary`·`findings`·`exceptions`·`errors`이고 `files`는 `-files`일 때만 있다. 경로는 root 상대 slash, 빈 collection은 `[]`, 안정 정렬, 시각·호스트·절대 경로 없음(같은 입력이면 같은 바이트)" — M1-B0 §8 (`internal/structurecheck/report.go:10-24`)
  - code-structure-policy §9 digest: "`policy_digest` = embed한 정책 소스 9개를 이름순으로 `이름 NUL LF정규화소스 NUL` 이어 붙인 SHA-256 hex다. revision 번호는 없다" — M1-B0 §5 (`internal/structurecheck/policy.go:14-25`)
  - code-structure-policy §7 자동 예외: "자동 예외는 셋뿐이다: package 앞 `// Code generated … DO NOT EDIT.`, 경로 segment `vendor`, `testdata`. 이 파일은 metric 없이 exception 목록에만 남고, 판정할 수 없으면 fail closed" — M1-B0 §4.2 (`internal/structurecheck/automatic.go:17-53`)
  - code-structure-policy §7 수동 예외: "수동 예외는 root의 `structure-exceptions.json`(선택)만 쓴다. 정확한 파일 경로, metric 열거, 함수 metric은 이름 있는 함수 `symbol`이다. kind `fixture`·`static_data`는 reason·review_when, `production`은 issue·reason·alternatives·review_when이 필수다. `static_data`에 함수·분기가 있으면 거부한다. 중복·없는 경로·낡은 항목은 blocking이고, 예외가 측정값을 숨기지 않는다" — M1-B0 §7 (`internal/structurecheck/manifest.go:14-31`)
- 고칠 어긋남:
  - `DESIGN.md:1-3`·`00-decisions.md:3-5` "Phase 1 범위에서는 이 문서가 우선… 유일한 방법은 이 문서를 수정하는 PR… 코드가 다르면 코드가 틀린 것" → 고친 문장: "DESIGN은 `core/**`·`cmd/theora/**`의 정본이다(콘솔 모양·동작은 `ui-design-standard.md`·`uiux-principles.md`, 구조 수치·판정은 `code-structure-policy.md`가 부속 정본). 동작을 바꾸는 Task가 같은 Task에서 해당 장을 고친다. 문서와 코드가 다르면 현재 동작에 맞춰 문서를 고치고, 코드가 결함이면 후속 Goal로 둔다". 근거: 설계는 Goal design 발행과 Task 병합으로 바뀐다(`core/engine/goal_branch.go:124-197`), 사용자 결정 2026-10-17, 17-11 L3.
  - `00-decisions.md:45` "재기동 시 처음부터, 자동 push 없음" → 삭제. 근거: 현행은 반대다. 재진입으로 attempt를 잇고(§4, `core/engine/restart_stages.go`) 엔진이 non-force push한다(`core/gitops/push.go`).
  - `01-scope.md:5` "UI·HTTP API 없음" → "단일 바이너리 `cmd/theora`: CLI, 감독 부모·엔진 자식(§15), 127.0.0.1 운영 콘솔(§16)". 근거: `cmd/theora/ui_lifecycle.go:51`, `parent.go`.
  - `01:6` "provider는 Codex 하나" → "provider는 `codex`(ChatGPT 계정 Responses)·`claude`(Messages)·`xai`(Responses)다. 로그인·refresh는 외부 CLI 없이 직접 한다(§8)". 근거: `core/config/context.go:64`, `core/claude/`.
  - `01:7` "역할은 implementer·reviewer 둘, Phase 1에서 다시 쓴다" → "역할은 implementer·reviewer·maestro·briefer·designer·curator·retro 일곱과 판정기 Jev다(§12)". 근거: `roles/`, `core/config/context.go:36-55`.
  - `01:19` "계정 하나" → "전역 resource reservation·quota group은 없다. 계정 전환은 provider별 `accounts.json` 순서와 역할별 모델 목록 순서로만 한다(§8)". 근거: `cmd/theora/account_switch.go`, `core/config/config.go:56`.
  - `01:21` "5개 테이블 (§17.11이 7로)" → "표 수 상한은 `theora.budget.json`의 `sqlite_tables`(현재 14)이고 표 목록은 §5 schema다". 근거: `core/store/schema.sql`, `theora.budget.json`.
  - `01:28`·`17-00:5` "conflict 자동 복구는 미룬다" → "충돌 해소 전용 역할·자동 rebase는 없다. 텍스트 충돌은 같은 attempt의 충돌 round에서 implementer가 푼다(§4)". 근거: `core/engine/restart_stages.go:31` `conflictStartsRound`.
  - `01:28`·`15:6`·`17-00:5` "역할 추가(maestro·briefer·curator 제외)… 다중 프로젝트 동시 운영 범위 밖" → "§12 밖의 역할(fixer·conductor 등)은 없다. 프로젝트마다 엔진 하나가 돌고 콘솔은 등록 프로젝트를 함께 본다. 프로젝트 사이 의존·숫자 우선순위·통합 실행 큐는 없다". 근거: `cmd/theora/project.go:329`(`~/.theora/projects.json`), `execution_endpoint.go:65`.
  - `02-dependencies.md:6` "CLI와 읽기 전용 UI(§16.1)" → "CLI·감독 부모·운영 콘솔(§16, 쓰기 포함)". 근거: `cmd/theora/console_write.go`, `console_execution.go`.
  - `02:10` "release PR은 gh CLI로 연다 (§17.9)" → "worktree·candidate commit·merge·통합 head 게시(upstream이면 non-force push, 없으면 `refs/theora/*` CAS)·Goal issue 사본(gh issue). git CLI를 실행한다". 근거: `core/gitops/hosting.go:42-70`, release 삭제 c6049493.
  - `02:17` `core/release/` 행 → 삭제. 근거: `ls core/` = agent briefer claude codex config engine gate gitops graph policy store.
  - `02:19-22` roles가 넷뿐 → "`roles/<role>/` 역할 계약(`agent.md`, Theora 전용 `theora.md`, 역할 `tools.md`, `skills/*.md`). 역할 일곱(§12). `roles/tools.md`는 공용 tool 설명". 근거: `find roles -type f`.
  - `02:22,24` curator "theora.lessons.md 갱신"과 `theora.lessons.md` 행 → 24행은 삭제한다. curator 행은 "로컬 교훈 digest(`.theora/lessons/digest.md`) 작성 역할(§12)"로 바꾼다. 근거: 루트에 파일 없음, `core/engine/lessons.go:46,231`, `curator_spec.go:72-91`.
  - `02:38,40` `engine → … release`, `release → …` → `engine → graph, store, gitops, gate, codex, agent, config, briefer`로 고치고 release 줄은 지운다. 근거: 실제 import.
  - `02:3-25` 표 누락 → 행을 더한다: `cmd/affected/`(gate의 affected 선택기, 표준 라이브러리만; `core/policy/source_test.go:99`, `theora.gate.json`), `cmd/structurecheck/`·`internal/structurecheck/`(구조 검사기, gate가 binary로만 실행).
  - `02:31`·`03:15` "직접 서드파티 2 (sqlite, x/sys)" → "직접 의존은 허용 목록(`modernc.org/sqlite`·`golang.org/x/sys`)의 부분집합이다(현재 sqlite 하나, x/sys는 간접)". 근거: `go.mod:5-17`, `core/policy/budget_test.go:66`. G-207이 이 줄을 바꾼다(아래 겹침).
  - `02:33` "버전·원본·해시는 docs/design/graph-compact.md §2에 고정" → §2.2 안에 고정값 한 줄(위 현행 규칙). 근거: 끝난 Goal 설계 파일은 인용하지 않는다.
  - `03-budgets.md:9-15` 표에 테스트 파일 행 없음 → "테스트 파일 logical lines | 600 권장 / 900 하드" 추가. 근거: `internal/structurecheck/metrics.go:17-18`.
  - `03:26` goroutine 예외 목록 누락 → "`theora run` 자식의 wake port 수신 하나"(`cmd/theora/child_signals.go:45`)와 "UI 변경 허브 수신 하나"(`cmd/theora/change_hub.go:109`, screen-push)를 더한다. 나머지는 코드와 일치한다: `console_lifecycle.go:192`, `console_execution.go:311`, `console_provider.go:53`, `ui_lifecycle.go:43-51`, `child_signals.go:116`, `parent_ui.go:34`, `core/store/changes.go:99`, `core/codex/judge.go:64-81`.
  - `03:28`·`03:51` 시간 주입 대상 "…·core/release" → "core/engine·core/agent·core/briefer". 근거: core/release 없음.
  - `03:31` "분할한 흐름 패키지(`core/release`, 뒤의 maestro)가 정의하는 Host" → 문장 삭제(지금 해당 패키지 없음, 필요할 때 더한다). 근거: 같음.
  - `03:32` "환경변수는 `THEORA_LIVE` 하나만 읽는다" → "Theora는 환경변수로 동작을 바꾸지 않는다(자식 프로세스에 넘길 환경만 고른다). 예외: 라이브 테스트 `THEORA_LIVE`(테스트만)와 엔진이 candidate gate에 넘기는 `THEORA_BUDGET_FILE`(policy 검사가 읽음)". 근거: `core/policy/repository_budget.go:7`, `core/engine/stages.go:450`, `core/gate/gate.go:317-322`.
  - `03:32` 설정 파일 목록 → 뒤에 "`~/.theora/projects.json`은 등록 프로젝트 목록(§10)이고 `.theora/data/*.json`(execution·inbox-dismissed·account-profiles)은 상태이며 설정이 아니다"를 더한다. 근거: `cmd/theora/project.go:329`, `console_inbox.go:27`, `console_profile.go:43`, `execution_endpoint.go:65`.
  - `03:40` "(…목록은 `TASKS.md` P1-T07)" → 괄호 삭제. 근거: 이력 파일, 실제 목록은 `core/engine/fake_git_contract_test.go`.
  - `03:47` §3.4-2 줄 세기 범위 누락 → "production `.go`만, `_test.go` 제외, 테스트만 있는 디렉터리도 패키지 수에 든다". 근거: `core/policy/budget.go:149,177`.
  - `03:63` `[submit-scope §§3–4]` 링크 → 위 두 줄을 §3.5에 직접 쓰고 링크는 삭제.
  - `03:65` "(task-to-main §3) … (task-to-main §4-2)" → "(§4 설계 발행)·(§4 Goal review 시작 뒤 design 변경 금지)"로 고친다.
  - `03:7` `[inbox-design-chat §2-3]`·`[inbox-dismiss]` 링크 → §3.1에는 단계 규칙만 남긴다(상수 5,000/2,000/2,000, 자동 Goal 없음; `core/engine/line_steps.go:10`). 카드 표시·클릭·×는 §17(ch-notify-design)로 보낸다.
  - `03:5` "(§17.5 (b))" → "(§3.1 표·패키지 판단, §12 maestro)".
  - `code-structure-policy.md:7,103,231,283` `../AGENTS.md#현재-소유권-배치와-변경-기준`·`#개발-완료-전-단일-계약` → 링크 삭제. 단일 계약 원칙("개발 완료 전에는 내부 계약 revision·호환 분기를 두지 않는다. 옛 DB는 §5 예외대로 그 자리에서 고친다")은 §0에 직접 쓴다. 근거: AGENTS.md는 하네스 계약이고 해당 절이 없다.
  - `code-structure-policy.md:14-16,101-110,126-136,204-217,287` Bridge·Flow·Crew·Studio·Room·Planner·Fixer·Analyst → 삭제. 소유권 문장은 "상태 전이는 `core/graph` 순수 함수 + `core/store` 한 메서드뿐(§3.2)"으로 바꾼다. 근거: 해당 subsystem·역할 없음.
  - `code-structure-policy.md:185-189` 자동 예외 4종 → 3종으로 고친다(static data는 수동 `static_data`). `:193-199` 수동 예외 서식 → `structure-exceptions.json` kind별 필드(위). 근거: `automatic.go:17-53`, `manifest.go:14-31`.
  - `code-structure-policy.md:237-248,253` "M1/B0 … 최소 출력 … policy revision" → 위 CLI·exit·JSON·`policy_digest` 규칙으로 바꾼다. 근거: `report.go:10-24`, `policy.go:14-25`.
  - `code-structure-policy.md:258` "hard violation이 있으면 bootstrap integration을 막는다" → "hard violation은 structurecheck를 실패시켜 Task gate를 막는다(gofmt 포함)". 근거: `theora.gate.json`, `check.go:117-130`, 16-phase2-first:149.
  - `code-structure-policy.md:26-51` 수치 표 → 숫자는 §3.1에 두고, 이 표 자리는 "수치: DESIGN §3.1"로 둔다(두 곳 표류 방지). 역할 계약 문장의 "per docs/code-structure-policy.md"는 파일이 남으므로 그대로 둔다.
  - 코드 쪽 후속(문서가 아니라 코드가 낡음):
    - `core/policy/source_test.go:101,103,132,241`과 `policy_test.go:75-78,107,222-223`의 죽은 `core/release` 항목
    - `core/engine/lessons.go:22` `lessonsFile = "theora.lessons.md"` 상수(사용처 확인 필요)
- 지울 이력 종류:
  - 측정표 "0.1 2026-10-05 main 상태"와 "루프가 닫힌 적 없다"
  - 결정 로그: "0.2 기존 코어 폐기", "0.3 Phase 1의 유일한 목표" 흐름도, "0.4 Auto-Relay에서 가져온 것" 출처 열(`fixer_resume.rs` 등). 현행 원칙과 이유만 §0에 남긴다.
  - "Phase 1/Phase 2/§16·§17에서 설계했다" 시점 표현과 "기존 코어 | Phase 1" 비교 표 형식(01:12-24)
  - "§2.3 Phase 1 작업 브랜치"(`core/p1`, "2026-10-05부로 중단", P1-T09)
  - "(사용자 결정 2026-10-11/2026-10-13)" 제목 꼬리
  - "이전에는 … needs_input 35건 중 16건 … G-82" 경위
  - "이전 목표(Linux 3분…) 641초(2026-10-10)" 측정 경위
  - "이력은 git log에 남기고 DESIGN에는 적지 않는다"는 §0 원칙 한 번으로 줄인다
  - 17-00의 절 순서·구현 순서 예외 결정(2026-10-06~10-10)
  - 17-43·17-45의 Task 분할·예산 예상·완료 조건·변경 허용 경로
  - 17-48의 goal 브랜치·착륙 worker·Goal PR 요지
  - "(옛 방향 감독은 §17.28, 철회)" 같은 철회 각주
  - code-structure-policy의 Igor-Thrago 출처·bootstrap·M1-T0x milestone·§10 Bootstrap integration 전체

### 4.2 ch-execution

새 파일은 `04-execution.md` 같은 이름으로 다시 쓴다. 코드·문서가 인용하는 번호 §4.1–§4.6(특히 §4.3-6-2, §4.4, §4.5, §4.6)은 뜻을 그대로 두고, 새 소절은 뒤에 붙인다: §4.7 이어 가기·재진입, §4.8 round 종류(fix·무변경·병합 tree·충돌·줄 수 막힘), §4.9 Goal 사이 의존·goal-review, §4.10 실행 제어 계약(계약 1 + "계약 0 (구 부모)" 소절 하나).

- 원본:
  - `docs/core/design/04-execution.md` 전체(다시 씀). §15로 넘길 줄(Ctrl+C 30s :121, 자기 wake 예약 :120의 엔진 프로세스 부분)은 ch-cli-engine이 옮길 수 있게 표시만 한다.
  - `01-scope.md:7–10` — 병렬 2·통합 직렬화, attempt 3회·`max_fix_rounds` 2, 재기동 이어 가기. 뜻은 04 §4.2·§4.5·§4.6에 이미 있다. 기본값은 §11 JSON을 가리킨다.
  - `16-phase2-first.md:159`(§16.7-2 변경 없는 fix round, 그대로 §4.8로), `:165`(goal close 전이 부분만, 명령은 §10).
  - `05-storage.md:23–25` — 실행 전용 읽기·자동시작 등록 경계 중 계약 규칙 문장을 §4.10에 둔다. 저장 열·예외는 §5에 남는다.
  - `00-decisions.md:43–56` — §4 규칙의 이유(fix round는 같은 대화, salvage 보존, touches 배제, provider 장애 무소모, ask_user 정지). 원칙 문장은 ch-foundation이 §0에 두고, §4는 규칙만 쓰고 §0을 가리킨다.
  - `17-02-continuation.md` — 복원 재료, 대화 복원 4단계, `# Restart` 상수, 재진입 표, `captureWithoutGate`, 바뀌지 않는 것(규칙 부분), 계약 1 사용자 종료 뒤 같은 프로세스 복원(→§4.7·§4.10). 예산 이월(→§7.6), 설계 채팅 L40(→§18), 재시작 쪽 일(→§15)은 다른 장 몫이다.
  - `17-16-provider-failure.md` 전체 → §4.4·§4.7. provider 실패 run의 fail은 지우지 않음, `providerEntry`, `sameAsInterrupted`, reset 대체, 따로 처리하는 run 종류.
  - `17-22-worktree-continue.md` — 17.22-1(병합 tree gate 재실행 3조건, `merged_gate_rerun`), -2(merged round, `continue{base,candidate,gate_run}`, worktree M으로 ff, 무변경 merged round 직행), -3(실패해도 worktree 유지, 지우는 세 때), -4(이전 worktree 찾기 a·b·c, 이어받기 3조건·절차, 이동 중단 완결, head 병합, round 1 capture), -9(답 재진입), 비교 attempt base 고정(L64) → §4.3·§4.7·§4.8. RoundMessage·대화 표·packet 줄(→§7), git 명령(→§9), 17.22-6 테스트 대기(→§14)는 다른 장 몫이다.
  - `17-32-conflict-round.md` — 충돌 round(attempt당 2회, `max_fix_rounds`에 세지 않음), `continue{kind}`, `after_abort`, 표식 3줄 검사, MERGE_HEAD commit, head sync·`capture_sync`, 비교 attempt는 sync하지 않음, 복원 → §4.8. gitops 함수 목록은 §9로 간다.
  - `17-47-cross-goal-deps.md` — `<goal>/<task>` deps, `Edge{GoalID,FromGoal,From,To}`, `deps_format`, ready = 직접 선행 done, 정렬 seq 우선 → §4.9. schema는 §5, `goal add` exit 2와 `status waits`는 §10이다.
  - `17-03-ui-write.md:32` — running Task에는 어떤 동작도 전이 표가 거부하고, 쓰기 뒤 wake한다(§4.2 한 줄).
  - `17-05-maestro.md` — Maestro run = `stage='maestro'`(attempt = 현재 attempt, round = n번째, 슬롯 밖 한 번에 하나), 계약 1에서도 Maestro·tell 유지, answer·retry·grant는 실행 선택을 바꾸지 않음 → §4.5·§4.10 한 줄씩.
  - `17-07-dirty-checkout.md` — "사용자 checkout의 변경을 지우거나 사용자 브랜치에 커밋하지 않는다, 로컬 main 전진은 ff-only best-effort이고 묻지 않는다". 뜻은 §4.3-6-5에 이미 있다.
  - `17-13-briefing.md:18–19` — brief run 시작 조건(한 번에 하나, 슬롯 밖, 예약 Goal `theora-briefer`, attempt 0)을 §4.5 슬롯 밖 역할 목록에 한 줄로 둔다.
  - `17-19-followup.md:13` — auth pause는 `ErrProviderRejected`와 `context_length_exceeded`가 아닌 failed 응답에만 걸리고, 모델 미지원·과부하는 backoff다(§4.4, §8과 함께).
  - docs/design(현행 규칙 출처): `run-control.md` §1·§2-2~2-6, `goal-order.md` §2-2, `merged-round-direct.md` §1-3·1-5, `focused-reading.md` §2.1·2.2, `line-budget.md` §1-3~1-6, `line-auto-grant.md` §2-1~3, `review-continue.md` §2-1·3-1~3, `model-compare.md` §2-1·2-3, `task-to-main.md` §3-1·3-2·4-1·4-2, `approved-run.md` §2.3(job 부분), `goal-waits-view.md` 2-2, `project-add.md` §4-3, `budget-rule-packet.md` §0(prepare의 budget 파일 검사), `task-execution-parallel.md` §§2·5(04:38·55–61·116–117에 이미 있고 인용만 바꾼다).

- 현행 규칙(docs/design에서 옮김):
  - **§4.10 계약 0 소절** (출처 run-control §1, 코드 core/store/run_control.go:13-110)
    - `run_control` 한 행의 mode는 `stopped`·`running`·`until`·`draining`이다. target은 until에서만 쓰며 `<goal>` 또는 `<goal>/<task>`다. 행이 없으면 running으로 읽는다.
    - `SetRunControl(c, from)`은 from이 nil이면 upsert한다. 아니면 저장된 (mode, target)이 둘 다 같을 때만 바꾼다(CAS). 오류는 `ErrControlTargetUnknown`·`ErrControlTargetDone`이다. 출처 run-control §1 (store/run_control.go:24-25,54,100-107)
    - until 범위 `graph.UpTo`: 경계 seq 이하의 끝나지 않은 Task와, edge를 거꾸로 따라간 끝나지 않은 선행 전부다. 줄을 둔 뒤 등록된 Task는 범위 밖이다. 출처 run-control §2-2 (graph/upto.go:11-47, engine/run_control.go:85-97)
    - mode별 허용
      - running은 모두 허용한다. until은 범위 안의 새 attempt·이어 가기·Goal review만 허용한다. draining은 범위와 무관하게 이어 가기만 허용한다. stopped는 아무것도 허용하지 않는다.
      - brief·designer는 모든 mode에서 돈다. Maestro·curator·retro·설계 발행은 running·until에서만 돈다. 계약 1에서는 늘 허용한다.
      - 출처 run-control §2-3 (engine/run_control.go:27-51, scheduler.go:141-154, curator.go:37, goal_branch.go:125, retro.go:86, goal_review.go:95)
    - draining이 모든 이어 가기를 허용하는 이유: 자식 교체가 진행 중 attempt를 이어 가기로 바꾸므로, attempt별 표시를 저장하지 않고도 진행 중인 것을 끝까지 가게 하기 위해서다. 출처 run-control §2-3 (run_control.go:42-43)
    - 자동 전이
      - until의 live 범위가 비면 draining으로 바꾼다. 사유는 `until reached`, target이 없어졌으면 `until target missing`이다.
      - draining인데 active·이어 갈 attempt·Maestro·curator·Goal review가 없으면 stopped(`drained`)로 바꾼다.
      - 쓰기는 CAS다. 실패하면 다음 판정에서 다시 읽는다. 바뀌면 INFO `run control`을 남긴다.
      - 출처 run-control §2-4 (run_control.go:55-83,106-150)
    - 줄을 정하거나 옮기거나 종료해도 진행 중 attempt는 끊지 않는다. 종료 단위는 attempt다. 범위 밖 attempt가 실패해 ready가 되면 다시 시작하지 않는다. 바로 멈추는 것은 긴급종료(halt)뿐이다. 출처 run-control §2-5·6 (run_control.go:27-47)
    - 계약 0 Goal 종료 `goals.stopped`
      - 그 Goal의 새 attempt와 Goal review 시작만 막는다. until의 이어 가기는 `scope`로, 새 attempt와 완료 판정은 `live`(`LiveScope`)로 본다.
      - stopped Goal의 Task는 touches를 점유하지 않는다. 계약 1 일반 Goal에는 쓰이지 않는다.
      - 출처 goal-order §2-2 (run_control.go:27-47,127-136, graph/upto.go:50-63)
  - **§4.5 스케줄러**
    - 백그라운드 job 슬롯은 Tick이 `e.mu` 아래에서 만들고 수집한다. worker는 결과를 보내고 Wake할 뿐이다. `startBackground`는 슬롯·메타를 공개한 뒤 goroutine을 시작한다. 출처 focused-reading §2.1·2.2 (engine/background_jobs.go:9-33)
    - 완료 수집 순서는 attempt → brief → cardSync → retro → maestro → approved → goalReview → curator, 그다음 설계 대화별 designer다.
      - 첫 오류에서 멈춘다. 결과는 한 번만 소비한다.
      - poll이 있는 슬롯(Goal review)은 Task 마무리를 확인하지 못하면 결과를 되돌린다.
      - 출처 focused-reading §2.1 (scheduler.go:326-336, background_jobs.go:35-61)
    - 종료 대기 `waitBackground`는 받은 값을 채널에 되돌린다. 30s를 넘으면 `read job shutdown exceeded 30s` 오류다. 출처 focused-reading §2.1 (background_jobs.go:63-79, scheduler.go:454)
    - 승인된 명령 job
      - Tick 끝(admit 뒤)에, 승인됐고 결과 없는 요청의 첫 항목 하나를 시작한다.
      - attempt 슬롯·mode·실행 선택·provider 상태와 무관하다. 교체 대기 중이나 엔진이 멈추는 중이면 시작하지 않는다. 정지(30s)와 교체 대기 `readWorkersActive`에 포함된다.
      - 출처 approved-run §2.3 (engine/approved_run.go:16-31, scheduler.go:71, rebuild.go:170,182)
    - `touch_waits`
      - admit 뒤 실제로 시작한 후보와 occupied를 active로, 시작하지 않은 후보를 waiting으로 나눈다.
      - `graph.TouchWaits`(shared_paths 제외)로 만들고, 값이 바뀔 때만 run.state에 쓴다. admit이 안 돈 Tick은 `{}`다.
      - 엔진 판정은 이 값을 읽지 않는다.
      - 출처 goal-waits-view 2-2 (scheduler.go:27,157, graph/ready.go:86, run_state.go)
    - Goal 진행은 issue에 기대지 않는다. scheduler에 issue 대기가 없다. 출처 project-add §4-3 (scheduler.go 전체, cmd/theora/goal_issue.go:39-51)
  - **§4.3-1 prepare**
    - 설계 발행 commit은 integration worktree에서 `docs/design/<goal>.md` 한 파일만 쓴다. 메시지는 `Design <goal-id>` + 빈 줄 + `Design-Hash: <sha256>`이고, gate하지 않는다. 출처 task-to-main §3-1 (gitops/goal_branch.go:39-99, engine/goal_branch.go:166-196)
    - 발행 여부는 fetch한 통합 head의 가장 최근 `Design <goal-id>` commit의 `Design-Hash`만 본다. 그래서 A→B→A update는 A를 다시 쓴다. 출처 task-to-main §3-1 (gitops/goal_branch.go:101-127)
    - design을 비우면 파일을 건드리지 않고 `design_published`만 비운다. 발행은 merge 잠금을 `TryLock`으로만 잡고, 병합 중이면 미룬다. 출처 task-to-main §3-1·3-2 (engine/goal_branch.go:137-150)
    - 설계 미발행 Goal은 Task admission과 Goal review 시작을 모두 하지 않는다. Maestro 두 진입점은 `goalHead`를 snapshot한다. 출처 task-to-main §3-2 (scheduler.go:182-188, store/goal_review.go:31, maestro.go:120, maestro_once.go:78)
    - prepare는 줄 수를 세지 않는다. 통합 head의 `theora.budget.json`을 `ReadLineBudget`으로 검사해, 없거나 형식이 틀리면 prepare 실패다. 출처 budget-rule-packet §0 (engine/line_packet.go:50-75)
  - **§4.8 줄 수 막힘**
    - 후보 diff에 `theora.budget.json`이 있으면 허용 경로와 무관하게 범위 위반이다(submit·capture 둘 다). 출처 line-budget §1-3 (engine/line_budget.go:250-267)
    - candidate gate와 merged-tree gate 직전에 `MeasureLines`로 잰다.
      - `그 시점 main 상한 + Task 증가분`을 넘으면 gate 없이 attempt·round를 유지한 채 `blocked`가 된다. reason은 `line_budget: <키> <측정>/<상한> …`이다.
      - 막힌 gate run result에 `{"line_budget":{stage,commit,main,over}}`를 남긴다.
      - 출처 line-budget §1-4 (line_budget.go:104-150)
    - 승인(`GrantBudget`·`grant_budget`·`task grant`·`POST /task/grant`)은 막힌 gate run에 `line_grant` note를 쓰고 Ready로 바꾼다. 증가분은 마지막 retry 뒤 모든 `line_grant.over`의 키별 합이다. 출처 line-budget §1-5 (line_budget.go:45-75, store/line_budget.go:13)
    - 재진입: candidate면 gate부터, merged면 merge부터(integration을 다시 만들고 다시 잰다) 한다. attempt·round는 올리지 않는다. 출처 line-budget §1-6 (line_budget.go:213-248)
    - 엔진 자동 승인 `line_grant{by:engine,reason:auto}`
      - candidate는 현재 gate run에, merged는 Merge 직후·Budget commit 전에 바깥 merge run에 쓴다.
      - `sqlite_tables`·`core_packages`만 멈춘다. 재실행·재시작해도 두 번 쓰지 않는다.
      - 출처 line-auto-grant §2-1~3 (line_budget.go:104-176)
  - **§4.8 무변경 merged round**
    - 생략은 두 조건이 다 맞을 때만 한다: implementer가 충돌 commit을 채택하지 않았고(`capturedHead` 없음), 원래 후보 C의 성공한 후보 gate run이 남아 있다.
    - 기록이 없으면 capture sync → gate → review → merge로 간다. 생략한 capture result에 `"skipped":"gate_review_unchanged_after_merged_gate"`를 남긴다.
    - 출처 merged-round-direct §1-3·1-5 (round_stages.go:18-34, merge_continue.go:58-69)
  - **§4.7 review 재진입**
    - 복원 원본은 마지막 non-review run 뒤 같은 round review run 중 `model_response`가 있는 가장 최근 것이다.
    - 첫 item이 `\nDiff: <base>..<candidate>\n`을 담은 user message가 아니면, WARN 뒤 reset 없이 새 packet으로 시작한다.
    - 출처 review-continue §2-1·3 (engine/restart_runs.go:336)
  - **§4.7 `# Restart` 문구**
    - review용 문구는 `conversation_events.go:15` 상수다. provider 실패 뒤에는 첫 문장을 "provider 요청이 실패해 run이 끝났다(<kind>)."로 바꾼다(implement도 같다).
    - 출처 review-continue §3-2 (conversation_events.go:15, restart.go:173-182)
  - **§4.7 이어 간 review run**
    - 같은 CacheKey `<goal>/<task>/a<n>/reviewer`·Prior·PriorTarget·Continued로 시작한다.
    - 첫 요청 전에 `{"continued_from":<id>}` note를 쓰고, interrupted로 닫을 때 note를 result로 옮긴다.
    - 출처 review-continue §3-1·3 (restart.go:24)
  - **§4.9 goal-review**
    - `WithGoalReview`
      - Task 2개 이상, `goal-review` 없음, `theora-` 예약 Goal 아님일 때 마지막 Task로 덧붙인다.
      - title `Goal 전체 리뷰`, 고정 spec, deps = 다른 Task 전부, touches·allowed = 합집합이다.
      - touches 50개·allowed 100개를 넘으면 같은 깊이의 상위 접두로 줄여 `allowed ⊇ touches`를 유지한다. 다른 Task 중 allowed가 빈 것이 있으면 빈 목록이다.
      - 출처 task-to-main §4-1, model-compare §2-1 (graph/goal_review.go:10-46)
    - Goal review run
      - `stage='goal_review'`, attempt 0·round 0이고, 슬롯 밖에서 한 번에 하나다.
      - 결과 없는 run 뒤에는 다음 기회에 다시 연다. 그동안 그 Task는 admission하지 않는다. reviewer 사슬을 쓴다.
      - 출처 task-to-main §4-2 (engine/goal_review.go:95-111, store/goal_review.go:86)
    - 설계 고정: `goal_review` run이 하나라도 있으면 design 변경은 `design_fixed`로 거부한다. `StartGoalReviewRun`은 design hash가 인자·`design_published`와 같을 때만 run을 넣는다. 출처 task-to-main §4-2 (store/goal_review.go:31,93-104)
    - `changes_requested`
      - result는 `{needs:"fix",findings,added_task,verdict,summary}`다. round 1 RoundMessage에 `# Findings`를 넣고, dispositions가 필수다.
      - attempt 2 이후도 같은 findings를 쓴다. 재시작하면 Goal review findings를 이전 findings로 넣는다.
      - 출처 task-to-main §4-2 (goal_review.go:18-24,403-415, restart_runs.go:74)
    - 무변경 수정: 후보가 base와 같아도 dispositions가 findings 전부를 `rejected`로 덮으면 candidate=base(`unchanged:true`)로 gate·review로 간다. 출처 task-to-main §4-2 (stages.go:283-301, goal_review.go:419-445)
  - **§4.3 비교 attempt**: implement는 `compare.role`(fallback 포함)로 돌고, reviewer·maestro는 설정값을 그대로 쓴다. 출처 model-compare §2-3 (engine/compare.go:47-56, attempt.go:451-452)

- 고칠 어긋남:
  - **04 본문**
    - `04-execution.md:67` "발행 실패는 … 다음 tick에 재시도" → "발행 실패는 그 Goal만 보류하고, 1분 뒤 그 Goal의 발행을 다시 시도한다(Goal별 예약 하나)." (core/engine/goal_branch.go:152 `retryLater("design/"+id)`, wake.go:53-63)
    - `04-execution.md:81` "로컬 main 전진은 … 매 tick 재시도 … 다시 checkout하면 다음 tick에 재시도" → "로컬 main 전진은 best-effort다. git 오류는 1분 뒤 다시 시도한다. checkout되지 않은 main(`stateUncheckedBranch`)·뒤에 있지 않은 main은 WARN만 남기고 예약하지 않는다. 엔진이 다음에 깨어날 때 다시 본다." (core/engine/main_merge.go:120-168)
    - `04-execution.md:105` "답은 가장 최근 needs_input으로 닫힌 run(implement 또는 merge, §17.7-4)" → "답은 가장 최근 needs_input implement run에 note로 붙는다. 엔진은 merge needs_input을 만들지 않는다." (engine/answer.go:14-35. store/actions.go:53은 옛 merge run도 받는다 → 코드 후속)
    - `04-execution.md:119` tick 순서 → "Tick: 수동 '다시 확인' fetch(`reloadMain`) → 설정 다시 읽기 → 최초 reset → designer·Task 중단 처리 → 완료 수집 → (정지 중이면 끝) → 회고 카드 동기화 → 실행 상태 읽기 → 로컬 main 전진 → 설계 발행 → curator → 재빌드·교체 판정(교체 대기 중이면 designer만 시작) → admission: ready 계산 → Goal review 시작 → (`canStart`면) brief → designer → (running·until·계약 1) retro → Maestro → 빈 슬롯만큼 attempt → 승인된 명령 → 회고 다음 일정 예약." (scheduler.go:15-71,101-155). 괄호 "(§17.5, auth pause 중에도 확인)"의 재빌드 인용은 §15로 고친다. "tick_interval 60s" 표현은 G-201 no-tick 결과를 따른다.
    - `04-execution.md:122` "기존 일곱 백그라운드 슬롯" → "백그라운드 슬롯은 brief·cardSync·retro·maestro·approved·goalReview·curator와 설계 대화별 designer다." (scheduler.go:326-336)
    - `04-execution.md:42,46,51,109` P1-T01·P1-T07·TASKS.md 7d 문장 → 지운다. 46은 현재형 한 줄 "pending→ready는 `DependenciesDone` 이벤트로 표현한다"로 둔다.
    - `04-execution.md:38` 계약 전환 서술("새 순수 이벤트 … 추가", "구 부모의 자동 자식 교체는 계약 0을 유지한다") → 현재형 전이 규칙으로 쓰고, 계약 0 문장은 §4.10 소절로 모은다.
    - 계약 0 처리: 운영 DB `.theora/data/core.sqlite3`의 `run_control.execution_contract`는 1이고 `~/.theora/projects.json`은 없다. 그래도 코드 경로(cmd/theora/run_control.go:121-140, core/engine/run_control.go)는 살아 있으므로 계약 0은 한 소절로 남긴다.
  - **17-02**
    - `17-02-continuation.md:5` "§17.7-4(merge 재진입), §17.16, §17.22-9 셋" → "시작 때 말고 run을 잇는 경로는 셋이다. provider 실패 뒤 같은 attempt, 답·예산 승인을 받은 implement(`answeredImplement`·`budgetLimit`), interrupted merge의 `pendingMerge`다." (answer.go:14-35,22, main_merge.go:173)
    - `17-02-continuation.md` 재진입 표 merge 행 "통합 브랜치 head" → "candidate가 이미 main(`goalHead`: upstream이면 `<remote>/<branch>`, 아니면 `refs/theora/<branch>`)에 들어 있으면 그 head로 AttemptMerged, 아니면 §4.3-6을 처음부터." (goal_branch.go:15-24, merge.go:88 `finishPublished`)
    - `17-02-continuation.md:32`와 표 전반의 용어 "통합 브랜치" → "main(통합 head)". 코드 문구 merge_continue.go:72가 "통합 브랜치"를 쓰는 RoundMessage는 §7이 정한다.
  - **17-16** `17-16-provider-failure.md:7` "review면 review 재실행" → "review면, 판정 없이 끝난 같은 round review run에 `model_response`가 있을 때 그 대화를 복원해 잇는다(`# Restart` 본문은 provider 실패 문구). 응답이 없었으면 같은 candidate로 review를 다시 연다." (restart_runs.go:280-300,320-325, restart.go:174-182)
  - **17-22**
    - `17-22-worktree-continue.md:27` "그 뒤는 보통 round다 …" → "그 뒤 round에서 변경이 있으면 보통 round(capture sync → gate → review → merge)다. 변경 없이 submit했고 원래 후보의 gate 통과 기록이 있으면 merge로 바로 가며, merge는 병합 tree gate를 다시 돈다." (round_stages.go:31, merge.go:99,117)
    - `17-22-worktree-continue.md:57`(conflict여도 이어받고 base 유지)이 현행이다. :106의 반대 서술은 이력이라 따로 고치지 않는다. (inherit_move.go:296-312)
  - **17-13** `17-13-briefing.md:18` "tick마다 … briefer 역할의 provider가 canStart면" → "엔진이 새 run을 시작할 수 있고(`canStart`, 엔진 전체 판정) 진행 중 brief run이 없으면, 가장 오래된 미완료 행으로 run 하나를 시작한다." (engine/brief.go:31)
  - **docs/design**
    - `docs/design/run-control.md` 2-3 표에 retro·designer가 없다 → 위 현행 규칙 문장이 맞다. (run_control.go:27-51, scheduler.go:141-154)
    - `docs/design/task-to-main.md` 4-1에 `theora-` 제외가 없다 → 코드가 맞다. (graph/goal_review.go:11)

- 지울 이력 종류:
  - Phase·Task 번호 머리와 테스트 이름 정정 문단: "(P1-T01 보완)", "P1-T01의 기존 일곱 이벤트만으로는…", "이 보완은 P1-T01 산출물에…", "P1-T07 완료 조건 테스트 이름…TASKS.md 7d".
  - 계약 0→1 전환 서술, "기존 이벤트…새 순수 이벤트를 추가한다" 같은 변경 대비 문장.
  - "관측 (2026-…)" 단락: 17-02 L3·L36 괄호, 17-16 L3, 17-22 L3·L17·L82–95·L112, 17-32 :3, 17-47 :3.
  - "사용자 결정 (2026-10-08)" 머리: 17-22 L5, 17-16 L11. 원칙 한 문장만 남긴다: "확인 없이 worktree를 지우지 않는다. 이어받기를 먼저 판정하고 salvage는 보조다."
  - "Task (Goal p2-…)"·완료 조건 테스트 목록·변경 허용 경로·"바뀌는 문장과 예산" 단락: 17-02 L44, 17-16 L11, 17-22 L97–108, 17-32 :111–127, 17-47 :20–29.
  - "§17.7-4(answeredMerge)에 이은 두 번째…" 같은 순서·비교 구절, 17-07 dirty/stash 질문 서술 전체.
  - "옛 DB의 `release_failed` 행" → §5 한 줄로 옮긴다. release·Goal 브랜치·착륙 worker 언급은 지운다.
  - tick 주기 표현("다음 tick", "매 tick", `tick_interval` 60s) → G-201 결과 문장으로 바꾼다.

- 코드 후속(문서가 아니라 코드가 낡음):
  - core/store/actions.go:36,53 — Answer가 옛 merge needs_input run과 `stash`(`ErrStashBy`)를 받는다.
  - core/engine/types.go:100,102 `StashCheckout`·`FastForwardCheckout`, gitops `ErrDirtyCheckout` — 호출처가 없다.
  - core/agent/packet.go:184 — 없는 "착륙 gate"를 말한다.
  - 계약 0 경로 제거 — 별도 설계가 필요하다(test-prune.md:27).

### 4.3 ch-storage-git

기준 main 9fb06eec(2026-10-17). 줄 번호는 각 파일 자체. 코드 근거 `file:line`.

- 원본:
  - DESIGN: `05-storage.md` 전체(1–163, SQL 블록 27–147), `09-git.md` 전체(1–19).
  - DESIGN 17-* (§5·§9 부분만): `17-03-ui-write.md` L7–14·L18(store 동작 계약·`by`·events 기록), `17-05-maestro.md` stage `maestro` runs 행·CHECK 재구성 문단, `17-06-output-reference.md` `model_request` 참조 형식(events 저장 형식) 문단, `17-07-dirty-checkout.md`(남길 한 줄), `17-09-release.md` L9(hosting 판정·gh 환경)·stage `release` 호환, `17-11-console.md` L129–132(`quotas` 쓰기 3종)·L175(`telegram_messages`), `17-13-briefing.md` L11·`briefings` 미완료 규칙, `17-14-accounts.md` L43(`accounts.state` 파일 — §8 정본, §5엔 파일 목록 한 줄만), `17-20-console-fixes.md`(Usage의 예약 Goal 제외), `17-22-worktree-continue.md` §4/§9 공동 3줄(worktree `M` ff 이동·지우는 때·이동 중단 완결)과 L57 head 병합, `17-23-display-numbers.md` L7–11(seq·summary·번호 부여), `17-28-babysitter.md` stage `watch` 잔존, `17-32-conflict-round.md` L107(gitops 함수 목록), `17-35-lessons.md` `judge_usage`, `17-39-credits.md` `quotas.credit_state`, `17-41-git-processes.md` 전체(결정 1–2만 현행), `17-47-cross-goal-deps.md` L6(`task_edges.from_goal`·재구성), `16-phase2-first.md` L22(§5 인용)·L157(push 환경 예외).
  - docs/design (§ 앵커): `p2-git-concurrency.md` §2-1~2-5, `task-to-main.md` §2-1, `designer-parallel.md` §2.1, `submit-scope.md` §2.1, `line-budget.md` §1-3·§1-7, `line-auto-grant.md` §3-2~3-4, `fake-git-tests.md` §2, `retro.md` §2-1·§3-8·§4-1, `attempt-ledger.md` §2-1, `model-compare.md` §2-1, `goal-order.md` §2-2-1, `design-chat-ui.md` §1-2~1-4, `console-detail-tabs.md`(`tasks.brief` 저장), `review-continue.md` §3-1·3, `gate-progress.md` §1(이름 인용만).
- 현행 규칙(docs/design에서 옮김):
  - 엔진 git은 한 저장소에 잠금 하나: `gitops.Repo`와 `WithBranch` 사본이 같은 `refs.lock`, engine은 `Git.Bind`로 사본만 만든다 — p2-git-concurrency §2-1 (core/gitops/repo.go:56-65, core/engine/repo.go:9-22)
  - engine은 git을 `Deps.Git`(engine `Git` interface)로만 쓰고 실제 저장소는 `RepoGit{*gitops.Repo}`가 `WithBranch`로 만족한다. engine production에 `gitops.Open`·type assertion 없음 — fake-git-tests §2 (core/engine/repo.go:10-22, git_interface_test.go:15 `TestEngineUsesGitInterfaceOnly`)
  - 읽기·쓰기 잠금(context 취소, 쓰기 대기자 있으면 새 읽기 대기). 하위 명령 표로 분류: 표 밖·worktree를 읽는 `status`·`diff`·`ls-files`·`--textconv`/`--ext-diff`/`--filters`는 쓰기, `config`는 인자로 구분. 잠금 안 git 프로세스 하나 — p2-git-concurrency §2-2 (git_class.go:9-60,107-215, repo.go:286-299)
  - 읽기 `diff`·`show`·`log`에 `--no-textconv --no-ext-diff`, 구분자 없는 읽기 `diff`에 `--`, 읽기 명령 환경 `GIT_OPTIONAL_LOCKS=0` — p2-git-concurrency §2-2 (git_class.go:220-236, repo.go:301-303)
  - 로컬 git은 2분 timeout + `WaitDelay` 5초, timeout은 `cause: timeout`이며 재시도 없음 — p2-git-concurrency §2-2 (repo.go:290-310, command.go:48-49)
  - 네트워크 명령(fetch·push·ls-remote)은 잠금 밖, `-c fetch.writeCommitGraph=false -c fetch.bundleURI= -c fetch.recurseSubmodules=false`. 모든 엔진 git에 `-c gc.auto=0 -c maintenance.auto=false -c core.fsmonitor=false` — p2-git-concurrency §2-3·2-4 (git_class.go:222-224)
  - git stderr 원문은 오류에 넣지 않고 원인 이름만(`config_unreadable`·`permission_denied`·`worktree_incomplete`·`lock_held`·`object_missing`·`not_repository`·`unknown`) — p2-git-concurrency §2-5 (git_class.go:249-265, command.go:12,37) (§13에도 한 줄)
  - `goalHead`는 fetch하지 않는다. fetch는 merge 각 시도와 설계 발행 앞에서만, remote-tracking ref는 엔진 push 성공 때 함께 움직인다 — task-to-main §2-1 (core/engine/goal_branch.go:15,166-175)
  - 설계 발행 commit: `PrepareGoalDesign` integration worktree에서 `docs/design/<goal>.md` 한 파일, 메시지 `Design <goal-id>` + `Design-Hash: <sha256>`, gate 없음. 발행 여부는 통합 head의 가장 최근 `Design <goal>` commit의 hash만 본다 — task-to-main §3-1 (core/gitops/goal_branch.go:39-127) (§4가 흐름, §9는 git 형식만)
  - detached worktree 이름 허용 목록 `maestro`·`build`·`release`(Goal review 경로)·`designer`(옛 경로 정리용)·`designer-<1 이상 10진, 앞 0 없음>`·`retro` — designer-parallel §2.1 (core/gitops/maestro.go:31-42, core/engine/goal_review.go:162)
  - 제출 tree는 HEAD가 아니라 실제 index 사본에서 시작한다(force-stage된 무시 파일 등 capture와 일치) — submit-scope §2.1 (core/gitops/submit_tree.go)
  - 후보 diff에 `theora.budget.json`이 있으면 범위 위반(submit allowed·capture 둘 다) — line-budget §1-3 (core/engine/line_budget.go:250-267)
  - 증가분이 있으면 병합 commit 위에 `Budget <goal>/<task>` commit(`Budget-Grant: <key> <old>→<new>`)을 얹어 merged-tree gate·push 대상으로 삼는다. fast 경로는 후보 위에 얹고 merged-tree gate 없음, 수정 round로 이어 갈 후보는 Budget commit을 뺀 병합 commit — line-budget §1-7 (core/engine/line_merge.go:11-12, merge_gate.go:54-55)
  - 착륙 측정 `merge_validated.measure{…}`와 main first-parent commit당 `line_step` note, first-parent 밖 closed Goal은 `validation_seq` 종결 note — line-auto-grant §3-2~3-4 (core/engine/line_steps.go:46-93, core/store/line_steps.go:39) (§5 note 형식 / §4 호출 지점)
  - `FinishRun`은 같은 run events의 마지막 비지 않은 `model_response` `<Provider>/<Model>`을 `runs.model`에 쓰고(계정 제외), 모델 미기록 응답만 있으면 빈 값(요청 모델로 채우지 않음) — attempt-ledger §2-1 (core/store/runs.go:113,144-147)
  - `tasks.compare` 값 = 빈 값 또는 JSON `{source,pair,base,arm,role}`, engine은 unmarshal만, 실패는 그 attempt `internal_error`, `UpdateGoal`은 바꾸지 않음 — model-compare §2-1 (core/engine/compare.go:12-20)
  - `SetGoalStopped`: 바뀌었을 때만 true, 없는 Goal·`theora-` 예약은 `ErrGoalUnknown`(단 `theora-compare-` 허용·비교 선택 같은 transaction), 끝난 Goal은 `ErrGoalFinished` — goal-order §2-2-1 (core/store/goal_stop.go:29-63)
  - `AddDesignTurn` 첨부 검사(턴당 5개, 이름 1–200 byte, text UTF-8·턴 합 256 KiB, 이미지 5 MiB·mime·≤2,000px, 턴 합 10 MiB, 한 transaction) + 오류 `*DesignAttachmentError{Reason}` 하나 + `DesignTurnMeta` 같은 UPDATE — design-chat-ui §1-2~1-4 (core/store/design_attachments.go:28-79, design_chats.go:457)
  - `tasks.brief`는 JSON 원문 그대로 저장 — console-detail-tabs (core/store/seq.go:23)
  - review run 이어 가기의 `continued_from` note와 interrupted 종료 때 note → result 이동 — review-continue §3-1·3 (core/engine/restart.go:24) (§4가 정본, §5엔 note 이름만)
  - 회고 카드 파일 `.theora/retro/cards/R<run>.<n>.md` 형식(머리 6줄 + `---` + 본문), 형식 오류·64 KiB 초과는 WARN 뒤 무시 — retro §3-8 (core/engine/retro_files.go:13-80) (§5 "DB 밖 파일" 목록에 한 줄, 정본 §12)
  - `RetroMetrics`는 store만 읽고 저장하지 않는다 — retro §2-1 (core/store/retro_metrics.go) (§12 정본, §5엔 읽기 전용 한 줄)
  - (17-*에서 옮김) store 동작(answer·retry·close·update·grant·tell)은 메서드 하나 = transaction 하나, `by` 인자, 시각은 store `time.Now` — 17-03 L7–12 (core/store/actions.go:29,78, goal_close.go:21, goal_update.go:21)
  - (17-*) `operator_answer`(+by)와 영향 Task 최근 run의 `operator_action` note를 같은 transaction에 — 17-03 L18
  - (17-*) `model_request` payload 참조 형식 `Keep`·`Append`, Instructions·Tools는 처음·변경 때만 — 17-06 (core/agent/request_refs.go:17) (05:157이 §17.6-1을 가리킴 → 본문으로)
  - (17-*) seq: `AddGoal` INSERT 안에서 `COALESCE(MAX(seq),0)+1`, Task는 JSON 순서, 다시 쓰지 않음 — 17-23 L7 (core/store/tasks.go:25)
  - (17-*) `quotas` 쓰기 `SaveQuota`(통째 교체)·`MergeQuota`(라벨별, 바뀌면 observed_at·true)·`SaveQuotaError`(값 유지) — 17-11 L129-132
  - (17-*) `telegram_messages` "기록만" 행 message_id 0, chat 바꿔도 행 유지 — 17-11 L175
  - (17-*) `briefings` 같은 `(chat_id,message_id)` 재삽입은 false, 미완료 = answer NULL·error ''·10분 이내, 같은 chat 미완료 3개 이상이면 `ErrBriefingFull` — 17-13 (core/store/briefings.go:15,40-66)
  - (17-*) Usage Goal별 표는 run 없는 예약 Goal 행을 뺀다 — 17-20 (core/store/runs.go:208)
  - (17-*) `refNames`: check-ref-format 통과 이름만 기억, `(*Repo).WithBranch` 같은 경로·refs에 branch만 바꿈 — 17-41 결정 1·2 (core/gitops/repo.go)
  - (17-*) hosting: upstream이 있고 `gh auth status`=0일 때만 Hosting on, 시작 INFO `upstream: <remote>|none; hosting: on|off`, gh는 PATH의 `gh`·`GH_PROMPT_DISABLED=1`·`GH_NO_UPDATE_NOTIFIER=1`, Hosting은 issue 연산 넷 — 17-09 L9 (cmd/theora/run.go:48-85, core/engine/types.go:111-115)
  - (17-*) 엔진은 사용자 checkout의 변경을 지우거나 사용자 브랜치에 커밋하지 않는다, 로컬 main 전진은 사람에게 묻지 않는다 — 17-07 (core/engine/main_merge.go:117-170)
  - (17-*) worktree를 지우는 때는 Task done·이어받지 않음 판정·사람 셋, `goal close`·reset은 지우지 않음, Task당 worktree 하나 / round+1은 `merge --ff-only M`(reset 없음) / 이동 중단은 다음 prepare가 완결 — 17-22 L69·74·77 (merge_continue.go:76-92, inherit.go:52-53, reset.go:105-131)
- 고칠 어긋남:
  - 05:7 둘째 예외 stage 목록에 `curate`·`design_review` 없음 → "`runs.stage` CHECK는 `prepare`…`merge`, `maestro`, `brief`, `curate`, `goal_review`, `design`, `design_review`, `retro`와 옛 `release`·`land`·`watch`" (core/store/schema.sql:35, runs_rebuild.go:15)
  - 05:7 "아래 아홉 예외와 task-to-main의 추가 예외"(실제 16종 + 문서에 없는 3종) → open 변경 표 하나(대상·조건·동시 open 처리)로 다시 쓰고 `tasks.allowed`(store.go:155-165), `tasks.brief`(seq.go:23), `quotas.credit_state`(seq.go:24)를 더한다 (core/store/store.go:51-56 순서)
  - 05:7 "그 밖의 schema 변경은 사용자가 DB 파일을 지운다 (Phase 1 데이터는 …)" → "그 밖의 schema 변경은 사용자가 DB 파일을 지운다. 그러면 run·events(실행·gate 출력)와 Goal 카드가 사라지며 Git의 코드·설계 이력으로 되살릴 수 없다."
  - 05:11 "열린 Goal은 다음 tick의 발행을 기다린다" → "열린 Goal은 엔진이 발행하며 실패하면 retryLater 뒤 다시 한다" (core/engine/goal_branch.go:142-156) — G-201 문구 겹침
  - 05:17 끝 "큐·질문 API와 모델 schema는 아직 공개하지 않는다" → 지움(chat-experience 착륙, `/api/design` 경로 존재 cmd/theora/console_api.go:57-70)
  - 05:149 "Goal 목록·cross-goal 의존 대상·release 목록에서 뺀다" → "release 목록" 삭제(release 없음; 제외는 `reservedGoals` core/store/design_chats.go:14)
  - 05:152 "engine의 정지·finish 배선과 HTTP는 … 후속 `design-cancel` Task가 함께 연다" → "엔진이 정지 턴을 `FinishStoppedDesignTurn`으로 마무리하고(core/engine/designer.go) HTTP는 cmd/theora/console_design_stop.go다"
  - 05:156 "curator 행은 2026-10-11까지의 이력이다" → "`curator` 값은 옛 행 호환으로 CHECK에만 남는다" (schema.sql:67)
  - 05:157 "이것이 Phase 1의 유일한 실행 증거다" → "events가 실행의 증거다"
  - 05:160 gate result "명령별 exit code와 출력 경로" → "gate=`{commands:[{argv,exit_code,stdout_truncated,stderr_truncated,output_event,skipped?}],passed,output(요약),affected?,skipped?}`, 출력 원문은 events" (core/engine/stages.go:353-373)
  - 05:160 merge result 필드 부족 → "`{heads_tried,expected_old,new,reason?,files,continue?,push_error?,publication_unknown?,gate?}`" (core/engine/merge.go:13-23)
  - 05:162 salvage 기록 위치 "마지막 run `result`에 기록" → 키 이름 `salvage_patch`·`salvage_bytes`를 적는다 (core/engine/attempt.go:376-382)
  - 17-23:10 "사람이 등록한 첫 Goal은 `G-2`부터" → "예약 Goal 셋(briefer·designer·retro)이 open의 `seq IS NULL` 채우기로 G-1~3을 받으므로 사람이 등록한 첫 Goal은 G-4" (core/store/store.go:55-56, seq.go:95-120)
  - 17-03:14 "`by`는 human 또는 maestro뿐" → "Answer는 human·maestro, 그 밖의 동작은 human·maestro·designer·engine" (core/store/actions.go:21-33, goal_close.go:22, goal_update.go:22, budget.go:19, maestro.go:25)
  - 17-03 L7–12 Go 시그니처 블록 낡음(`Retry(ctx, ref, by, reasons...)`) → 지우고 위 문장만 (actions.go:78)
  - 09:5 "위 두 변수 및 GIT_INDEX_FILE만" → 뒤에 "예외: push는 사용자 인증 설정을 읽도록 `GIT_CONFIG_NOSYSTEM=0`으로 덮는다" (core/gitops/push.go:41; 지금은 16-phase2-first.md:157에만 있음)
  - 09:4 "`push`는 upstream에 대한 non-force 게시만" → "엔진 게시는 `PushCommit(remote, commit, branch)` 하나(`--`·40자 commit·force 표식 거부)" (core/gitops/push.go:59-75, core/engine/goal_branch.go:116; `Push`는 production 호출 없음)
  - 09:16 `FastForwardCheckout` 문단 → 지움. 로컬 전진은 `AdvanceBranch(branch, commit, expectedOld)`: 자손 확인 → checkout된 worktree의 HEAD=expectedOld일 때만 `merge --ff-only`, 아니면 `ErrBranchNotCheckedOut` (core/gitops/integration.go:197-262, core/engine/main_merge.go:117-170) — G-203 git-unused와 같은 변경
  - 09:17 "깨끗함 = `git status --porcelain --untracked-files=no`" → 지움(검사 `checkoutFiles`는 죽은 `FastForwardCheckout`만 씀, integration.go:163). 판정은 `worktree list --porcelain -z`의 `branch refs/heads/<branch>`만 남김 (integration.go:237-249)
  - 09:13 gitops 목록(17-32:107 포함)에 `ConflictFiles`·`CommitParents`·`StageFiles` 누락 → 목록을 `MergeHead`·`ConflictFiles`·`PendingMerge`·`AbortMerge`·`UpstreamLog`·`StageFiles`·`CommitParents`로 (core/gitops/merge_head.go:13-90)
  - 17-41:11,15-21 `opened`·`repoMu`·`gitops.Open` fallback → "`e.repo(ctx, branch)` = `Deps.Git.Bind(ctx, branch)`, engine은 저장소를 열지 않는다" (core/engine/repo.go:12-22)
  - 17-22:93 "gitops는 worktree 실패에 stderr 첫 줄을 붙인다" → "git stderr는 원인 분류에만 쓰고 오류 문자열에 넣지 않는다" (core/gitops/command.go:12,37)
  - p2-git-concurrency §2-1 `GitRepo()` interface → 코드의 `Git.Bind` (core/engine/repo.go:12)
  - 코드 쪽 후속(문서 아님): `GoalIDsWithPrefix`(core/store/release.go, 테스트만 호출), `StashCheckout`·`FastForwardCheckout`·`UpdateBranch`·`PrimaryCheckout`(core/engine/types.go:99-102), `ErrStashBy`(core/store/actions.go:18,36), `reservedGoals`의 `theora-babysitter`(design_chats.go:14), Goal review worktree 이름 `release`(goal_review.go:162,273) — 앞 셋은 G-203이 지운다.
- 지울 이력 종류: "(2026-10-06 관측: events 957MB … p2-second-evidence 4)" 측정 괄호(05:7), "(Phase 1 …)"·"Phase 1의 유일한" 문구, 각 예외의 출처 Goal 꼬리(`§17.9`·`p2-goal-branch 3-1`·`attempt-ledger §2-1`·`(gate-progress)` 등 → 번호 없는 규칙으로), "옛 `watch` §17.28 철회"·"curator 행은 2026-10-11까지" 날짜 이력, 미래형 Task 언급("후속 `design-cancel` Task가", "아직 공개하지 않는다"), docs/design 링크 9곳(05:13,15,17,21,25,149–151,154), 09:16 "Task 목록의 세 인자 표기는 …" P1 TASKS 이력, 09:14 "(line-budget)" 꼬리, 09:15 "Goal 브랜치를 생성·push·design reset하지 않으며 착륙 worker와 그 Git API는 없다" 없는 것 서술, 17-41 관측·측정 결과·기대 감소·완료 조건, 17-22/17-32 관측·Task 문단(이 장으로 오는 줄에는 안 섞음).

### 4.4 ch-gate-checks

- 원본:
  - `docs/core/design/06-gate.md` 전체(§6, 16줄).
  - `docs/core/design/14-acceptance.md` 전체(§14, 8줄 — 7줄 "문서·코드 일치"만 머리말로, 나머지 이력).
  - `docs/core/design/03-budgets.md:35-42` §3.3 테스트 규칙(→ §14. 03 파일 자체는 ch-foundation 몫, §3.3 자리에 §14 참조 한 줄).
  - `docs/core/design/16-phase2-first.md:121-149` §16.6 merge gate(파일 형식·affected·읽는 버전·없음 처리·run 시작 검사·`theora gate`·초안 표·gofmt), `:167` §16.7-6 UI 테스트 임시 포트(→ §14).
  - `docs/core/design/04-execution.md:73` gate 출력 요약·발췌 규칙(gate 고유 → §6로 옮기고 §4.4에는 "§6 출력 요약" 참조만; ch-execution과 합의).
  - `docs/core/design/17-22-worktree-continue.md:82-95` §17.22-6(진행 정지 대기·단언 약화 금지·TestMain template 정리 → §14), `:67` 병합 tree gate 재실행(→ §4, §6은 참조 한 줄).
  - `docs/core/design/17-11-console.md:58` 끝·`:149` 끝(브라우저 확인·Node DOM fixture 문장 → §14 원칙만).
  - 공통 "Node 기반 브라우저 테스트는 쓰지 않는다" 7곳: `17-25:44`, `17-26:29`, `17-29:159`, `17-31:69`, `17-33:165`, `17-34:199`, `17-38:196`(삭제, 현행 규칙은 §14가 대신 적는다).
  - `docs/core/OPERATOR-BRIEF.md` 6절(`:72-83`, 착륙 뒤 사용 확인 → §14는 원칙만, 절차는 브리프에 둔다), `docs/core/REVIEW-PROTOCOL.md:41-52`(기계 검사)·`:77-79`(운영 동거·UI·테스트 품질)·8절 `:148-150`(콘솔 화면 검수 → §14 원칙과 연결, 절차는 프로토콜에 둔다).
  - docs/design: `gate-progress.md` §1·§3, `p2-diff-gate.md` §2·§3·§4, `line-budget.md` §1-8, `project-add.md` §3-5, `until-progress.md` §1, `test-wait.md` §1·§2·§3, `slow-tests.md` §0-3·§4-2, `fake-git-tests.md` §3-1·§5, `project-add-fixtures.md` §2, `p2-design-split.md` §3-3, `p2-git-concurrency.md` §2-6, `check-evidence.md` §2-1~§2-4, `console-behavior-tests.md` §0(G-204, 열린 설계 — 콘솔 검사 규칙의 근거).
  - 코드 근거 확인: `core/gate/gate.go:15,290,317-321`, `core/gate/text.go:10-79`, `core/engine/stages.go:312-327,366,438-495`, `core/engine/merge_gate.go:22-200`, `core/engine/run_temp.go:14,34`, `cmd/theora/gate.go:22-225`, `cmd/theora/run.go:27,330-368`, `cmd/theora/project.go:207-221`, `cmd/affected/main.go`, `theora.gate.json`, `cmd/theora/console_standard_test.go:22-50`, `console_shell_test.go:371-440`, `console_table_test.go:20-80`, `console_table_test.mjs:78-79`, `console_execution_test.mjs:9-10`.

- 현행 규칙(docs/design에서 옮김):
  - §6 gate run의 `progress` JSON은 `{step,steps,command(argv 앞 세 토큰),at,packages,done,failed,next}`; `packages`는 affected 수(`./...`면 0), `next`는 결과 줄이 아직 없는 첫 affected 인자(go test가 인자 순서로 결과를 찍어서); 결과 줄은 `ok`/`FAIL`/`?` 요약 줄만 세고 출력 상한 뒤에도 센다; Task log는 gate result에서 `affected`만 읽는다 — gate-progress §1·§3 (core/gate/gate.go:40,64,108-110; core/store/task_log.go:21,68). 머리 라벨 글은 §16으로.
  - §6 이 저장소의 `cmd/affected`: `go.mod`·`go.sum`·`theora.gate.json`·`cmd/affected/` 변경이면 `./...` 한 줄; 경로는 가장 가까운 Go 패키지(지운 파일 포함); 패키지 밖 경로는 각 패키지 `_test.go` 문자열 리터럴(정확한 경로·파일 이름, `*` glob, 상위 디렉터리)로 매핑; `go list -deps -test -json ./...` 역방향으로 전이 확장; `.go`가 하나라도 바뀌면 `./core/policy`; 정렬·중복 제거 — p2-diff-gate §2 (cmd/affected/main.go:22-82, packages.go:73-140).
  - §6 이 저장소 gate는 build·vet·structurecheck를 늘 전체로, `go test`만 `{affected}`로 돈다(기존 테스트는 이미 통과 상태이고 동작을 바꾸면 그 테스트도 같이 고치므로); import 밖 결합을 놓친 실패는 다음에 그 패키지를 건드리는 gate가 잡고, 넓히려면 `{affected}`를 `./...`로 되돌린다 — p2-diff-gate §3·§4 (theora.gate.json).
  - §6 `THEORA_BUDGET_FILE`(main 상한+증가분)은 상속하지 않고 엔진이 candidate gate 자식 env에만 넣으며, `core/policy` 줄 수·테이블 수 검사만 읽고 없으면 `ReadBudget(root)`; 병합 tree gate는 tree 안 파일을 읽는다 — line-budget §1-8 (core/engine/stages.go:450, core/gate/gate.go:317-321, core/policy/repository_budget.go:7).
  - §6 gate run이 없으면 reviewer packet `Gate commands:`에 `(없음: theora.gate.json이 base에 없다)`, `Gate results:`에 `theora.gate.json 없음: …diff만으로 판정한다.`, implementer `# Gate output` 생략 — project-add §3-5 (core/agent/packet.go:58-63,103-107,237). 이미 16:131 문장에 있음 → §6에 한 번만.
  - §6 `theora gate` 출력 첫 줄·끝 줄은 `revision: <HEAD 40자> <clean|dirty>`(git 밖 `none`, 실패 `unknown`), affected를 쓰면 `테스트 대상 N개 패키지` 줄 — p2-review-protocol §1 (cmd/theora/gate.go:37,69,80-95,105). §10과 나누면 §6이 정본, §10은 참조.
  - §14 `core/engine` fixture 대기(`until`·`waitJobs`)는 총 시간이 아니라 무진전으로 실패한다: 진전 = `f.log` 길이 + provider 요청 수, 60초 무진전 `no progress for …`, 시작부터 10분 `wait limit … exceeded`; 이유: 부하로 느린 것과 멈춘 것을 가른다; 단언은 약화하지 않는다 — until-progress §1, 17-22-6 (core/engine/fixture_test.go:467-560).
  - §14 engine fixture는 일이 생길 때만 step한다: 엔진 `Wake`(관찰 hook `Deps.AfterWake`, coalesce된 Wake에도 불림), step 밖 진척 변화, 진척을 바꾼 step 뒤 한 번, 또는 1초 — test-wait §1 (core/engine/wake.go:15-23, types.go:180-181, fixture_test.go:487-502). G-201 착륙 뒤 다시 확인.
  - §14 `core/engine` 최상위 `Test*`는 첫 문장에서 `t.Parallel()`; 예외는 `serialTests`(이름→이유, 10개 이하)뿐이고 `TestEngineTestsParallel`이 AST로 지킨다; flake면 표에 넣기 전에 공유 자원을 찾는다 — test-wait §2 (core/engine/parallel_tests_test.go:12-24,95-110).
  - §14 `core/engine` `TestMain`은 template 저장소를 만들고 끝에 지우며, 자식 프로세스 모드(`os.Args`에 `--`)는 만들지 않는다 — test-wait §3, 17-22-6 (core/engine/fixture_test.go:640-662).
  - §14 실제 git에 닿는 engine 테스트 수는 측정값 상한(현재 88) 이하이고 각 테스트는 `realGitReason` 카탈로그에 이유가 있다; 넘으면 목록·이유를 적고 상한을 측정값으로 올린다(목적은 전환 누락 감지) — fake-git-tests §5 (core/engine/real_git_count_test.go:78-106, real_git_cases_test.go:112).
  - §14 가짜 Git은 모르는 호출을 통과시키지 않는다: `fakeGit.Local`은 `checkout --detach <commit>`·`rev-parse --verify MERGE_HEAD`만, 그 밖은 "unsupported"; 가짜 commit id는 40자 hex — fake-git-tests §3-1 (core/engine/fake_git_test.go:435-440).
  - §14 실제 git 행렬은 git 동작이 다른 변형만 실제 저장소, 엔진 쪽 축은 가짜; 재시작 지점 변형은 줄이지 않음; 목록은 `TestRealGitVariants`가 고정; 테스트를 지울 때 그 단언이 남는 변형에 있어야 한다 — slow-tests §0-3·§4-2 (core/engine/real_git_variants_test.go:38, real_git_cases_test.go:79).
  - §14 엔진이 도는 동안 같은 저장소에 git을 부르는 테스트 helper는 `Repo.Local`을 쓴다(엔진 밖 행위자를 재현하는 자식 프로세스는 예외) — p2-git-concurrency §2-6 (core/gitops/repo.go:331).
  - §14 cmd/theora 공용 fixture(`projectStore`·`gitProject`·`configProject`)는 git을 부르지 않고(설정 + gate 초안만), 실제 `project add`는 그 명령이 주제인 테스트만, `.git` 없는 폴더엔 `outsideRepoDir`; `TestProjectFixturesWithoutGit`가 지킨다 — project-add-fixtures §2 (cmd/theora/project_fixture_test.go:12,21,35).
  - §14 cmd/theora `TestMain`은 HOME·USERPROFILE만 임시로 바꾸고 TMP·TEMP·TMPDIR은 gate가 준 run TMP를 쓴다(`TestTestTempIsInherited`) — project-add-fixtures §2 (cmd/theora/console_profile_test.go:18-30, project_fixture_test.go:91).
  - §14 UI 테스트는 실제 `127.0.0.1:7470`을 잡지 않는다: listen 주소는 cmd/theora 안에서 주입(production 고정 7470, 설정 키 없음), 테스트는 임시 포트, 사용 중 오류는 실제 포트를 담는다 — 16:167 (cmd/theora/ui_test.go:195,368,574 `TestUITestsIgnoreRealPort`).
  - §14 DESIGN 파싱 테스트: `TestSchemaMatchesDesign`은 `docs/core/design/05-*.md`, `TestConfigDefaultsMatchDesign`은 `11-*.md`를 glob으로 읽고 정확히 한 파일이어야 한다 — p2-design-split §3-3 (core/store/store_test.go:524, core/config/config_test.go:92).
  - §14 **콘솔 검사 규칙**: 콘솔 화면 동작은 Node `cmd/theora/*_test.mjs` fixture(Go 테스트가 `consoleModuleDir`로 실제 화면 모듈을 띄워 실행)와 headless Edge/Chromium 동작 검사(`TestConsoleShellDOM`, `console_table_test.mjs`·`console_execution_test.mjs`)로 검사한다; UI 기준 세부(색·치수·뷰포트)는 gate가 전수 검사하지 않고 리뷰가 본다; node·브라우저가 없으면 skip이 아니라 실패한다; 제공 정적 파일의 Go 소스 글자 검사는 금지·보안 확인(외부 URL 없음, 금지 API 미사용, CSP)에만 쓴다; 이유: 글자 단언은 동작이 아니라 이름·마크업 모양을 고정해 같은 동작의 리팩터를 깨뜨린다 — console-behavior-tests §0 (console_table_test.go:20,76-80; console_shell_test.go:384-390; console_toast_test.go:9-11; CSP 검사 console_pages_test.go·console_test.go).
  - §14 확인 항목 분류: 설계의 각 확인은 `리뷰 전 필수` 또는 `착륙 뒤 운영 관찰`로 표시하고 담당·환경·관찰 결과·남길 근거를 적는다; §0에 결과 판단 확인, Task에 리뷰 전 완료 조건, 사후 관찰을 Task 의무로 쓰지 않는다 — check-evidence §2-1·§2-2 (roles/designer/agent.md:70-72).
  - §14 에이전트 도구로 할 수 없는 필수 확인(실제 IME·사람의 브라우저 조작)은 등록 전에 사용자와 담당·환경·시점·근거 전달을 정하고 자동 테스트·gate를 같은 확인으로 삼지 않는다; 등록 뒤 불가·모순은 `ask_user`, 구현자는 필수 확인을 사후 관찰로 옮기거나 완료 조건을 낮추지 않는다 — check-evidence §2-3·§2-4 (roles/designer/agent.md:72-74, roles/implementer/agent.md:37).
  - §14 착륙 뒤 운영 확인: 콘솔을 바꾼 Goal은 done 뒤 운영 세션이 UI를 새 판본으로 바꾸고 headless로 1440×900·1024×768·390×844 × 라이트·다크를 캡처, 표준 §9·원칙 '검수할 때'를 영향 범위에서 보고 확인/미확인(실제 터치·IME·보조기기)을 나눠 `.theora/evidence/<goal>/`에 남긴다; 실제 포인터·IME는 운영자 몫 — REVIEW-PROTOCOL 8절, 17-11:58·149 (절차는 REVIEW-PROTOCOL·OPERATOR-BRIEF 6절에 두고 §14는 원칙 + 링크).

- 고칠 어긋남:
  - `06-gate.md:13` 상속 목록에 `THEORA_BUDGET_FILE` 없음 → "목록 + `THEORA_BUDGET_FILE`은 상속하지 않고 엔진이 candidate gate에만 넣는다" (core/gate/gate.go:317-321).
  - `06-gate.md:9` 머리 라벨 `단계/전체 명령 · 경과 · 패키지 n/m 완료 …` → "`step/steps <argv 앞 세 토큰> · 경과`, affected 수를 알면 `패키지 n/m 완료`, `./...`면 `패키지 n개 완료`, `(실패 k)`, `<패키지> 결과 대기`" (cmd/theora/console_log.go:137-152) — 글은 §16으로 옮긴다.
  - `16-phase2-first.md:129` "위 세 명령에 structurecheck를 더한다, go test에 -timeout=25m" → "이 저장소 gate는 `affected`로 `go run ./cmd/affected`를 쓰고 `go build ./...`·`go vet ./...`·`go test {affected} -count=1 -timeout=25m`·`go run ./cmd/structurecheck -root .`을 순서대로 돈다(전체 `timeout` 30m)" (theora.gate.json:1-10).
  - `16-phase2-first.md:137` "`theora init`의 초안" → "`theora project add`의 초안(같은 표, `package.json`은 `scripts.test`가 있을 때만)" (cmd/theora/gate.go:174-225, project.go:207-221). 없으면 `gate 없음: 검사를 두려면 theora.gate.json을 commit하라 …` 한 줄.
  - `16-phase2-first.md:133` 오류 문구 "(theora init이 초안을 쓴다)" → 문서는 "파일이 있는데 틀리면 exit 2" (cmd/theora/run.go:27 문구 자체가 낡음 → 코드 후속).
  - `16-phase2-first.md:135` `theora gate`에 revision 줄·`테스트 대상 N개 패키지` 줄 없음 → 위 현행 규칙 문장 추가 (cmd/theora/gate.go:37,69,80-95).
  - `03-budgets.md:38` "네트워크는 `THEORA_LIVE=1`일 때만, `core/codex`의 live smoke 테스트 하나에서만" → "네트워크는 `THEORA_LIVE=1`일 때 provider 패키지(`core/codex`·`core/claude`)의 live 테스트만 쓴다" (core/claude/client_test.go:78, core/codex/admission_test.go:14, options_test.go:159, request_test.go:76).
  - `03-budgets.md:42` "`t.Skip`은 `THEORA_LIVE` 미설정 live 테스트에서만" → "`t.Skip`은 live 테스트(`THEORA_LIVE` 없음·자격 파일 없음)와 OS가 symlink를 만들 수 없을 때만 쓴다" (core/claude/client_test.go:82, core/codex/options_test.go:163, cmd/structurecheck/main_test.go:175, internal/structurecheck/source_test.go:349).
  - `03-budgets.md:39` 테스트 파일 상한 언급 없음(ch-foundation 표에 600/900 추가 예정) — §14는 상한을 되풀이하지 않고 §3 참조.
  - `REVIEW-PROTOCOL.md:43` "build·vet·전체 테스트·structurecheck …, 전체 테스트에 core/policy가 든다" → "build·vet·변경 영향 패키지 테스트(`{affected}`, `--all`이면 전체)·structurecheck(gofmt 포함). `.go`가 바뀌면 `core/policy`가 affected에 든다" (theora.gate.json, cmd/affected/main.go:22-82).
  - `OPERATOR-BRIEF.md:80` 증거 `docs/core/acceptance/<goal>-evidence.md` → "증거는 `.theora/evidence/<goal>/`에 남긴다" (AGENTS.md:10, REVIEW-PROTOCOL.md:150).
  - `OPERATOR-BRIEF.md:22` "검증 원문은 PR 증거에도 남긴다" → "검증 원문은 증거 파일에 남긴다" (Task PR 없음, REVIEW-PROTOCOL.md:130).
  - `17-22-worktree-continue.md:87-91` "고칠 것: 대기 판정을 진행이 멈춘 시간으로 한다" → 이미 구현(현행 규칙으로 §14에) (core/engine/fixture_test.go:513-551).
  - 코드 후속(문서가 아니라 코드): `cmd/theora/run.go:27` "theora init" 문구; `cmd/theora/gate.go:130` `theora gate`는 affected를 쓸 때 `<branch>@{upstream}`이 없으면(로컬 모드 프로젝트) 오류로 끝난다 — 문서엔 "upstream이 없으면 `--all`을 쓴다"로 적거나 코드에서 `refs/theora/<branch>` 대체를 후속 Goal로.

- 지울 이력 종류:
  - Phase 1 완료 조건 전체(`core/p1`, `scripts/check.*`, P1-T07·T09, 15,000줄, "PR에 남긴다") — 14-acceptance:1-6.
  - 측정·사건 꼬리: "641초(2026-10-10, 병렬 320개, 합 2,531초)", "엔진 gate run 1630이 실패했다", "이전 목표(Linux 3분, Windows 5분)", "테스트를 빠르게 하는 일은 별도 주제" — 03:41, 16:129.
  - 사건 서술 머리: "P2 운영에서 gate와 merge 조건이 달라 gofmt 위반이 통과했다" (16:121, "merge 조건 = gate" 한 문장만), "운영자가 theora ui를 띄워 두면 모든 gate가 실패했다" (16:167), "16.7 운영 개선 (P2 운영 관측)" 머리.
  - 전환 절차: 16:151 "지우는 것"(p2-gate·gate-cli·scripts 삭제 순서).
  - "Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정)" 7곳과 같은 절의 "Go 테스트가 제공 파일 문자열을 단언" 완료 조건 문단.
  - "(2026-10-15 운영자 결정)", "브라우저 확인은 병합 뒤 운영 세션에서 한다" 같은 날짜·Goal 꼬리(17-11:58·149).
  - TASKS.md 인용(03:41 "목록은 TASKS.md P1-T07").
  - 17-22-6의 관측·재현 기록과 미룬 계획(≈14줄).
  - OPERATOR-BRIEF 6절의 "별도 Goal 브랜치·PR·착륙 worker·sync/fix Task는 없다", "LANDING 절·착륙 배지는 없다", "(2026-10-07 결정)" (이 장이 고치는 줄만; 나머지 브리프 정리는 해당 Task).
  - 17-35 "fake PASS는 품질 검증이 아니다" — §14로 옮기지 않음 권장(검사 방식 규칙이 아니다).

### 4.5 ch-agent-roles

새 장 골격(제안): `07-agent.md` = §7.1 Provider 인터페이스 · §7.2 루프 · §7.3 Tool(역할별 표) · §7.4 출력 상한·출력 참조 · §7.5 실측 입력과 compaction · §7.6 예산과 무진전 · §7.7 프롬프트 조립(packet) · §7.8 엔진 메시지와 규칙 알림(Round·Restart·Merged tree·Attempt·Direction check·Approved run). §7.1–7.7 번호는 유지한다(AGENTS.md:8 §7.6, packet.go:46 §7.7, OPERATOR-BRIEF:36·56 §7.6·§7.3, usage-briefing.md:18 §7.6). `12-roles.md` = §12.1 계약 출처·조립·길이·대응표 · §12.2 implementer · §12.3 reviewer(설계 리뷰 포함) · §12.4 maestro · §12.5 briefer · §12.6 designer(요지만, 상세는 §18) · §12.7 curator·교훈 · §12.8 retro · §12.9 Jev(역할 아님, `judge` 설정).

- 원본:
  - `docs/core/design/07-agent.md` 전체(142줄; :43 ChatBoundary·:47 design_stream은 §18로 넘기고 §7.2에 훅 한 줄, :49–55 경로 규칙은 §7.3에 두고 이유는 §13을 가리킴).
  - `docs/core/design/12-roles.md` 전체(18줄).
  - `03-budgets.md:67–74` §3.6(본문은 §3에 남기고 §12.4가 가리킴), `03-budgets.md:56–65` §3.5(§12.2·§12.3이 가리킴), `00-decisions.md:49–56·64`(fixer 거절·선언 밖 표시·스텝 상한 없음 — §0은 ch-foundation, §7은 가리킴).
  - `17-01-input-cap.md` "engine은 ContextTokens를 agent에 그대로 넘긴다, 문자 상한 없음" → §7.5.
  - `17-02-continuation.md:36–38` 이어 가는 run의 예산 이월(`Spec.Continued`, target 변경 시 비캐시 입력 제외) → §7.6.
  - `17-04-compaction.md` §17.4-1~-6(판정 50%·low-water 25%·checkpoint 5%, 보호 대상, causal group, `# Checkpoint` JSON·merge, `compaction_failed`, `read_output`, `read_file`/`run`/`search` 잘림, append-only·캐시 키, compaction note·예산 차감, 계약 문구) → §7.3·§7.5·§7.6·§12.2·§12.3.
  - `17-05-maestro.md` 판단 주체 표·재량 (a)~(d)·시작 조건·한도(10/3/2)·`maestro_trigger`·tell·store 조회·설계자 상담·읽기 worktree·Maestro tool 표·request_run·packet 순서·계약 요지 → §12.4 (감독 부모·재빌드·run.state·status MAESTRO 절은 ch-cli-engine).
  - `17-06-output-reference.md` `AssembleRequests`·`BuildRequestRefs`·직렬화 검사 → §7.4, `run` 전체 출력 파일(`.theora/outputs/<goal>--<task>--a<n>/<call_id>.txt`) → §7.4.
  - `17-13-briefing.md` briefer 원칙·엔진 자식 run·stage `brief`·tool 표·packet·실패 처리·계약 요지 → §12.5.
  - `17-15-model-chain.md` `Tried` 사용량·대상 변경 차감(§7.6), 역할 창 = 항목 최솟값(§7.5).
  - `17-17-checkpoint.md` 전체(`OutputSchema`→`text.format`, delta 스키마 다섯 키, `checkpointInputHead`, `CheckpointInstructions` 고정 이유) → §7.5.
  - `17-19-followup.md` `# Previous attempt` findings 머리줄, round에 `# Findings` 없을 때 dispositions 오류, checkpoint `changed_files` → §7.7·§7.3·§7.5.
  - `17-20-console-fixes.md` 브리핑 packet Inbox Maestro 줄 = `TaskHandedOver` → §12.5.
  - `17-22-worktree-continue.md` `# Merged tree` RoundMessage, 대화 이어 가기 표(`merged_gate_failed`·`merge_raced`·`budget:"limit"`), `budget` limit/context 구분, `# Attempt n` 메시지·`# Operator` 절, `Inherited worktree` 줄 → §7.6·§7.7·§7.8.
  - `17-23-display-numbers.md` Maestro Goal 제목 규칙 → §12.4.
  - `17-28-babysitter.md` §17.28-7(:111–121 규칙 알림) → §7.8, 감독 역할 없음·`roles.babysitter` 무시·`resetWatch` → §12.1.
  - `17-35-lessons.md` §17.35-1(교훈 주입)·-2(관련 파일)→§7.7, -3(Jev 판정 state·배치·비용·401)→§12.9, -4 현행 curator 문장→§12.7.
  - `17-36-tool-batches.md` 독립 read·search·edit 묶기, 순서 실행·종료 tool 뒤 무시 → §7.3.
  - `17-42-judge-key.md`·`17-44-judge-switch.md` 엔진 쪽 규칙(키 호출마다 읽기, 토글 기본 켜짐, `judgeActive`, `liveJudge.Nouls`, 키별 401 정지) → §12.9.
  - docs/design: `p2-review-protocol.md` §2-1·2-2·2-4·3-3·3-6, `babysitter-remove.md` §0·§2-1·§2-2, `role-contracts-trim.md` §0-1·0-2·0-5·0-6·0-9, `check-evidence.md` §3, `lean-code-rule.md` §0, `outcome-first.md` §4-2·§5, `p2-goal-branch.md` §6-3·§7-1·§7-2, `lessons-select.md` §1-2·§2·§2-3·4, `retro.md` §2-1~2-9·§3-2·3-3·3-6·3-8, `approved-run.md` §2.1–2.6, `limit-review.md` §1-8, `budget-rule-packet.md` §0, `review-continue.md` §2-1·§3-2, `register-review.md` §2, `designer-base-check.md` §2, `compare-console.md` §2-3, `task-to-main.md` §4-3, `project-add.md` §3-5, `design-chat-ui.md` §2-4~6, `designer-chat.md` §3-4, `run-feedback-fixes.md` §0, `submit-scope.md` §3.3(본문은 §3.5, §7.3은 가리킴). 인용만: `role-contracts.md`, `jev-selection.md`, `jev-usage.md`, `jev-cleanup.md`, `escalate-question.md`, `escalate-once.md`, `maestro-designer.md`.

- 현행 규칙(docs/design에서 옮김):
  - §7.3 `diff`: `from?`·`to?`·`path?`, `to` 없으면 `<from>..<candidate>`(from 기본 base), `to`가 있으면 Spec `DiffRanges`의 정확한 쌍만, 512 KiB — task-to-main §4-3 (core/agent/schema.go:33, search.go:127–143).
  - §7.3 `submit_review`: `prior` 필수, 이전 finding 1..N마다 정확히 한 `{finding,resolved,reason}`(없으면 빈 배열), `resolved:false`는 정확히 한 새 finding의 `reraises`, resolved 번호의 reraise는 거부, run result에 그대로 — p2-review-protocol §2-1·2-2 (core/agent/finish.go:195–221, schema.go:64).
  - §7.3 designer `save_draft`: `goal`에 `design` 키면 거부, 원 객체 `ParseGoalSpec` 뒤 design을 넣어 재검증, 그 pending 턴에만 `SaveDesignTurnDraft`, 결과 `saved revision <n>: <id> tasks <t> edges <e>`+경고 줄 — designer-chat §3-4 (core/engine/designer.go:397–461).
  - §7.2 `Spec.Images`는 첫 user Item에만, 이어 가는 run은 이번 턴 이미지를 `RoundImages`로 round 메시지에, `Result.Last{Provider,Model,Input}` — design-chat-ui §2-4~6 (core/agent/loop.go:57–63, core/engine/designer_continue.go:79).
  - §7.5 `inputChars`는 reasoning `Raw`를 빼지 않고 실측 비율 `r`로 흡수, 요청 전 토큰 세기 API는 쓰지 않음(이유: 요청 수 증가·provider별 차이) — run-feedback-fixes §0 (core/agent/loop.go:515–523).
  - §7.7 Goal에 design이 있으면 Task packet의 Goal spec 뒤 `Design: docs/design/<goal-id>.md` 한 줄 — p2-goal-branch §6-3 (core/engine/stages.go:31–33, core/agent/packet.go:187–189).
  - §7.7 Goal review packet: `# Goal`(title·spec·Design 줄·design 원문)·`# Task`·`# Repository`(main·head)·`# Task merges`(done Task마다 merge result `expected_old..new` 40자·title·spec·바뀐 파일)·`# Files now`, diff 본문 없이 `diff to`로 읽음 — task-to-main §4-3 (core/engine/goal_review.go:318–366).
  - §7.7 reviewer `# Prior findings` 끝 문구 "각 이전 finding의 해결 여부를 `prior`에 적는다. 해결되지 않았으면 새 finding에 `reraises`로 다시 올린다. 새 finding은 blocking만 올린다" — p2-review-protocol §2-4 (core/agent/packet.go:223–229).
  - §7.7 `allowed`가 있으면 `# Changes outside allowed paths`에 파일마다 `test`/`same-dir`/`other`와 adjacent 대조(`근거 없음`·`§3.5 밖`·`rule <n>: <reason>`, 2a 테스트는 같은 디렉터리 2a production 필요), 비면 `# Adjacent changes`에 그대로 — p2-review-protocol §3-3·3-6 (core/agent/packet.go:110–170).
  - §7.7 base에 `theora.gate.json`이 없으면 reviewer packet `Gate commands:` 아래 `(없음: theora.gate.json이 base에 없다)`, `Gate results:`에 고정 문장, implementer round의 `# Gate output` 생략 — project-add §3-5 (core/agent/packet.go:58–63,103–107,237).
  - §7.7 `# Code size budget`은 `deps.MeasureLines != nil`인 프로젝트의 implementer·reviewer packet에 같은 고정 규칙 문장 하나(`TestRoleCodeBudgetAuthority`가 글자 확인), prepare는 줄 수를 세지 않고 통합 head `theora.budget.json`을 `ReadLineBudget`으로 검사해 없거나 틀리면 prepare 실패 — budget-rule-packet §0 (core/engine/line_packet.go:50–75).
  - §7.8 review용 `# Restart` 문구 = conversation_events.go:15 상수, provider 실패 뒤면 첫 문장을 "provider 요청이 실패해 run이 끝났다(<kind>)."로 치환(implement도 같음); review 복원 원본 = 마지막 non-review run 뒤 같은 round review run 중 `model_response`가 있는 최근 run, 첫 item에 `\nDiff: <base>..<candidate>\n`이 없으면 WARN 뒤 새 packet — review-continue §2-1·§3-2 (core/engine/restart.go:173–182, restart_runs.go:336).
  - §7.8 규칙 알림 `allowed`: 성공한 `write_file`·`edit_file`·`delete_file`의 링크 푼 상대 경로가 `graph.CoversPath(task.allowed)` 밖이면 고정 문장, `allowed`가 비면 판정 없음, touches는 안 씀 — babysitter-remove §2-1 (core/agent/rules.go:44–69).
  - §7.8 규칙 알림 `test_deleted`: `*_test.go` 쓰기·삭제 전후 `go/parser`(SkipObjectResolution)로 수신자 없는 `Test`·`Benchmark`·`Fuzz` 이름 집합 비교, 사라진 이름(개명 포함)이면 알림, 파싱 실패면 판정 없음 — babysitter-remove §2-1 (core/agent/rules.go:69).
  - §7.8 알림 메시지 = `# Direction check` + 빈 줄 + 공통 문장("이 알림은 finding이 아니며 …계속한다.") + 빈 줄 + 규칙 문장들, 판정은 경로 비교와 go/parser뿐(git·프로세스·LLM 없음), 조언이지 거부 아님(이유: 호출은 이미 실행됐고 §3.5 예외가 있음) — babysitter-remove §2-1 (core/agent/rules.go:105–117).
  - §12.1 LLM 방향 감독(babysitter) 역할은 없다: `roles.babysitter`는 무시·WARN·저장 때 지움, 엔진 자식 시작 때 `resetWatch`가 옛 `theora-babysitter/babysitter`의 running watch run만 interrupted로 닫고 예약 Goal을 만들지 않음 — babysitter-remove §2-2 (core/engine/watch.go:11–25, reset.go:96).
  - §12.1 엔진 알림(`# Direction check`·`submit scope notice: <key>`·`# Code size budget`·`# Previous attempt`)에 대한 할 일은 알림 본문만 말하고 계약에는 두지 않는다; 계약은 역할의 일·판단 기준·제출 형식만, Theora 전용은 `theora.md`, tool 사용법은 `tools.md`, 같은 규칙은 한 곳 — role-contracts-trim §0-1·0-2 (core/agent/rules.go:116–121, core/engine/submit_scope.go:48–53, line_packet.go:108).
  - §12.1 skill은 절차만, 계약·theora.md·tools.md·skill 머리의 규칙을 되풀이하지 않고 숫자·목록은 계약을 가리킴 — role-contracts-trim §0-5 (core/agent/skills_contract_test.go:9).
  - §12.1 계약 문장 대응표 `core/agent/testdata/role-contract-map.json`: 기준 글 11개의 모든 문장, `old` 정규화 sha256 고정, 옮기면 `where`·`new` 고침, `new`는 `where` 파일에 글자 그대로, `where`는 허용 목록 안이며 `engine:true`만 `docs/core/design/`·`docs/design/` 가능, skill·하네스(`AGENTS.md`·skills.go 머리)는 목적지 불가(이유: 하네스는 대체·16,000자 초과 때 생략) — role-contracts-trim §0-2·0-6 (core/agent/contract_map_test.go:136–217).
  - §12.1 엔진 조립 코드를 더하며 그 문장을 계약에서 지우는 변경은 Task를 나눈다: 더하는 Task는 문장을 남기고, 지우는 Task는 실행 바이너리가 더하기 Task의 merged_commit을 포함함을 운영자가 확인한 뒤 시작(엔진은 강제하지 않음) — role-contracts-trim §0-9 (core/engine/scheduler.go:63–69).
  - §12.2 implementer: 예산 숫자와 무관하게 늘 더 적은 코드(단순한 변경·삭제 우선, 더하기 전 재사용, spec이 요구한 것만, 설계 방향 이탈이면 ask_user) — lean-code-rule §0 (roles/implementer/agent.md:19).
  - §12.2 implementer 확인 근거: 실행 안 함·중단·출력 없음은 미확인, 실패는 실패로; 원문이 필요한 확인은 명령/절차·revision·환경·종료 상태·원문을 적고 미래 hash·가짜 exit code 금지, implementer 전용 출력 id·접근 불가 `.theora/`·임시 파일은 근거 아님; `tests_run`은 실제 실행 문자열 배열, 착륙 뒤 관찰은 따로 표시 — check-evidence §3 (roles/implementer/agent.md:31–35).
  - §12.3 reviewer: 예산과 무관하게 기존 함수·타입 중복, spec 밖 추가 코드, 설계 방향 이탈을 근거와 함께 짚을 수 있으면 blocking — lean-code-rule §0 (roles/reviewer/agent.md:43).
  - §12.3 Goal review는 설계에 `## 0. 결과`가 있으면 그 결과·확인 방법이 main에서 성립하는지 먼저 보고 아니면 blocking, 그 절이 없는 옛 설계는 선언하지 않은 결과로 blocking 금지 — outcome-first §5 (roles/reviewer/agent.md:31).
  - §12.3 설계 리뷰어는 별도 역할이 아니라 `reviewer` 역할의 설정·모델·계약을 쓴다(이유: 기준이 REVIEW-PROTOCOL에 있고 읽기 tool로 충분) — register-review §2 (core/engine/design_review.go:57).
  - §12.4 `budget_exhausted: ` blocked의 Maestro packet은 같은 attempt implement run별 토큰·시간·멈춘 지점(마지막 tool·경로)·`salvage_bytes`와 변화·앞선 `budget_grant` 이유를 싣고, 한도로 끝난 implement run마다 result `salvage_bytes`를 남김 — limit-review §1-8 (core/engine/attempt.go:382, budget_maestro.go:38–43).
  - §12.4 `request_run`: blocking run(`MaestroBlockingRun`)이 있어야 하고 결정 없는 요청이 이미 있으면 거부, 식별자는 note의 `events.seq`(attempt 번호는 retry 때 재사용되므로 안 씀) — approved-run §2.1 (core/store/run_requests.go:99–111).
  - §12.4 승인 명령 실행: 직전 `RunRequestValid` 실패면 `run_result{error:"expired"}`, worktree 없으면 `"worktree missing"`; cwd = blocking run worktree, `TMP`·`TEMP`·`TMPDIR`는 run 전용 임시 디렉터리(끝나면 삭제), timeout `tools.run_timeout`(0이면 15분), 캡처 1 MiB·결과 64 KiB(UTF-8 경계, `[exit N]` 보존) — approved-run §2.3 (core/engine/approved_run.go:34–120).
  - §12.4 note 형식 `run_request{argv,reason,by,maestro_run}`·`run_approval{request,approve,by}`·`run_result{request,exit,output,error,duration_ms}`, 엔진 메시지 `# Approved run\nargv: …\n[exit N]\n<output>`·거부 `명령 승인 거부: <argv JSON>`, run.log `approved run <goal>/<task> exit=<n> duration=<d>` — approved-run §2.2·2.3 (core/store/run_requests.go:111–271, approved_run.go:57).
  - §12.4 열린 요청(`RunRequestOpen`)이 있으면 그 Task의 설계자 상담을 시작하지 않음; 명령은 argv 하나, 자동 승인 목록 없음, implementer는 직접 요청 못 하고 needs_input으로 말함 — approved-run §2.3(e)·§2.6 (core/engine/consult.go:61, core/agent/maestro.go).
  - §12.5 브리핑 답 형식: Goal마다 `<goal-id> (<title>)` 아래 summary, 남은 Task를 사용자 행동 필요 → 막힘·대기 → 진행 중 → 시작 전, done은 개수만, 단계 세부는 막힘 설명·질문 때만 — outcome-first §4-2 (roles/briefer/agent.md:7,17).
  - §12.6 설계자는 이전 턴에서 인용한 사실을 `save_draft` 전에 다시 확인(main이 움직였을 수 있음) — designer-base-check §2 (roles/designer/agent.md:36).
  - §12.7 교훈 쌍: Task 병합 성공 뒤(merge 잠금 안) 그 attempt review findings와 다음 implement dispositions를 번호로 짝지어 `fixed`만, goal-review는 goal_review findings, 실패는 WARN; `.theora/lessons/<goal>.pairs.md`에 `## L<run>.<index>`+task·file:line·finding(300)·why(1,200)·fix(1,200)·fixed_in append, `.theora/lessons/log` 줄 번호가 기록 순서 — p2-goal-branch §7-1 (core/engine/lessons_pairs.go:53–155).
  - §12.7 digest `.theora/lessons/digest.md` 첫 줄 `<!-- theora-lessons through=<log 줄> -->`, 크기 상한 없음; curate run(슬롯 밖, stage `curate`, 대상 = 마지막 쌍의 Task)은 `roles.curator`가 있고 log가 through보다 20줄 이상 많고 curate가 돌지 않을 때, 입력 digest+새 쌍, 출력 `submit_digest` 하나, 쓰기 전 이전 판을 `digest-<through>.md`(hard link)로, reviewer·gate·Goal 없음 — p2-goal-branch §7-2 (core/engine/curator.go:16–120, curator_spec.go:72–120).
  - §12.7 `submit_digest`는 `CheckDigest`(첫 줄·UTF-8·through 일치)로 검사, 거절은 `submit_digest rejected: <오류>. Fix it and call submit_digest again.` tool 결과로 run 계속, 마지막 거절은 `Result.RejectedDigest`·실패 run result `digest`, 끝은 run 예산 — lessons-select §1-2 (core/agent/loop.go:484, curator_spec.go:21·37).
  - §12.7 curate 시작: 병합 성공 직후 버퍼 1 `curateDue` 알림+wake(잠금 해제 뒤), 알림 때만 조건 확인, `mergeMu.TryLock` 실패면 되넣고 그 밖 불충족은 버림, 재시작 뒤 비어 있음; 실패한 curate는 재시도·backoff 없음, 재빌드 교체는 curator를 기다리지 않고 끊긴 curate는 interrupted — lessons-select §2·§2-3·4 (core/engine/merge.go:24–33, curator.go:31–59, rebuild.go:169–170).
  - §12.8 retro 지표: `store.RetroMetrics(since,until,shared)`가 store만 읽어 계산(LLM·Jev·저장 없음), 값 소수 둘째 반올림, 근거 Runs 오름차순 최대 20, 이름 `<지표>[@<대상>]`, Task 완료 = 마지막 성공 merge 끝(없으면 goal_review); Task 지표(`tasks_done`·`task_wall_h@`·`implement_runs@`·`review_rejected@`·`gate_failed@`·`ready_wait_min@`·`human_wait_min@`/`maestro_wait_min.sum`·`review_rounds@`·`reraises@`)와 run 지표(`gate_flaky`·`test_failed_goals@`·`merge_failed@`·`merge_wait_min.p50`·`aux_failed@`·`interrupted@`·`tokens_m@`·`cached_pct@`) — retro §2-1~2-9 (core/store/retro_metrics.go, retro_tasks.go:46–114, retro_runs.go:49–133).
  - §12.8 retro attempts 표는 prepare run마다 새 실행(`execution`), 모두 interrupted인 실행은 다음에 합침, 행마다 `execution`·`questions`·`finished`(현재 attempt 마지막 실행이고 Task가 running·ready·pending이면 false), 미완 interrupted면 `open`, 비교 Task는 마지막 review 성공이면 `passed` — compare-console §2-3 (core/store/attempt_ledger.go:156–190).
  - §12.8 retro run: 슬롯 밖·ancillary에서 `roles.retro`가 있고 돌고 있지 않을 때 `.theora/retro/run-now`면 trigger `now`, `every≠off`이고 due면 `schedule`(trigger note 뒤 요청 파일 삭제); 정기 slot grid·소비(성공 또는 실패 2회, interrupted는 시도 아님)·재시도(interrupted 즉시, failed 1시간 뒤)·밀린 주기 한 번, 콘솔과 엔진이 같은 `RetroDue` — retro §3-2·3-3 (core/engine/retro.go:57·86–114, retro_due.go, retro_admission.go:15).
  - §12.8 retro packet 기간 = 마지막 성공 retro run `started_at`~지금(처음이면 7일), 절 `# Metrics`·`# Reviews`(60,000자 넘으면 오래된 것부터 개수 줄)·`# Lessons`·`# Cards`·`# Goals`; 카드 파일 `.theora/retro/cards/R<run>.<n>.md` 머리 6줄+`---`+본문, 형식 오류·64 KiB 초과는 WARN 뒤 무시, 같은 run 카드는 다시 쓰지 않음 — retro §3-6·3-8 (core/engine/retro_packet.go:22–105, retro_files.go:13–80).

- 고칠 어긋남:
  - `07-agent.md:35` "submit/submit_review/ask_user/ok/nudge" → "call.Name이 역할의 종료 tool(submit·submit_review·ask_user·reply·escalate·answer·retry·grant_budget·close_goal·submit_cards·submit_digest 등)이면 검증 뒤 run 종료, 뒤의 call은 무시" (core/agent/finish.go:41–63, maestro.go:68–76, retro.go:60, loop.go:476; `nudge` 없음).
  - `07-agent.md:68` `diff` 행 → 위 현행 규칙의 `from?`·`to?`·`path?` 문장 (core/agent/schema.go:33, search.go:131–138). `DiffBases`는 값을 넣는 곳이 없으니 "from은 BaseCommit만" (후속: `Spec.DiffBases` 죽은 필드).
  - `07-agent.md:80` `submit_review` 인자에 `prior`·`reraises?` 추가 (core/agent/schema.go:64–66, finish.go:195–221).
  - `07-agent.md:57–80` 표에 maestro tool(answer·retry·grant_budget·close_goal·reply·escalate{to}·request_run·add_goal·update_goal·restart), briefer tool(task·log·usage·tell·reply), curator `submit_digest` 행을 더함 (core/agent/maestro.go:68–90, brief.go:18–26, loop.go:464–490).
  - `07-agent.md:129` 교훈 "prepare base에 커밋된 `theora.lessons.md`" → "implementer에만: prepare에서 로컬 `.theora/lessons/digest.md`의 Jev 선택 유형(실패면 count 순 12,000 rune, WARN `lessons judge skipped`)과 같은 파일의 `<goal>.pairs.md` 짝(`# Lessons from the same files`, 8,000 rune)을 조립해 prepare note `lessons_given`·`lessons_text`에 고정, 그 attempt의 모든 run이 같은 글" (core/engine/lessons.go:23–24,51–80,124,229–252).
  - `07-agent.md:140` `# Direction check` 서술에 공통 문장이 없다 → 공통 문장 포함 (core/agent/rules.go:105–117).
  - `07-agent.md:141` Prior findings 끝 문구 "같은 번호로 다시 올려라" → `prior`·`reraises` 문구 (core/agent/packet.go:223–229).
  - `07-agent.md` 캐시 키(17-04-compaction.md:44에서 옮겨 올 문장) → "attempt run `<goal>/<task>/a<n>/<role>`, Maestro `<goal>/<task>/maestro`, 브리핑 `briefing:<id>`, 설계 대화 `design-chat:<chat id>`" (core/engine/stages.go:107, maestro.go:198, brief.go:68, designer.go:118).
  - `17-02-continuation.md:36` review 이월 문장 안의 모순 → 앞 문장(review 대화 이어 가기도 같은 이월, 새 round의 review·gate·merge는 이월 없음)만 남김 (core/agent/loop.go:226, types.go:89–91).
  - `17-17-checkpoint.md:9` delta 판별 위치 → "engine은 저장된 요청이 이 상수와 완전히 같으면 delta로 보고 대화 복원(`conversation_events.go`·`designer_continue.go`·`answer.go`)과 예산 이월(`restart_runs.go`)에서 뺀다. `cmd/theora/account_state.go`의 복사 상수는 계정 reasoning 기록에서 delta를 뺀다" (core/engine/answer.go:68, designer_continue.go:152, cmd/theora/account_state.go:16–18).
  - `17-19-followup.md:22` implementer 계약에 넣는다던 문장은 없다 → "implementer 계약은 Previous attempt를 진단 자료로 다루고 dispositions는 그 round에 findings가 있을 때만 요구한다; round 1 빈 dispositions는 packet 머리줄과 submit 검증이 강제" (roles/implementer/agent.md:11,45, core/agent/packet.go:84, finish.go:102).
  - `17-22-worktree-continue.md:26` RoundMessage "main이 …에서 …로" → "통합 브랜치가 `<이전 base 12자>`에서 `<H 12자>`로 움직였고 …" (core/engine/merge_continue.go:72).
  - `17-22-worktree-continue.md:70–75` 대화 이어 가기 표 → 아래에 "표에 없는 failure(`line_budget_exceeded`·`empty_candidate` 등)는 새 대화" (core/engine/inherit.go:382–391).
  - `design-chat-ui.md` §2-4~6 "Prior run에는 붙이지 않는다" → `RoundImages`로 round 메시지에 싣는다 (core/engine/designer_continue.go:79).
  - `approved-run.md` §2.3 "Env: §6 환경변수" → run 전용 임시 디렉터리만 준다 (core/engine/approved_run.go:62–120).
  - `designer-base-check.md` §2 "reread any cited…" → 계약 문구 "recheck any citations from earlier turns before save_draft because main may have moved" (roles/designer/agent.md:36).
  - `12-roles.md:1` 제목 "(Phase 1에서 다시 쓴다)" → "## 12. 역할 계약".
  - `12-roles.md:5` implementer 요지에 lean-code·check-evidence 기준을 본문으로(링크 대신), 이유 괄호의 날짜 관측 삭제 (roles/implementer/agent.md:19,31–35).
  - `12-roles.md:6` "(§17.28-7)" → §4 충돌 round 절을 가리킴; `register-review §7.2` 링크 → §12.3/§18 본문 (roles/reviewer/agent.md:27).
  - `12-roles.md:7` "반복 예산 소진은 … 예산 증액 `escalate`" → "`budget_exhausted`는 직전 승인 뒤 진척이 있으면 `grant_budget`. 같은 지점에서 막히면 다른 접근이 있을 때 `retry`(reason에 바꿀 접근), Task가 크면 `update_goal`로 나눈 Task를 더하고 원래 Task를 좁힌 뒤 `retry`. Goal review가 시작된 Goal이라 Task를 더할 수 없을 때만 새 Goal을 `add_goal`하고 원래 Goal을 `close_goal`(§3.6, roles/maestro/agent.md:35, core/store/goal_update.go:77)"; "DESIGN·TASKS" → "DESIGN" (core/agent/maestro.go:70, roles/maestro/agent.md:23).
  - `12-roles.md:8` "995줄 전체" 등 수치 → "DESIGN은 색인이며 Task spec이 가리키는 장 파일과 §3만 읽는다" (docs/core/DESIGN.md 색인 구조).
  - `12-roles.md:9` briefer "§17.13 … outcome-first §4를 따른다" → §12.5 본문(위 답 형식) (roles/briefer/agent.md:7,13–24).
  - `12-roles.md:10` curator "spec의 finding을 `theora.lessons.md` 유형에 … tool은 implementer와 같다" → "슬롯 밖 `curate` run이 `.theora/lessons/log`의 새 짝을 digest 유형에 접어(기타 없음, 합치면 `- Merged:`) digest 전체를 `submit_digest`로 낸다. 엔진이 형식·through를 검사하고 이전 판을 `digest-<through>.md`로 남긴다. 다른 tool은 없다" (roles/curator/agent.md, core/agent/loop.go:464–490, core/engine/curator_spec.go:53–91).
  - `12-roles.md:14` designer 요지의 docs/design 링크(designer-chat §4-3, project-add §6-1, outcome-first 2–3절, check-evidence, register-review, design-chat-flow) → §18 본문을 가리킴, "§16.6 표" → gate 명령 표의 새 위치(§6) (roles/designer/agent.md:25).
  - `12-roles.md:15` retro "([retro §3])" → §12.8 본문, 읽기 전용 worktree에서 `read_file`·`list_dir`·`search`를 쓰고 종료는 `submit_cards` (core/agent/schema.go:17,24, core/agent/retro.go:29,60).
  - `12-roles.md:16` 결정 카드 문단 → §18로 옮김(§12.6은 가리킴).
  - `12-roles.md:18` 측정 나열·"사용자 결정 2026-10-17"·P1-T00 삭제 → "모든 역할 `agent.md` 4,000–20,000자, `agent.md`+`theora.md` ≤20,000자, `tools.md`는 합에서 제외" (core/agent/packet_test.go `TestRoleContractsLengthAndContent`).
  - `17-00-intro.md` "역할 추가(maestro·briefer·curator 제외)" → §12 머리 "역할은 implementer·reviewer·maestro·briefer·designer·curator·retro 일곱이다. Jev는 역할이 아니라 `judge` 설정이다" (core/config/context.go:36–55, config.go:430–458).
  - `17-05-maestro.md:3` "main PR·리뷰·병합은 §17.9의 release" → "main 착륙은 Task merge 단계에서 엔진이 한다(§4)" (core/config/config.go:167–168).
  - `17-05-maestro.md:9` 표의 `main_checkout_dirty` 질문 행 삭제(그 질문 없음, 17-07 참고).
  - `17-13-briefing.md:7` 계약 길이 "4,000~16,000자" → "4,000~20,000자"; `:11` 테이블 상한 이력 → "`briefings`는 §3.1 표 수 상한에 든다" (theora.budget.json:6).
  - `17-13-briefing.md:9` 단계 기준 순서·`<stage>, attempt…` Task 줄 → outcome-first 답 형식 (roles/briefer/agent.md:17–19).
  - `17-13-briefing.md:18` "briefer 역할의 provider가 canStart면" → "엔진이 새 run을 시작할 수 있고(`canStart`) 진행 중인 brief run이 없으면 가장 오래된 미완료 행으로 run 하나" (core/engine/brief.go:31; "tick마다"는 G-201 결과 문장을 따름).
  - `17-13-briefing.md:20` packet 절 목록 → "`# Briefing`(질문·`Now:` UTC)·`# Goal outcomes`·`# Snapshot`(열린 Task 표와 Inbox)·`Engine: running`+`run.state` JSON·`quotas` JSON·`# Conversation`(24시간·10개·각 1,000자)·`# Finish`, release 줄 없음" (core/briefer/packet.go:20–90).
  - `17-23-display-numbers.md:21` "Maestro 계약에 40자 상한" → "계약은 제목 규칙을 적고 40 rune 상한은 `ParseGoalSpec`이 강제" (roles/maestro/agent.md:53, core/graph/spec.go:115); release fix Goal 제목 문장 삭제.
  - `17-35-lessons.md:33` digest through `<run>.<index>` → "첫 줄은 정확히 `<!-- theora-lessons through=<n> -->`" (core/engine/lessons.go:251–252).
  - `17-35-lessons.md:75` "`roles.curator`가 자동으로 Goal을 만들고" → "기록된 쌍이 20개 이상이면 슬롯 밖 curate run이 digest를 갱신" (core/engine/curator.go:17–40).
  - `17-44-judge-switch.md:12` `liveJudge`의 `Nouls`·`Choice`, "curator는 finding마다/배치 도중 꺼지면" → "`liveJudge.Nouls`는 호출마다 키를 한 번 읽어 활성 확인과 요청을 함께 하고 비활성이면 `engine.ErrJudgeOff`; curator는 Jev를 부르지 않는다" (cmd/theora/judge.go:39–75).
  - 후속(코드, 문서 아님): `core/agent/packet.go:184` 없는 "착륙 gate" 문구; `Spec.DiffBases`·`attemptState.diffBases`·`PacketInput.SyncReview` 죽은 필드; `core/engine/lessons.go:22` `lessonsFile`(test-prune이 지움); `core/store/design_chats.go:14` reservedGoals의 `theora-babysitter`; round 1 dispositions 문장을 implementer 계약에 되돌릴지.

- 지울 이력 종류: "관측 (2026-10-…)"·"probe (…)" 문단(07:100, 12:5·8, 17-01·04·13·15·17·19·22·28·35·36), "사용자 결정 (날짜)" 머리(17-05·13·15·17·22·35·42·44), "17.x-n Task (Goal …) 지금 등록한다"·완료 조건·변경 허용 경로·예산 증액 문단(모든 17-* 끝), 측정 표·실측 문자 수(12:18, 17-28 측정·Jev 거름망, 17-35-5, 17-36 측정), 철회·대체 머리("p2-goal-branch로 대체됨, 이력", 17-28 철회, 17-35-4 옛 curator Goal 흐름), 이력 인용 괄호(07:84 "AGENTS.md·Issue #466", "§16.7-4의 문장은 이 절로 대체" 같은 메타), release·착륙 gate·통합 브랜치 서술(17-05:3, 17-22 통합 브랜치 용어), babysitter 역할·packet·Task 서술(17-28-1~6), Phase 표기(12:1, theora.md "Phase 1 authority"), docs/design·acceptance 링크(12-roles 12곳, 07-agent 9곳, `../acceptance/p2-ops-evidence.md`).

### 4.6 ch-provider-config

제안 절 구성: 08-providers.md = 8.1 원칙·인증·로그인(codex·claude·xai·API 키·CLI UA) / 8.2 요청(공통 Client, Responses·Messages, 헤더, 캐시 키, 재시도, observer, 오류 분류) / 8.3 모델(카탈로그·capability·service_tier·창) / 8.4 계정·모델 사슬(accounts.json, fileProvider, 결과별 처리, reasoning, accounts.state, 시작 검사) / 8.5 사용량·한도·크레딧·프로필 / 8.6 provider 실패와 auth pause(분류만, 재진입은 §4). 07-agent:29·11:32가 §8.2·§8.3을 인용하므로 8.1–8.3 번호를 유지한다.

- 원본:
  - docs/core/design/08-codex.md 전체(§8.1–8.3)
  - docs/core/design/11-config.md 전체(§11, 파싱 블록 3–16)
  - docs/core/design/13-security.md 전체(§13)
  - 16-phase2-first.md §16.2(22–26 사용량·`theora usage`·Jev 열), §16.3(28–69 자격 파일·API 키·로그인·refresh 표·클라이언트 구조·xAI·역할별 provider 선택·authTime), §16.4(71–108 Claude provider)
  - 15-questions.md:3(모델 이름·effort 유효성은 provider 카탈로그가 판정)
  - 07-agent.md:49–55(경로 규칙·`{tmp}`·tool_denied — §13 참조만), 06-gate.md:13(환경 allowlist — §13 참조만)
  - 17-01-input-cap.md(context_tokens·카탈로그·옛 키), 17-07-dirty-checkout.md(옛 키 `dirty_*` 한 줄)
  - 17-11-console.md: §8 묶음(L98–L145 Quota 구조·헤더 해석·조회 주소·MergeQuota·`/quota/refresh`·Auth 직렬화·NoRefresh·`/provider/connect`), §11 묶음(L252–L254 SaveRoles·SaveShownModels·SaveRetro), §13 묶음(L52·L153·L157·L192·L202 토큰 파일·Host/Origin·CSP·외부 출처)
  - 17-12-login.md 전체, 17-14-accounts.md(§8 부분), 17-15-model-chain.md(§8·§11 부분), 17-19-followup.md L10–L15(과부하 재시도·모델 미지원·exhausted·auth pause 범위)
  - 17-30-stream-retry.md 전체, 17-31-settings-select.md(모델 항목·카탈로그 보관·`models.shown`), 17-34-role-picker.md(ModelWindows·창 해석 순서), 17-37-account-limits.md(§8 계정 부분)
  - 17-39-credits.md(창 적용 범위·`credits.json`·CreditState·사용량 건너뛰기·즉시 조회), 17-40-account-profile.md(프로필 조회·`account-profiles.json`)
  - 17-42-judge-key.md(키 파일·비노출 → §13), 17-44-judge-switch.md(`judge` 기본값·`judge.json` → §11), 17-35-lessons.md §17.35-3(`judge` 키·가격·월 상한·외부 전송 → §11·§13)
  - 17-46-live-settings.md(어느 키가 언제 적용되는지 한 줄만 §11, 나머지는 §15), 17-05-maestro.md(maestro 상속 → §11), 17-13-briefing.md(`roles.briefer` 상속 → §11), 17-03-ui-write.md(Origin 규칙 → §13), 17-09/17-21/17-27(`release_branch` 거부 한 줄 → §11)
  - docs/design: claude-api-key.md §2(키 계정 갱신·401·ErrCreditExhausted·키 가리기), maestro-designer.md §2.3(인증 대기 역할), p2-design-split.md §2(`max_parallel_tasks` 1–16·SaveLimits), run-feedback-fixes.md §0(run_allow는 sandbox 아님), readme-start.md §2-6(신뢰 경계), p2-git-concurrency.md §2-5(git stderr 비노출), approved-run.md §2.4(명령 승인 보안 — 13:10에 이미 있음, 인용 대상), jev-selection.md §2(13:9 인용 대상), chat-experience.md §3(08:43 인용 대상), designer-parallel.md §2.2(reasoning keep, 17-14:36 인용 대상)

- 현행 규칙(docs/design에서 옮김):
  - §8.1 Claude API 키 계정은 요청·조회 전에 만료 갱신을 하지 않는다. 401이면 `NoRefresh`와 무관하게 갱신 분기보다 먼저 `ErrProviderRejected{401,"claude API key rejected"}`이고, CLI UA 갱신은 키 계정에 쓰지 않는다 — claude-api-key §2 (core/codex/client.go:106, query.go:47)
  - §8.2 `ErrCreditExhausted`(Unwrap → ErrProviderUnavailable)는 400 + `credit balance is too low`, 400 + `error.message`가 `You have reached your specified`로 시작, 429 + `error.details.error_code` `enforced_spend_limit_reached`(재시도 없음)이며 키 계정에 한하지 않는다 — claude-api-key §2 (core/codex/limit.go:100-108, core/claude/options.go:52)
  - §8.6 인증 대기 역할: stage `design`→designer, `design_review`→reviewer, 설계자 상담(stage `maestro`)은 attempt의 명시 역할(designer)이 stage 규칙보다 우선. 대기는 전역이고 상담의 provider_rejected는 designer 목록 provider의 자격 파일 변경으로 풀린다 — maestro-designer §2.3 (core/engine/provider.go:56-70,82-104,147-163)
  - §11 `limits.max_parallel_tasks`: 로드는 양수면 통과, 콘솔 저장 `config.SaveLimits`는 1–16 정수만 받고 그 키만 temp·검증·rename으로 바꾼다(다른 설정 저장과 같은 잠금) — p2-design-split §2 (core/config/limits.go:9-40, config.go:352)
  - §13 `tools.run_allow` 접두 목록은 sandbox가 아니다(`go run`·`node`는 임의 코드를 돈다). 격리는 attempt worktree와 엔진이 하는 병합이 맡는다 — run-feedback-fixes §0 (core/agent/tools.go `argvAllowed`)
  - §13 신뢰 경계: 파일 도구는 worktree 밖에 못 나가지만 allowlist argv는 사용자 계정의 OS 권한으로 돌고 샌드박스가 없다. Theora는 신뢰하는 저장소에만 쓴다 — readme-start §2-6 (README.md:102)
  - §13 키 가리기: 구조화 비밀 필드 `api_key`·`x-api-key`, 문자열 패턴(같은 필드·`sk-ant-…`). 키는 자격 비밀 목록과 요청 시점 secrets 양쪽에 들어가 다시 읽은 뒤에도 보내던 요청의 옛 키를 가린다 — claude-api-key §2 (core/codex/redact.go:83, auth.go:170,193)
  - §13(§9와 공유) git stderr 원문은 오류에 넣지 않고 고정 문구와 대조한 원인 이름(`config_unreadable`·`permission_denied`·`worktree_incomplete`·`lock_held`·`object_missing`·`not_repository`·`unknown`)만 붙인다 — p2-git-concurrency §2-5 (core/gitops/git_class.go:249-265)
  - (참고, DESIGN 안에서 §11로 모을 것) `judge.provider`=typesafe·`model` 비지 않음·`url` 절대 http(s)(자격·fragment 없음)·`usd_per_million_input`(생략=0.042, 유한 ≥0)·`monthly_usd_cap`(0/생략=상한 없음) — 지금 17-35:61·64에만 있음 (core/config/judge.go:10-75)

- 고칠 어긋남:
  - 08-codex.md:1 "Codex 클라이언트" → "Provider·모델·계정"(세 provider가 같은 `codex.Client`를 쓴다; core/claude는 Options만) (core/claude/options.go, core/codex/client.go)
  - 08-codex.md:7 저장 필드 `{access_token,refresh_token,id_token,account_id,expires_at}`·경로 `codex-auth.json` → "`<provider>-auth.json`·`<provider>-auth-<n>.json`(0600): `provider`, `access_token`, `refresh_token`, `expires_at`, 선택 `id_token`·`account_id`·`email`·`user_agent`·`api_key`·`workspace_id`" (core/codex/auth.go:33-42, cmd/theora/account_files.go)
  - 08-codex.md:23 "`theora logout` 파일을 삭제한다" → "`theora logout --provider <p> [--account <key>]`: 쓴 번호를 `.used` 표시 파일로 먼저 남기고 그 계정 auth 파일만 지운다. revoke 없음" (cmd/theora/account_login.go:283-306, main.go:84)
  - 08-codex.md:30 CacheKey가 implementer·reviewer 둘뿐 → "attempt run `<goal>/<task>/a<n>/<role>`, Maestro `<goal>/<task>/maestro`, 브리핑 `briefing:<id>`, 설계 대화 `design-chat:<chat>`" (core/engine/stages.go:107, maestro.go:198, brief.go:68, designer.go:118)
  - 08-codex.md:21 refresh 실패 뒤 "auth 파일 mtime이 바뀌면 재개(tick)" → 로그인 wake 경로 반영 — G-201 겹침, 수에 넣지 않음 (cmd/theora/run.go:118)
  - 11-config.md:20·22·26·30·38 `init` → `project add`(init 명령 없음) (docs/core/design/10-cli.md:41, cmd/theora/project.go)
  - 11-config.md:22 "`roles.curator` 없으면 꺼짐(교훈 갱신 Goal을 만들지 않음)" → "없으면 curate run(로컬 digest 갱신)을 열지 않는다. 짝 기록과 교훈 주입은 계속" (core/engine/curator.go:31-60)
  - 11-config.md:24 → "`project add`의 기본 설정은 designer를 Maestro와 같은 값으로 쓴다. 위 블록은 designer를 생략하며 로드 때 Maestro를 물려받는다" 추가 (core/config/config.go:124, config_test.go:122)
  - 11-config.md:34 "설정 → Codex 카탈로그 → 모델 표" → "설정 → 그 역할 목록 provider들의 카탈로그(codex `Catalog`의 `max_context_window`, claude·xai `ModelWindows`의 `max_input_tokens`→`context_length`) → 코드 표(`gpt-6.1-sol` 1,050,000, `grok-4.7` 500,000, `claude-opus-*` 1,000,000)" (cmd/theora/model_roles.go:18-42, core/config/context.go:11-30, core/codex/query.go:102)
  - 11-config.md:42 "Task gate만 남으며 착륙 worker·gate·Goal 브랜치는 없다 ([task-to-main])" → 키 오류 문장만 남김 (core/config/config.go:207)
  - 11-config.md:46 "`project`·`judge` 밖의 키는 … 다음 tick에" → "roles·limits(`tools.run_timeout` 포함)·`tools.run_allow`·retro는 다음 run부터, `project`·`judge`는 재시작 필요(WARN `settings change needs restart`), `models.shown`은 콘솔 표시만" (cmd/theora/settings_reload.go:49-59, run.go:380) — "tick" 단어는 G-201 겹침
  - 13-security.md:1 "(Phase 1에서 지키는 것만)", :11 "샌드박스·계정 분리·일반 권한 승인 UI는 Phase 2다" → "샌드박스·계정 분리는 없다(위 신뢰 경계)" (README.md:102)
  - 13-security.md:4 UI 쓰기 목록(불완전: 설계 채팅·실행 제어·비교·회고·명령 승인·`/provider/key`·`/provider/credits`·`/provider/order`·`/settings/limits`·`/inbox/dismiss` 빠짐) → "UI 쓰기는 §16의 POST 경로뿐이며 Host·Origin 검사를 거친다" (cmd/theora/console_write.go:60,142-170, ui.go:55-64,119)
  - 13-security.md:5·8 외부 host 누락 → 더할 것: Claude 프로필 `api.anthropic.com/api/oauth/profile`, xAI `cli-chat-proxy.grok.com/v1/user?include=subscription`, Claude API 키 확인 `api.anthropic.com/v1/models?limit=1`, Jev 키 확인 `api.typesafe.ai/v1/models`. 한도 조회는 세 provider 모두 새로고침과 사용량 거절 때 즉시 조회(계정당 1분 1회)뿐 (cmd/theora/console_profile.go, console_provider.go:87-138, console_judge.go, quota_skip.go:136)
  - 13-security.md:6 "외부 CLI는 release_branch 프로젝트의 release가 부르는 `gh`(pr…merge)뿐" → "사람의 명령 승인을 빼면 외부 CLI는 upstream이 있는 프로젝트의 `gh`(auth status, issue create·edit·comment·close)뿐" (cmd/theora/run.go:82, core/gitops/hosting.go:42-70)
  - 13-security.md:7 "(§4.3-6-4의 `--ff-only` 제외)" → "예외: checkout된 main의 ff-only 전진(§4.3-6-5)과 `project add`의 대상 파일 index 맞춤(§10)" (core/engine/main_merge.go:161-168, cmd/theora/project.go)
  - 13-security.md:8 "통합 브랜치 upstream으로 git push(§16.7). release가 있으면 git fetch와 gh" → "main에 upstream이 있으면 그 remote로 git fetch·non-force push와 `gh`가 접속하는 GitHub(issue 사본)" (core/engine/scheduler.go:17,74, core/engine/goal_issue.go:34-89)
  - 17-11-console.md:L141 "모델 후보(`Client.Catalog`·`Client.ModelIDs`)가 UI가 provider에 보내는 유일한 요청" → "UI가 provider에 보내는 요청은 `/api/settings/models` 후보 조회(`Catalog`·`ListedModels`, NoRefresh)와 API 키 확인뿐. 한도 조회·refresh는 하지 않는다" (cmd/theora/console_api.go:190, core/codex/catalog.go:83, console_provider.go:107)
  - 17-11-console.md:L145 "`Options.ModelsURL`(xAI만)" → "Claude `api.anthropic.com/v1/models?limit=100`, xAI `api.x.ai/v1/models`의 `data[]`를 `ListedModels`가 읽는다" (core/claude/options.go:16, core/codex/options.go:31, catalog.go:83-108)
  - 17-11-console.md:L136 한도 조회 "auth 파일이 있는 계정마다" → "OAuth 계정마다(API 키 계정은 건너뜀)" (cmd/theora/child_signals.go:158-170)
  - 17-11-console.md:L202 Sec-Fetch-Site 보호 GET이 `/api/settings/models` 하나 → "`/api/settings`·`/api/settings/models`·`/api/settings/budget`·`/api/design/stream/*`·`/api/design/attachment/*`는 `Sec-Fetch-Site`가 있으면 same-origin·none만(아니면 403)" (cmd/theora/console_api.go:143-146) — §13
  - 17-11-console.md:L135 헤더 갱신 전달 "엔진 tick의 `\n` → SSE changed" → "MergeQuota 커밋은 변경 허브로 화면에 전달" — G-200 겹침, 수에 넣지 않음 (cmd/theora/change_hub.go:33-43)
  - 17-12-login.md:L16 "Client를 처음 만들 때와 24시간마다 확인" → "CLI 버전 표에 행이 있는 provider로 요청을 보낼 때 그 계정 파일의 첫 요청과 그 뒤 24시간마다 `LatestCLIVersion`(계정별 메모리 시각). 지금 UA보다 높을 때만 `SetUserAgent`. API 키 계정은 확인 안 함. 실패는 INFO `CLI version check failed`" (cmd/theora/run.go:500-520, account_switch.go:126-130)
  - 17-14-accounts.md:L50 "Claude·xAI: hook 없음" → "Claude hook은 지출 한도 429(`enforced_spend_limit_reached`)를 `ErrCreditExhausted`로 바꾼다(재시도 아님). 그 밖의 사용량 정지는 헤더 창 100%. xAI hook 없음" (core/claude/options.go:19,44-55)
  - 17-14-accounts.md:L31 결과 목록에 크레딧 소진 누락 → "`ErrCreditExhausted`는 그 계정 `exhausted`(지금+1시간, reason `credit: <본문>`), 다음 계정·대상으로. 만료 전 늦은 성공이 와도 active로 되돌리지 않고 재시작 때 되살리지 않는다. claude 400 `prompt is too long`은 `ErrContextOverflow`" (core/codex/client.go:281-294, cmd/theora/account_switch.go:249-251, account_state.go:212-217)
  - 17-14-accounts.md:L32 failed 응답 → "`context_length_exceeded`·`server_is_overloaded`·`server_error`가 아닌 failed 응답(뒤 둘은 Client가 5xx처럼 재시도)" (core/codex/client.go:168-171,195-205)
  - 17-15-model-chain.md:L47 "지금 … 자격 파일이 없으면 시작하지 않는다. 이를 …로 바꾼다" → "`theora run`은 implementer·reviewer·maestro·briefer·designer 역할마다 목록 provider 중 하나라도 client를 만들 수 있으면 시작(복원된 `ErrAccountExhausted`도 통과). 빠진 provider는 INFO `role provider unavailable at start`. curator·retro는 검사하지 않는다" (cmd/theora/model_roles.go:72-110)
  - 17-19-followup.md:L15 "`exhausted`는 모델 미지원에만 남는다" → "`exhausted`(1시간)는 모델 미지원(`model_unsupported: …`)과 API 크레딧 소진(`credit: …`)뿐. 구독 사용량 한도는 quota 표, 거부는 `rejected`" (cmd/theora/account_switch.go:249-251)
  - 17-46-live-settings.md:29·33 `Settings` 필드 → "`Settings{Roles, Retro, Limits, RunAllow}`. 빈 Briefer·Designer를 채우고 바뀐 묶음 `roles`·`limits`·`run_allow`·`retro`를 INFO로" (cmd/theora/settings_reload.go:59, core/engine/settings.go:91-94) — 본문은 §15(ch-cli-engine), §11에는 적용 시점 한 줄만
  - 참고(다른 장이 고침): 01-scope.md:19 "계정 하나·rotation 없음"은 ch-foundation이 §8 참조로 고친다.
  - core/config/config.go:168·336·207 오류 문구의 Goal 이름("Goal 착륙(p2-goal-branch)", "task-to-main")은 `doc-switch`가 지금 규칙 설명으로 바꾼다(이 장은 거부 동작만 적는다).

- 지울 이력 종류:
  - "관측 (2026-…)" 문단: 08:51(fast 400 관측 → "`fast`는 거부, Fast 등급 id는 `priority`" 한 구절), 17-12 L3–L8, 17-14 L3–L6, 17-15 L3–L7, 17-19 L3–L9, 17-30 :3, 17-39 :3–7, 17-01 L3·L10–L12, 17-11 L5–L17, 16:67·87 날짜 꼬리
  - "사용자 결정 (날짜)" 목록: 17-14 L8–L11, 17-15 L9–L15(특정 모델 순서·품질 판단), 17-39 :9–16, 17-11 L19–L31, 17-46 결정 경위
  - "Task (Goal p2-…)"·완료 조건·변경 허용 경로·운영 확인·실행 분할: 17-12 L19–L23, 17-14 L65–L73, 17-15 L65–L71, 17-19 L33–L41, 17-30 :17–25, 17-39 :56–78(낡은 테스트 이름 포함), 17-40 :16, 17-42 :13, 17-44 :19, 17-46 :46–62, 17-01 L9·L14, 17-11 L262–L269
  - "바뀌는 문장"·"이 설계 PR이 고친다"·예산 상한 올리기 문장: 17-12 L17, 17-11 L256–L260, 각 17-* 끝 "예산: §3.1 상한을 올린다"
  - 출처·실험 이력: 08:18–19(legacy-core·igor-sir 값 확인, "빼는 실험은 하지 않는다"), 08:18 "PR에 근거를 적는다"
  - Phase 문구: 13:1·13:11, 08:1 제목, 16:1 제목
  - release·landing 폐지 기록: 13:6·13:8 release, 11:42 task-to-main 서술, 17-21·17-27 전체
  - 철회 꼬리: 11:18 "(§17.28, 철회)"
  - 끝난 절차: 17-12 L13·17-11 L143 AdoptCLI 자격 복사 삭제
  - 현재 설정과 다른 예시 JSON: 17-15 L19–L27(중립 예시로 바꾸거나 삭제)
  - 운영 수치: 17-01 비용 측정·p2-second-evidence 링크

### 4.7 ch-cli-engine

새 파일: `docs/core/design/10-cli.md`(§10 CLI, 이름 유지 — README:75가 경로 인용), `docs/core/design/15-engine.md`(§15 엔진 프로세스, 15-questions 대체).

- 원본:
  - 10-cli.md 전체(1–71) → §10. 단 38(run.lock·시작 검사)·44–47(계약 1 start/stop·execution-control.lock·냉기동·종료 코드) → §15.
  - 16-phase2-first.md:135(`theora gate` CLI 한 줄만; 본문은 §6), 161(`goal update`), 163(`log` 출력 축약), 165(`goal close`) → §10.
  - 17-02-continuation.md: 재시작 쪽 일(ctx 취소·30s·run.lock 해제·같은 인자 재실행, 재개는 새 프로세스 시작 절차) → §15. 나머지는 §4.
  - 17-05-maestro.md: 감독 부모(`run --child`, stderr 64KiB, 종료 코드 표, exit 3 교체·10s 사망 되돌림, 10s 재기동·10분 3회 Maestro 질의·시간당 2회, os/exec 같은 콘솔, 부모 코드 바뀜 줄), MaestroOnce·`# Engine failure`·last_restart, 재빌드 조건·절차 1–4, run.state·status MAESTRO 절 → §15/§10. 나머지는 §12.
  - 17-08-wake.md 전체 → §15(wake 채널, 7471 계약 0, 화면 변경 허브, 계약 1 `runtime/execution.json`). `tick_interval` 키 문장은 §11.
  - 17-10-rebuild.md 전체 → §15(판정 head, 빌드·교체 시점, 교체 대기 조건, 3분 상한, 빌드 관찰값, 냉기동 계약 경계). 교체 시점 근거 한 줄 → §0.
  - 17-46-live-settings.md → §15 설정 다시 읽기(Tick 첫머리 Reload, Settings 묶음, 재시작 필요 키 WARN, 열린 run은 시작 값). 키 표는 §11.
  - 17-11-console.md:21·31·35–38·44–48·252 → §15(UI 별개 프로세스, 부모 pid·재시작 중 판정, `/engine/stop`·`/engine/reload` 신호 파일, 부모가 UI 띄움, UI 자기 교체, `ui.pid`·`ui stop`). 나머지는 §16·§17.
  - 17-12-login.md:11(`login --provider claude|xai` 출력), 17-14-accounts.md(`logout --account`, 추가 순서), 17-15-model-chain.md:47(시작 검사) → §10/§15.
  - 17-18-telegram-handoff.md:13(`parent.stopped_at`·`stop_reason`) → §15. 알림은 §17.
  - 17-20-console-fixes.md:16(status MAESTRO 거르기) → §10. 17-20 사용량 예약 Goal 제외 → §10 usage 한 줄(+§5).
  - 17-23-display-numbers.md(표기 `G-n`·`T-n`, status `NO` 열, 번호 인자 해석, Goal JSON summary·제목 40 rune) → §10.
  - 17-26-console-cleanup.md:15(엔진 메뉴 `다시 확인` 의미만) → §15. 화면은 §16.
  - 17-47-cross-goal-deps.md(`goal add` missing_dependency exit 2, status `waits …`, `<goal>/<task>` 표기) → §10. 나머지 §4.
  - 17-06-output-reference.md:14–16(`events compact`) → §10.
  - 17-09-release.md:9(시작 INFO `upstream: …; hosting: on|off`, gh 환경변수) → §15(시작 검사). 나머지 §9/§11/§5 또는 삭제.
  - 04-execution.md:120(자기 wake 예약)·126–128(reset 재기동) → §15 쪽 문장. ch-execution 소유 파일.
  - 11-config.md:46(다시 읽기) → §15로 본문, §11엔 인용 한 줄.
  - 15-questions.md 전체(7줄): 3행 → §8(ch-provider-config), 6행 끝 → §0(ch-foundation), 나머지 이력.
  - docs/design: status-view.md §0·2-2·2-3(·2-4는 코드와 다름), run-control.md §4·§5(계약 0 CLI·냉기동 플래그), goal-order.md §2-2-3(`goal stop|start`), task-add.md §2-1·2·3·5·6, touches-update.md §0·§2-4, project-add.md §2-4(.gitignore 판정), p2-publish-events.md §1-2(`goal issue`), attempt-ledger.md §2-2·2-3(`retro attempts`), model-compare.md §2-4(`compare add`), retro.md §2(`retro metrics` 인용만), approved-run.md §2.2(`task approve`), p2-rebuild-main.md §1-4, rebuild-diverged.md §0, restart-visible.md(규칙 0, 인용만), design-during-rebuild.md(C, 규칙 0).
- 현행 규칙(docs/design에서 옮김):
  - status 엔진 줄 `엔진: 켜짐 · 바이너리 <12자>` + ` = main`/` · main보다 n commit 뒤, 빌드 대상 변경 있음|없음`/` · main의 조상이 아님`, 꺼짐 `엔진: 꺼짐 · 마지막 바이너리 <12자>`; 재빌드·재시작을 단정하지 않는다(실패 head를 다시 빌드하지 않으므로 사실만) — status-view §0·2-3 (cmd/theora/state.go:87-168)
  - status 표: 숨긴 Goal `숨긴 Goal: done n · closed m (--all)`, 0개면 `진행 중인 Goal 없음`, BLOCKED_REASON 공백 정리·80 rune(79+`…`)·빈 값 `-`, MERGED_COMMIT 12자 — status-view §2-2 (output.go:93,127,340-352)
  - `goal stop|start <goal>`: 출력 `G-<seq> <goal> stopped|started`, 같은 상태면 exit 0, `ErrGoalUnknown`·`ErrGoalFinished` exit 2; 계약 1 일반 Goal은 `/execution` goal 범위 — goal-order §2-2-3 (cmd/theora/goal_stop.go:13-44)
  - 계약 0 `controlRun`: start→running(종료 중·until이면 취소), until→until+target, stop→draining, halt→stopped+halt 파일; CLI `start [<t>]`·`stop [--now]` 대응 — run-control §5 (cmd/theora/run_control.go:22-64,93-130)
  - 계약 0 부모는 첫 자식 전 한 번만 행을 씀(없음 stopped, `--start` running, `--until` until, 둘 다/검증 실패 exit 2, `runtime/halt` 삭제), 부모 안 자식 재기동은 다시 쓰지 않음 — run-control §4 (parent.go:122, run_control.go:176)
  - goal update 거부 Rule: `task_deleted`·`review_started`·`deps_changed`·`cycle`·`missing_dependency`, DB 불변 — task-add §2-1~3 (core/store/goal_update.go:182,191,317,332,357)
  - goal-review 재계산은 파일의 goal-review touches·allowed를 무시하고 다른 Task 최종 값으로 `GoalReviewPaths`; done이면 안 함; 새 Task가 더해질 때만 — task-add §2-5, touches-update §2-4 (goal_update.go:184-193,215-239)
  - 새 Task는 파일 순서대로 `T-<n>`; `Updated n items`에 새 Task 수 포함 — task-add §2-6 (goal_update.go:195-196)
  - touches 변경은 running Task를 멈추지 않으며 진행 중 attempt는 시작 때 touches로 packet을 만든다 — touches-update §0 (core/engine/stages.go:555-565)
  - `project add`의 `.gitignore` 일치: 줄 끝 CR·끝 ASCII 공백만 떼고 `.theora/`·`/.theora/`와 같을 때(앞 공백·escape된 끝 공백은 불일치) — project-add §2-4 (cmd/theora/project.go:189-200)
  - `goal issue <goal>`: 있으면 번호 출력, 없으면 생성 뒤 `SetGoalIssueIfMissing`(0일 때만), 실패면 만든 issue 닫기, 성공 시 wake — p2-publish-events §1-2 (cmd/theora/goal_issue.go:182-215)
  - `goal add`: hosting off면 시도·경고 없이 Issue 0, on에서 5회 실패면 "나중에 `theora goal issue`" 경고 뒤 등록 — project-add §4-3 (goal_issue.go:39-51,80-117)
  - `retro attempts [--since] [--json]` 인자·표 열·빈 결과 `해당 기간 attempt 없음`, 행 정의(실행 단위·outcome·finished·models·토큰·시간·Task 특징) — attempt-ledger §2-2·2-3 (cmd/theora/retro.go:83-115, core/store/attempt_ledger.go)
  - `compare add <plan.json>` 검증(id·arm 형식, tasks 조건, `compare needs max_parallel_tasks >= <n>`), base 선택, Task 생성 규칙, 출력 `G-<seq> theora-compare-<id>: <n>쌍 <m>Task 등록`, issue 없음·wake — model-compare §2-4 (cmd/theora/compare.go:88-265)
  - 자동 재빌드는 `go build -buildvcs=false`, 빌드 전 `<binary>.revision` 삭제, 성공 때 두 줄(head 40자, `<크기> <mtime UnixNano>`), 쓰기 실패 = 빌드 실패; `BinaryRevision`은 stat 일치 때만 첫 줄, 아니면 VCS 표시 — p2-rebuild-main §1-4 (core/engine/rebuild.go:40-92,366,386)
  - 판정 head 조회 실패·빈 head면 판정 안 함; `rebuild skipped: head is not a descendant` WARN은 head마다 한 번, 빌드 시작 때 기록 비움 — rebuild-diverged §0 (rebuild.go:242-270,286)

- 고칠 어긋남:
  - 10-cli.md:20 "끝에 RELEASE·MAESTRO 절 (§17.9·§17.5)" → "끝에 MAESTRO 절" (cmd/theora/output.go:156; RELEASE 코드 없음)
  - 10-cli.md:51 `RELEASE` 절 문장 → 삭제 (같은 근거)
  - 10-cli.md:38 "`project.release_branch`가 있으면 … `gh auth status` … exit 2 (§17.9)" → "통합 브랜치에 upstream이 있고 `gh auth status`가 0이면 hosting on(issue 사본), 아니면 off로 시작하며 INFO `upstream: <remote>|none; hosting: on|off`를 남긴다. `project.release_branch`는 설정 오류다." (cmd/theora/run.go:48-86, core/config/config.go:167-168)
  - 10-cli.md:67 "착륙한 Goal(`landed_commit`이 비어 있지 않음)의 goal update는 거부" → "완료된 Goal(모든 Task가 done 또는 `closed:`)의 goal update는 `goal_completed`로 거부" (core/store/goal_land.go:12-30)
  - 10-cli.md:39 ".gitignore 공백을 뗀 줄은 유지" → 위 project-add §2-4 문장 (project.go:189-200)
  - 10-cli.md:7–36 명령 표에 `theora task grant <goal>/<task> <reason>` 없음 → 행 추가 "line·예산 blocked Task에 사람의 예산 승인을 기록(`store.GrantBudget`, by human)" (cmd/theora/main.go:126,150; tasks.go:190)
  - 10-cli.md:34 `theora gate` → `theora gate [--all]` (main.go flagAllowed `gate: all`; cmd/theora/gate.go:40; 의미는 §6)
  - 10-cli.md:51·17-20:16 status MAESTRO 거르기 → "기본은 done·closed Task를 빼고(`--all`이면 포함), blocked이고 닫히지 않은 Task의 escalate는 `TaskHandedOver`일 때만, `answer`는 늘 빼며, 상담 결정은 `consult:` 줄로 보인다" (output.go:170-240). status-view §2-4 "TaskHandedOver를 쓰지 않는다"도 코드와 다름
  - 10-cli.md:3·5·44·45 계약 0 문장 → "계약 0 DB는 새 부모의 첫 수동 냉기동에서 백업 뒤 계약 1로 바뀐다. 전환 전 DB(구 부모 아래 자식)에서만 `controlRun`·7471 wake·`/run/control`이 쓰인다" 한 소절로 축소 (cmd/theora/parent.go:104-110, execution_contract.go:22-24; 운영 DB `run_control.execution_contract=1` 확인). 계약 0 코드 제거는 후속 Goal
  - 10-cli.md:21·27·28·29·32·33·34 § 인용(§4.1·§16.7·§16.2·§16.1·§17.11-1·§16.6) → 새 장 번호
  - 17-05-maestro.md:13·75 "통합 브랜치에 core/** 변경 병합 / 통합 브랜치 head" → "판정 head(main의 goalHead: upstream이면 `<remote>/<branch>`, 아니면 `refs/theora/<branch>`)가 자식 revision과 다르고" (core/engine/rebuild.go:241-244, goal_branch.go:15-24)
  - 17-05-maestro.md:75·80 "`vcs.revision`이 없는 빌드(`-buildvcs=false`)는 재빌드가 꺼진다" → "재빌드는 `-buildvcs=false`로 빌드하고 revision은 옆 `.revision` 파일로 판정한다(stat 불일치면 VCS 표시, 둘 다 없으면 INFO 후 꺼짐)" (rebuild.go:40-92)
  - 17-05-maestro.md:83 run.state 키 목록 → "`writer_pid`, `binary_revision`, `auth_paused`, `push_failed`, `last_restart`, `touch_waits`, 선택 `rebuild`·`local_main_diverged`·`judge_unauthorized`, 부모의 `parent`" (core/engine/run_state.go:38-50)
  - 17-05-maestro.md:84 MAESTRO 절 (1) 제외 키 → `binary_revision`·`parent`·`rebuild`·`writer_pid`·null·빈 값 (cmd/theora/state.go:68)
  - 17-05-maestro.md:3 "`main` PR·리뷰·병합은 §17.9의 release가 한다" → "main 착륙은 엔진이 Task merge 단계에서 한다(§4)" (config.go:167-168; release 코드 없음)
  - 17-10-rebuild.md:14 교체 대기 작업 목록 → "Maestro·승인 명령 실행·Goal review·brief·설계자·retro·card sync" (rebuild.go:170,182)
  - 17-08-wake.md:11 `"tables":["tasks","runs"]` 예시 → "`tables`는 그 커밋이 바꾼 표 이름 목록(`projects`·`run.state`·`inbox.hidden`·`login`은 특수 이름)" (core/store/changes.go:20,26)
  - 17-08-wake.md:9 UI 측 "바이트를 받으면 SSE, 5초 polling은 60초 fallback" → 삭제(§16 SSE 단락이 정본; UI는 wake 접속 성립·끊김 때만 `run.state` 변경·`event: engine`, tick 바이트는 버림 — cmd/theora/console_events.go:197-211; 17-11:36도 같은 수정)
  - 17-46-live-settings.md:29·33 Settings 필드 → "`Settings{Roles, Retro, Limits, RunAllow}`; 빈 Briefer·Designer를 채우고 바뀐 묶음 `roles`·`limits`·`run_allow`·`retro`를 INFO `settings reloaded`로 남긴다; Limits에는 `tools.run_timeout`도 든다" (core/engine/settings.go:62-100, cmd/theora/settings_reload.go:59, run.go:374-384)
  - 17-18-telegram-handoff.md:13 "`parent.stopped_at`(RFC3339)" → "RFC3339Nano UTC" (cmd/theora/parent_stop_test.go:84)
  - 17-15-model-chain.md:47 "자격 파일이 없으면 시작하지 않는다 … 로 바꾼다" → "`theora run`은 implementer·reviewer·maestro·briefer·designer마다 목록의 provider 중 하나라도 client를 만들면 시작(`ErrAccountExhausted`도 통과), 빠진 provider는 INFO `role provider unavailable at start`" (cmd/theora/model_roles.go:72-110)
  - 17-23-display-numbers.md:10 "release fix Goal … 첫 Goal은 G-2" → "사람·Maestro `add_goal`은 `AddGoal`에서 번호, 예약 Goal 셋(briefer·designer·retro)은 open 뒤 `seq IS NULL` 채우기로 번호를 받아 사람의 첫 Goal은 G-4" (core/store/seq.go:95-120, store.go:56-57) — §10 표기 문단에 반영
  - 17-26-console-cleanup.md:15 엔진 메뉴에 `다시 확인` 누락 → §15에 "`다시 확인`(`POST /engine/reload`): 꺼져 있으면 409, 아니면 `runtime/reload`를 쓰고 wake; 엔진은 다음 Tick 처음에 upstream fetch(실패 WARN) 뒤 설정·main·재빌드·인증 확인" (cmd/theora/console_lifecycle.go:40, child_signals.go:104-106, scheduler.go:17)
  - README.md:96 "roles·limits·tools는 다음 run부터" → "roles·limits·tools(run_allow·run_timeout)·retro" (settings.go:91-94) — 링크와 함께 doc-switch Task가 고침
  - 후속(코드): status 엔진 줄이 로컬 `refs/heads/<branch>`와 비교하고 엔진 재빌드는 goalHead와 비교 — status를 goalHead로 (core/gitops/repo.go:245, cmd/theora/state.go) · `cmd/theora/run.go:27` 오류 문구 "theora init이 초안을 쓴다" · config.go:168,336 오류 문구 "Goal 착륙(p2-goal-branch)" · `core/engine/goal_review.go:162,273` worktree 이름 `release` · `engine.Deps.ReleaseBranch` 죽은 필드(types.go:156) · 계약 0 경로 제거(test-prune.md:27이 별도 설계로 미룸).

- 지울 이력 종류:
  - "관측 (2026-…)" 문단(17-08 L3, 17-10 L5 p2-release 로그, 17-05 L83·86 p2-second-evidence 괄호, 17-46 L3, 17-11 L5–17).
  - "사용자 결정 (2026-10-07/10/16)" 머리·날짜(10-cli:45, 17-11 L19–31 결정 1–12, 17-46 "(사용자 확인 2026-10-10)").
  - "Task (Goal …)"·완료 조건 테스트 목록·변경 허용 경로·예산·"바뀌는 문장"·"나중"·운영 확인(17-08 L17, 17-10 L31·33·35, 17-46 L46–62, 17-05 L88·90).
  - release·landing·RELEASE 절·`release_branch`·gh PR 서술(10-cli:20·38·51, 17-05:3, 17-09 거의 전부), 착륙 worker·통합 브랜치 용어.
  - 계약 0 전환 경위 문장(10-cli:3·44·45 "구 부모 … 유지", 17-10 L27 "운영 부모 재시작 … 아직 수행하지 않았다").
  - 삭제 기록 "`task.lock`은 쓰지 않는다 (삭제)"(10-cli:48), "`init` 명령·별칭은 없다" 같은 부정 서술(41).
  - 메타 문장 "§16.7-4의 문장은 이 절로 대체", "engine-wake Task가 …", "차후: Telegram"(17-08 L7·9·15).
  - 15-questions의 legacy-core 관측·Phase 범위 밖·§17 순서 문장.

### 4.8 ch-console

새 파일 `docs/core/design/16-console.md`(§16 콘솔, `16-phase2-first.md` 대체). 근거 조사: D1(16-phase2-first·UI 문서), D2-part-00(17-03·17-08·17-10), D2-part-11(17-11), D2-part-12(17-13~17-15·17-18), D2-part-19(17-19~17-24), D3(17-25~17-44), D4(docs/design 콘솔 B·C), D5(인용). 기준 main de925113.

제안 소절(§16 안; §16.6 번호 충돌 주의 — 아래 테스트·인용 참고):
- 16.1 지위·부속 정본(모양 = `docs/core/ui-design-standard.md`, 동작 = `docs/core/uiux-principles.md`, 데이터·API·실행 계약 = DESIGN) / 16.2 UI 서버·요청 경계 / 16.3 화면 갱신(SSE·변경 허브) / 16.4 공통 틀(사이드바·툴바·엔진 메뉴·토스트·탐색) / 16.5 Task 보드·그래프 / 16.6 상세(로그·개요·Goal 탭·입력) / 16.7 실행 제어 화면(계약 1, 계약 0 소절) / 16.8 완료·프로젝트·사용량·비교 / 16.9 설정(계정·Role·예산·알림·Jev) / 16.10 사용현황 패널 / 16.11 HTTP 경로·응답 필드 표.
- 시각 수치(토큰·치수·컴포넌트)는 옮기지 않고 ui-design-standard를 가리킨다(17-24-1 폐기, D2-19·D4).

- 원본:
  - docs/core/design/16-phase2-first.md §16.1(L5–L19, UI 서버·텍스트 경로·SSE). 나머지 §16.2→§8/§10, §16.3·§16.4→§8, §16.5 이력, §16.6→§6, §16.7→§4/§9/§10/§14는 다른 장이 먼저 가져간다.
  - 17-11-console.md §17.11-2(L50–L94 화면), §17.11-3 화면부(L147–L149 사용현황 패널, L141 UI 모델 조회), §17.11-5(L184–L248 HTTP 경로·필드), §17.11-6(L250–L254 설정 저장의 화면 쪽), §17.11-1 중 L36–L39(변경 허브·SSE), L0 L3(정본 문장). (§0·§4·§5·§8·§11·§13·§15·§17·§18 몫은 각 장.)
  - 17-03-ui-write.md L14–L30 중 폼 POST 형식·Origin·`/execution` 경계(→§16.2/§16.11).
  - 17-08-wake.md L9–L11 중 변경 허브 `tables` 문장(→§16.3; 나머지는 §15).
  - 17-13-briefing.md 중 §16 한 줄(사용량 역할별 `brief`, 예약 Goal 숨김).
  - 17-14-accounts.md L54–L63 콘솔(`/api/settings` accounts·login_error, `/api/quotas` 행, `/provider/*`, Provider 계정 표, 사용현황).
  - 17-15-model-chain.md L61–L63 콘솔(로그 model 표기, 모델별 탭, `roles_inherited`, 배지, Role 행).
  - 17-18-telegram-handoff.md 중 받은편지함 표시 한 줄(§17과 공유).
  - 17-19-followup.md 콘솔(`/api/log` open·순서, `run-open`, 소진 배지).
  - 17-20-console-fixes.md 콘솔(완료 행 클릭, `/task/<goal>/<task>` 주소, `/usage` Accept, 토큰 만료 title, 상속 문구).
  - 17-21-release-progress.md L3 대체 문장 하나(Goal 행 issue 링크·`issue-close` 경고).
  - 17-23-display-numbers.md 표기 `G-n`·`T-n | 제목`, API `seq`·`summary`·`related`.
  - 17-24-console-layout.md 17.24-2~4(L18–L48 기능·배치만).
  - 17-25-console-defects.md, 17-26-console-cleanup.md, 17-29-tool-log.md, 17-31-settings-select.md(화면·저장 큐), 17-32-conflict-round.md 콘솔 한 줄(`(round로 이어감)`), 17-33-log-model.md, 17-34-role-picker.md(Role 카드), 17-37-account-limits.md, 17-38-merge-log.md, 17-39-credits.md 17.39-5 화면(`건너뜀`·`크레딧` 칩, 크레딧 토글), 17-40-account-profile.md 상세 칸, 17-42-judge-key.md 카드, 17-44-judge-switch.md 토글.
  - docs/design(done Goal): board-graph §2·3·4·5, graph-compact §0·2·3·4, graph-edge-routing §2, board-filter-bar §0~2, toggle-in-place §0·2, done-goal-fold §0~2, compare-console §2-2·2-3, console-toast §0, console-regroup §0·2, console-project-board §2·4, goal-waits-view §2-4, until-icon §2, console-detail-tabs §2·3, console-nav-fast §2·3·4, usage-panel-compact, restart-visible §0, goal-review-running 결정 1·3, claude-api-key §2(claude-key-account), task-execution-parallel §4·§5 머리, run-control 6절, goal-order §2-2-4, inbox-dismiss §2(카드 × 화면 한 줄).
  - 부속 정본 docs/core/ui-design-standard.md(402줄), docs/core/uiux-principles.md(240줄): 유지, §16이 가리킨다.

- 현행 규칙(docs/design에서 옮김; DESIGN에 없는 것만):
  - 보드 보기 `상태별·Goal별·그래프`, 기본 상태별, localStorage `boardView`(`status|goals|graph`), 읽기 실패·모르는 값 → `status` — board-graph §2 (console.js:6,276,2218)
  - Goal별: 열린 Goal 묶음은 `goals` 순서로 펼침, done·closed Goal은 `끝난 Goal n개` 한 줄(접힘) 안에 Goal별 접힌 묶음, 접힘은 `state.goalFolds` 메모리만, 검색어 있으면 일치 없는 묶음 숨김 — board-graph §4 (console.js:838,879-903; views.js:384)
  - Goal별·그래프 DOM 교체는 직전 생성 HTML 문자열과 비교한다(살아 있는 innerHTML은 `selected` class로 늘 달라 보이므로) — board-graph §4·5 (console.js:879,906-909,921,938)
  - `depth` 계산의 순환은 구성원을 0으로 두고 끝낸다(멈추지 않음) — board-graph §3 (console_snapshot.go:189-191)
  - 브라우저는 `/static/elk.bundled.js`·`/static/elk-license.txt`만 읽고 CDN에 접속하지 않는다. ELK 전역이 없으면 실패 표시, 수제 배치 fallback 없음 — graph-compact §2 (index.html:8; console_api.go:57,104-106; graph.js:57; console.js:946)
  - 그래프 카드 200×96, 입·출력 각 좌우 중앙 한 점, 화살촉은 목적지 바깥 3px — graph-compact §0(값은 graph-nodes 갱신분) (graph.js:5,48,77; console.css:550)
  - ELK 옵션 `layered/RIGHT/ORTHOGONAL, nodeNode 24, betweenLayers 48, edgeEdge 10, padding 16/32, randomSeed 1`, `portConstraints=FIXED_POS`(출력 EAST·입력 WEST 중앙) — graph-compact §2 (graph.js:17-25)
  - 공선 선분 공유 시 한 번 재계산(목적지 둘 이상인 source만 전용 입력 port), topology당 최대 두 번 — graph-compact §2 (graph.js:8-19,56-61)
  - 결과 검사(우중앙→좌중앙, 마지막 가로 선분 >3px, 직각, 카드 관통·무관 선 겹침 없음) 실패면 `fail` — graph-compact §2 (graph.js:43-55; console.js:946)
  - 배치 입력은 출처 포함 Task key·seq 순, 상태·제목·검색 제외; 캐시는 (프로젝트/Goal)별 topology → 좌표 Promise, 빠진 Goal 항목 삭제, 그래프를 떠나면 전부 삭제 — graph-compact §2·3 (graph.js:62-71; console.js:205,934)
  - 노드 강조: 선택 노드에 닿은 선(나가는·들어오는 선 모두)을 `graph-overlay` 층에 accent·SVG별 marker로 복사해 그림, `aria-pressed`, 같은 노드·Esc·빈 곳·노드 소멸 때 해제 — graph-compact §4 (console.js:948-970,2223-2241; console.css:544-549)
  - 모든 그래프 선은 `--line-strong` 1px(done 선 색 없음), cross·wait는 점선 — graph-edge-routing §2 갱신분 (console.css:540-548)
  - 누르면 상태가 바뀌는 버튼은 같은 자리에 남는다. 사용현황 목록은 요약 위 뜬 층(`bottom:calc(100% + 6px)`), 보드 보기를 바꿔도 검색란 유지 — toggle-in-place §0 (console.css:120; console.js:221)
  - 그래프 검색: 서버 선필터 행에서 일치 Task가 있는 Goal만 그림, 일치 카드 `match`(`--accent-soft` 배경), 빈 결과 `일치하는 Task가 없습니다.`/`열린 Goal이 없습니다.` — toggle-in-place §0·2 갱신분 (views.js:389-413,434; console_project_data.go:150-163)
  - 토스트 둘: 오류(`role=alert`, ×·key 닫기까지), 안내(`role=status`, 5초, hover·focus 동안 멈춤), `stay`는 자동 닫힘 없음, 성공 확인 토스트 없음 — console-toast §0 (console.js:492-524)
  - 토스트 동일 판정: key 있으면 key로만 교체·닫기, key 없는 오류는 같은 글 하나만 두고 맨 아래로 — console-toast §0 (console.js:501-503)
  - 토스트 key별 닫힘: `engine`·`partial`(× 없음)·`login`·`refresh`·`rebuild`·`engine-restart`·`ui` — console-toast §0 (console.js:164-165,515,620,1030,1448-1449,2130,2144)
  - 로그인 진행 중 `계정 추가` 재클릭은 `login` 토스트가 없을 때만 key 없는 안내 `로그인이 진행 중이다` — console-toast §0 (console.js:2120)
  - `fail()`은 오류 토스트와 함께 `#area-error` 글자를 남긴다(`refresh`·`partial`·`quota`·`login` 제외, 중복 생략) — 코드만 (console.js:526-534)
  - `#toasts`는 오른쪽 아래(가장자리 16px, 폭 `min(360px,100vw−32px)`) — 코드만 (console.css:170,183)
  - 받은편지함 카드마다 ×(`알림 지우기`), 머리 `알림` + `모두 읽음`(보이는 key 전부), 카드 글 왼쪽 정렬, snapshot `inbox[].key` — inbox-dismiss §2 (console.js:741-742,2153-2154)
  - Goal 헤더·그래프 lane 뒤 `waits_for` 칩 `선행 G-n`·`파일 대기 G-n`, `refLabel`(같은 Goal `T-n`, 다른 Goal `G-n T-n`, 못 찾으면 id), pending 힌트는 직접 선행만, ready+waits는 `파일 대기: ` — goal-waits-view §2-4 (views.js:342,354-356,372,381)
  - 그래프 `waits`는 막는→기다리는 Task `graph-edge wait` 점선(화살촉 없음, title `파일 겹침`), 열은 `before` — goal-waits-view §2-4 (views.js:393,425; console.js:929)
  - 상세 탭 `로그·개요·Goal`(키 log·task·goal), localStorage `detailTab`, 원본·복사는 로그 탭만, Goal 탭은 열 때 `/api/goal/<goal>` 한 번(체크리스트·design Markdown·`Goal 닫기`) — console-detail-tabs §2 (index.html:65; console.js:456-466,1480)
  - 개요 탭 육하원칙 표(왜·무엇을·어떻게·누가·언제·어디서, brief 없으면 summary/title/`spec 원문 참고`), spec은 접힌 `<details>`, 그 아래 run 표 — console-detail-tabs §2 (views.js:571-577)
  - `V.md`는 전체 `esc` 뒤 지원 문법만 태그로(링크 http·https·상대만), 원시 HTML 렌더 없음 — console-detail-tabs §3 (views.js:7-10)
  - 같은 origin 링크는 첫 snapshot 뒤에만 가로채 `navigate`(pushState→applyRoute→view, 재조회 없음), 수정키·가운데 버튼·target·download는 브라우저, 이동은 `state.serial`을 올려 늦은 응답을 버림 — console-nav-fast §2 (console.js:183-250,2193)
  - `/task/<goal>/<task>`면 보드 뒤 그 Task를 엶; 설정 진입 때만 `/api/settings`, 설정을 떠날 때 자동 저장 flush 뒤 이동·drag 중 이동 없음, 사이드바는 다시 그리지 않음 — console-nav-fast §2 (console.js:225-250)
  - `refresh()`는 진행 중이면 "한 번 더"만 표시, `/api/snapshot` 동시 최대 1개 — console-nav-fast §3 (console.js:1404-1410)
  - `/api/settings`는 budget을 싣지 않고 `GET /api/settings/budget`은 예산 탭을 그릴 때만(저장소 스캔이라) — console-nav-fast §3 (console_api.go:57,88,144)
  - `loadLog`는 새 run section만 붙이고 기존 section은 옮기지 않으며 scrollTop을 지킨다(맨 아래면 따라감) — console-nav-fast §4 (console.js:1616-1626)
  - 콘솔 Task 행은 진행 중 run이 있고 running이거나 (ready이고 stage `goal_review`)이면 `running`·stage·round를 붙인다(DB 상태는 ready) — goal-review-running 결정 1 (console_snapshot.go:418-426)
  - `goal_review` 중 Task 상세에는 지시(tell)가 없다 — goal-review-running 결정 3 (console.js:1581)
  - `POST /provider/key {provider,key,workspace_id?}`: claude만, key 20–512 rune 공백 없음, `wrkspc_…`, `GET /v1/models?limit=1` 10초·리다이렉트 없음 확인, 200이면 0600 → `addAccount` → wake(엔진 꺼져도), 401·403→400 `키가 거부됐습니다…`, 그 밖 502, 키·업스트림 본문 미노출 — claude-api-key §2 (console_provider.go:87-138; console_key_error.go:13-31)
  - 계약 1 Task·Goal·프로젝트 명령은 응답의 출처 `snapshot`을 즉시 반영하고 재조회·1초 polling을 하지 않는다 — task-execution-parallel §5 머리 (execution.js:36-54)
  - 요청 중 잠금은 같은 대상에만, 같은 출처 다른 조작은 최근 generation으로, 늦은 응답은 반영한 행 version을 되돌리지 않음 — task-execution-parallel §5 머리 (execution.js:3-17,27,44-47)
  - Goal·프로젝트 시작/종료는 토글 하나로 합치지 않는다(부분 종료 뒤 전체 시작을 다시 넣어야 하므로) — task-execution-parallel §4
  - 검색으로 행이 숨어도 프로젝트 전체 시작·종료 범위는 서버가 정한 프로젝트 전체 — task-execution-parallel §4 (execution.js:36)
  - 계약 0 상단 버튼(꺼짐·stopped `시작`, running `종료`·`긴급종료`, until `시작`·`종료`·`긴급종료`, draining `시작`·`긴급종료`), 긴급종료는 600ms 길게 누르기(click·확인 창 없음, `aria-label="긴급종료 (길게 누르기)"`), `#engine-actions`는 HTML이 바뀔 때만 — run-control 6절 (console.js:652-666,697-707)
  - 계약 0 엔진 칸 맨 오른쪽은 토글 칸(`종료`/`전체 시작`, 대기 중 `종료 중…`/`시작 중…`, `.run-toggle` 최소 78px) — toggle-in-place §2 (console.js:661-665,690-696; console.css:384)
  - 계약 0 여기까지 버튼 이름·title 3종(`여기까지 실행`/`여기까지로 변경`/`여기까지만 실행`), 늘 `until <행>`, label 글자 버튼, hover 미리보기 `--bg-hover`, 줄 행 `aria-pressed`, `heldRun` 힌트 `멈춤 · 시작하면 이어 감`, Goal 상세 `이 Goal까지 실행` — until-icon §2 + run-control 6절 (views.js:291-309,350,562; console.js:590-598)
  - 계약 0 Goal 종료 화면: Goal 머리 `종료`/`시작` 버튼(접기 밖), `종료됨` 칩, 안내 `Goal 종료됨 · Goal을 시작하면 진행`, snapshot `control.scope`는 엔진 `live`와 같은 정의(저장 status로 계산) — goal-order §2-2-4 (views.js:349,377,442)
  - 비교 보고서 요약 모수·`rule`·쌍 표 칸 규칙(n·passed·r1_passed·비율·평균, n 0이면 null/`–`, 첫 arm 대비 gap·ratio) — compare-console §2-3 (compare_projection.go:102-156; console_compare_report.go)

- 고칠 어긋남:
  - 16-phase2-first.md:13·17-11-console.md:52·225 정적 자원 다섯 → "`/static/`은 console.css·console.js·views.js·design.js·graph.js·table.js·execution.js·elk.bundled.js·elk-license.txt, 그 밖 404" (console_api.go:57,101-108)
  - 16-phase2-first.md:7 "착륙 단계·landing 배지·release 칩 없음" 부정문 → "Goal 행은 issue 링크와 Task 진행, 모든 Task done이면 done" (views.js:524)
  - 17-11:52·:87 설정 탭 셋 → "`Provider 계정 / Role·모델 / 병렬 수·코드 예산 / 알림`(`/settings/accounts|roles|budget|notify`)" (console_api.go:88; views.js:727-728)
  - 17-11:202 Sec-Fetch-Site 대상 하나 → "`/api/settings`·`/api/settings/models`·`/api/settings/budget`·`/api/design/stream/*`·`/api/design/attachment/*`는 Sec-Fetch-Site가 있으면 same-origin·none(아니면 403)" (console_api.go:143-146)
  - 17-11:202·17-03-ui-write.md:16 form 경로 넷 → "form POST는 `/task/answer`·`/task/retry`·`/task/tell`·`/task/grant`·`/goal/close` 다섯, 나머지 콘솔 쓰기는 JSON" (ui.go:119; console_write.go:60)
  - 17-11:204–248 경로 표 누락 → POST `/engine/reload`·`/settings/limits`·`/settings/retro`·`/retro/run`·`/provider/key`·`/provider/credits`·`/judge/key`·`/judge/delete`·`/judge/enabled`·`/inbox/dismiss`·`/task/grant`, GET `/api/settings/budget`·`/settings/budget`·`/api/design/attachment/<…>` 행 추가 (console_write.go:60,142-170; console_api.go:57,88)
  - 17-11:36 "바이트를 받거나 접속하면 바뀜" → "UI는 wake 접속 성립·끊김 때만 그 출처 `run.state` 변경과 `event: engine`을 낸다. tick 바이트는 버린다" (console_events.go:197-211) [G-200]
  - 17-11:135 "엔진 tick 끝 `\n`으로 SSE changed" → "`MergeQuota` 커밋은 변경 허브로 SSE `changed`가 되고 엔진에는 wake" (main.go:37-38; change_hub.go:33-43) [G-200]
  - 17-08-wake.md:11·17-11:37 `tables` 예시 불일치 → "`tables`는 그 커밋이 바꾼 표 이름 목록(`projects`·`run.state`·`inbox.hidden`·`login`은 특수 이름)" (core/store/changes.go:20,26)
  - 17-11:37 끝 "60초 fallback 제거는 browser-board에서" → 삭제, 현행은 SSE 끊긴 동안 60초 polling (console.js:2277) [G-200]
  - 17-11:141 "UI가 provider에 보내는 유일한 요청은 `/api/settings`의 후보(`Client.ModelIDs`)" → "UI의 provider 요청은 `/api/settings/models` 후보 조회(`Catalog`·`ListedModels`, NoRefresh)와 API 키 확인뿐, 한도 조회·refresh 없음" (console_api.go:190; codex/catalog.go:83; console_provider.go:107)
  - 17-11:54 카운터 `Blocked·Running·Ready·Pending`·'로컬 사용자' → "카운터 `대기·준비·실행 중·막힘·완료 n`, 사이드바 아래 접기 버튼과 사용현황" (index.html:28-41; console.js:639-641) [G-193]
  - 17-11:72·:74 상세 탭 둘·개요의 `Goal 닫기` → "탭 `로그·개요·Goal`, `Goal 닫기`(사유)는 Goal 탭, 외부 출처엔 없음" (index.html:66; console.js:1480)
  - 17-11:71·:81·17-24-console-layout.md:30·:35·:36 열·두 줄 ID → "상태별 `ID/제목/Goal/진행/동작`, Goal별 `ID/제목/상태/동작`, 완료 `Goal/ID/제목/시도/Commit/완료`, 한 줄 행; 폭은 table.js(ID 80/64, Goal 240/120, 진행 240/140, 상태 220/140, 시도 80/64, Commit 140/96, 완료 115/90, 동작 128/128, 제목만 가변 최소 200)" (table.js:2-10) [G-193]
  - 17-11:85·17-14:62·17-24:43 사용량 계정별 탭 → 삭제, "사용량 보기는 Goal별·역할별·모델별, 계정별은 설정 Provider 계정 표" (console.js:1006; console_api.go:403-419)
  - 17-11:206 snapshot 필드 누락 → `execution`, `engine.stopped_at`·`stop_reason`·`touch_waits`, inbox `seq`·`task_title`·`run`·`limit_seq`·`key` 추가 (console_snapshot.go:23-33,337-348,526-536)
  - 17-11:222 `/api/settings` 필드 누락 → `limits{max_parallel_tasks}`·`credits`·`judge{key,enabled,url}`·`retro` 추가 (console_settings.go:84; console_retro.go:72-110)
  - 17-11:226 "`{revision, roles}` 네 역할 비어 있지 않은 배열" → "implementer·reviewer·maestro·briefer·designer는 배열 필수, curator·retro는 선택(빈 배열 = 끄기, 키 삭제)" (console_roles.go:59-82)
  - 17-11:40 "종료는 대상 상세를 1초마다 최대 30초 읽어 확인" → 삭제(계약 1 polling 없음, 응답 snapshot 반영) (execution.js:36-54)
  - 17-11:73·17-19-followup.md:27 "section을 끝으로 옮김" → "새 section만 붙이고 기존은 두며 scrollTop 유지" (console.js:1616-1626) [G-200]
  - 17-11:68·17-24:28 "직접 출력 강조", "180×52", done 선 녹색 → 위 graph-compact·graph-edge-routing 현행 문장 (console.js:959; graph.js:5; console.css:540,548)
  - 17-11:69·17-24:20–23 위쪽 막대 + 도구 줄 sticky 32px → "하나의 툴바 `header#filters`: 왼쪽 제목·프로젝트·보기·검색(넘치면 `search-folded`), 오른쪽 카운터·요약·실행 제어·엔진 동작·`⋯`·테마·엔진 메뉴·종" (index.html:32-55; console.js:339-358) [G-193]
  - 17-24:20–21 사이드바 240/56·로고 옆 접기·1100px → "220px(접으면 48px), 접기 버튼 아래쪽, 1024px 미만 접기 숨김, 689px 미만 아래 탭 막대(`Task 보드·완료·설계·프로젝트·⋯`)" (console.css:97,376,788-789; index.html:29,70-73)
  - 17-24:16 패널 48%·최소 520px → "상세 패널 기본 50%·최소 420px, 경계 끌어 폭 변경(`--panel-width`)" (console.css:249; index.html:56,59)
  - 17-24:30 그룹 `Blocked→Running→Ready→Pending` → "대기→준비→실행 중→막힘(+일시정지), 빈 그룹 숨김" (console.js:784-786)
  - 17-24:32·17-19:27 열린 run `var(--select)`/accent 막대 → "열린 run 머리줄 `--bg-sub`·굵기 500, 원본은 탭 줄 `.tab-tools`의 아이콘 토글 `#raw`(aria-pressed)와 `#log-copy`, 로그 탭에서만" (console.css:326; index.html:65; console.js:462)
  - 17-24:40 프로젝트 release 카드·release 브랜치 → "패널 탭 `목표/개요`, 개요는 경로·병합 브랜치·설정 파일, 표 열 `프로젝트/경로/진행/실행/대기/상세`" (views.js:505-520)
  - 17-24:44 설정 머리 `저장` 버튼·"다음 시작 때 적용" → "항목별 자동 저장·저장 상태 표시, 머리 저장 없음, Role 변경은 다음 run부터" (views.js:720-730)
  - 17-24:24 받은편지함 종류(🚀 release) → "질문·막힘·Maestro 결정·명령 승인·구조 검토·자가개선·엔진 정지·계정·전송 실패" (console.js:723; console_inbox.go:208) [§17과 공유]
  - 17-24:46 `↑↓`·`+ 모델 추가` → Role 행 문장(아래 17-15:63) (views.js:598-629)
  - 17-14-accounts.md:62 계정마다 한도 카드 → "사이드바 사용현황은 카드 하나(`#quota-card`·`<details id=quota-menu>`), 펼친 목록에 계정마다 한 행, 접힘은 고른 provider의 사용 중 계정" (console.js:744-756)
  - 17-15-model-chain.md:62 "네 번째 탭 모델별" → "세 번째 탭 `모델별`은 `model_usage` 요약 표(trigger가 `model_response`·`provider_tried` Tried별 누적)를 `store.ModelUsage`로" (console.js:1006; store/model_usage.go:23-52)
  - 17-15:63 `↑`·`↓`·`삭제`·고급 → "행마다 fast 토글·모델 메뉴·effort 막대·상태 배지, 순서는 드래그나 메뉴 `위로`·`아래로`, 삭제는 메뉴(하나면 없음), 고른 모델의 창 크기를 모르거나 양수 `context_tokens`가 있으면 `컨텍스트 창 (토큰)` 칸을 보이고, 편집 중인 칸은 포커스를 잃을 때까지 남긴다" (views.js:598-607,623-624, console.js:1250)
  - 17-13-briefing.md:7 "네 번째 카드 Briefer" → "'보고자' 카드(설명 'Telegram 브리핑'), 오른쪽 열 검토자 다음" (views.js:191,627,630)
  - 17-20-console-fixes.md:22 상세 주소 → "`/task/<goal>/<task>?source=…&from=tasks|done&<목록 query>`, 닫으면 목록 주소로" (console.js:29-33,452,1554)
  - 17-20:14 release 받은편지함 행 → 삭제 (console.js:723 라벨은 죽은 코드 follow-up)
  - 17-25-console-defects.md:9 stamp → "`stamp(at)` = `YYYY-MM-DD HH:MM KST`(UTC+9 고정), `clock(at)` = 지역 `HH:MM:SS`" (views.js:247,251-255)
  - 17-25:14·:15·17-29:147 `engine.BriefEventSummary` → `briefer.EventSummary` (core/briefer/log.go)
  - 17-25:26 datalist → "Role 탭은 그린 뒤 `/api/settings/models`를 한 번 받아 `.model-menu`와 사용 모델 패널만 다시 채움"
  - 17-25:32·17-37 Provider 표 폭 → "`table-layout:fixed`, 계정 20%·상세 22%·동작 150px, `.provider-scroll` 최소 880px" (console.css:397-400)
  - 17-25:37–38 한도 목록 머리 버튼·`한도 새로고침` → "사용현황 메뉴를 열 때 한 번 조회, 머리는 `사용현황 · <프로젝트>`+상태(`엔진 정지`·`조회 중…`·오류)" (console.js:744-766)
  - 17-25:40 리셋 절대 시각 → "`resetText` = 남은 시간, 지났으면 `리셋 지남`, 절대 시각은 `<time>` 툴팁" (views.js:258-262,502)
  - 17-25:55 compose → "textarea rows=3, 버튼 `답변`·`지시`·`예산 승인`(`budget_exhausted: `·`line_budget: `일 때), `지시`는 running이고 stage≠goal_review, 읽기 전용 프로젝트엔 없음, 초안 복원" (console.js:1562-1588)
  - 17-26-console-cleanup.md:15 엔진 메뉴 `다시 확인` 누락·:16 토스트 "헤더 아래 오른쪽" → "켜짐: `다시 확인`·`UI 재시작`·구분선·`엔진 끄기`, 꺼짐: `엔진 켜기`·`UI 재시작`; 토스트 오른쪽 아래" (console.js:676-680; console.css:170)
  - 17-26:25 열 간격 → "두 열 행 간격 16px, 열 안 카드 간격 0" (console.css:337,448)
  - 17-11:92·17-31:18 토스트 4초 → 5초, hover·focus 동안 멈춤 (console.js:492)
  - 17-11:89·17-31:44 자동 저장 300ms → "종류와 상관없이 마지막 유효 변경 뒤 공용 500ms 타이머가 끝나면 직렬 큐 하나(roles·models·limits·retro·judge·`credits:<계정>`)를 차례로 보낸다(한 종류를 바꾸면 다른 종류의 대기 저장도 뒤로 밀린다), 표시 `저장 대기→저장 중→저장됨`, 400은 항목 문구+`다시 시도`, 409는 info 토스트" (console.js:1847-1869,1886-1953)
  - 17-31:42·:51·:58·17-34:187 babysitter 카드·끄기 → "카드 일곱, `끄기`는 Curator·Retro만, 둘이 낮은 열에 붙음" (views.js:590,630-634)
  - 17-29:155 펼친 본문 → "`.event-detail`에 seq마다 `.source-box`(최대 240px, `원문 복사`), 짝은 `── 결과 ──`·`── 모델 응답 ──` 구분 뒤, 잘리면 `원문이 N자에서 잘렸습니다`" (console.js:1767-1770; console.css:831-834)
  - 17-29:146 결과 칸 → "`.event-end` 안 `.event-result[data-tone]`, ok `--add-text`, error `--danger-text`" (console.css:308,320-322)
  - 17-33:156–158 색 토큰(`--warn-bg`) → "칩 `--log-read/edit/cmd/submit` 배경·`--text-sub` 글자, diff `--del-text/--add-text`, 줄 `--bg-sub`" (console.css:303-319) [G-193]
  - 17-33:138 run 머리 → "역할·`.run-model`(· model · effort, accent 아님)·부가·round span" (console.js:1657-1664)
  - 17-33:145 `모델 응답 대기…` → `다음 이벤트 대기 중`(spinner) (console.js:1547)
  - 17-33:139 전환 `이전 → 새` → `이전 · 새` (console.js:1692)
  - 17-34:188 fast 토글 → "`aria-label="빠른 모드"`, title `fast mode` / codex 아니면 `fast는 Codex만`(disabled)" (views.js)
  - 17-37:170 aria 문구 → `aria-roledescription="드래그로 순서 변경 · Alt+위/아래"` (views.js:644)
  - 17-38:184 gate 머리 → "`병합 tree gate · run N [status]` + 대상·진행 표시" (console_log.go:87)
  - 17-39-credits.md:53 크레딧 체크박스 → "구독 계정 행 토글 버튼 `한도 뒤 크레딧`(aria-pressed), 자동 저장 큐로 `POST /provider/credits {account,allow}`" (views.js:644; console.js:1957-1963)
  - 17-40-account-profile.md:13 상세 칸 → "상세 칸 `플랜 <plan>`, `구독 만료 <상대 시각>`(툴팁 절대), 크레딧만; account id·토큰 만료는 계정 칸 title" (views.js:644-650)
  - 17-42-judge-key.md:5 `확인` 버튼 → "`API 키` password 입력과 `취소`·`저장`(→`POST /judge/key`), `키 삭제`, 상태 `키 저장됨|없음 · TypeSafe 콘솔`" (views.js:665)
  - 17-44-judge-switch.md:14 체크박스 `사용` → "아이콘 토글 `data-judge-enabled aria-pressed`(`aria-label="Jev 사용"`)+`켜짐/꺼짐`, 자동 저장 큐로 `/judge/enabled`, 실패는 오류·`다시 시도`(되돌리지 않음)" (views.js:665; console.js:1957-1963)
  - 17-23-display-numbers.md:10 예약 Goal 번호 → 화면 쪽 문장만: "예약 Goal(`theora-briefer`·`theora-designer`·`theora-retro`)은 status·snapshot·done·Goal 목록에 나오지 않는다" (store/design_chats.go:14) — 번호 부여 문장은 §5(ch-storage-git)
  - console-toast 설계·restart-visible §0 "UI 재시작 409" → 수동 `POST /ui/restart`는 늘 받는다(17-11:48이 현행) (console_lifecycle.go:20-25)
  - 코드 follow-up(문서는 현재 코드대로 적고 후속 Goal로): 개요 탭 어디서 칸의 없는 `goal/<goal>` 브랜치(views.js:574); 계약 1 `executionHint` 파일 대기가 refLabel 미사용(views.js:333); `release` 라벨(console.js:723)·stage `"release"`(console_execution_view.go:87) 죽은 코드; `goalIssueWait` 늘 false(console_snapshot.go:428); 끝난 Goal 지연 조회 경로·`graphRoutes tone='done'`(console.js:839-917) 죽은 코드 후보; run-control.md:251-253 옛 아이콘 규칙.

- 지울 이력 종류:
  - "관측 (2026-10-0x)" 문단(17-11 L5–17, 17-19 L3–9, 17-20 L3–9, 17-24 L3, 17-25 :3, 17-29·17-33 "지금(`<hash>`)" 관측), live probe 값·UA 관측.
  - "사용자 결정 (날짜)" 번호 목록(17-11 L19–31 등) → 이유 한 줄만 §0/§16.1에.
  - "Task (Goal `p2-console` …)"·완료 조건·변경 허용 경로·운영 확인 절(17-11-8, 17-24-5, 17-25-7, 17-26-5, 17-29-3, 17-31-3/4, 17-33-4, 17-34-4, 17-37 :13, 17-38-3, 17-39-6, 17-40 :16, 17-42 :13, 17-44 :19).
  - 예산·상한 변경 문장("§3.1 상한을 800→1,200", 17-11-7 "2,000→3,000", 각 절 "예산:" 줄).
  - "Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08)" 7곳과 소스 문자열 단언 테스트 이름 목록.
  - release·landing·LANDING·release 칩·카드 폐지 기록(16:7, 17-11 L62·L83·L173·L181·L206, 17-21 전체, 17-24:40, 17-26-1).
  - babysitter·`(§17.28, 철회)` 꼬리표, `.settings-exit` 카드, `/ops` 404 부정문, `codex/console-ui` 브랜치·커밋 70a290b0 복사 안내, "(스크린샷 n·m)" 표기, `.theora/console-ref/*.png`.
  - "착륙 뒤 운영자가 … 캡처/관찰" 문장(→ §14 운영 확인 규칙으로만), "이 설계 PR이 고친다" 메타, 대체 이력("이전 graph-edge-routing … 대체", "(§17.34-2가 대체)").
  - UI 문서 판 이력: ui-design-standard.md:3·uiux-principles.md:3 "v1.2 · 2026-10-16 (… Codex 리뷰 3회)", ui-design-standard.md:10 "이전 판은 저장소 밖".
  - 17-24-1 공통 생김새 수치 전체(표준 문서와 다름).

### 4.9 ch-notify-design

장 경계(제안, 다른 장 Task와 맞출 것)
- §17 알림·받은편지함 = Telegram(연결·polling·알림 키·받는 것·`/status`·명령·브리핑 요청의 Telegram 쪽), 넘김 판정 `TaskHandedOver`의 사람 쪽 노출, 받은편지함(종류·행 규칙·지우기·카드 클릭), GitHub issue 사본(등록·편집·코멘트·닫기, `goal issue` 의미, retro 카드 issue 동기화), 엔진 정지 알림. `/telegram/*`·`/inbox/dismiss` 경로 행은 §17이 가진다.
- §18 설계 대화 = 설계 채팅 전체: store 동작(턴·큐·첨부·결정·등록 표식), 설계자 run(대화별 job·packet·이어 가기·정지·한도), 초안·`save_draft`·결정 카드·삭제 제안, 등록 리뷰(review/revise 턴·PASS 등록·재시작), steer 경계·`design_stream`, `/api/design*`·`/design/*` 경로 행, 화면 동작(세 칸·입력 보존·IME·미리보기·읽기 위치·진행 줄·컨텍스트 표시).
- 남기는 곳: §5는 schema 블록(`design_chats`·`design_turns`·`design_attachments`·`telegram_messages`·`briefings` 포함)과 열 추가 예외 목록(05:13·15·17)만. §16은 HTTP 표에서 위 경로를 §17·§18로 가리키기만. 모양 수치(폭·색·말풍선·380px 등)는 `ui-design-standard.md` 소유라 옮기지 않는다. §12는 designer·reviewer·briefer 계약 요지와 상담(consult), §8은 이미지 wire 형식·reasoning keep, §9는 detached worktree 이름 허용 목록, §15는 부모 `stop_reason` 기록.

- 원본:
  - 17-11-console.md §17.11-2 L60(retro 카드)·L62(받은편지함)·L64(🔧 명령 승인 카드)·L77(설계 화면)·L94(IndexedDB 입력 보존), §17.11-4 L151–182 전체(Telegram), §17.11-5 L232–241(설계 API)·L245–248(`/telegram/*`)
  - 17-18-telegram-handoff.md 전체(L3 명령 계약 0/1, L7 원칙, L9–L11 넘김·❓/🧭, L13 엔진 정지 알림, L15 retro 카드 알림)
  - 17-13-briefing.md L13(브리핑 요청 판정)·L16(엔진 stopped 답·10분·답장 전송)
  - 17-20-console-fixes.md L13–L14(TaskHandedOver 한 곳, 받은편지함 Maestro/결정 행)
  - 17-23-display-numbers.md L14 근처 Telegram 표기 문장(`T-<n> | <제목>`, `✅ G-<n> …`)
  - 17-24-console-layout.md L24(받은편지함 종류)·popover 문장(console.css:187, console.js:722-743)
  - 17-02-continuation.md L40(설계 채팅 입력 claim·resetDesigner·queue pause)
  - 17-36-tool-batches.md L9(설계 채팅 steer 경계에서 배치 나머지 제외)
  - 17-05-maestro.md L32–34(넘김 판정·ConsultDecisions의 받은편지함·Telegram 노출 부분만; 상담 자체는 §12)
  - 03-budgets.md:7 뒤쪽(📐 카드 표시·Telegram 1회·카드 클릭 → 설계 채팅·× 감춤; 단계 규칙은 §3에 남음)
  - 05-storage.md:149–152(설계 대화 표 동작 → §18; 05:13·15·17 열 추가 예외는 §5에 남김)
  - 07-agent.md:43(ChatBoundary)·:47(design_stream observer)·:75(save_draft 행 설명)·:77(reply draft_action·결정 카드) → §18, §7에는 훅 한 줄·tool 표 행만
  - 12-roles.md:14(designer 계약 요지 중 대화·초안 흐름)·:16(결정 카드)
  - 13-security.md:4 Telegram 토큰 문장(§13에 남기고 §17은 가리킴)
  - docs/design: design-chat-ui §0·§1-2~4·§2-4~6·§3-1~2·§4(API·화면), chat-experience §2·§3·§4·§5·§6.1·§6.2·§7·§8, chat-compose §2·§3.1–3.2, chat-input-stability §2.2·§3.1, design-chat-controls §3·§5.1–5.3, designer-chat §2-1·§3-1~5·§4·§5, design-chat-flow §3.1–3.4·§5.1, designer-parallel §2.1·§2.4, register-review §2·§3.1–3.6·§4·§5·§6.2–6.3·§7, designer-base-check §2, design-progress §3·§4.1–4.6, outcome-first §2-1·2-2·§3-1~4, inbox-dismiss §2, inbox-design-chat §2-1·2-3, escalate-question·escalate-once(규칙은 17-18 L11에 이미 있음), p2-publish-events §1-1·1-2·1-3·§1, retro §4-1·2, line-auto-grant §3-7, maestro-designer(§17 노출 부분은 17-05에 이미 있음)
  - 코드 대조: cmd/theora/telegram_*.go, console_inbox.go, console_snapshot.go:279-505, console_structure.go, goal_issue.go, core/engine/goal_issue.go·retro_cards.go·designer*.go·design_review.go·designer_packet.go·designer_continue.go·designer_stop.go, core/store/design_*.go·briefings.go, cmd/theora/console_design*.go, console/design.js

- 현행 규칙(docs/design에서 옮김):
  - §17 지우기는 받은편지함 감추기일 뿐, Task·질문·카드·Telegram은 그대로; key는 `.theora/data/inbox-dismissed.json`(배열, 0600 temp+rename), 지금 행의 key만 남김; `/status`도 같은 snapshot — inbox-dismiss §2 (cmd/theora/console_inbox.go:26-27,100-145)
  - §17 사건 key: 행 `key` 있으면 그대로(`engine-stopped:<at>`), 없으면 kind·id·goal·task·run·text·발생값 sha256 앞 16 hex; 발생값은 blocked·needs_input이면 maestro 아닌 마지막 run id, 나머지는 `at` — inbox-dismiss §2 (console_inbox.go:31-58)
  - §17 `POST /inbox/dismiss {keys}`: 빈 목록·모르는 필드 400, snapshot에 없는 key 무시 200, 프로세스 잠금+파일 잠금 안 교체, 깨진 파일은 WARN 뒤 빈 목록 — inbox-dismiss §2 (console_inbox.go:82-178)
  - §17 popover: 항목마다 `×`(`알림 지우기`), 머리 `알림`과 `모두 읽음`(보이는 행 key 전부), 빈 상태 `볼 것이 없습니다` — inbox-dismiss §2·17-24 (console.js:722-743,2153-2154)
  - §17 structure 행 id `<step.Key>:<step.Package>` — inbox-design-chat §2-1 (console_structure.go:19)
  - §17 카드 클릭 때 snapshot에서 같은 kind·id 재확인, 없으면 `카드가 더 이상 열려 있지 않습니다.`, 있으면 받은편지함 닫고 `/design/<chat>` — inbox-design-chat §2-3 (console.js:2155-2163)
  - §17 Telegram 구조 검토 알림은 올라간 `LineSteps` 행마다 `structure:<key>:<commit>` 한 번 — line-auto-grant §3-7 (telegram_notices.go:189)
  - §17 issue는 `AddGoal` 전에 같은 프로세스가 만들고 번호를 INSERT에 넣음, AddGoal 실패면 닫음, CLI·콘솔 같은 함수(5회·12초) — p2-publish-events §1-1 (cmd/theora/goal_issue.go:80-170)
  - §17 issue 본문: 첫 줄 backup copy 문장, `# <id>: <title>`·`## Summary`·`## Specification`·`## Tasks`(done `- [x]`)·`## Design`; 예약 Goal은 issue 없음 — p2-publish-events §1-1 (goal_issue.go:59-81, core/engine/goal_issue.go:129-139)
  - §17 `theora goal issue <goal>`: 있으면 번호만, 없으면 만들고 `SetGoalIssueIfMissing`, 실패면 닫음, 성공이면 wake (§10은 명령 한 줄만) — p2-publish-events §1-2 (goal_issue.go:182-215)
  - §17 Task done 직후 Goal별 잠금 안에서 카드 재읽기 → `gh issue edit` → `## Task merged` 코멘트 → 마지막 Task면 닫기 — p2-publish-events §1-3 (core/engine/goal_issue.go:19-60,143-160)
  - §17 gh 실패는 WARN(stderr 원문 없음)이고 사건을 막지 않음, 등록 생성 5회 외 재시도 없음 — p2-publish-events §1 (goal_issue.go:166-195)
  - §17 retro 카드 issue 동기화: 엔진 worker 하나, 호출 최대 5개·각 30초, issue 0 → create, 본문 hash 다르면 edit, adopted → 코멘트 후 Goal done이면 닫기, dropped → 사유 코멘트 후 닫기, 실패는 카드별 5분 뒤 — retro §4-1·2 (core/engine/retro_cards.go:35-84,121-233)
  - §18 첨부는 text와 png·jpeg만(세 provider 공통), text는 `text/plain` 저장 — design-chat-ui §0·§1-2 (core/store/design_attachments.go:79)
  - §18 `AddDesignTurn` 첨부 검사: 턴당 5개, name 1–200 byte·`/`·`\`·NUL 없음, text UTF-8·턴 합 256 KiB, 이미지 5 MiB·DetectContentType=mime·가로세로 ≤2,000, 턴 합 10 MiB, 거부면 턴도 없음 — design-chat-ui §1-2 (design_attachments.go:34-79)
  - §18 첨부 오류는 `*DesignAttachmentError{Reason}` 하나, 콘솔 `errors.As`로 400 — design-chat-ui §1-2 (design_attachments.go:28-30)
  - §18 답·실패·정지는 `DesignTurnMeta{AnsweredModel,ContextUsed,ContextWindow}`를 같은 UPDATE에, 읽기 턴은 Cached·Model·AnsweredModel·Context*·첨부 목록(data 없음) — design-chat-ui §1-3·4 (core/store/design_chats.go:457)
  - §18 `Spec.Images`는 첫 user Item에만, 이어 가는 run은 이번 턴 이미지를 `RoundImages`로 — design-chat-ui §2-4~6 (core/agent/loop.go:57-63, core/engine/designer_continue.go:79)
  - §18 packet `# Attachments`: 턴 순, text `## <turn> <name>`+fenced, 이미지 `(이미지, 요청에 첨부)`, 못 실으면 `(본문은 이번 요청에 없음)`; 지난 턴엔 이름만 — design-chat-ui §3-2 (core/engine/designer_packet.go:51-60)
  - §18 text 본문 예산 `max(0, min(262144, W*3/10, W*27/25 − rest))` rune, 최신 턴부터 파일 단위 — design-chat-ui §3-2 (designer_packet.go:112-120)
  - §18 요청 이미지: 이번 턴 전부 + 지난 턴 최신부터 합 15 MiB·20개(Claude 32 MB·20장 제한 때문) — design-chat-ui §3-2 (designer_packet.go:16,138)
  - §18 턴 model snapshot으로 실행(명시 선택은 fallback 없음, `기본`은 수용 시점 역할 체인), 없으면 `roles.designer` — design-chat-ui §3-1 (core/engine/designer.go:100-117, console_design_choices.go:40-64)
  - §18 `/design/send`·`/design/queue/edit`만 본문 16 MiB, 나머지 64 KiB — design-chat-ui §4 (console_write.go:117-121)
  - §18 명시 model 창: roles.designer 같은 항목 → `ResolveContextTokens` → 다른 역할 최솟값, 0이면 400 안내, 다른 context_tokens·목록 밖 모델 400 — design-chat-ui §4 (console_design.go:261-331)
  - §18 API 필드 보완(턴 cached·model·answered_model·context_*·attachments, `GET /api/design/attachment/<id>` inline·nosniff·Sec-Fetch-Site·404) — design-chat-ui §4 (console_design.go:118-151,237-258, console_api.go:133,144)
  - §18 화면 첨부: >2,000px는 canvas 재인코딩(jpeg 0.9), 붙여넣기 이미지 첨부, 클라이언트 선검사, 초안 패널 `theora.design.draft` localStorage — design-chat-ui §4 (design.js:104,251,716-721)
  - §18 실행 후보 순위: 열린 run 연결 턴 → 결정 답 → 수용 steer → ready → queued FIFO → 자동 review/revise, 같으면 id 순 — chat-experience §4 (core/store/design_delivery.go:231-237)
  - §18 request_hash는 최초 수용 때 한 번(입력 목록 고정, 서버 기본 snapshot 제외) — chat-experience §4 (design_delivery.go:156, design_chats.go:145)
  - §18 수용 입력 snapshot은 composer가 소급 수정하지 않음, 바꾸는 길은 queue edit(version CAS)뿐 — chat-experience §3·§4 (design_delivery.go changeDesignQueue)
  - §18 등록 본체 전 writer transaction에서 미답 질문·대기 입력·정지·판본 재확인 후 `registering_turn_id`, 대기 입력 있으면 리뷰 턴 steered로 닫음, 외부 등록 중 DB tx 없음 — chat-experience §6.2 (core/store/design_reviews.go:100-133)
  - §18 결정 카드는 입력별 `accepts_choices`(새 UI만 true), 옛 탭 send에 pending 카드면 409 — chat-experience §8 (design.js:826,888, core/engine/designer.go:121)
  - §18 브라우저는 provider 완성 이벤트로 답을 확정하지 않고 terminal 뒤 저장 답으로 교체, 끝·정지·steered·choice에서 스트림 닫고 상세 재읽기 — chat-experience §2·§7.4 (design.js:480-487,873)
  - §18 Fast는 effort와 독립, catalog tier id만, 미지원이면 기본값으로 바꾸고 안내 — chat-experience §3 (design.js:576)
  - §18 대화 제목은 첫 메시지 첫 줄 앞 60 rune·불변, 미완료 턴은 시간 만료 없음 — designer-chat §2-1 (design_chats.go:160-165)
  - §18 설계자 run: 예약 Task `theora-designer/designer`, stage `design`(review는 `design_review`), attempt 0, round = stage run 수+1, 슬롯 밖 — designer-chat §3-1 (designer.go:48-97)
  - §18 한 턴 한 run, `MaxTotalTokens=min(limit,300000)`·`MaxRunDuration=min(limit,30m)` — designer-chat §3-5 (designer.go:20-21,119-120)
  - §18 CacheKey `design-chat:<chat>` — designer-chat §3-3 (designer.go:118)
  - §18 새 packet 순서 `# Chat`→`# Conversation`(200,000자 넘으면 첫 턴+최근, `(중간 n턴 생략)`)→`# Draft`→`# Goals`(40개)→`# Message`→첨부→`# Finish` — designer-chat §3-3 (designer_packet.go:15-17,36-55,200-225)
  - §18 실패 기록: budget_exhausted 고정 문구, interrupted 미기록, provider_unavailable·rejected는 일반 턴이면 `PauseDesignQueue`, revise면 실패 기록, 그 밖 `설계자가 답하지 못했습니다 (<failure>).`, run_id 유지 — designer-chat §3-5 (designer.go:22,312-346)
  - §18 `save_draft`: `goal.design` 키 거부, ParseGoalSpec 뒤 design 넣고 재검증, 그 pending 턴에만 저장, 결과 `saved revision <n>: …`+경고 줄 — designer-chat §3-4 (designer.go:397-461)
  - §18 초안 정본은 `design_chats.draft`뿐(`.theora/drafts` 안 씀), goal-review Task는 초안에 넣지 않음 — designer-chat §3-4 (designer.go:397-431, core/graph/goal_review.go)
  - §18 이어 가기 판정(실행 chain, review 건너뜀, 실패 턴 missed, P 조건 RunID·events·BaseCommit·이미지 20개·15 MiB·`ContinuationFits`, 아니면 WARN `design turn starts fresh`) — design-chat-flow §3.1 (designer_continue.go:51-115,227-259)
  - §18 이어 가는 spec(Prior·PriorTarget·Continued·RoundMessage·RoundImages, `continued_from` note) — design-chat-flow §3.2 (designer_continue.go:78-81,117-160)
  - §18 `# Turn` 메시지 순서(`## Base`→`## Draft`(매 턴 원문)→`## Goals`→`## 답하지 못한 메시지`→`## Message`→`## Finish`) — design-chat-flow §3.3 (designer_continue.go:162-202)
  - §18 화면 대화는 compaction과 무관(store에서 그림) — design-chat-flow §3.4 (design_chats.go, core/agent/compaction.go)
  - §18 delete 제안 답에 대상·효과·확인 문구 `초안삭제 r<n>`, id·revision 불일치면 고정 오류 — design-chat-flow §5.1 (designer.go:260-292)
  - §18 대화마다 job 하나(`e.designers[chat]`), 동시 상한 없음, `PendingDesignTurns` 대화별 — designer-parallel §2.1 (designer.go:29-46,90-96, design_chats.go:219-221)
  - §18 worktree `.theora/worktrees/designer-<chat>`를 main remote head에 detached로 run 앞에서 만들고 끝나면 지움 — designer-parallel §2.1 (designer.go:25-27,145-149)
  - §18 시작 정리 `resetDesigner`(register 제안 무효화→PASS 등록 대조→열린 run interrupted→worktree 삭제) — designer-parallel §2.1 (designer.go:348-391)
  - §18 시각 표시 위치(말풍선 왼쪽·메타 줄 앞·`시작하는 중`) — designer-parallel §2.4 (design.js:71,347,371)
  - §18 설계 리뷰어는 `reviewer` 역할 설정·계약 그대로 — register-review §2 (design_review.go:57)
  - §18 register 제안이 현재 초안과 같으면 안내 문구+review 턴을 `AnswerDesignTurnThen` 한 tx로, 같은 판본 changes_requested면 재리뷰 거부 안내 — register-review §3.1 (designer.go:276-286, designer_continue.go:44-48)
  - §18 review 턴은 reviewer run(stage design_review, 대화 job 자리·`designer-<chat>` worktree, PriorFindings, 한도는 reviewer) — register-review §3.2 (design_review.go:30-60)
  - §18 리뷰 대상은 `source_turn_id` 직접 턴의 제안, 초안과 다르면 고정 문구로 실패 — register-review §3.2-1 (design_review.go:20-56)
  - §18 리뷰 packet 순서(`# Design review`→`# Design`→`# Goal card`→`# Open tasks`→`# User messages`→`# Designer reply`→`# Prior findings`) — register-review §4 (design_review.go:126-228)
  - §18 결과 선저장, changes_requested면 요약 답+revise 턴 한 tx, 실패·한도 고정 문구 — register-review §3.2-3·§5.3·§5.4 (design_review.go:230-265)
  - §18 revise 턴은 직전 설계자 대화를 잇고 review 대화는 잇지 않음 — register-review §3.4 (designer_continue.go:206-240)
  - §18 PASS 등록: tx 재검사 → tx 밖 `Deps.RegisterGoal` 정확히 한 번(WithoutCancel+5분, 재시도 없음), 성공·실패·nil 고정 문구 — register-review §3.3 (design_review.go:267-300)
  - §18 등록 본체는 `registerGoalCard` 하나를 콘솔 `/goal/add`와 엔진 `Deps.RegisterGoal`이 같이 씀 — register-review §6.3 (cmd/theora/run.go:276, core/engine/types.go:148)
  - §18 재시작: 이미 pass인 review 턴은 다시 리뷰 안 함, `DesignCardRegistered`로 확인 문구, 자동 재등록 없음 — register-review §3.6 (design_review.go:323-374)
  - §18 리뷰↔반영 반복 횟수 상한 없음, 끝나는 조건 다섯 — register-review §3.5 (designer.go:260-292, design_review.go:230-265)
  - §18 `## Base` 한 줄(같으면 `main 그대로`, 다르면 범위+다시 읽으라는 문장), 바뀐 파일 목록 없음 — designer-base-check §2 (designer_continue.go:164-170)
  - §18 설계자 계약: 이전 턴 인용은 `save_draft` 전 재확인 — designer-base-check §2 (roles/designer/agent.md:36)
  - §18 새 대화·초안 없음이면 grill → 결과·확인 방법 보이고 "초안으로 작성할까요?" 동의 뒤 저장, §0 결과 변경도 동의 뒤 — outcome-first §2-1·2-2 (roles/designer/agent.md:42-44,98)
  - §18 초안 형식(제목 `# <무엇을 무엇으로 한다> (<id>)` 40자, `## 0. 결과`→`## 1. 부족한 것`→설계→하지 않는 것→Task) — outcome-first §3-1·3-2 (agent.md:48-53)
  - §18 Task 묶기(≈300줄, 부족한 것 번호 표기, summary ≤200자) — outcome-first §3-3·3-4 (agent.md:58,62,78)
  - §18 정지: 엔진은 정지 표식 턴의 job cancel만(실행 정지 모드에서도), claim 실패면 run interrupted, 늦은 reply/save는 `FinishStoppedDesignTurn` — design-chat-controls §3 (core/engine/designer_stop.go:26-61, designer.go:340-344)
  - §18 정지 뒤 `stopping` 동안 버튼 `생성 정리 중` 비활성, 다음 메시지 저장·run은 정리 뒤 — design-chat-controls §3 (console_design.go:118, design.js:860)
  - §18 읽기 위치 보존(하단 40px 추적, anchor 키 보존, 전송 뒤 강제 이동 없음) — design-chat-controls §5.1 (design.js:92,233)
  - §18 시각 HH:MM·날짜 구분선, 공유 제목 `<draft id> (<draft title>)`/`새 대화` — design-chat-controls §5.2 (design.js:6,15-16)
  - §18 컨텍스트 점유율 = 최신 본 요청 측정 하나, 창 판정·`다음 요청에서 확인`·`측정값 없음`·`창 크기 미확인` 구별 — design-chat-controls §5.3 (designer.go:225-260, console_design.go:122, design.js:8-9,245-246)
  - §18 미리보기: 최종 전송 bytes를 96px canvas로, data/object URL 없음(CSP), bitmap close, 실패면 그 파일만 빠짐 — chat-compose §3.1–3.2 (design.js:721,734-747)
  - §18 빈 값·공백만이고 첨부 없으면 전송 숨김, 첨부만이면 그대로 — chat-compose §2 (design.js:846-860)
  - §18 IME 조합 중 Ctrl+Enter·send 무시·자동 전송 예약 없음 — chat-input-stability §2.2 (design.js:296-300,879)
  - §18 늦은 결과는 `currentEditor` 확인 뒤 적용, 첫 전송 뒤 GET 실패에도 chat ID 유지·재전송 없음 — chat-input-stability §2.2·§3.1 (design.js:141,191,270-272)
  - §18 진행 줄(접힘, `<지금 하는 일> · <경과>`, 끝나면 `<n분 m초> 동안 작업`, 오류면 `작업 기록`) — design-progress §4.1–4.2 (design.js:345-372,425-430)
  - §18 지금 하는 일 문구 표(tool별, 경로 60자) — design-progress §4.3 (design.js:375-383)
  - §18 진행 로그 받기(2초 `GET /api/log/theora-designer/designer?run=&after=`, 끝나면 한 번 더) — design-progress §4.4 (design.js:402-418) ⚠ screen-push가 push로 바꿈
  - §18 `drawLogRun`은 전역 `state.after`를 쓰지 않고 최대 seq 반환 — design-progress §3 (console.js:182,1622-1644)
  - §18 턴별 진행 node 보존(closure Map, scrollTop 유지) — design-progress §4.5 (design.js:315,345-352)

- 고칠 어긋남:
  - 17-11-console.md:180(`/run`·`/stop`·`/halt` = controlRun) → "계약 0에서는 controlRun, 계약 1에서 `/run`·`/stop`은 연결 프로젝트 전체 `execution start|stop`, `/halt`는 제거 안내로 답한다" (telegram_poll.go:176-199)
  - 17-11-console.md:181 Running 항목 `<goal>/<task> <stage> r<round> <경과>` → "Running은 `T-<n> <stage> r<round> <경과>`, needs_input은 `T-<n> <질문 첫 줄>`" (telegram_status.go:45,50)
  - 17-11-console.md:161–171 알림 표에 키 누락 → `retro:<card id>`/`retro:<run>`(제안 없음), `structure:<key>:<commit>` 📐, `engine-stopped:<stopped_at>` 🛑 세 행 추가 (telegram_retro.go:32-36, telegram_notices.go:180-189)
  - 17-11-console.md:164 needs_input 행 "가장 최근 Maestro 결과가 escalate면 그 사유" → "escalate가 그 질문 키의 run(마지막 run)일 때만 그 사유, 아니면 질문 원문" (telegram_notices.go:144,203-219; escalate-once)
  - 17-11-console.md:173 "착륙 시작·결과 알림과 LANDING 절은 없다…" → 삭제(없는 기능 기록)
  - 17-11-console.md:62 받은편지함 종류에 `engine_stopped`·지우기 없음 → "exit·maestro·port로 멈추면 `engine_stopped` 카드, 카드는 `POST /inbox/dismiss`로 숨긴다" (console_snapshot.go:492-505, console_inbox.go:176,238)
  - 17-11-console.md:206 snapshot inbox 필드 → `seq`·`task_title`·`run`·`limit_seq`·`key` 추가 (console_snapshot.go:526-536)
  - 17-11-console.md:204–248 경로 표에 `/inbox/dismiss` 없음 → §17 경로 목록에 넣음 (console_write.go:146)
  - 17-11-console.md:239·05-storage.md:17 끝 "큐·질문 API와 모델 schema는 아직 공개하지 않는다" → 삭제, 질문·큐 API는 활성 (design.js:826,888, console_design*.go)
  - 17-11-console.md:241 `/goal/add` "(designer-chat 5-5)" → "등록 본체 `registerGoalCard`(§18)" (run.go:276)
  - 17-13-briefing.md:13 브리핑 요청 = "명령(`/status`·`/help`)도 ❓ 답장도 아닌 텍스트" → "명령(`/status`·`/help`·`/run`·`/stop`·`/halt`), ❓ 답장, 🔧 승인·거부 답장이 아닌 텍스트(다른 답장 포함)" (telegram_poll.go:117-131,141-171)
  - 17-18-telegram-handoff.md:13 `parent.stopped_at`(RFC3339) → "RFC3339Nano UTC" (parent_signals.go:85)
  - 17-20-console-fixes.md:14 "release·auth_paused·push_failed 행은 그대로" → "Task 행, closed Goal 제외, auth_paused·push_failed·structure·retro·engine_stopped·run_request 행" (서버에 release 행 없음)
  - 17-20-console-fixes.md:13 `consoleMaestroInbox`(console_snapshot.go) → "Maestro 행은 console_snapshot.go, Task 행·지우기는 console_inbox.go" 또는 경로 생략 (console_snapshot.go:279, console_inbox.go:35-68)
  - 17-24-console-layout.md:24 종류 "❓·⛔·🧭·🚀 release·⚠ 계정" → "질문·막힘·Maestro 결정·명령 승인·구조 검토·자가개선·엔진 정지·계정·전송 실패" (console.js:723, console_inbox.go:208)
  - inbox-dismiss.md `모두 지우기` → 코드 `모두 읽음`(checkcheck) (console.js:742)
  - 05-storage.md:149 Begin/FinishDesignDecision 설명 → BeginDesignDecision은 삭제 확인만(등록은 리뷰 경로), FinishDesignDecision 문장은 쓰지 않는다(test-prune store-unused가 함수·문장 삭제, 완료 조건이 `docs/core/design`에서 이름 0줄) (design_decisions.go:57,138)
  - 05-storage.md:152 "후속 `design-cancel` Task가 함께 연다" → 삭제(정지 배선·HTTP 있음, designer_stop.go, `/design/stop`)
  - design-chat-ui §2-4~6 "Prior run에는 이미지를 붙이지 않는다" → "이어 가는 run은 이번 턴 이미지를 RoundImages로" (designer_continue.go:79)
  - designer-chat §3-5 provider 실패 턴 "미완료로 남고 다시 시작" → "일반 턴은 턴을 남기고 `PauseDesignQueue`, revise는 실패 기록" (designer.go:312-346)
  - register-review §3.2 "`e.designer` 하나, `.theora/worktrees/designer`" → 대화별 job·`designer-<chat>` (designer.go:65-68,152-153)
  - chat-experience §2 Enter 전송/Shift+Enter → Ctrl+Enter 전송·Enter 줄바꿈(console-standard 착륙분) — 옛 문장 버림 (design.js)
  - design-during-rebuild §0 "30분 상한" → 3분(17-10:18) — DESIGN이 그 파일을 인용하지 않으므로 DESIGN 본문만 3분으로 적는다
  - 코드 후속(문서 아님): `SetDesignTurnRun` production 호출자 없음(design_chats.go:223); `goalIssueWait` 늘 false → `issue 없음 — 대기`·`TestStatusShowsIssueWait` 도달 불가(console_snapshot.go:428); `issueCard` 중복(cmd/theora/goal_issue.go:59, core/engine/goal_issue.go:129); console.js:723 `release` 라벨 죽은 코드; `design_chats.go:14` reservedGoals의 `theora-babysitter`

- 지울 이력 종류:
  - "관측 (2026-10-08 …)" run 사례 문단(17-18 L5), "사용자 결정 (날짜)." 머리(17-18 L7, 17-11 L19–31의 Telegram 범위 5·6·7번)
  - "(Goal `retro`, `stop-alert`)"·"(Goal `retro`, `retro-cards`; …)" 같은 Goal·Task 라벨, "retro run은 배포 전에는 없어 …" 시점 구절
  - "Task (Goal …)" 단락: 17-18 L17, 17-11-8의 `telegram` Task 완료 조건·변경 허용 경로
  - release·landing 폐지 기록(17-11:173 옛 land/release 키, 17-20:14 release 행, 17-24 🚀 release)
  - 미래형·과도기 문장(05:17 "아직 공개하지 않는다", 05:152 "후속 design-cancel Task", "운영 세션이 있으면…" 운영 절차)
