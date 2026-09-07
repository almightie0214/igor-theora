# M6-T17 실행 격리 연결부 검증 근거

이 문서는 [M6-T17](M6-B5-PARALLEL-DEVELOPER-LOOP.md#m6-t17)의 worker source 조사·수정·검증 입력이다. 독립 Reviewer PASS, merge admission, Task 완료 판정이나 큐/handoff 정본을 대체하지 않는다. 독립 재검토와 exact reviewed tree·target-ref 확인은 relay가 수행한다.

## Source 범위

- 조사 base/head: `3d4c0b007ce19f0b372dcc2be9c53285de94e3fb`.
- 해당 Git tree: `402a079a6281fb283224299f9474f8a06f60267a`.
- 수정 delta: `internal/flow/execution_resources.go`, `internal/flow/resource_windows_alias_test.go`, [현재 resource 계약](../graph-execution.md#task-graph-병렬성), 이 문서.
- Worker는 commit하지 않는다. 수정 후 reviewed tree identity는 relay의 review 입력에서 확정해야 한다.

## 확인한 연결부

| 경계 | 실제 source / 고정된 검증 |
| --- | --- |
| template outcome와 completion | `internal/flow/development.go`의 `DevelopmentContract`, `DecideDevelopmentResult`; `development_test.go`. Review pass·conflict·gate violation·미연결 Publish가 Task 성공을 만들지 않는 순수 계약이다. |
| worktree ownership/reopen | `internal/studio/worktree.go`의 `AllocateWorktree`, `reopenWorktree`와 `worktree_git.go`의 `validateOwnedWorktree`; `TestWorktreeIsolationAndReopen`, replacement·incomplete·claim mismatch 테스트. 다른 worktree의 같은 파일 변경을 격리하고 dirty/untracked 재열람을 보존한다. |
| immutable Artifact와 object retention | `CaptureImplementation`, `ReadImplementation`, Bridge의 `CaptureImplementationArtifact`; `TestImplementationImmutableAndRetainedAfterGC`, concurrent retention·foreign/symbolic pin·omitted changes·replacement object 테스트. Flow Sources에는 기존 input Artifact ID만 전달한다. |
| 물리 resource와 미정산 effect | `Claim`, `ValidateExecutionResources`; `TestExecutionResourceClaims`, `TestResourceClaimsAtomicAndGlobal`, `TestResourceSettlementAndReopen`. 공유 DB/ref 및 directory/descendant 경쟁, settled release, unknown/restart quarantine과 영구 Edge 미추가를 확인한다. |
| 복수 dispatch/cancel/result | `Root.DispatchReady`, `holdDispatchLease`, Bridge `agentRuntime.DispatchReady`; `TestDispatchReadyOverlapsAndIsolatesCancellation`, failure/capacity·partial admission·lease 테스트. `TestParallelStudioDispatchCancellationIsolation`은 실제 Studio 경로에서 HTTP 실행 중첩과 Lane/workspace/context/result 격리를 검증한다. |

Provider fixture는 로컬 transport이며 live provider 검증이 아니다. Worktree 할당·capture는 trusted composition API이고 receipt 자체는 lease가 아니다. 자동 frontier refill, Publish, T06 이후 expansion은 이번 변경으로 활성화하지 않는다.

## 확인·수정한 finding

**F01 — Windows 미존재 경로의 끝 `.`·공백 alias가 resource lease를 우회한다.**

`physicalWritePath`는 기존 ancestor까지 `EvalSymlinks`한 뒤 미존재 tail을 붙였다. 따라서 `shared`와 `shared.` 또는 `shared `를 별도 identity로 저장할 수 있지만 Win32 디렉터리 생성은 같은 물리 경로에 도달한다. 별도 sibling claim이 승인되는 red와 `os.SameFile`에 의한 실제 alias를 native Windows에서 확인했다.

수정은 `validateWritePathSpelling`에서 Windows의 모호한 component를 filesystem 해석 전에 거부한다. `Claim`과 `ValidateExecutionResources`가 같은 검증을 사용한다. 기존 parent traversal 거부는 유지하며 `.` 자체는 정상 current-directory component로 남긴다. 새 abstraction이나 platform dependency는 추가하지 않았다. 입력 철자 검증과 filesystem 해석은 각각 독립된 실패 책임으로 분리했다.

`resource_windows_alias_test.go`는 다음을 고정한다.

- 미존재 trailing-dot·space 경로 거부 및 실제 동일 directory임을 확인.
- 이미 held된 canonical path에 대한 sibling alias claim 거부 및 Run 추가 없음.
- 정상 독립 경로 claim 허용.
- authorized parent 아래라도 모호한 descendant에 대한 사용 권한 거부.

## 실행한 검증

모든 출력은 relay가 지정한 attempt tmp `C:/work/igor-theora/.relay/worker-sessions/M6-T17-3d4c0b007ce1/tmp`에 보존했다.

| 검증 | 결과 / 출력 |
| --- | --- |
| 수정 전 `go test ./internal/flow -run TestResourceWindows -count=1` | exit 1, 의도한 alias 승인 실패; `windows-alias-red.log` |
| Flow focused resource/dispatch/development 회귀, `-count=1` | exit 0; `focused-green.log` |
| `go test ./internal/studio -run "TestWorktree\|TestImplementation" -count=1` | exit 0; `studio-focused.log` |
| `go test -tags theora_fixture ./internal/bridge -run "TestParallelStudioDispatchCancellationIsolation\|TestCaptureImplementationArtifact" -count=1` | exit 0; `bridge-fixture.log` |
| `go test ./...` | exit 0; `go-test.log` |
| `go vet ./...` | exit 0; `go-vet.log` |
| tmp로 `go build -o <tmp>/structurecheck.exe ./cmd/structurecheck` 후 해당 binary `-root .` 직접 실행 | exit 0; `structure.json`, `structure.stderr`; complete=true, hard/blocking=0, 기존 soft=22, 변경 Go 파일 finding 없음 |
| 변경 Go 파일 `gofmt -l`, `git diff --check` | 출력 없음, exit 0 |

검증 플랫폼은 Windows native다. 다른 OS와 race detector는 이번 attempt에서 실행하지 않았다. 구조 gate의 최초 complexity finding은 철자 검증 책임 분리 후 재실행해 해소했다.

읽기 전용 보조 agent는 `codex/default`의 weekly quota 소진으로 조사 없이 실패했다. 결과를 수거했으며 독립 리뷰 근거로 사용하지 않는다. 이 문서의 source 조사와 테스트는 worker 자신의 증거다. 외부 전송·GitHub/PR 갱신·통합은 수행하지 않았다.
