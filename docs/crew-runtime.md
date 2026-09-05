# Crew runtime과 Studio 소비 경계

이 문서는 Bridge가 소유하는 Crew lifecycle과 M5 Studio가 소비할 immutable snapshot interface의 현재 정본이다. 설정 형식은 [Crew registry](crew-registry.md), 책임 분리는 [Crew 책임](agents-and-runtime.md#crew-책임)을 따른다. Provider dispatch, Room, process 실행과 OS 격리를 구현하거나 보장하지 않는다.

## Composition과 shutdown

[`bridge.openRuntime`](../internal/bridge/runtime.go)은 directory lease와 SQLite를 준비하고 Flow 초기화 뒤 [`crew.Open(ctx, db)`](../internal/crew/root.go)을 호출한다. Crew 초기화가 실패하면 ready 전에 오류를 반환하고 기존 cleanup이 subsystem, DB, lease를 해제한다. Crew SQL과 migration은 Crew package 안에만 남는다.

`crew.Root`는 `Publish`, `Query`, `Resolve`, `Shutdown`을 제공한다. `crew.New()`와 zero root는 inactive이며 command는 `crew.ErrRuntimeUnavailable`로 실패한다. `Open`은 `OpenStore`의 schema 검증을 재사용한다. Root 복사본은 같은 Store와 종료 상태를 공유한다.

Bridge의 idempotent `Close`는 Crew → Flow → DB → lease 순서다. `Root.Shutdown`은 진행 중 transaction이 끝나기를 기다리고 이후 storage 접근을 차단한다. Store는 DB를 빌릴 뿐 닫지 않는다. 이미 읽어낸 immutable snapshot은 shutdown 뒤에도 사용할 수 있는 값이다. 읽기가 완료된 Resolve의 순수 material 구성까지 중단하거나 provider 실행을 취소하는 API는 아니다.

## Exact snapshot 소비 예시

신뢰한 Bridge composition은 열린 `crew.Root`를 Studio 소비자에 전달한다. 설정 writer만 `Publish`를 사용하며 Studio admission은 `Resolve`를 사용한다. 새로운 HTTP/RPC endpoint나 runtime dispatch는 아직 노출하지 않는다.

```go
// configured는 Root.Publish의 ConfigRevision 결과 또는 Root.Query의 exact 결과다.
request := crew.ResolveRequest{
    Project: configured.Project,
    Revision: configured.Revision,
    ConfigDigest: configured.Digest,
    Profile: "reviewer",
    Tools: []crew.ToolID{"workspace.read"},
}
snapshot, err := crewRoot.Resolve(ctx, request)
if err != nil {
    return err // default profile, route, authority로 fallback하지 않는다.
}
material := snapshot.Material()
snapshotDigest := snapshot.Digest()
allowed := snapshot.EffectiveTools()
// broker는 직접 호출에서도 allowed.Allows(toolID)를 검사한다.
```

[`ResolveRequest`, `CrewSnapshot`, `SnapshotMaterial`](../internal/crew/snapshot.go)은 설정 revision/digest, Role/Agent/Profile, exact 계약·Skill metadata/body, Tool policy·authority digest, 축소된 Tool 목록, route 선호를 고정한다. `Material()`은 detached copy다. `Digest()`는 canonical material JSON의 SHA-256이며 execution evidence가 아니다. 설정 schema는 `crew.ConfigSchemaVersion=1`이다. snapshot은 별도 mutable latest reference를 사용하지 않는다.

실행 가능한 fixture는 [`TestRuntimeCrewRoleSnapshotsReopen`](../internal/bridge/crew_runtime_test.go)이다. Project `project`, revision `1`, Profile `implementer`/`reviewer`/`fixer` 각각에 해당 Role 계약, `workspace.read`, 고정 account `account`, provider/model `provider`/`model`, policy `policy@v1`을 resolve한다. Skill 목록은 이 fixture에서 비어 있다. digest는 exact provenance의 임시 repository 경로도 포함하므로 hardcoded hex 대신 반환한 `ConfigRevision.Digest`를 그대로 전달한다. 계약·Skill 본문과 설정 변경 후 과거 내용 재현은 [`TestSnapshotReproduce`](../internal/crew/snapshot_test.go)가 검증한다.

M5는 Project와 origin 인증, catalog capability/account 접근 검증, 승인 execution profile, Run Manifest 저장, broker 강제 및 실제 route/usage evidence를 별도로 구현해야 한다. 요청 Tool은 저장된 ceiling의 부분집합이며 빈 목록은 deny-all이다. Crew resolve를 OS 격리나 provider 가용성 증명으로 취급하지 않는다.

## M4-T08 구현 evidence

- Base/head at implementation: `67e5902c7e0acdfc854cc7fb2f2c9d25d102f2d1`. Worker는 commit하지 않으며 최종 tree identity와 독립 마감은 relay 소유다.
- 변경 경로: `internal/bridge/{runtime.go,crew_runtime_test.go}`, `internal/crew/{root.go,root_test.go,store.go}`, `docs/{crew-registry.md,crew-runtime.md}`.
- Windows native RED: `go test ./internal/bridge -run TestRuntimeCrewRoleSnapshotsReopen -count=1` — 미구현 Root command로 exit 1. GREEN: `go test ./internal/bridge ./internal/crew -count=1`, `go test ./...`, `go vet ./...`, `git diff --check` — exit 0. 전체 suite에 M2 Maestro/Bridge process smoke와 Flow crash/reopen regression이 포함된다.
- Lifecycle regression은 세 Role exact snapshot·receipt의 실제 file DB 재열기, inactive/종료 Root의 publish/query/resolve 거부, Root 복사본 종료 공유, 중복 shutdown, borrowed DB 보존, nil DB·취소된 open 거부를 검증한다.
- 구조 gate build와 실행 exit 0: `go build -o <paths.tmp>/structurecheck.exe ./cmd/structurecheck`, `<paths.tmp>/structurecheck.exe -root .`. report: `C:/work/igor-theora/.relay/worker-sessions/M4-T08-67e5902c7e0a/tmp/structure-report.json`; diagnostic: 같은 경로의 `structure-stderr.txt`.
- 다른 플랫폼 native/compile-only 검증은 미수행이다. 외부 effect와 runtime dispatch는 비활성이다. 이 evidence는 milestone 독립 마감이나 다음 작업 개시 선언이 아니다.
