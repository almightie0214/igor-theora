# PR 리뷰 절차

> 이 문서는 **아무 문맥도 없는 새 리뷰 세션**이 그대로 따라 할 수 있도록 쓴다. 따르는 쪽은 둘이다: 운영 세션이 새 컨텍스트로 띄운 사람 쪽 리뷰어(예: read-only Codex 세션)와 Theora의 reviewer run(`roles/reviewer/agent.md`가 이 문서를 가리킨다). 둘이 다른 곳은 그 자리에 적었다.
> 리뷰어는 이 문서, Goal 카드·Task spec·`allowed`(착륙 리뷰는 `# Goal`, 설계 리뷰는 Goal별 설계 파일과 Goal 카드), spec이 가리키는 [`DESIGN.md`](DESIGN.md)의 절과 §3, 실제 diff, 실행한 검사의 원문만을 근거로 판정한다.
> 구현자의 PR 설명·commit 메시지·댓글·`submit.summary`는 대조할 주장이지 근거가 아니다.

## 0. 리뷰 종류와 입력

| 종류 | head → base | 수용 기준 |
| --- | --- | --- |
| Task 리뷰 | 작업 브랜치(엔진은 candidate commit) → Goal 브랜치 `goal/<goal>` | Goal 카드의 Goal spec과 해당 Task spec·`allowed`(읽을 DESIGN 절, 완료 조건 테스트, 변경 허용 경로) |
| sync Task 리뷰 | sync Task candidate → Goal 브랜치 `goal/<goal>` | Goal 카드·sync Task spec. 충돌 파일별 Goal head와 main commit 두 부모 쪽 diff를 모두 읽고 양쪽 변경과 해소를 판정한다 ([p2-goal-branch §4-5](../design/p2-goal-branch.md)) |
| Goal 리뷰 (착륙) | `goal/<goal>` → `main` | `merge-base(main, head)..head` 전체. 해당 Goal 카드의 title·spec·design과 Task spec·merged_commit, 이전 착륙 리뷰의 findings·`prior`. 동기화한 Goal head가 그대로 main에 ff push된다고 보고 main과의 상호작용까지 판정한다. 설계 파일도 같은 PR에 든다 |
| 설계 리뷰 | 등록 전 설계안 (별도 설계 PR 없음) | Goal별 설계 파일 `docs/design/<goal-id>.md`와 Goal 카드, 고치는 DESIGN 절·인용 결정·사용자 결정 |

리뷰 요청자는 종류, Goal id, head(설계 리뷰는 설계안 판본)를 준다. 코드 리뷰는 PR 번호·base, Task 리뷰는 Task id도 준다. 빠진 것이 있으면 리뷰를 시작하지 않고 요청한다. reviewer run의 입력은 packet이다: `# Goal`·`# Task`(착륙 리뷰는 `# Landing`·`# Goal`), `# Repository`(base·candidate commit, diff 통계, gate 결과), `# Implementer claims`, `# Prior findings`(있으면).

sync Task의 `# Main synchronization review`에서는 충돌 파일마다 `git diff <Goal head> <candidate> -- <파일>`과 `git diff <main commit> <candidate> -- <파일>`을 모두 본다. 한쪽을 그대로 고른 해소가 사라지는 combined diff(`--cc`)는 쓰지 않는다. 충돌 파일 밖의 변경(fix round 포함)도 Goal head..candidate의 목록과 diff로 검토한다. 해소의 의미 검증은 해당 Task의 gate가 한다.

## 1. 준비

코드 리뷰의 변경 이력을 확인한다 (설계 리뷰는 제공된 설계안과 Goal 카드를 읽는다):

```bash
git fetch origin <base> <head-branch>
git log --oneline origin/<base>..origin/<head-branch>        # 이 PR의 커밋
git diff --stat origin/<base>...origin/<head-branch>         # 변경 파일 목록
```

reviewer run은 이 명령 대신 `# Repository`와 `diff` tool(base..candidate)을 쓴다.

