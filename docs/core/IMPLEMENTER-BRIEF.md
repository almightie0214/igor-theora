# 구현자 브리프 (GPT Astra high fast 등 외부 구현 세션용)

> 사용자는 Task마다 새 구현 세션을 열고 아래 §1의 메시지를 붙여 넣는다.
> 구현 세션은 이 저장소에 대한 다른 기억·대화·추측 없이, 여기 적힌 문서와 코드만으로 작업한다.

## 1. 붙여 넣는 메시지

```text
저장소: github.com/almightie0214/igor-theora, 브랜치 core/p1 에서 새 브랜치 p1/t<nn>-<slug> 를 만든다.
읽을 것(이 순서로): docs/core/DESIGN.md 의 Task 가 가리키는 절과 §3, docs/core/TASKS.md 의 P1-T<nn> 항목, docs/core/IMPLEMENTER-BRIEF.md.
할 것: P1-T<nn> 하나만 구현한다. Task 항목의 "변경 허용 경로" 밖의 파일은 건드리지 않는다.
끝내기 전에: go run ./cmd/theora gate 를 돌려 exit 0 을 확인하고 (theora.gate.json, DESIGN §16.6),
Task 항목의 완료 조건 테스트가 전부 존재하고 통과함을 확인한다.
PR: base core/p1, 제목 "P1-T<nn>: <Task 제목>", 본문은 IMPLEMENTER-BRIEF.md §3 형식. Draft 로 연다.
```

## 2. 작업 규칙

1. **설계가 정본이다.** DESIGN.md와 코드가 다르면 코드를 고친다. 설계가 틀렸다고 판단되면 구현을 멈추고 PR 본문 "설계 질문"에 적은 뒤 설계를 고치는 커밋을 **별도로** 올린다. 설계를 조용히 우회하는 구현은 리뷰에서 반려된다.
2. **범위는 Task 항목이 정한다.** 다음 Task를 미리 하지 않는다. "확장을 위한 interface", "나중에 쓸 설정 키", "혹시 몰라 넣은 분기"는 전부 반려 사유다. 필요가 생기면 그때 그 Task에서 넣는다.
3. **예산은 하드 상한이다.** DESIGN §3.1. Task 항목에 적힌 줄 수 가이드를 넘기면 왜 넘겼는지 PR에 적는다. 줄 수를 맞추려고 파일만 쪼개는 것은 금지다.
4. **테스트를 먼저 돌려 본다.** 완료 조건에 적힌 테스트 이름을 그대로 쓴다. 실패하는 입력(거부·충돌·사이클)을 반드시 테스트한다. `t.Skip`은 `THEORA_LIVE` 미설정의 live 테스트에만 쓴다. Windows 전용 테스트 파일은 만들지 않는다.
5. **기존 코드는 참고만 한다.** `git show legacy-core:internal/studio/codex_sse.go` 처럼 읽는다. 복사한 함수에는 `// ported from legacy-core:<path>` 를 남기고, 복사 뒤 DESIGN 규칙(오류 구분, 금지 어휘, 예산)에 맞게 고친다. 통째로 가져오지 않는다.
6. **오류는 원인별로.** DESIGN §3.2. 하나의 `ErrX`를 여러 원인에 쓰지 않는다.
7. **금지 어휘**(DESIGN §3.2)를 식별자에 쓰지 않는다. `policy` 테스트가 잡지만 잡히기 전에 쓰지 않는다.
8. **네트워크·실계정은 테스트에서 쓰지 않는다.** Codex는 `httptest`와 fixture로, git은 임시 저장소로 테스트한다.
9. **커밋은 작게, 메시지는 사실만.** "fix", "update" 금지. 무엇을 왜 바꿨는지 한 줄.
10. **모르면 묻는다.** PR 본문의 "설계 질문"에 적고 Draft로 둔다. 추측으로 메우지 않는다.

## 3. PR 본문 형식

```markdown
## Task
P1-T<nn> — <제목>

## 변경
- <파일/패키지> — <무엇을>
(변경 허용 경로 밖 파일: 없음 | <목록과 이유>)

## 완료 조건 대조
- [ ] <TASKS.md의 완료 조건 1> — <어느 테스트/명령이 증명하는가>
- [ ] ...

## 검증 (직접 실행한 원문)
- OS: <Windows 11 / Linux ...>, Go: <go version>
- theora gate: exit <n>
- go test ./... -count=1: <요약 마지막 10줄>
- structurecheck: exit <n>, hard <n>, soft <n>
- core/** logical lines: <n>

## 설계 질문 / 설계 수정
- 없음 | <질문> | <DESIGN §x.y 를 이렇게 고쳤고 이유는 ...>

## 범위 밖으로 미룬 것
- <발견했지만 이 Task가 아닌 것. 다음 Task 번호 또는 Phase 2>
```

"검증" 절은 실제 실행 원문이어야 한다. 실행하지 않은 검사를 통과로 적으면 리뷰에서 PR 전체가 반려된다.

## 4. 자주 하는 실수 (전부 반려 사유)

- 설계에 없는 `Manager`, `Service`, `Registry`, `Context` 구조체 추가
- `ErrConflict` 같은 범용 오류 하나로 모든 검증 실패 처리
- 재기동 시 "이어서 하기" 로직 추가 (DESIGN §4.6: reset뿐)
- 모델 출력·tool 인자를 검증 없이 파일 경로·argv로 사용
- 테스트에서 git 또는 HTTP를 mock interface로 대체
- `time.Sleep`으로 동기화하는 테스트
- `go test` 캐시 결과를 검증 근거로 제출 (`-count=1` 필수)
- 리뷰 지적을 고치면서 지적받지 않은 다른 부분까지 "정리"
