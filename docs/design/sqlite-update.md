# sqlite 드라이버를 v1.60.1로 올린다 (sqlite-update)

_revision 3 (2026-10-21): r1·r2 반영 — `go 1.26.0` 유지, 원인은 추정으로 적음, worker 동시 동작 단정 삭제, require 유지 문구._

## 0. 결과

사용자 요청(2026-10-21): "modernc.org/sqlite를 v1.60.1로 올리는 Goal을 등록해줘."

계기: 2026-10-21 16:00:37 UI 프로세스(`theora ui`, 바이너리 cd1597b0)가 Windows access violation(0xc0000005)으로 죽었다. 덤프(`.theora/runtime/ui.log` 23행부터)의 죽은 스레드는 Telegram notice 루프의 `Store.PendingAssistantAsks` 쿼리 안 `modernc.org/sqlite/lib._winRead` → `libc.XReadFile`이다. 덤프가 증명하는 것은 그 쿼리 안 ReadFile 호출에서 access violation이 났다는 사실까지다. 레지스터에 문자열 조각(`task-execution-control`, `activat`)이 들어 있어 ReadFile에 넘긴 포인터의 메모리가 해제되어 다른 값으로 덮였다고 **추정**하지만, 어느 쪽(드라이버 내부·호출 코드)이 메모리를 망가뜨렸는지는 덤프로 확정할 수 없다. 스냅샷 worker는 `database/sql.OpenDB`를 부른 것은 확실하나(그 goroutine이 만든 connectionOpener가 덤프에 있다) 그 순간 sqlite 연결을 여는 중이었는지는 스택이 없어 알 수 없다. 그 빌드(c6169bdc→cd1597b0)의 diff는 CSS·JS·docs만이고 Go 코드는 바뀌지 않았다. ui.log(10/08 이후)에서 이런 크래시는 처음이다.

현재 드라이버는 v1.58.0이고 최신은 v1.60.1이다. v1.60.0부터 `conn.interrupt`가 연결의 TLS를 다른 goroutine에서 쓰지 않는다("a libc.TLS is not safe for concurrent use", `conn.go`). 그 주석은 현재 `sqlite3_interrupt`가 TLS를 건드리지 않는다고도 적고 있어 방어적 변경이고, 이번 덤프에서는 interrupt goroutine이 대기 중이었다. 업그레이드가 이 크래시를 없애는지는 **모른다**. 이 Goal은 드라이버를 최신으로 두어 알려진 동시성 수정을 받는 것이며, 효과 확인은 §3의 운영 관찰이다. 재현이 없어 확인 수단은 착륙 뒤 운영 관찰뿐이다.

- `go.mod`의 `modernc.org/sqlite`가 v1.60.1이고 `go.sum`이 그에 맞는다. 코드 변경은 없다. 2026-10-21 현재 main(cd1597b0)에서 v1.60.1로 `go build ./...`가 exit 0임을 확인했다(scratch go.mod, 저장소 미변경).
- 확인:
  1. `go list -m modernc.org/sqlite`가 `modernc.org/sqlite v1.60.1`을 찍는다.
  2. 새 테스트 없음. 전체 검사는 gate가 한다(affected 패키지 테스트·build·vet·structurecheck).

## 1. 부족한 것

- `go.mod` 7행 `modernc.org/sqlite v1.58.0`, 간접 `modernc.org/libc v1.75.6`, `go 1.26`. v1.60.1은 `modernc.org/libc v1.77.1`과 `go 1.26.0`을 요구하고 `go mod tidy`는 `golang.org/x/sys v0.48.0`·`golang.org/x/sync v0.23.0`도 함께 올린다.
- DESIGN §2.2는 직접 의존을 이름으로만 적고 판본을 적지 않으므로 문서 변경은 없다.

## 2. Task

**`driver-bump` — go.mod의 modernc.org/sqlite를 v1.60.1로 올린다** — §0 전부.

- `go get modernc.org/sqlite@v1.60.1` 뒤 `go mod tidy`. 기대 diff: `modernc.org/sqlite v1.60.1`, `modernc.org/libc v1.77.1`, `golang.org/x/sys v0.48.0`, `golang.org/x/sync v0.23.0`, `go 1.26` → `go 1.26.0`(새 의존이 1.26.0을 요구하므로 tidy가 올리며 그대로 둔다)과 `go.sum` 갱신. 이 네 모듈 외 require는 유지하고 `toolchain` 줄을 더하지 않는다.
- Go 코드·문서·테스트는 고치지 않는다. 컴파일이 깨지면(드라이버 API 변경) 그 사실을 보고하고 멈춘다. 현재 main에서는 깨지지 않음을 확인했다.
- 변경 허용 경로: `go.mod`, `go.sum`.
- 리뷰 전 필수 검사: 없음. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §2.2 외부 의존, §15.4 재빌드(go.mod·go.sum 변경은 재빌드 대상).

## 3. 착륙 뒤 운영자 확인

- 재빌드 뒤 엔진·UI가 새 바이너리로 뜨는지 본다(UI는 self-swap, 없으면 사용자가 다시 띄운다).
- 이후 며칠간 `.theora/runtime/ui.log`와 run.log에 `Exception 0xc0000005`가 다시 나오는지 본다. 다시 나오면 드라이버 업그레이드로 해결되지 않은 것이므로 덤프를 모아 새 Goal(UI의 스냅샷별 store open/close를 프로젝트별 연결 하나로 바꾸는 쪽)을 설계한다.