Goal 카드의 출처는 엔진 리뷰의 packet, 사람 쪽의 `.theora/goals/` Goal JSON 또는 store다. 로컬 등록 카드가 정본이고 issue·PR 본문은 사본이다. reviewer run은 `.theora/`를 직접 읽지 않고 packet을 쓴다.

읽는 순서: Goal별 설계 파일과 Goal 카드·Task spec·`allowed`(착륙 리뷰는 `# Goal`) → spec이 가리키는 DESIGN 절, §3(예산·규칙), §1.2·§1.3(단순화·미룬 것) → diff 전체(설계 리뷰는 설계안 전체). diff를 읽기 전에 설계를 읽는다. **DESIGN.md는 목차다. 필요한 절의 파일만 읽는다** (`docs/core/design/`, DESIGN §12). spec이 절을 가리키지 않으면 목차에서 변경 파일이 속한 절을 찾아 해당 파일을 읽는다.

diff가 이 문서나 `roles/reviewer/agent.md`를 바꾸면 base의 판본으로 판정한다. 리뷰받는 PR이 자기 리뷰 기준을 바꾸지 못한다. 그 변경 자체는 설계 변경으로 §4에서 읽는다.

## 2. 기계 검사

리뷰 증거용 사람 gate는 전체 테스트를 선택하는 `theora gate --all`을 권한다.

merge 조건의 기계 검사는 `theora gate`(또는 `go run ./cmd/theora gate`) 하나다. 저장소 루트의 `theora.gate.json`을 실행하며(DESIGN §16.6) build·vet·전체 테스트·structurecheck(gofmt 포함)가 들고, 전체 테스트에 `core/policy`(import 방향, §3.1 줄 수, §3.2 금지 어휘 등 §3.4)가 든다.

- 하나라도 실패하면 **그 자체로 `CHANGES_REQUESTED`** 다. 실패 원문을 finding에 붙인다. "Windows에서는 통과한다"는 설명은 Linux 실패를 면제하지 않는다 (DESIGN §3.2: 모든 테스트는 양쪽에서 통과).
- **명령을 실행할 수 있는 리뷰어**는 PR head에서 직접 돌린다.
- **실행할 수 없는 리뷰어**(reviewer run: 엔진이 gate를 돌려 결과를 packet에 넣는다. read-only 세션)는 제공된 원문을 증거로 쓴다: packet의 gate 결과, 또는 작성자가 직접 돌린 원문. verdict에 출처와 head를 적는다. 원문이 없거나 다른 head의 것이면 그 검사를 통과로 적지 않고 요청한다. 실행하지 않은 검사를 통과로 적지 않는다.
- **사람 쪽 gate 증거**(직접 실행·작성자 원문)는 `theora gate` 출력의 첫 줄과 끝줄이 모두 `revision: <리뷰하는 HEAD의 40자 SHA> clean`일 때만 유효하다. 두 revision이 리뷰 head와 같고 둘 다 clean이어야 한다. `none`·`unknown`·`dirty`, 두 줄의 불일치·누락은 증거가 아니다. 유효한 원문을 요청하고 통과로 적지 않는다. exit 0만으로 head의 검사를 확인했다고 보지 않는다.
- **엔진 gate 증거**는 packet의 gate run에 기록된 candidate commit과 결과로 head를 대조한다. 사람 쪽 revision 줄 규칙으로 이를 대체하지 않는다.
- 착륙 리뷰의 gate는 기본적으로 main 동기화 뒤 Goal head 전체에 실행한다 (p2-goal-branch §4-3). 예외는 `limits.land_gate=false`의 명시적 생략이다 (DESIGN §11, [p2-land-gate-switch §1](../design/p2-land-gate-switch.md)): land result의 `gate: "skipped"`와 packet의 "착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다"를 확인하고 verdict에 생략 상태·출처·head를 적는다. `skipped`는 실행·exit 0·통과 증거가 아니며 Task gate 결과를 동기화한 Goal head의 gate 증거로 대신 쓰지 않는다. 이 설정에 따른 생략 자체는 blocking이 아니고 Goal 리뷰·ff push는 계속한다. Task gate는 생략하지 않는다. 그 밖의 gate 원문 누락·실패·head 불일치는 위 증거 규칙을 그대로 따른다.

