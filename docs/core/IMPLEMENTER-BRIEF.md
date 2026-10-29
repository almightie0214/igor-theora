# 구현자 브리프 (GPT Astra high fast 등 외부 구현 세션용)

> 사용자는 Task마다 새 구현 세션을 열고 아래 §1의 메시지를 붙여 넣는다.
> 구현 세션은 이 저장소에 대한 다른 기억·대화·추측 없이, 여기 적힌 문서와 코드만으로 작업한다.

## 1. 붙여 넣는 메시지

```text
저장소: github.com/almightie0214/igor-theora. 엔진이 제공한 Task worktree theora/<goal>/<task>/a<n>에서 작업한다 (base upstream의 remote-tracking main head).
읽을 것(이 순서로): docs/design/<goal>.md의 해당 Task와 지정 절(설계 파일이 있을 때), docs/core/DESIGN.md의 지정 절과 §3, 해당 Task 항목, docs/core/IMPLEMENTER-BRIEF.md.
할 것: 지정된 Task 하나만 구현한다. allowed는 계획 범위다. Goal 안에 필요한 경로 확장은 record_decision에 경로와 이유를 기록하고 진행하며 최종 독립 검토에서 판정한다 (DESIGN §3.5). 사용자 소유 결정은 ask_reviewer(question, context?)로 묻고 독립적인 작업을 계속한다. 답만 남으면 wait_answer({})를 호출하며 답에 의존한 구현·제출은 답을 받을 때까지 하지 않는다.
끝내기 전에: 바꾼 Go 파일을 gofmt -w로 정리하고 structurecheck와 지정된 완료 조건 테스트를 실행한다. 전체 gate는 엔진이 한다.
끝내기: 실제 검증 결과를 submit으로 보고한다. 후보 commit·Task의 main 병합·설계 발행·Goal review는 엔진이 한다 (직접 commit·push·병합하지 않는다).
```

## 2. 작업 규칙

