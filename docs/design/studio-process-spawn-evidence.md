# Studio 비공개 process spawn 경계

Owner: Studio. [Process profile ADR](../decisions/process-execution-profiles.md)의 spawn/identity 구현 증거다. Production process Tool 활성화나 sandbox 보장 문서가 아니다.

## 구현과 소비 경계

- M5-T11 base: `d2ff8ed59ba332ce33a5664b7e9effce694afe39`. 최종 tree/commit identity는 relay receipt가 소유한다.
- `internal/studio/process.go`의 비공개 `Store.spawnProcess`, `processRequest`, `processReceipt`를 package fixture가 소비한다. 공개 command나 production wiring을 추가하지 않는다. `DispatchTool`은 Crew에 포함된 `process.run`도 계속 거부한다.
- 기존 manifest와 durable Project approval을 읽고 exact receipt/digest, native platform, Crew Tool, 현재 취소/만료를 재검사한다. 필수 `currentAuthority` callback은 신뢰된 Project composition이 현재 operator/policy/scope를 검증하는 경계다. Agent가 공급하지 않으며 현재 production 구현은 없다.
- `studio_process_calls`는 Run/Call별 request digest와 receipt를 저장한다. Intent를 먼저 commit하고 승인 재검사를 거쳐 spawn한다. 중복은 기존 receipt를 반환하고 payload 충돌은 거부한다. 재시작의 intent-only receipt는 `effect_unknown`이며 재실행하지 않는다.
- Dispatch/Run/Invocation/Call, profile approval, workspace/scratch, absolute executable와 SHA-256, 명시적 environment, 각 stdio identity, 관측한 PID/exit를 receipt에 묶는다. 실제 실행 중 Windows process handle 또는 Linux `exec.Cmd.Process`를 소유한다. PID만으로 재시작 뒤 child를 제어하지 않는다.
- Windows/amd64는 detached·suspended CreateProcess → Job 할당 → Resume 순서이며 Job에 kill-on-close를 설정한다. Handle-list로 전용 stdio만 상속하고 console host는 연결하지 않는다. Arguments는 `windows.EscapeArg`로 OS argv encoding하며 shell을 실행하지 않는다. Linux/amd64는 argv 배열과 새 process group을 사용한다.

## 제공 제한

- 신뢰된 allocator/operator는 실행 중 executable 및 directory를 교체하지 않아야 한다. Path 검사는 hostile concurrent replacement를 막는 sandbox가 아니다. Workspace/scratch 및 모든 상위 디렉터리의 `.git` directory/file을 검사해 Git checkout 내부 경로는 allocator 검증 구현 전 거부한다. 현재 fixture는 별도 disposable non-Git directory만 사용한다.
- Environment는 Windows에서 OS API로 조회한 `SystemRoot`만 포함하고, 다른 platform에서는 비어 있다. 임의 환경 입력 API나 부모 환경 상속을 제공하지 않는다. 동일 사용자 credential 파일 접근을 격리하지 않는다.
- Output 저장은 stream별 32 KiB로 제한한다. 초과분은 버려 pipe backpressure를 줄이고 truncation을 기록한다. Child 종료 뒤 reader deadline으로 descendant EOF 무한 대기를 피한다. 완전한 drain/error와 descendant 정산은 아직 제공하지 않는다.
- 따라서 child exit code 0도 `ToolEffectUnknown`이다. Spawn 실패만 child 없는 `ToolFailed`로 구분한다. Cancel/timeout을 지원한다고 표시하지 않으며 canceled context는 spawn 전 거부한다. 실행 중 취소/timeout·단일 Wait 경합은 T12, descendant 확인은 T13, Flow reconciliation은 T14가 연결한다.

## 검증

Windows/amd64 native:

- `go test ./...`, `go vet ./...`: exit 0.
- `TestProcessIdentity`: 정상 child exit, stdout/stderr, secret canary 비상속, receipt와 reopen 중복 identity.
- `TestProcessSpawnFailure`: 유효 executable 형식이 아닌 파일의 실제 spawn 실패, PID 없음과 dispatch receipt.
- `TestProcessApprovalFence`, `TestProcessDispatchFences`, `TestProcessProfileDeny`: 현재 권한 누락/거부, 취소된 승인/context, foreign principal, 미선택 profile, 잘못된 argv/path, 충돌 payload 거부.
- `TestProcessDirectoryRejectsAncestorGit`: 일반 checkout의 `.git` directory와 linked worktree의 `.git` file 아래 nested workspace 거부. 수정 전 두 fixture의 실패를 확인했다.
- `TestProcessJobAssignmentFailure`: 실제 suspended child 생성 뒤 잘못된 Job handle로 native `AssignProcessToJobObject`를 호출해 `ERROR_INVALID_HANDLE`을 유발한다. Child 실행 canary 부재, exact child Wait/exit code 1, `effect_unknown`, process/thread/job 및 stdio handle 8개의 폐쇄를 확인한다. 두 새 regression은 Windows native에서 `-count=10` 통과했다.
- `TestProcessRunsWithoutConsole`: child가 `CONIN$`을 열 수 없고 stdout/stderr pipe 수집과 Job descendant 정산은 유지됨을 확인한다.
- 기존 `TestToolBroker`: production process 직접 호출 거부 유지.
- Fresh `go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck`, `<task-tmp>/structurecheck.exe -root .`: exit 0. 기존 soft warning만 남으며 새 hard finding 없음.

Linux/amd64: `GOOS=linux GOARCH=amd64 go test -c -o <task-tmp>/studio-linux.test ./internal/studio` compile-only 성공. Native group/child 실행은 not-run이며 활성화 근거가 아니다.

Attempt artifact 위치는 `.relay/worker-sessions/M5-T11-d2ff8ed59ba3/tmp/`의 `go-test.txt`, `go-vet.txt`, `structure-report.json`, `structure-stderr.txt`다. Review 수정 검증은 `review-go-test.txt`, `review-go-vet.txt`, `review-structure-report.json`, `review-structure-stderr.txt`에 보존한다. Descendant의 handle 상속 canary와 hostile concurrent workspace 교체는 이번 증거로 PASS를 주장하지 않는다.