완료 조건에 **이름이 적힌 테스트**가 실제로 있는지 확인한다. 실행할 수 있으면 `go test ./<pkg>/ -run '<TestName>' -count=1 -v`, 아니면 소스에서 확인한다. 이름이 없거나 `t.Skip`되거나 요구를 단언하지 않으면 blocking.

## 3. 범위 검사

- Task의 `allowed`가 비어 있지 않으면 `# Changes outside allowed paths`가 범위 판정의 목록이다. `diff --stat`의 모든 파일과 대조한다. `allowed`가 없거나 빈 목록이면 spec 산문의 **변경 허용 경로**로 판정한다. `# Changes outside declared touches`는 스케줄 선언과의 차이를 알리는 정보일 뿐이며 `touches`를 허용 경로 대신 쓰지 않는다.
- 허용 경로 밖 파일은 blocking이다. 예외는 spec이 명시적으로 허용했거나 DESIGN §3.5의 딸린 변경인 경우뿐이다. spec이 문서 동기화를 허용한 DESIGN·TASKS 수정은 설계 변경인지 오타 수정인지 판정하고, 설계 변경이면 이유를 확인한다. §3.5의 딸린 변경(계약 변경으로 깨진 기존 테스트의 준비 부분, 같은 디렉터리 production의 확인된 원인 수정과 회귀 테스트 또는 기계적으로 딸린 선언)은 submit `adjacent`의 파일별 `file`·`rule`(`1`·`2a`·`2b`)·`reason`(packet에 표시)이 diff와 맞으면 범위 위반이 아니다. 근거가 없거나 §3.5의 제한(spec이 요구하지 않는 단언·기대값·timeout 변경, 테스트 삭제, 다른 패키지 production, 새 API·전역 상태·goroutine·플랫폼 분기·의존성·재시도·오류 무시·fallback 등)에 걸리면 blocking이다.
- `allowed`가 있으면 packet의 파일별 `test`·`same-dir`·`other` 및 `근거 없음`·`§3.5 밖`·`rule <n>: <reason>` 대조를 읽는다. `other`는 §3.5가 덮지 않는다. `same-dir`는 rule `2a`·`2b`만, `test`는 `1`·`2a`만 해당하며 `2a` 테스트에는 같은 디렉터리의 `2a` production 항목이 있어야 한다. 기계 대조가 맞아도 reviewer는 내용(1은 준비 부분만인지, 2a 회귀 테스트는 수정 없이 실패하는지, 2b는 선언뿐인지)을 검토한다. `allowed`가 비었으면 기계 대조 없이 `# Adjacent changes`에 실린 항목을 산문 spec과 §3.5로 판정한다.
- 열린 Goal spec의 허용 경로가 `docs/core/DESIGN.md`의 §N 문장이면 분할 뒤에는 §N을 담은 `docs/core/design/` 파일을 뜻한다. 기존 touches(`docs/core/DESIGN.md`)는 새 파일을 덮지 않으며, 동시 수정은 §17.32의 충돌 round가 푼다.
- 열린 spec의 "§3.1 상한 기록" 요구는 `theora.budget.json`의 해당 값을 측정값으로 갱신하는 것으로 읽는다 (이력은 git log에 남긴다).
- spec의 **범위 밖**, 다음 Task의 선구현, DESIGN §1.3에서 미룬 것이 들어왔는가. 들어왔으면 blocking. "미리 해 두면 편해서"는 이유가 아니다.
- `theora.gate.json` 변경은 spec이 요구할 때만 허용한다 (DESIGN §12·§16.6).
- §3.2 금지 어휘·§2.2 import 규칙 위반을 policy 테스트가 잡지 못한 곳(문자열로 만든 이름, 문서의 필수 테스트 이름)도 본다.
- 설계 리뷰: 설계안의 Task별 허용 경로가 필요한 변경을 모두 담는가. 테스트가 파싱하는 블록(§5 schema, §11 설정)을 바꾸면 그 테스트도 통과해야 한다. 새 Goal·Task를 정의하면 [OPERATOR-BRIEF](OPERATOR-BRIEF.md) 2절 체크리스트(금지어 없는 테스트 이름, 필요한 파일을 다 담은 허용 경로, 읽을 DESIGN 절 번호)를 적용한다.
- 착륙 리뷰: 해당 Goal과 무관한 변경이 있으면, 사람 리뷰어는 `git log`로 그 출처(어느 Task·설계 commit이 넣었는가)를 확인한다. reviewer run은 이력을 볼 수 없으므로(`diff`는 고정된 `merge-base(main, head)..head`) 그 변경을 해당 Goal 설계와 DESIGN의 해당 절에 대조해 내용만 판정하고, 출처를 확인하지 못했다는 한계를 summary에 적는다. 출처를 모른다는 것만으로는 blocking이 아니다.