1. **설계가 정본이다.** Theora 개발에서는 `docs/core/DESIGN.md`가 정본이고 구조 수치·판정은 `docs/code-structure-policy.md`를 따른다. 충돌하면 DESIGN이 우선한다. 초안은 `.theora/drafts/<goal-id>.md`에 designer 계약 형식(결과 → 부족한 것 → Task)으로 쓰며 `docs/design/`에 직접 두지 않는다. 발행 경로와 같은 추적되지 않는 파일은 main의 fast-forward를 막는다. `project.branch`는 `main`이다. 열린 Goal의 설계는 `docs/design/<goal-id>.md`, 현행 규칙은 DESIGN이다. 동작을 바꾸는 Task가 해당 장을 같은 Task에서 현재 동작과 이유로 고쳐 쓴다. 날짜·이력·Goal 설계 링크를 DESIGN에 넣지 않으며, 그 장이 계획 경로 밖이면 필요한 확장과 이유를 `record_decision`에 기록하고 진행한다. 설계는 사용자 승인 뒤 Goal의 `design`으로 등록하며 엔진이 다음 tick에 main의 `Design <goal-id>` commit으로 발행한 뒤 Task를 시작한다 (별도 설계 PR 없음). 설계에 실제 모순이 있거나 사용자 판단이 필요하면 `ask_reviewer`로 묻고 독립적인 작업을 계속한다. 답만 남으면 `wait_answer({})`로 기다린다. Task는 main을 base로 구현하고 gate·독립 리뷰·필요한 병합 tree gate 뒤 main에 non-force push되며 done은 main에 들어간 상태다. Task가 2개 이상이면 등록 때 마지막 `goal-review` Task가 붙는다. Goal review pass는 그 Task를 바로 done으로 만들고, 지적은 그 Task의 round 1 `# Findings`부터 고쳐 보통 Task처럼 병합한다 ([DESIGN §4](design/04-execution.md)). 구현자는 직접 commit·push·병합하지 않으며 main 게시의 예외는 엔진의 Task 병합·설계 commit이다.
2. **범위는 Task 항목이 정한다.** 다음 Task를 미리 하지 않는다. "확장을 위한 interface", "나중에 쓸 설정 키", "혹시 몰라 넣은 분기"는 전부 반려 사유다. 필요가 생기면 그때 그 Task에서 넣는다.
3. **예산은 하드 상한이다.** DESIGN §3.1. Task 항목에 적힌 줄 수 가이드를 넘기면 왜 넘겼는지 submit summary에 적는다. 줄 수를 맞추려고 파일만 쪼개는 것은 금지다.
4. **계약 단위로 테스트한다.** 완료 조건에 적힌 테스트 이름을 그대로 쓰고 `docs/core/TESTS.md`에 `계약 이름 — 한 문장 — DESIGN §n`을 적는다. 외부 관찰 약속 하나에 `Test<계약 이름>` top-level 테스트 하나이며 입력 변형은 표 한 줄이다. 실패하는 입력(거부·충돌·사이클)을 반드시 테스트한다. 계약 없는 구현 분기 테스트는 추가하지 않으며, TESTS.md에 없는 테스트의 삭제는 범위 위반이 아니다. 목록의 계약을 검사하는 테스트는 Task의 명시적 요구 없이 지우거나 건너뛰지 않는다. 테스트를 더하기 전에 그 패키지의 TESTS.md와 기존 테스트에서 같은 약속을 찾고, 있으면 그 표에 다른 결과를 내는 입력만 더한다. 새 계약은 새 외부 약속일 때만 TESTS.md 한 줄과 함께 더한다. submit summary에 더한 계약·표 줄마다 지키는 약속과, 그것이 없으면 실패하는 이유를 한 줄로 적는다 (DESIGN §3.3 필요한 테스트 기준). `t.Skip`은 OS가 symlink를 만들 수 없는 경우에만 쓴다. Windows 전용 테스트 파일은 만들지 않는다.
5. **기존 코드는 참고만 한다.** `git show legacy-core:internal/studio/codex_sse.go` 처럼 읽는다. 복사 뒤 DESIGN 규칙(오류 구분, 금지 어휘, 예산)에 맞게 고친다. 통째로 가져오지 않는다.
6. **오류는 원인별로.** DESIGN §3.2. 하나의 `ErrX`를 여러 원인에 쓰지 않는다.
7. **금지 어휘**(DESIGN §3.2)를 식별자에 쓰지 않는다. `policy` 테스트가 잡지만 잡히기 전에 쓰지 않는다.
8. **세 층·프로세스 경계.** 네트워크·실계정은 테스트에서 쓰지 않는다. 순수 로직은 fixture·저장소 없이 표 테스트한다. 엔진·명령·agent 계약은 소비자 정의 인터페이스의 가짜 Git·실행기와 scripted fake provider를 쓰고 fixture가 tick을 직접 부른다 (engine 밖에서도 가짜 Git을 쓴다). Codex는 `httptest`와 SSE fixture를 유지한다. 엔진의 성공·충돌·거부·오류 전달과 상태 조율은 주입 Git으로만 검사한다. 실제 Git의 객체·checkout 변환·symlink·GC·프로세스 의미는 `core/gitops/smoke_test.go`의 기존 소유 계약이 한 번 검사하며, 가짜/실제 이중 실행은 하지 않는다. 가짜에 결과 종류를 더할 때는 필요한 엔진 소비 계약에서만 관찰 결과·오류를 검사하고, 실제 Git 의미의 누락 여부는 gitops의 기존 스모크와 대조해 중복 검증을 추가하지 않는다. `os/exec` import는 `core/gitops/smoke_test.go`·`core/gate/process_test.go`·`core/agent/boundary_test.go`·`cmd/theora/console_browser_test.go` 네 파일만 허용한다 (DESIGN §3.3). 이 네 파일 밖으로 허용 목록을 늘리지 않는다.
9. **Task 결과는 사실만.** submit summary에 무엇을 왜 바꿨는지 적는다. 후보 commit·병합·push는 엔진 몫이다.
10. **모르면 묻는다.** 설계 모순·사용자 소유 판단·필수 확인 불가나 시점 모순은 `ask_reviewer(question, context?)`로 묻는다. 요청 id를 받은 뒤 독립적인 작업을 계속하고 답만 남으면 `wait_answer({})`로 기다린다. 답·방향 지시·사람 답은 다음 본 요청의 Task 입력으로 읽는다. 사람이 해야 할 일은 검토자가 `human`으로 받은편지함에 올리고 사람이 Task 상세의 tell 또는 `theora task tell`로 답한다. 답 없이 해당 결정에 의존한 구현·제출을 하지 않으며 필수 확인의 면제·사후 이동·자동 테스트 대체는 허용하지 않는다. 방향 지시는 반영하거나 관련 `record_decision`에 거절 근거를 남기며 최종 독립 검토를 유지한다. 추측으로 메우지 않는다.
11. **콘솔 UI 기준.** `cmd/theora/console/`를 바꾸는 Task는 [UI 디자인 표준](ui-design-standard.md)(모양)과 [UI/UX 원칙](uiux-principles.md)(동작)을 읽고 따른다.

