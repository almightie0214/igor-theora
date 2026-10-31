# PR 리뷰 절차

> 이 문서는 **아무 문맥도 없는 새 리뷰 세션**이 그대로 따라 할 수 있도록 쓴다. 따르는 쪽은 둘이다: 운영 세션이 새 컨텍스트로 띄운 사람 쪽 리뷰어(예: read-only Codex 세션)와 Theora의 reviewer run(`roles/reviewer/theora.md`가 이 문서를 가리킨다). 둘이 다른 곳은 그 자리에 적었다.
> 리뷰어는 이 문서, Goal 카드·Task spec·`allowed`(Goal 리뷰는 `# Goal`·`# Task merges`·`# Files now`, 설계 리뷰는 사람 쪽의 설계 초안·Goal 카드 또는 채팅 packet의 `# Design`·`# Goal card`), spec이 가리키는 [`docs/core/DESIGN.md`](DESIGN.md)의 절과 §3, 실제 diff, 실행한 검사의 원문만을 근거로 판정한다.
> 구현자의 PR 설명·commit 메시지·댓글·`submit.summary`는 대조할 주장이지 근거가 아니다.

## 0. 리뷰 종류와 입력

| 종류 | head → base | 수용 기준 |
| --- | --- | --- |
| Task 리뷰 | 작업 브랜치(엔진은 candidate commit), 범위 `base_commit..candidate_commit`, 병합 대상 main | Goal 카드의 Goal spec과 해당 Task spec·`allowed`(읽을 DESIGN 절, 완료 조건 테스트, 변경 허용 경로). 충돌 해소도 같은 Task의 round다 (DESIGN §4.8) |
| Goal 리뷰 (`goal-review` Task) | Goal의 Task별 main 병합 범위 `<expected_old>..<new>`와 현재 main | `# Goal`의 title·spec·design, `# Task merges`의 Task spec·성공한 merge run 범위, `# Files now`의 현재 파일. Goal 목적·설계 대비 누락과 Task 간 어긋남을 본다. Task 하나의 세부 리뷰를 반복하지 않고 사이에 들어온 다른 Goal 변경은 문맥으로만 읽는다 ([DESIGN §4.9](design/04-execution.md#49-goal-사이-의존과-goal-review)) |
| 설계 리뷰 | 등록 전 설계안 (별도 설계 PR 없음, diff·gate 없음) | 사람 쪽은 Goal별 설계 초안 `.theora/drafts/<goal-id>.md`와 Goal 카드. 설계 채팅은 reviewer run의 `# Design review` packet에 담긴 `# Design`·`# Goal card` 판본. 고치는 DESIGN 절·인용 결정·사용자 결정과 §4의 다섯 질문으로 판정 ([DESIGN §20.6](design/20-design-chat.md#206-독립-리뷰와-등록)) |

리뷰 요청자는 종류, Goal id, head(설계 리뷰는 설계안 판본)를 준다. Task 리뷰는 Task id·base·candidate, Goal 리뷰는 Task별 병합 범위와 현재 main head도 준다. PR이 있는 사람 쪽 요청에는 PR 번호도 적는다. 빠진 것이 있으면 리뷰를 시작하지 않고 요청한다. Task reviewer run의 입력은 packet이다: `# Goal`·`# Task`, `# Repository`(base·candidate commit, diff 통계, gate 결과), `# Implementer claims`, `# Prior findings`(있으면). 설계 채팅 reviewer run은 `# Design review`·`# Graph width`·`# Design`·`# Goal card`·`# Open tasks`·`# Related goals`·`# User messages`·`# Designer reply`와 이전 지적이 있으면 `# Prior findings`를 받는다. `# User messages`와 초안 §0 결과를 대조해 사용자 요청·결정에서 벗어나면 blocking으로 본다. `# Designer reply`는 지적 처리 주장이지 근거가 아니다. Goal review run은 `# Goal review`·`# Goal`·`# Task merges`·`# Files now`를 받는다. Task별 범위는 성공한 merge run의 `expected_old`·`new`(40자 SHA)다.

Task reviewer packet은 결정 원문과, 후보가 있으면 고정 manifest의 이름·소유·파일·digest 및 읽기 전용 `{assets}/<snapshot>/...` 경로를 제공한다. Git diff 밖의 후보 원문을 직접 읽고 검토하며 읽을 수 없는 후보를 PASS로 취급하지 않는다. Goal 리뷰와 비교 심판도 관련 Task의 고정 후보와 결정을 함께 본다. PASS와 리뷰 대화는 같은 candidate commit과 manifest digest에만 적용한다.

Goal review run의 `diff` tool은 허가된 `from`·`to` 쌍으로 Task별 병합 diff를 읽는다. `to`가 없으면 기존 base..candidate 규칙이며, Task별 범위를 하나의 연속 Goal diff로 합치지 않는다. 충돌 해소는 별도 sync Task가 아니라 해당 Task의 `# Merge conflict` round이며, Task 리뷰가 main head..candidate diff와 충돌 파일을 검토한다 (DESIGN §4.8).

## 1. 준비

코드 리뷰의 변경 이력을 확인한다 (설계 리뷰는 제공된 설계안과 Goal 카드를 읽는다):

```bash
git fetch origin <base> <head-branch>
git log --oneline origin/<base>..origin/<head-branch>        # 이 PR의 커밋
git diff --stat origin/<base>...origin/<head-branch>         # 변경 파일 목록
```

reviewer run은 이 명령 대신 Task packet의 `# Repository`와 `diff` tool(base..candidate)을 쓴다. Goal 리뷰는 `# Task merges`의 각 범위로 `git diff <expected_old> <new>`(reviewer run은 허가된 `from`·`to` 쌍)와 현재 main의 파일을 읽는다. 다른 Goal이 사이에 병합되므로 `merge-base..head` 하나를 Goal 전체 diff로 쓰지 않는다.

Goal 카드의 출처는 엔진 리뷰의 packet, 사람 쪽의 `.theora/goals/` Goal JSON 또는 store다. 로컬 등록 카드가 정본이고 issue·PR 본문은 사본이다. reviewer run은 `.theora/`를 직접 읽지 않고 packet을 쓴다.

읽는 순서: Goal별 설계 파일과 Goal 카드·Task spec·`allowed`(Goal 리뷰는 `# Goal`·`# Task merges`·`# Files now`) → spec이 가리키는 DESIGN 절, §3(예산·규칙), §1.2·§1.3(단순화·미룬 것) → diff 전체(설계 리뷰는 설계안 전체). diff를 읽기 전에 설계를 읽는다. **`docs/core/DESIGN.md`는 목차다. 필요한 절의 파일만 읽는다** (`docs/core/design/`, DESIGN §12). 절 §N의 파일 이름은 `docs/core/DESIGN.md` 목차에 있다. 이름을 짐작하지 말고 목차나 `list_dir docs/core/design`으로 확인한다. spec이 절을 가리키지 않으면 목차에서 변경 파일이 속한 절을 찾아 해당 파일을 읽는다.

diff가 이 문서나 `roles/reviewer/agent.md`·`roles/reviewer/theora.md`를 바꾸면 base의 판본으로 판정한다. 리뷰받는 PR이 자기 리뷰 기준을 바꾸지 못한다. 그 변경 자체는 설계 변경으로 §4에서 읽는다.

## 2. 기계 검사

설계 리뷰에는 diff·gate가 없다. 아래 gate 증거 규칙은 코드 리뷰에 적용하며 설계 리뷰에 gate 원문을 요구하거나 실행하지 않은 검사를 통과로 적지 않는다. 설계안의 완료 조건 테스트는 계획한 이름·검증 내용·허용 경로를 OPERATOR-BRIEF §2로 확인하고 아직 구현되지 않은 테스트의 존재·실행을 요구하지 않는다.

리뷰 증거용 사람 gate는 전체 테스트를 선택하는 `theora gate --all`을 권한다.

merge 조건의 기계 검사는 gate다. 사람 쪽 `theora gate`(또는 `go run ./cmd/theora gate`)는 저장소 루트의 `theora.gate.json`을 실행하며(DESIGN §6) build·vet·변경 영향 패키지 테스트(`{affected}`, `--all`이면 전체)·structurecheck(gofmt 포함)·uicheck가 든다. 엔진의 후보 gate는 같은 후보의 직접 Go 전체 검사에 포함됨이 확정되는 Task `checks`만 패키지 합집합으로 한 번 검사하고, 나머지는 gate 파일 명령 뒤 원래 argv 순서로 별도 실행한다. 같은 `Gate results:`에 실제 결과를 남기며 첫 실패에서 멈춘다. gate 파일이 없으면 `checks`도 실행하지 않으며 `Task checks:`의 `(gate 없음: 실행하지 않음)`은 통과가 아니다. 병합 tree gate와 사람 쪽 `theora gate`에는 Task `checks`를 덧붙이지 않는다. `.go`가 바뀌면 `core/policy`(import 방향, §3.2 금지 어휘 등 §3.4)가 affected에 든다.

- 하나라도 gate 판정이 실패하면 **그 자체로 `CHANGES_REQUESTED`** 다. 2a `[base]`의 exit≠0은 기대한 결과이지 이 실패에 해당하지 않으며, 지적된 회귀로 실패했는지는 §3·§4에서 원문으로 판정한다. 실패 원문을 finding에 붙인다. "Windows에서는 통과한다"는 설명은 Linux 실패를 면제하지 않는다 (DESIGN §3.2: 모든 테스트는 양쪽에서 통과).
- **명령을 실행할 수 있는 리뷰어**는 PR head에서 직접 돌린다.
- **실행할 수 없는 리뷰어**(reviewer run: 엔진이 gate를 돌려 결과를 packet에 넣는다. read-only 세션)는 제공된 원문을 증거로 쓴다: packet의 gate 결과, 또는 작성자가 직접 돌린 원문. verdict에 출처와 head를 적는다. 원문이 없거나 다른 head의 것이면 그 검사를 통과로 적지 않고 요청한다. 실행하지 않은 검사를 통과로 적지 않는다.
- **사람 쪽 gate 증거**(직접 실행·작성자 원문)는 `theora gate` 출력의 첫 줄과 끝줄이 모두 `revision: <리뷰하는 HEAD의 40자 SHA> clean`일 때만 유효하다. 두 revision이 리뷰 head와 같고 둘 다 clean이어야 한다. `none`·`unknown`·`dirty`, 두 줄의 불일치·누락은 증거가 아니다. 유효한 원문을 요청하고 통과로 적지 않는다. exit 0만으로 head의 검사를 확인했다고 보지 않는다.
- **엔진 gate 증거**는 packet의 gate run에 기록된 candidate commit과 결과로 head를 대조한다. 사람 쪽 revision 줄 규칙으로 이를 대체하지 않는다.
- Goal review run은 이미 main에 들어간 Task들의 병합 범위와 현재 파일을 리뷰하며 새 gate·merge를 실행하지 않는다 (DESIGN §4.9). 이것은 실행해야 할 gate의 생략이나 통과 증거가 아니다. Task 후보 gate와 필요한 병합 tree gate는 그대로 필수이며, 그 결과를 현재 main 전체에 실행한 gate 증거로 대신 쓰지 않는다. Goal review verdict에는 새 gate가 없는 run이라는 점과 입력의 현재 main head·Task별 범위 출처를 적는다. Task 리뷰에서 요구되는 검사 원문의 누락·실패·head 불일치는 위 증거 규칙을 따른다. Goal review packet은 성공한 Task merge run의 범위를 제공하며, 새 gate 결과나 각 Task의 gate 원문을 다시 요구하는 단계가 아니다. `limits.land_gate`는 모르는 키로 버려지며 착륙 gate·설정에 따른 skipped 예외는 없다 (DESIGN §11).

Task 리뷰에서는 완료 조건에 **이름이 적힌 테스트**가 실제로 있고 그 계약 이름이 `docs/core/TESTS.md`에도 있는지 확인한다 (Goal 리뷰는 Task 세부 리뷰를 반복하지 않고 목적·설계 대비 누락과 Task 간 정합성을 본다). `Task checks:`가 있으면 후보와 일치하는 `Gate results:`에서 각 원래 argv를 대조한다. 별도 실행 check는 해당 argv·exit·원문 참조로 확인한다. 합친 check는 충족 기록과 같은 run·candidate의 실제 명령·원문 참조를 따라 전체 검사에 포함되었고 결과가 완전한 성공인지 확인하며 필요하면 `read_output`으로 읽는다. 원래 argv가 별도 실행된 것으로 서술하지 않으며 실패·시작 오류·잘림·불완전 출력은 충족 근거가 아니다. 옵션의 의미나 포함 관계가 다르거나 불명확하면 별도 실행 결과가 필요하고, 2a `[base]`·`[candidate]` 쌍은 합침 대상이 아니다. 구현자 summary나 연결되지 않은 패키지 `ok` 줄만으로 이름 적힌 테스트의 실행·충족을 추측하지 않는다. `checks`가 없는 Task는 소스에서 확인하며 기존 산문을 소급해 필드로 옮기라고 요구하지 않는다. 테스트나 TESTS.md 계약 이름이 없거나 `t.Skip`되거나 요구를 단언하지 않으면 blocking.

## 3. 범위 검사

- `allowed`는 계획한 경로, `touches`는 스케줄 선언이다. `# Changes outside allowed paths`와 `# Changes outside declared touches`를 실제 diff의 모든 파일과 대조하되 계획 밖이라는 사실 자체를 blocking으로 보지 않는다. 실제 변경과 결정 원문을 Goal·Task 목적에 대조해 필요한 변경인지 판정한다.
- 경로 확장은 `record_decision`의 경로·이유와 실제 diff를 검토한다. 제출의 `adjacent` 분류나 결정 누락만으로 기계적으로 blocking 판정하지 않는다. 목적 밖 변경·다음 Task 선구현·사용자 소유 결정 변경·검사 또는 보안 규칙 위반은 blocking이다. DESIGN 수정도 동작과 이유에 맞는지 확인한다. §3.5의 딸린 변경이 기재되면 해당 근거와 테스트 준비·production 변경의 내용을 실제 diff로 확인하며 테스트 보호·구조 규칙은 유지한다.
- `docs/core/TESTS.md`에 없는 테스트의 삭제는 범위 위반이 아니다. 목록의 계약을 검사하는 테스트의 삭제·개명은 Task가 명시적으로 요구할 때만 허용된다.
- submit의 실제 tree 점검은 유지하되 allowed 밖 또는 adjacent 누락만으로 제출을 거절하지 않는다. packet의 파일별 `test`·`same-dir`·`other` 및 `근거 없음`·`§3.5 밖`·`rule <n>: <reason>` 대조는 선택적 자료이며 독립 판정을 대신하지 않는다. 2a 검사 자료가 있으면 Repository의 `Adjacent base checks:`와 Gate results의 `[base]`·`[candidate]` argv·exit·발췌를 대조한다. `[candidate]` exit 0, `[base]` exit≠0이어야 하지만 nonzero만으로 회귀 실패라고 보지 않는다. base의 실패한 테스트 이름과 실패 지점이 지적된 회귀인지, 로딩·빌드 오류가 아닌지 확인하며 발췌가 잘렸으면 `read_output`으로 읽는다.
- 저장소 규모의 측정·승인 기록을 요구하지 않는다. 예산 파일은 일반 후보 파일과 같은 범위·제출·리뷰 기준을 따르고, 검증한 후보 또는 최종 병합 commit을 그대로 게시한다. 저장된 grant를 게시 tree의 변경 근거로 쓰지 않는다 (DESIGN §3.1·§4.3-6).
- spec의 **범위 밖**, 다음 Task의 선구현, DESIGN §1.3에서 미룬 것이 들어왔는가. 들어왔으면 blocking. "미리 해 두면 편해서"는 이유가 아니다.
- `theora.gate.json` 변경은 spec이 요구할 때만 허용한다 (DESIGN §12·§6).
- §3.2 금지 어휘·§2.2 import 규칙 위반을 policy 테스트가 잡지 못한 곳(문자열로 만든 이름, 문서의 필수 테스트 이름)도 본다.
- 설계 리뷰: 설계안의 Task별 허용 경로가 필요한 변경을 모두 담는가. 테스트가 파싱하는 블록(§5 schema, §11 설정)을 바꾸면 그 테스트도 통과해야 한다. 새 Goal·Task를 정의하면 [OPERATOR-BRIEF](OPERATOR-BRIEF.md) 2절 체크리스트(금지어 없는 테스트 이름, 필요한 파일을 다 담은 허용 경로, 읽을 DESIGN 절 번호)를 적용한다.
- Goal 리뷰: 범위는 해당 Goal의 `# Task merges`에 적힌 Task별 main 병합 diff다. 사이에 들어온 다른 Goal의 변경은 리뷰 대상이 아니다. 현재 main도 읽어 Goal 목적·설계 대비 누락과 Task 간 정합성을 판정한다. 출처는 packet의 성공한 merge run 범위(사람 쪽은 store 또는 해당 범위의 `git log`)로 대조한다. 출처를 확인하지 못했다면 한계를 summary에 적고, 모른다는 것만으로 blocking으로 만들지 않는다.

## 4. 적대적 읽기 (diff 전체를 한 줄씩)

각 항목에 대해 "어떤 입력·상태에서 이 코드가 틀리는가"를 묻고, 재현 조건을 적을 수 있을 때만 finding으로 만든다. 다른 곳에 이미 있는 방어를 확인한 뒤 누락을 보고한다. finding마다 그 지적이 비롯된 규칙(DESIGN 절, 이 문서의 항목, 또는 일반 원리)을 적는다. 해결 제안을 붙여도 되지만 제안이라고 표시하고 요구로 쓰지 않는다. 구현자·설계 담당자는 원인을 자기 말로 적는다.

사람 쪽과 reviewer run 모두 diff가 고치려는 결함과 지적하는 결함마다 깨진 가정·규칙과 그 소유 지점을 적고, 같은 원인을 공유하는 호출·형제 경로를 찾는다. 수정 뒤에도 같은 결함이 남은 형제 경로는 불완전한 수정으로 blocking이다. 찾은 경로는 다음 round로 미루지 않고 지적에 전부 적어 한 round에서 닫을 수 있게 한다. 새 지적은 원인 하나에 finding 하나로 묶는다. 미해결 이전 지적은 §5가 가리키는 "Prior findings and dispositions" 절대로 번호마다 정확히 하나의 finding을 `reraises`로 다시 올리고, 그 원인에서 찾은 경로를 그 finding에 적으며 같은 원인으로 별도 새 finding을 만들지 않는다. 두 이전 지적이 같은 원인이면 각각 다시 올리고 각 finding에 공통 원인을 적는다.

- **설계 대조.** DESIGN의 해당 절(상태 전이 표, attempt 절차 순서, 실패 enum, SQL schema, tool 표, 헤더·본문 형식, git 명령 규칙)과 코드가 글자 단위로 같은가. 다르면 코드가 틀렸거나 설계가 틀렸다. 어느 쪽인지 판정하고, 설계가 틀렸다면 설계 수정이 같은 PR에 있는지 본다. 동작을 바꾼 Task가 해당 DESIGN 장을 같은 Task에서 고치지 않았거나, DESIGN에 날짜·이력 서술이나 `docs/design/<goal>.md` 링크를 넣었으면 blocking이다.
- **오류 처리.** 범용 sentinel 재사용, 오류 삼킴(`_ = err`), 오류를 로그만 하고 계속 진행, 오류 문자열에 토큰·절대 경로 노출, 일시 장애와 거부의 잘못된 분류.
- **동시성.** mutex 없이 공유되는 map/slice, ctx를 받지 않는 blocking 호출, goroutine 누수(종료 경로), 자식 프로세스 그룹 종료 누락, §3.2 허용 목록 밖의 goroutine.
- **Git.** `--force`·`reset --hard`·`clean`·허용 밖 `push`의 존재, `update-ref`에 expected_old 누락, 사용자 worktree를 건드리는 경로, hooks 비활성화 누락.
- **파일시스템.** worktree 밖 경로 탈출(`..`, 절대 경로, symlink), `.git`·`.theora` 접근, 임시 파일·임시 저장소 정리.
- **재기동.** 실행 중 중단·재시작 뒤의 상태: `running`으로 남은 run, 메모리에만 있던 답·대기·비교 집합, 남은 worktree. §4.6 reset과 §4.7 재진입이 그것을 닫거나 잇는가.
- **운영과의 동거.** 테스트·gate가 같은 머신에서 도는 운영 엔진의 자원을 건드리는가: 고정 포트(UI 7470), 실제 `.theora/data`·`config`·`runtime`, 사용자 홈의 자격 파일, 실제 provider·`gh`·네트워크(§3.3: 외부 network 없이 검사).
- **UI.** `cmd/theora/console/`를 바꾸는 diff는 [UI 디자인 표준](ui-design-standard.md)(모양)과 [UI/UX 원칙](uiux-principles.md)(동작)으로 읽는다. 표준 §10 금지 목록 위반, 토큰 밖 색·치수·굵기, 원칙의 '하지 말 것'에 해당하는 변경은 blocking이다. 기존 셀에 새 기능을 덧붙여 행 높이·열 폭·위계를 깨는 변경도 blocking이다. UI 기준은 설계·구현·리뷰가 따르는 지침이다. gate는 콘솔 화면의 UI 기준 세부(스타일·크기)를 전수 검사하지 않으며, 테스트는 동작을 본다. 리뷰어는 기준 위반을 diff에서 지적할 수 있지만, 전수 브라우저 검사를 요구하지 않는다.
- **테스트 품질.** 2a는 `[base]`·`[candidate]` 검사 원문을 대조해 수정 없이 지적된 회귀에서 실패하고 후보에서는 통과하는지 확인한다. 바깥 runner의 `--- FAIL:`·`not ok`·exit만으로 안쪽 검사가 단언에 도달했다고 추측하지 않으며, 로딩·빌드 오류인지 실패한 테스트 이름·실패 지점으로 구별한다. 잘린 원문은 `read_output`으로 읽는다. 테스트가 실제 요구를 검증하는가, 아니면 구현을 반복 기술하는가. 실패해야 하는 입력(사이클, 중복 id, 거부되어야 할 경로, conflict)이 있는가. fake가 production 코드 경로를 우회하는가. 전체 테스트 시간 상한(§3.3)을 깎아 먹는 대기가 있는가. 새 테스트가 TESTS.md 계약 없이 구현 분기를 검사하면 blocking이다. 계약 하나에 top-level 테스트 하나이며 입력 변형은 그 안의 표로 둔다. 더해진 테스트 함수·TESTS.md 계약 줄·표 줄마다 DESIGN §3.3 필요한 테스트 기준을 확인하고 어긋나면 기준을 짚어 blocking이다. 엔진 조율은 주입 Git으로만 검사하고 실제 Git의 객체·checkout 변환·symlink·GC·프로세스 의미는 `core/gitops`의 기존 스모크가 단독으로 소유하는지 확인한다. 가짜/실제 이중 실행을 요구하거나 새 엔진 동작을 소비 계약 밖의 가짜 전용 대조로 중복 검사하지 않는다. `os/exec` 허용 목록은 DESIGN §3.3의 네 최종 파일 밖으로 늘리면 blocking이다 (기존 목록의 축소·같은 패키지의 지정 최종 파일로 교체만 허용).
- **코드 구조.** 파일·함수가 권장 상한을 넘으면 변경 설명에 책임과 사유가 있는가. 구조 하드 상한은 병합을 막지만 저장소 줄 수·표 수·패키지 수의 규모 증가는 별도 승인 조건이 아니다 (DESIGN §3.1). "분할만 하고 책임은 그대로"인 기계적 쪼개기는 사람이 잡는다.
- **단순화 위반.** DESIGN §1.2에서 "없음"으로 적은 것(별도 정산 상태, conflict 자동 복구, 전역 reservation, Room·Plugin)과 §1.3에서 미룬 것이 다른 이름으로 들어와 있는가. interface·추상화·설정 키가 설계에 없는데 추가됐는가.
- **주석.** 바뀐 줄의 주석이 DESIGN §3.2를 어기면(코드와 다름, 코드 재서술, 이력·Goal·Task·날짜, 풀리지 않거나 Goal 설계를 가리키는 절 참조) blocking이다. 재현 조건 대신 그 주석과 어긋나는 코드 또는 참조 대상을 적는다. 이 항목은 주석 내용만 판정한다.
- **설계 리뷰.** 새 문장이 코드·다른 절과 모순되지 않는가. 바뀌는 문장의 목록이 실제로 바뀐 곳과 같은가. 숫자(상한, 길이, 시간)가 측정이나 결정에 근거하는가. 다음 다섯을 반드시 묻는다:
  1. 엔진 밖 행위자(사람의 push, GitHub, 다른 세션)와의 경합에서 보장이 서버·저장소 수준에서 성립하는가.
  2. 엔진이 자기 자신을 바꾸는 경우 중간 상태의 엔진이 실행되지 않는가. 재빌드 시점과 활성화 확인이 정해져 있는가.
  3. 지금 운영 상태(진행 중 run, 과거 Goal, 옛 설정·파일)에서 새 규칙으로 넘어가는 절차가 있는가.
  4. 상위 전체안·사용자 결과와 이 Goal/관련 Goal의 책임·완료된 공급 Task 계약이 맞는가. 보완의 소유 Goal과 그 Goal 완료 뒤에도 남는 필요, 바뀌는 결과·순서가 분명한가. 설계 채팅 검토자는 `# Related goals`의 후보별 현재 카드·Task spec·상태·실제 deps를 읽고 done/closed·최근 목록 밖·파일 비겹침 책임도 대조한다. 필드가 있는 후보의 목록이 우선이고 same-id 생략은 등록 목록 상속, 명시 `[]`는 빈 문맥이며 다른 초안 목록은 섞지 않는다. 상세 design은 정본 참조로 필요한 것만 확인한다. 진행 중이거나 등록된 다른 Goal의 spec·허용 경로·touches 충돌은 기존 `# Open tasks`의 현재 store 정보(겹치는 Task의 spec 원문 포함)로 판단한다. 발행된 설계 파일은 없거나 등록본보다 낡을 수 있어 현재 등록 사양 대신 쓰지 않는다. 충돌을 현재 Goal 확대·deps 추가로 덮기 전에 양쪽 미완료 spec/design/deps의 공동 개정·제거를 검토했는가. 공급 Task 분할·결과 이동이 다른 Goal의 소비 계약까지 반영하는가. 사용자 승인은 필요성·책임·순서 검증을 대신하지 않는다. 초안·보완·답 접수에서 Goal 공통 사용자 결정의 원문·출처·범위가 정본 spec/design에 유지되어 다른 Task가 재사용할 수 있는가. Task 한정 허락 확대·거절한 환경정보의 반복 요구·착륙 뒤 관찰의 구현 선행 전환을 하지 않았는가. 답 접수와 정본 반영을 구별하고 다른 Task에 자동 답을 만들지 않는가.
  5. 지울 수 있는 선행이 있는가. deps마다 후행이 소비하는 선행의 계약이 Task 단락에 적혀 있는가. 교차 Goal 선행이 `goal-review`면 그 Goal 전체 완료가 필요한 이유가 적혀 있는가. 계약도 이유도 없는 선행(파일 겹침·서술 순서만을 이유로 한 선행 포함)은 blocking이다. 소비하는 계약(교차 `goal-review`면 Goal 전체 완료 이유)이 적힌 선행은 남긴다. Task 수와 같은 사슬 길이와 `width:` 줄의 `review-deps`는 어느 dep을 다시 볼지 가리키는 신호이며 그 자체로 blocking이 아니다. 폭 수치는 설계자 주장이 아니라 엔진 계산 줄로 본다. 설계 채팅은 `# Graph width`에 Goal id·초안 revision과 함께 제공한 `width:` 줄을 쓴다. 이 줄은 해당 저장 카드에서 `save_draft`와 같은 계산으로 다시 구하며 설계 Markdown의 복사값에 의존하지 않는다. 사람 쪽은 해당 판본의 `save_draft` 결과 줄을 제공받아 본다.

## 5. Verdict

사람 쪽 판정은 아래 형식으로 쓴다. prior·reraises·fixed·rejected와 설계 리뷰의 해결 기준은 [`roles/reviewer/agent.md`의 "Prior findings and dispositions" 절](../../roles/reviewer/agent.md#prior-findings-and-dispositions)이 정본이며 사람 쪽과 reviewer run 모두 이를 따른다. reviewer run은 `submit_review`로 판정을 낸다. 별도 착륙 리뷰·Goal PR 코멘트는 없다. 엔진은 마지막 Task가 done이 되면 issue를 갱신하고 닫는다 (DESIGN §19.7).

```text
## Verdict: PASS | CHANGES_REQUESTED

### 기계 검사
- Task의 theora gate: exit <n>  (출처: 직접 실행 | 작성자 원문 | packet, head <sha>. 실패 시 원문 발췌)
- Goal review run: 새 gate 없음 (통과 증거 아님), 현재 main head <sha>, Task별 병합 범위·출처 <목록>
- 사람 쪽 gate 증거: 첫 줄 revision: <sha> clean / 끝줄 revision: <sha> clean
- 완료 조건 테스트: <이름> PASS/FAIL ...

### 이전 finding 해결 여부 (prior)
| 직전 리뷰 번호 | resolved (true/false) | reason (reviewer 계약의 Prior findings and dispositions 절에 따른 근거 또는 확인 불가 사유) |
| --- | --- | --- |
| <n> | <true/false> | <근거> |
(이전 finding이 없으면 없음)

### Blocking findings
1. <file:line> — <무엇이 틀렸고 어떤 입력에서 드러나는가> — 규칙: <비롯된 규칙> — 설계 근거: DESIGN §x.y — reraises: <미해결 직전 번호, 새 지적이면 생략>
...

### Minor (verdict에 영향 없음)
- ...

### 범위
- 계획 경로 밖 파일: 없음 | <목록과 결정·실제 변경에 대한 Goal·Task 목적 대조>   (Goal 리뷰는 해당 Goal의 Task별 병합 범위)
```

사람 쪽의 이전 finding 표와 findings의 `reraises`도 reviewer 계약의 "Prior findings and dispositions" 절을 따른다.

Task 리뷰의 기계 검사는 실행한 gate 명령별 exit code와 대상 head를 적는다. Goal review run은 §2대로 새 gate가 없는 run임을 밝히고 현재 main head·Task별 병합 범위와 출처를 적는다. 구조화된 `prior`·`reraises`는 Task review run result에 남는다.

- `PASS`는 "Blocking findings가 0개이고 요구되는 기계 검사가 전부 통과"일 때만이다. 설계 리뷰에는 gate 요구가 없고 Goal review run에는 새 Goal-head gate 요구가 없지만, Task에 요구되는 검사 실패나 실제 blocking finding을 면제하지 않는다. 실행하지 않은 검사를 통과로 주장하지 않는다.
- `CHANGES_REQUESTED`에는 blocking finding이 1개 이상 있어야 한다. 취향·스타일·장래 아이디어는 blocking이 아니다.
- 리뷰어는 코드를 고치지 않는다. 수정은 구현자가 같은 Task의 fix round에서 한다 (Goal 리뷰 지적은 마지막 `goal-review` Task의 round 1 `# Findings`부터 고쳐 보통 Task처럼 gate·독립 리뷰·main 병합, DESIGN §4.9). 설계 채팅의 지적은 설계자가 초안을 고쳐 새 판본으로 다시 리뷰받는다. 다음 리뷰는 reviewer 계약의 "Prior findings and dispositions" 절에 따라 이전 지적을 판정하고 새 커밋의 diff(설계 리뷰는 새 초안 판본)를 §4로 읽는다.
- 리뷰어가 설계 자체의 결함을 발견하면 blocking finding으로 적되 "설계 결함"이라고 표시한다. Goal·Task 범위 안에 필요한 DESIGN 동기화는 구현자가 경로와 이유를 기록하고 진행하며 리뷰어가 실제 수정과 결정을 검토한다. 결과 등 사용자 소유 결정을 바꾸는 설계 변경은 구현자가 `ask_reviewer(question, context?)`로 판단을 요청하고 독립적인 작업을 계속한다. 답만 남으면 `wait_answer({})`로 기다리며 답 없이 해당 결정에 의존한 구현·제출을 하지 않는다. 검토자가 사람이 해야 할 일을 `human`으로 받은편지함에 올리면 사람은 Task 상세의 tell 또는 `theora task tell`로 답하고 구현자는 다음 본 요청의 Task 입력으로 읽는다. 필수 확인 불가·시점 모순도 같은 경로로 묻되 확인의 면제·사후 이동·자동 대체는 허용하지 않는다. redirect는 반영하거나 관련 `record_decision`에 거절 근거를 남기며 최종 독립 검토자는 원 지시·답·실패와 구현 응답을 함께 판정한다. 읽기 전용 검토자가 대신 구현하거나 질문 도구를 호출하지 않는다.
- 사람 쪽 코드 리뷰는 PR에 남긴다. gh 로그인이 PR 작성자와 같으면 승인 리뷰를 쓸 수 없으므로 `gh pr comment <n> --body-file <file>`(또는 `gh pr review <n> --comment`)로 남기고 첫 줄의 Verdict가 판정이다. 등록 전 설계 리뷰는 §5 판정을 설계 담당자에게 전달한다 (별도 설계 PR 없음).

## 6. 병합

병합 정본은 [DESIGN §4.3-6](design/04-execution.md#43-6-merge)의 **엔진 Task→main 병합**이다 (사용자 상시 위임). 사람의 사용 확인과 우회 금지는 [OPERATOR-BRIEF §4](OPERATOR-BRIEF.md#4-사용-확인)·[§5](OPERATOR-BRIEF.md#5-하지-않는-것)를 따른다. 엔진은 후보 gate와 독립 Task 리뷰 PASS 뒤 fetch한 main에 병합하고 필요한 병합 tree gate를 통과시킨다. `merge_validated {head:H,commit:N}`을 기록한 뒤 N을 main으로 non-force push하고, 성공한 merge run의 H..N 결과를 저장한 뒤에만 Task를 done으로 만든다. Goal 브랜치·착륙 worker·sync/fix Task는 없다. main 게시의 예외는 이 Task 병합과 등록·갱신된 설계의 `Design <goal-id>` commit이다. 사람이 `gh pr merge`하거나 직접 push하여 gate·리뷰를 우회하지 않는다.

리뷰 뒤 candidate 또는 후보 manifest가 바뀌면 기존 PASS를 새 대상의 증거로 쓰지 않는다. main이 움직이면 엔진은 새 head에서 병합 tree gate를 실행한다 (Task 리뷰는 다시 하지 않는다, §4.3-6). push 직전 main이 전진해 non-ff로 거부되면 같은 merge run에서 fetch부터 다시 한다. 충돌·병합 tree gate 실패는 해당 Task의 round로 돌아간다. Goal의 다른 Task가 모두 done이면 마지막 `goal-review`의 슬롯 밖 Goal review run이 Task별 병합 범위와 현재 main을 검토한다. pass면 그 Task를 attempt·merge 없이 바로 done으로 만들고, 지적이면 같은 Task가 round 1 `# Findings`부터 수정·gate·독립 리뷰·main 병합한다. Task가 하나인 Goal은 그 Task의 독립 리뷰가 Goal 리뷰다.

사람 쪽 **설계 리뷰의 PASS 뒤 등록은 설계 담당자**가 한다. 사용자 승인을 받아 Goal 카드(`design` 포함)로 등록한다. 엔진은 다음 tick에 설계를 main에 발행한 뒤 Task를 시작한다 (DESIGN §4.3-1, 별도 설계 PR 없음). 설계 채팅의 `# Design review` packet을 받은 reviewer run의 PASS는 그 자체로 등록 권한이 아니다. `review` 요청은 PASS 답과 등록 준비 안내를 보이고 사람의 등록 요청을 기다린다. 사용자가 명시적으로 등록을 요청한 `register` 출처만 리뷰 PASS 뒤 엔진이 그 판본을 등록한다 ([DESIGN §20.6](design/20-design-chat.md#206-독립-리뷰와-등록)). 지적이 있으면 설계자가 고친 새 판본으로 다시 리뷰하며, PASS와 등록 성공은 구별한다. 사람 쪽 등록 절차는 그대로다. 설계 리뷰 PASS는 구현 변경의 main 병합 승인이나 구현 완료가 아니다.

## 7. 리뷰 요청 메시지 예시 (운영 세션이 새 컨텍스트에 준다)

```text
igor-theora 저장소를 docs/core/REVIEW-PROTOCOL.md 절차대로 리뷰해줘.
종류: 설계 리뷰 | Task 리뷰 | Goal 리뷰(goal-review). Goal: <goal>, Task: <task, 해당할 때>.
Task 리뷰: 병합 대상 main, base: <sha>, candidate: <sha>, PR #<n, 있을 때>.
Goal 리뷰: 현재 main head <sha>, Task별 병합 범위 <task> <expected_old>..<new>와 해당 Goal 카드·Task spec·현재 파일 목록.
설계 리뷰: .theora/drafts/<goal-id>.md의 <판본>과 Goal 카드 <제공한 JSON>.
읽기 전용이면 제공된 gate 원문과 head를 대조하고 출처를 적어줘. 사람 쪽 원문은 첫 줄·끝줄 revision이 리뷰 head와 같고 둘 다 clean일 때만 증거야.
결과는 §5 형식으로, 이전 finding이 있으면 번호별 해결 여부와 미해결 reraises도 써줘.
```

## 8. 콘솔 화면 검수 (착륙 뒤, 운영자)

콘솔을 바꾼 Goal이 done이 되면 운영 세션이 UI를 새 판본으로 바꾼 뒤 headless Chromium/Edge로 1440×900, 1024×768, 390×844(CSS px) × 라이트·다크를 캡처한다. [UI 디자인 표준 §9](ui-design-standard.md#9-검수-체크리스트시각)와 [UI/UX 원칙 '검수할 때'](uiux-principles.md#검수할-때)의 항목을 영향 범위에서 확인하고, 확인한 항목과 확인하지 못한 항목(실제 터치, IME, 보조기기, 생소한 아이콘의 이해도)을 나눠 `.theora/evidence/<goal>/`에 남기며 캡처를 사용자에게 보낸다. 위반은 후속 Goal로 고친다.