## 4. 적대적 읽기 (diff 전체를 한 줄씩)

각 항목에 대해 "어떤 입력·상태에서 이 코드가 틀리는가"를 묻고, 재현 조건을 적을 수 있을 때만 finding으로 만든다. 다른 곳에 이미 있는 방어를 확인한 뒤 누락을 보고한다.

- **설계 대조.** DESIGN의 해당 절(상태 전이 표, attempt 절차 순서, 실패 enum, SQL schema, tool 표, 헤더·본문 형식, git 명령 규칙)과 코드가 글자 단위로 같은가. 다르면 코드가 틀렸거나 설계가 틀렸다. 어느 쪽인지 판정하고, 설계가 틀렸다면 설계 수정이 같은 PR에 있는지 본다.
- **오류 처리.** 범용 sentinel 재사용, 오류 삼킴(`_ = err`), 오류를 로그만 하고 계속 진행, 오류 문자열에 토큰·절대 경로 노출, 일시 장애와 거부의 잘못된 분류.
- **동시성.** mutex 없이 공유되는 map/slice, ctx를 받지 않는 blocking 호출, goroutine 누수(종료 경로), 자식 프로세스 그룹 종료 누락, §3.2 허용 목록 밖의 goroutine.
- **Git.** `--force`·`reset --hard`·`clean`·허용 밖 `push`의 존재, `update-ref`에 expected_old 누락, 사용자 worktree를 건드리는 경로, hooks 비활성화 누락.
- **파일시스템.** worktree 밖 경로 탈출(`..`, 절대 경로, symlink), `.git`·`.theora` 접근, 임시 파일·임시 저장소 정리.
- **재기동.** 실행 중 중단·재시작 뒤의 상태: `running`으로 남은 run, 메모리에만 있던 답·대기·비교 집합, 남은 worktree. §4.6 reset과 §17.2 재진입이 그것을 닫거나 잇는가.
- **운영과의 동거.** 테스트·gate가 같은 머신에서 도는 운영 엔진의 자원을 건드리는가: 고정 포트(UI 7470), 실제 `.theora/data`·`config`·`runtime`, 사용자 홈의 자격 파일, 실제 provider·`gh`·네트워크(§3.3: `THEORA_LIVE` 밖에서는 network 없음).
- **테스트 품질.** 테스트가 실제 요구를 검증하는가, 아니면 구현을 반복 기술하는가. 실패해야 하는 입력(사이클, 중복 id, 거부되어야 할 경로, conflict)이 있는가. fake가 production 코드 경로를 우회하는가. 전체 테스트 시간 상한(§3.3)을 깎아 먹는 대기가 있는가.
- **예산.** 파일·함수가 권장 상한을 넘으면 PR 설명에 사유가 있는가. 상한을 올린 PR은 측정 근거와 이전 값을 §3.1에 남겼는가. "분할만 하고 책임은 그대로"인 기계적 쪼개기는 사람이 잡는다.
- **단순화 위반.** DESIGN §1.2에서 "없음"으로 적은 것(별도 정산 상태, conflict 자동 복구, 전역 reservation, Room·Plugin)과 §1.3에서 미룬 것이 다른 이름으로 들어와 있는가. interface·추상화·설정 키가 설계에 없는데 추가됐는가.
- **설계 리뷰.** 새 문장이 코드·다른 절과 모순되지 않는가. 바뀌는 문장의 목록이 실제로 바뀐 곳과 같은가. 숫자(상한, 길이, 시간)가 측정이나 결정에 근거하는가. 다음 넷을 반드시 묻는다:
  1. 엔진 밖 행위자(사람의 push, GitHub, 다른 세션)와의 경합에서 보장이 서버·저장소 수준에서 성립하는가.
  2. 엔진이 자기 자신을 바꾸는 경우 중간 상태의 엔진이 실행되지 않는가. 재빌드 시점과 활성화 확인이 정해져 있는가.
  3. 지금 운영 상태(진행 중 run, 과거 Goal, 옛 설정·파일)에서 새 규칙으로 넘어가는 절차가 있는가.
  4. 진행 중이거나 등록된 다른 Goal의 spec·허용 경로·touches와 충돌하지 않는가.

