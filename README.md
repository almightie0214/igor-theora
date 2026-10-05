# Igor Theora

Igor Theora는 Goal의 의존 Task를 선택하고, Task별 worktree에서 구현·검사·독립 리뷰를 거쳐 통합하는 Agent 실행 코어다. Phase 1은 이 최소 루프를 작은 코드 예산 안에서 구축한다.

```text
Goal(JSON) 등록
→ 의존이 끝난 Task를 자동 선택
→ Implementer가 Task 전용 worktree에서 구현
→ 구조 gate + 프로젝트 검사(go build/vet/test)
→ 독립 Reviewer가 diff 검토
→ main에 non-force 통합
→ 다음 ready Task 자동 시작
```

시작 방법: P1-T08 이후 `theora init`.

## 문서

- [Phase 1 설계](docs/core/DESIGN.md)
- [작업 큐](docs/core/TASKS.md)
- [리뷰 절차](docs/core/REVIEW-PROTOCOL.md)

## 참고 계보

- [Auto Relay](https://github.com/almightie0214/Auto-Relay): queue, wave/member, worktree, review/fix, rotation, salvage와 integration의 행동 참고
- [Igor-sir](https://github.com/almightie0214/igor-sir): 직접 provider protocol, durable conversation ledger, compaction, Tool authority와 RPC 경계 참고
- [Igor-Thrago](https://github.com/almightie0214/igor-thrago): Role routing, 공용 Tool model, UI, Task Graph, worktree와 provenance 참고
- [zvec-grep](https://github.com/zvec-ai/zvec-grep): local-first FTS/BM25/vector hybrid retrieval과 embedding model 배포 방식 참고

이들은 새 제품의 runtime dependency나 호환성 정본이 아니다. Igor Theora의 현재 문서와 구현이 유일한 authority가 된다.
