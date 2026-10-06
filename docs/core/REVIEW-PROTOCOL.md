# Phase 1 PR 리뷰 절차

> 이 문서는 **아무 문맥도 없는 새 리뷰 세션**이 그대로 따라 할 수 있도록 쓴다.
> 리뷰어는 이 문서, [`DESIGN.md`](DESIGN.md), [`TASKS.md`](TASKS.md)의 해당 Task 항목, 그리고 PR의 실제 diff와 자기가 직접 돌린 명령 결과만을 근거로 판정한다.
> 구현자의 PR 설명·commit 메시지·댓글은 대조할 주장이지 근거가 아니다.

## 0. 입력

리뷰 요청자는 다음을 준다. 빠진 것이 있으면 리뷰를 시작하지 않고 요청한다.

- PR 번호 (base는 `core/p1`, 설계 PR만 `main`)
- Task id (`P1-Tnn`)

## 1. 준비 (명령을 그대로 실행한다)

```bash
git fetch origin core/p1 <pr-head-branch>
git checkout <pr-head-branch>
git log --oneline origin/core/p1..HEAD          # 이 PR의 커밋
git diff --stat origin/core/p1...HEAD           # 변경 파일 목록
```

읽는 순서: `DESIGN.md` 전체 → `TASKS.md`의 해당 Task 항목 → diff 전체. diff를 읽기 전에 설계를 읽는다.

## 2. 기계 검사 (전부 직접 실행, 결과를 verdict에 붙인다)

```bash
go run ./cmd/theora gate                         # theora.gate.json 전부 (DESIGN §16.6). 명령별 exit code가 출력된다
go test ./core/policy/ -count=1 -v 2>&1 | tail -20
```

하나라도 실패하면 **그 자체로 `changes_requested`** 다. 실패 원문을 finding에 붙인다. "Windows에서는 통과한다"는 PR 설명은 Linux 실패를 면제하지 않는다 (DESIGN §3.2: 모든 테스트는 양쪽에서 통과).

추가로 Task 항목의 **완료 조건에 이름이 적힌 테스트**가 실제로 존재하고 돌아가는지 확인한다:

```bash
go test ./core/<pkg>/ -run '<TestName>' -count=1 -v
```

이름이 없거나 `t.Skip`되거나 본문이 비어 있으면 blocking.

## 3. 범위 검사

- `git diff --stat`의 모든 파일이 Task 항목의 **변경 허용 경로** 안에 있는가. 밖에 있는 파일이 하나라도 있으면 blocking (예외: Task 항목이 "문서 동기화"를 허용한 `docs/core/DESIGN.md`·`TASKS.md`의 수정. 이 경우 수정이 설계 변경인지 오타 수정인지 판정하고, 설계 변경이면 PR 설명에 이유가 있어야 한다).
- Task 항목의 **범위 밖** 목록에 있는 것이 들어왔는가. 들어왔으면 blocking. "미리 해 두면 편해서"는 이유가 아니다.
- DESIGN §1.3(Phase 2 항목), §3.2 금지 어휘, §2.2 import 규칙 위반이 있는가. policy 테스트가 잡지 못한 위반도 사람이 본다.

## 4. 적대적 읽기 (diff 전체를 한 줄씩)

각 항목에 대해 "어떤 입력·상태에서 이 코드가 틀리는가"를 묻고, 재현 조건을 적을 수 있을 때만 finding으로 만든다.