## 5. Verdict

사람 쪽 판정은 아래 형식으로 쓴다. reviewer run의 `submit_review`는 verdict·findings·summary·`prior`로 내고 각 finding에 필요한 `reraises`를 붙인다. 착륙 리뷰의 Goal PR 코멘트는 엔진이 쓴다 (p2-goal-branch §5-4).

```text
## Verdict: PASS | CHANGES_REQUESTED

### 기계 검사
- theora gate: exit <n> | skipped (착륙만, limits.land_gate=false)  (출처: 직접 실행 | 작성자 원문 | packet, head <sha>. 실패 시 원문 발췌; skipped는 미실행이며 통과 아님)
- 사람 쪽 증거 (실행한 gate만): 첫 줄 revision: <sha> clean / 끝줄 revision: <sha> clean
- 완료 조건 테스트: <이름> PASS/FAIL ...

### 이전 finding 해결 여부 (prior)
| 직전 리뷰 번호 | resolved (true/false) | reason (diff·gate 근거 또는 확인 불가 사유) |
| --- | --- | --- |
| <n> | <true/false> | <근거> |
(이전 finding이 없으면 없음)

### Blocking findings
1. <file:line> — <무엇이 틀렸고 어떤 입력에서 드러나는가> — 설계 근거: DESIGN §x.y — reraises: <미해결 직전 번호, 새 지적이면 생략>
...

### Minor (verdict에 영향 없음)
- ...

### 범위
- 허용 경로 밖 파일: 없음 | <목록과 spec·adjacent 근거>   (착륙 리뷰는 해당 Goal)
```

`submit_review`의 `prior`는 `# Prior findings`가 있으면 직전 리뷰 findings 목록의 번호(매 리뷰 1부터 새로 매김)마다 정확히 한 항목 `{"finding": n, "resolved": true|false, "reason": "..."}`을 담는다. dispositions의 번호를 다시 세지 않는다. 이전 finding이 없으면 `prior: []`다. diff·gate로 해결을 확인할 수 없으면 `resolved:false`와 확인 불가 사유를 쓴다. 미해결 번호마다 정확히 한 새 finding에 `reraises: n`을 붙인다. 해결된 번호는 다시 올리지 않는다. 사람 쪽도 위 표에 원래 번호를 모두 쓰고, 미해결 지적의 새 번호 옆에 `reraises`로 직전 번호를 적는다.

착륙 리뷰 코멘트의 기계 검사는 실행한 gate 명령별 exit code이며, 명시적 생략이면 §2의 skipped 상태를 적는다. head는 끝줄에 적는다. 구조화된 `prior`·`reraises`는 review·land run result에 남는다.

