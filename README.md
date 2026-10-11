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

## 시작

Go 1.26과 Git 2.36 이상이 필요하다. Theora checkout에서 바이너리를 빌드한다.

```powershell
go build -o .theora/bin/theora.exe ./cmd/theora
.theora/bin/theora.exe init --project <프로젝트 절대 경로> --branch main
.theora/bin/theora.exe login --project <프로젝트 절대 경로>
.theora/bin/theora.exe goal add <goal.json> --project <프로젝트 절대 경로>
.theora/bin/theora.exe run --project <프로젝트 절대 경로>
```

Linux/macOS에서는 출력 바이너리 이름의 `.exe`를 생략할 수 있다. `login`이 출력한 URL을 브라우저로 열어 로그인한다.

merge 조건은 대상 프로젝트 루트에 커밋된 `theora.gate.json`이다 ([설계 §16.6](docs/core/design/16-phase2-first.md#166-merge-gate-theoragatejson)). `init`은 이 파일이 없을 때 표지 파일에 따라 Go(build·vet·test), Rust(build·test), npm(test script가 있을 때), Python(pytest) 중 첫 해당 초안을 쓰고 출력한다. 초안을 확인·수정한 뒤 Git에 커밋하라. 해당 표지가 없으면 직접 정의해야 하며, 기존 gate 파일은 덮어쓰지 않는다.

`theora gate --project <프로젝트 절대 경로>`는 현재 tree의 gate 파일을 실행하고 명령별 argv·exit code·stdout·stderr를 출력한다. 모두 통과하면 exit 0, 명령 실패는 1, 파일이 없거나 틀리면 2다. `.theora/config/theora.json` 없이도 실행할 수 있다. 명령은 순서대로 실행하며 첫 실패에서 멈춘다. `run`은 시작 시 통합 브랜치 head의 gate 파일을 검증하고, 후보 tree는 base commit의, 병합 tree는 새 head의 gate 파일로 검사한다. 이 저장소의 gate는 Go build·vet·test와 `go run ./cmd/structurecheck -root .`(구조·gofmt 검사)를 실행한다. `theora structurecheck` 명령은 없다.

다른 provider는 먼저 `claude auth login` 또는 `grok login --oauth`로 해당 CLI에 로그인한 뒤, `theora login --provider claude` 또는 `theora login --provider xai`를 실행한다 (`--project`로 대상 프로젝트 지정). Theora는 이때 CLI 자격을 한 번 가져오고 이후 자체 인증 파일로 직접 refresh한다. `logout --provider <provider>`는 해당 provider의 인증 파일만 삭제한다.

`.theora/config/theora.json`의 `roles.<role>.provider` (`codex`·`claude`·`xai`)와 `model`을 원하는 값으로 바꾼 뒤 `run`을 재시작한다. 기본 provider는 `codex`이고, xAI 모델은 사용자가 지정한다 (예: `grok-4.5`).

`status [goal]`은 실행 중에도 Goal·Task 상태를 조회하고, `log <goal>/<task> [--attempt n] [--run id] [--raw]`는 저장된 실행 기록을 출력한다. 막힌 Task는 `task retry <goal>/<task>`, 질문으로 멈춘 Task는 `task answer <goal>/<task> "답변"`으로 다시 대기시킨다. `run`은 foreground로 실행하며 Ctrl+C로 종료한다. 인증 파일은 `logout`으로 삭제한다.

설정은 `.theora/config/theora.json` 하나다. `init`은 기존 설정을 덮어쓰지 않는다. `project.role_contracts`는 Theora checkout의 `roles/` 디렉터리를 가리키며, checkout을 옮기면 이 경로도 수정한다. Goal JSON 형식은 [설계 §10](docs/core/design/10-cli.md#10-cli-cmdtheora)을 따른다.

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