- **설계 대조.** DESIGN의 해당 절(상태 전이 표, attempt 절차 순서, 실패 enum, SQL schema, tool 표, 헤더·본문 형식, git 명령 규칙)과 코드가 글자 단위로 같은가. 다르면 코드가 틀렸거나 설계가 틀렸다. 둘 중 무엇인지 판정하고, 설계가 틀렸다면 설계 수정이 같은 PR에 있는지 본다.
- **오류 처리.** 범용 sentinel 재사용, 오류 삼킴(`_ = err`), 오류를 로그만 하고 계속 진행, 오류 문자열에 토큰·절대 경로 노출.
- **동시성.** mutex 없이 공유되는 map/slice, ctx를 받지 않는 blocking 호출, goroutine 누수(종료 경로), 자식 프로세스 그룹 종료 누락.
- **Git.** `--force`·`reset --hard`·`clean`·`push`의 존재, `update-ref`에 expected_old 누락, 사용자 worktree를 건드리는 경로, hooks 비활성화 누락.
- **파일시스템.** worktree 밖 경로 탈출(`..`, 절대 경로, symlink), `.git`·`.theora` 접근, 임시 파일 정리.
- **테스트 품질.** 테스트가 실제 요구를 검증하는가, 아니면 구현을 반복 기술하는가. 실패해야 하는 입력(사이클, 중복 id, 거부되어야 할 경로, conflict)이 테스트에 있는가. fake가 production 코드 경로를 우회하는가.
- **예산.** 파일·함수가 권장 상한을 넘으면 PR 설명에 사유가 있는가. 하드 상한 초과는 structurecheck가 잡지만, "분할만 하고 책임은 그대로"인 기계적 쪼개기는 사람이 잡는다.
- **단순화 위반.** DESIGN §1.2에서 "없음"으로 적은 것(재개, 정산, lease, 복구 계층)이 다른 이름으로 들어와 있는가. interface·추상화·설정 키가 설계에 없는데 추가됐는가.

## 5. Verdict

GitHub PR review로 남긴다. 형식:

```text
## Verdict: PASS | CHANGES_REQUESTED

### 기계 검사
- theora gate: exit <n>  (실패 시 원문 발췌)
- 완료 조건 테스트: <이름> PASS/FAIL ...
- structurecheck: exit <n>, hard <n>, soft <n>
- core/** logical lines: <n> / 15000

### Blocking findings
1. <file:line> — <무엇이 틀렸고 어떤 입력에서 드러나는가> — 설계 근거: DESIGN §x.y
...

### Minor (verdict에 영향 없음)
- ...

### 범위
- 허용 경로 밖 파일: 없음 | <목록>
```

- `PASS`는 "Blocking findings가 0개이고 기계 검사가 전부 통과"일 때만이다. 다른 의미는 없다.
- `CHANGES_REQUESTED`에는 blocking finding이 1개 이상 있어야 한다. 취향·스타일·장래 아이디어는 blocking이 아니다.
- 리뷰어는 코드를 고치지 않는다. 수정은 구현자가 같은 PR에 커밋하고, 다음 리뷰 세션은 **이전 finding의 해결 여부**를 먼저 확인한 뒤 새 커밋의 diff만 다시 §4로 읽는다.
- 리뷰어가 설계 자체의 결함을 발견하면 blocking finding으로 적되 "설계 결함"이라고 표시한다. 구현자는 그 Task 안에서 DESIGN을 고치는 커밋을 추가할 수 있고, 리뷰어는 그 설계 수정도 검토한다.

## 6. 병합

병합은 OPERATOR-BRIEF 6절대로 한다: PASS 뒤 세션이 병합한다 (사용자 상시 위임, OPERATOR-BRIEF 6-8). 조건: 최신 head에 `PASS` 리뷰가 있고, 그 리뷰 이후 커밋이 없다. 리뷰 뒤에 커밋이 추가되면 다시 리뷰한다. squash 여부는 자유이나 `--force` push로 리뷰된 head를 바꾸는 것은 리뷰 무효다. 통합 브랜치 → `main` PR은 `project.release_branch`가 설정되면 DESIGN §17.9의 release가 같은 조건(head gate, reviewer run의 PASS, 리뷰한 head 뒤 커밋 없음)으로 리뷰·병합한다.

## 7. 리뷰 요청 메시지 예시 (사용자가 새 세션에 붙여 넣는다)

```text
igor-theora 저장소 PR #<n> 을 docs/core/REVIEW-PROTOCOL.md 절차대로 리뷰해줘.
Task: P1-T<nn>. base 브랜치: core/p1. 리뷰 결과는 PR review로 남겨줘.
```
