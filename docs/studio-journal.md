# Studio Room/Lane journal

Studio는 Room/Lane identity와 append-only journal을 소유한다. 이 문서는 현재 storage API와 신뢰 경계를 설명한다. HTTP 실행, Context Resolver 및 사용자-facing Room dispatch는 제공하지 않는다. Agent Run admission은 [manifest 저장 경계](studio-manifest.md)가 제공한다. 의미 정본은 [Room과 Agent Lane](agents-and-runtime.md#room)이다.

## Public boundary

- `internal/studio.OpenStore(ctx, db)`는 Bridge-owned SQLite DB를 빌린다. `JournalSchemaVersion = 2`이며 version 1은 기존 journal을 보존해 transaction 안에서 migration한다. 다른 version은 거부한다. Studio table만 생성하고 Flow/Crew state는 수정하지 않는다.
- `Store.CreateRoom(ctx, project, command)`는 `RoomRef`를 반환한다. Project-scoped command 재전송은 같은 identity를 반환한다.
- `Store.CreateLane(ctx, room, agent, roleRevision, command)`는 `LaneRef`를 반환한다. 같은 Room의 여러 Lane을 허용하며 Agent와 Role contract revision을 불변으로 저장한다. 같은 command의 다른 payload는 `ErrConflict`다.
- Room/Lane ID는 Studio의 cryptographic random identity다. Provider session ID 입력 필드는 없다.
- `Store.Append(ctx, AppendCommand)`는 sequence가 있는 `Entry` receipt를 반환한다. 같은 Lane/command의 정확한 재전송은 기존 receipt를 반환하고 body/visibility 변경은 거부한다. UPDATE/DELETE는 DB trigger로도 거부한다.
- `Store.Query(ctx, JournalQuery)`는 sequence 오름차순으로 자기 Lane의 event와 같은 Room의 명시적 `Shared` event만 반환한다. 다른 Lane의 `Private` event는 SQL 필터 뒤에도 입력에 포함되지 않는다.
- `Store.Shutdown()`은 활성 transaction이 끝날 때까지 기다리고 새 접근을 거부한다. 빌린 DB를 닫지 않는다.

## Admission과 query 제한

`RoomRef`와 `LaneRef`는 bearer credential이 아니다. 호출자는 인증된 Project/Agent admission에서 scope를 공급해야 하며 model argument나 사용자 요청의 임의 handle을 직접 전달하면 안 된다. Store는 Project, Room, Lane, Agent, Role revision 전체를 저장된 identity와 대조한다. 동일 Agent의 다른 private Lane도 자동 공유하지 않는다. Bridge production wiring은 아직 없으며 후속 runtime composition에서 인증 경계를 연결한다.

Visibility는 `Private` 또는 `Shared`를 명시해야 한다. 기본값으로 공유하지 않는다. Event body는 유효 UTF-8의 1–16384 bytes이고 page는 1–100 entries다. 따라서 page body 총량은 최대 1.6 MiB 미만이다. `After`에는 직전 page의 마지막 `Entry.Sequence`를 넣으며 음수 cursor와 범위 밖 limit은 거부한다. Sequence는 전역 순서이며 visible event 사이에 gap이 있을 수 있다.

소비 순서: `CreateRoom` → `CreateLane` → `Append` → `Query{Lane: admittedLane, After: lastSequence, Limit: 50}`. Reopen 뒤 같은 creation command를 재전송하면 저장된 Room/Lane reference를 회수한다. Invocation과 provider continuation은 이 identity를 교체하지 않는다.

## 검증 evidence

M5-T02 base: `828aa689837939798ed125660102f50c34e520d9`. 변경은 `internal/studio/{store.go,schema.sql,identity.go,journal.go,journal_test.go,journal_safety_test.go}`와 이 문서다. Worker는 commit/head 또는 relay handoff를 만들지 않는다.

- `TestJournalReopenVisibilityAndReplay`: 실제 file DB reopen, 여러 Lane, receipt replay, private 격리, pagination.
- `TestJournalRejectsInvalidScopeAndBounds`: cross-Room/Project/Agent/revision 거부, payload와 page 제한, SQL mutation 거부, shutdown.
- `TestJournalConcurrentReplay`: 동시 중복 append의 단일 durable event.
- `TestJournalSchemaAdmission`: nil DB와 미지원 schema 거부.
- Windows native에서 `go test ./...`, `go vet ./...`, `gofmt` 및 freshly built `structurecheck -root .` exit 0. 다른 OS native 실행은 미수행이다.
- Gate output: relay session `M5-T02-828aa6898379/tmp/{go-test.log,go-vet.log,structure-report.json,structure-stderr.log}`. 기존 Flow soft warning은 남아 있으며 Studio finding과 blocking finding은 없다.

다음 Agent Run admission은 이 scoped Lane identity와 journal을 소비한다. Room dispatch, model 호출, Tool effect 및 provider credential은 이번 storage boundary에 활성화되지 않았다.
