# Studio process descendant 검증 evidence

Owner: Studio. 이 문서는 private process executor의 정리 evidence와 제한을 기록한다. 권한 정본은 [Process 실행 프로필 ADR](../decisions/process-execution-profiles.md)이며 production Tool 활성화 선언이 아니다.

## 구현 경계

- `executeProcessWithAssignment`는 suspended child를 Job에 넣은 뒤 실행한다. Cancel은 owned Job 전체를 종료한다. 자연 종료 뒤에도 `settleProcessJob`이 Job을 종료하고 active process accounting이 0인지 최대 1초 확인한 후 pipe drain을 마친다. Job query/종료 실패나 잔존은 `DescendantError`와 `effect_unknown`으로 남는다. Job handle은 확인 이후 닫는다.
- Linux `executeProcess`는 `waitid(WNOWAIT)`로 child를 reap하지 않고 관찰한다. `settleProcessGroup`의 단일 owner가 cancel/자연 종료에서 private process group에 SIGKILL을 전달한 **뒤에만** `cmd.Wait()`로 reap한다. Unreaped child가 PID 재사용을 막으며 reap 이후 numeric PGID에 신호를 보내지 않는다. 관찰 오류는 group 신호 없이 unknown으로 보존한다. `setsid` 이탈을 배제할 수 없으므로 `DescendantsCleared`를 선언하지 않고 `effect_unknown`을 유지한다. Group 종료는 적대적 코드 containment가 아니다.
- `processReceipt.DescendantsCleared`와 `DescendantError`는 기존 durable receipt JSON에 포함된다. 예전 receipt의 누락 boolean은 false이며 중복 호출로 process를 다시 실행하지 않는다.
- `spawnProcess`와 process Tool dispatch는 계속 비공개/실패 폐쇄다. Job 정리 성공만으로 Tool 성공이나 Flow slot 해제를 선언하지 않는다. 후속 effect reconciliation과 production loop wiring이 필요하다.

## Fixture와 관찰

현재 profile: `trusted-local-windows`, `windows/amd64`. 위험 고지·제한·활성화 조건은 실제 `RiskDigest`로 고정하며 형식 revision은 두지 않는다.

- `TestProcessDescendantCleanup`: parent가 pipe를 물려준 grandchild를 남겨도 Job이 비고 drain이 완료된다. Job 밖의 fixture-owned 무관한 process는 생존한다. Parent/grandchild는 ambient secret canary를 상속하지 않는다.
- `TestProcessJobBreakawayDenied`: Job 내 child의 `CREATE_BREAKAWAY_FROM_JOB` spawn이 거부된다.
- `TestProcessJobUnknownOnQueryFailure`: invalid Job에서 종료 확인을 만들지 않는다.
- `TestProcessTrustedLocalBoundaryRisk`: 승인 receipt의 현재 `RiskDigest`를 확인하고 disposable workspace 밖의 synthetic 다른 workspace/DB/ref/credential-store 파일에 직접 쓰기가 가능함을 확인한다. 이는 **격리 부재의 관찰**이며 write 차단 PASS가 아니다. 실제 DB, ref, secret은 사용하지 않는다.
- 기존 `Process` fixture가 승인 취소/권한 fence, Git directory·symlink 제공 제한, explicit environment/handle, Wait·cancel·timeout·pipe 오류를 함께 검증한다.
- Linux `TestProcessGroupEscapeRemainsUnknown`은 child가 별도 session을 만들 수 있어도 unknown을 유지하는 fixture다. 이번 환경에서는 **compile-only**이며 Linux 동작 PASS나 활성화 근거가 아니다.

## Review 수정 검증

Reap 이후 numeric PGID 사용의 재사용 위험 지적을 수용했다. `TestProcessGroupSignalBeforeReap`은 자연 종료와 cancel 모두 signal→reap 순서와 단일 reap을 고정한다. 관찰 실패에서는 신호를 보내지 않고, 신호 실패는 reap evidence와 함께 보존한다. 새 owner가 없는 상태에서 focused test의 build failure를 확인한 뒤 구현하여 green으로 만들었다. 이 순서 fixture는 Windows에서 native 실행했으며 Linux syscall 검증을 대신하지 않는다.

Linux `TestProcessGroupZombiePinsIdentity`는 실제 `waitid(WNOWAIT)` 반복 관찰로 zombie가 reap 전까지 유지되는지 확인하는 fixture다. Linux/amd64 binary 생성은 통과했지만 native 실행은 미수행이다. Review 수정 후 전체 Go test/vet와 fresh structural gate를 다시 실행했다.

## 실행 identity와 결과

Task `M5-T13`, base `8bd5f04f63bcb0b5f2bea4cfbec07cc588b45ae5`. 최종 reviewed tree identity는 relay가 소유한다. 변경은 `internal/studio/process*.go`와 이 evidence 문서다.

- Red: `go test ./internal/studio -run "^TestProcessDescendantCleanup$" -count=1` exit 1, descendant pipe drain 불완료.
- Windows native: `go test ./internal/studio -run Process -count=1 -v` exit 0. OS 세부 version은 task tmp의 `platform.txt`에 기록한다.
- Linux/amd64 compile-only: `GOOS=linux GOARCH=amd64 go test -c -o <task-tmp>/studio-linux.test ./internal/studio` exit 0 (Windows cmd에서는 `set`으로 환경 지정).
- `go test ./...`, `go vet ./...`, fresh `go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck` 및 `<task-tmp>/structurecheck.exe -root .`: exit 0.
- Attempt evidence root: `.relay/worker-sessions/M5-T13-8bd5f04f63bc/tmp/`. `process-native.txt`, `go-test.txt`, `go-vet.txt`, `structure-report.json`, `structure-stderr.txt`는 저장소 정본이 아닌 실행 artifact다.

다음 작업은 이 receipt identity와 unknown 상태를 보존해 durable effect reconciliation에 연결한다. Linux native fixture, 적대적 sandbox 검증, 실제 사용자 process 호출은 이번 evidence에 포함하지 않는다.