- `PASS`는 "Blocking findings가 0개이고 요구되는 기계 검사가 전부 통과"일 때만이다. 착륙에서 §2의 `limits.land_gate=false`에 따라 명시적으로 skipped인 gate만 이 통과 요구에서 제외한다. 생략을 통과로 주장하지 않으며, 다른 검사 실패나 실제 blocking finding을 면제하지 않는다.
- `CHANGES_REQUESTED`에는 blocking finding이 1개 이상 있어야 한다. 취향·스타일·장래 아이디어는 blocking이 아니다.
- 리뷰어는 코드를 고치지 않는다. 수정은 구현자가 같은 Task의 fix round에서 한다 (착륙 리뷰는 같은 Goal의 fix Task, p2-goal-branch §4-4). 다음 리뷰는 **이전 finding의 해결 여부**를 원래 번호로 먼저 `prior`에 판정하고, 미해결은 `reraises`로 다시 올린 뒤 새 커밋의 diff를 §4로 읽는다. 새로 넣는 것은 blocking뿐이다.
- 리뷰어가 설계 자체의 결함을 발견하면 blocking finding으로 적되 "설계 결함"이라고 표시한다. 설계 수정은 Task가 명시적으로 허용한 범위에서만 한다. 허용하지 않은 설계 변경은 구현자가 `ask_user`로 판단을 요청하며, 승인된 설계 수정도 리뷰어가 검토한다.
- 사람 쪽 코드 리뷰는 PR에 남긴다. gh 로그인이 PR 작성자와 같으면 승인 리뷰를 쓸 수 없으므로 `gh pr comment <n> --body-file <file>`(또는 `gh pr review <n> --comment`)로 남기고 첫 줄의 Verdict가 판정이다. 등록 전 설계 리뷰는 §5 판정을 설계 담당자에게 전달한다 (별도 설계 PR 없음).

## 6. 병합

병합은 OPERATOR-BRIEF 6절의 **엔진 착륙**이다 (사용자 상시 위임, OPERATOR-BRIEF 6-8). Task 리뷰의 병합은 엔진이 Goal 브랜치 `goal/<goal>`에 한다 (DESIGN §4.3). Task가 모두 done이면 착륙 worker가 main 동기화 → 동기화한 Goal head gate(§2의 설정에 따른 명시적 생략 가능) → 필요한 Goal 리뷰의 PASS 뒤 **검증한 head를 main에 force 없이 ff push**한다 (p2-goal-branch §4-3). main 직접 push 금지의 유일한 예외다. 사람이 `gh pr merge`하거나 직접 push하여 이 절차를 우회하지 않는다.

리뷰 뒤 head가 바뀌면 기존 PASS를 새 head의 증거로 쓰지 않는다. 착륙 gate는 기본적으로 매번 실행하되 `limits.land_gate=false`이면 §2처럼 skipped로 기록한다. Goal 리뷰의 재실행·sync만 바뀐 경우의 리뷰 생략은 p2-goal-branch §4-3의 규칙을 따르며, gate 설정과 별개다. push 직전에 main이 전진하면 서버가 non-ff push를 거부하고 엔진은 동기화부터 다시 한다. 동기화 충돌·gate 실패·리뷰 지적은 같은 Goal의 sync·fix Task로 돌아간다. 설계 파일은 같은 Goal PR에 포함되며 별도 설계 PR을 열지 않는다.

사람 쪽 **설계 리뷰의 PASS 뒤 등록은 설계 담당자**가 한다. 사용자 승인을 받아 Goal 카드(`design` 포함)로 등록한다 (p2-goal-branch §6). 설계 리뷰 PASS는 main 병합 승인이나 구현 완료가 아니다.

## 7. 리뷰 요청 메시지 예시 (운영 세션이 새 컨텍스트에 준다)

```text
igor-theora 저장소를 docs/core/REVIEW-PROTOCOL.md 절차대로 리뷰해줘.
종류: 설계 리뷰 | Task 리뷰 | sync Task 리뷰 | Goal 리뷰(착륙). Goal: <goal>, Task: <task, 해당할 때>.
코드 리뷰: PR #<n>, base: goal/<goal> (착륙은 main), head: <sha>.
설계 리뷰: docs/design/<goal-id>.md의 <판본>과 Goal 카드 <제공한 JSON>.
읽기 전용이면 제공된 gate 원문과 head를 대조하고 출처를 적어줘. 사람 쪽 원문은 첫 줄·끝줄 revision이 리뷰 head와 같고 둘 다 clean일 때만 증거야.
결과는 §5 형식으로, 이전 finding이 있으면 번호별 해결 여부와 미해결 reraises도 써줘.
```