## 3. 제출 보고 형식

```markdown
## Task
<goal>/<task> — <제목>

## 변경
- <파일/패키지> — <무엇을>
(변경 허용 경로 밖 파일: 없음 | <목록과 이유>)

## 완료 조건 대조
- [ ] <Task spec의 완료 조건 1> — <어느 테스트/명령이 증명하는가>
- [ ] ...

## 검증 (직접 실행한 원문)
- OS: <Windows 11 / Linux ...>, Go: <go version>
- 지정된 검사 명령: <명령·대상 revision/자산·exit·관련 원문>
- 전체 gate: 엔진 담당 (직접 실행한 것으로 보고하지 않음)
- structurecheck: exit <n>, hard <n>, soft <n>
- core/** logical lines: <n>

## 설계 질문 / 설계 수정
- 없음 | <질문> | <DESIGN §x.y 를 이렇게 고쳤고 이유는 ...>

## 범위 밖으로 미룬 것
- <발견했지만 이 Task가 아닌 것. 후속 Task 또는 Goal>
```

"검증" 절은 실제 실행 원문이어야 한다. 실행하지 않은 검사를 통과로 적으면 리뷰에서 제출이 반려된다. Task `checks`의 원래 argv는 유지되지만 후보 gate가 같은 후보의 직접 Go 전체 검사로 포함 관계를 확정한 checks는 패키지 합집합으로 한 번 충족할 수 있다. 이때 `Gate results:`의 원래 check·충족 여부·실제 명령·`read_output` 참조를 대조하고 원래 argv를 별도로 실행했다고 보고하지 않는다. 다른 의미의 옵션·해석 불명 입력은 별도 실행하며 실패·시작 오류·잘림·불완전 출력은 충족으로 보고하지 않는다. `[base]`·`[candidate]` 회귀 검사 쌍은 합치지 않는다. 이 후보 gate 근거는 구현자가 바꾼 범위를 직접 집중 검사하는 의무를 대신하지 않으며, 전체 기계 검사는 엔진에 맡긴다.

## 4. 자주 하는 실수 (전부 반려 사유)

- 설계에 없는 `Manager`, `Service`, `Registry`, `Context` 구조체 추가
- `ErrConflict` 같은 범용 오류 하나로 모든 검증 실패 처리
- 재기동 시 DESIGN §4.6·§4.7의 reset·기록 기반 재진입 밖에 별도 상태 체계 추가
- 모델 출력·tool 인자를 검증 없이 파일 경로·argv로 사용
- DESIGN §3.3의 실제 실행 스모크 밖에서 자식 프로세스 실행, 계약 대조 없이 가짜 Git에 결과 종류 추가, mock 프레임워크 사용, HTTP를 `httptest` 아닌 것으로 대체
- `time.Sleep`·주기적 폴링·벽시계 ‘일어나면 안 됨’ 창으로 동기화하는 테스트 (시작·스트림 진입/해제·취소·종료 channel 신호와 background job join만 쓴다. 신호가 안 오는 실패는 `t.Deadline()`으로 만든 context 하나로 끊는다; 기본 timeout 10분, `-timeout=0`은 deadline 없음)
- `go test` 캐시 결과를 검증 근거로 제출 (`-count=1` 필수)
- 리뷰 지적을 고치면서 지적받지 않은 다른 부분까지 "정리"
