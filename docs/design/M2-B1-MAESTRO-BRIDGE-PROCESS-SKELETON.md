# M2 — B1 Maestro가 Bridge process를 기동하는 최소 Go skeleton

> 상태: implementation-ready (`M2`, Roadmap `B1`)
>
> 추적: [Roadmap #1](https://github.com/almightie0214/igor-theora/issues/1), [Issue #2](https://github.com/almightie0214/igor-theora/issues/2)
>
> 선행 milestone: [M1 / B0 structural complexity gate](M1-B0-REPOSITORY-STRUCTURE-GATE.md)
>
> 후속 milestone: B2 Flow Graph kernel

## 1. Goal

Igor Theora의 첫 product runtime으로 별도 `maestro` process와 그 process가 소유하는 `bridge` child process를 실제로 기동한다.

완료 시 다음 vertical process lifecycle이 동작해야 한다.

```text
maestro 시작
→ exact bridge binary spawn
→ Bridge data directory와 SQLite open
→ Flow/Crew/Studio boundary wiring
→ ready + heartbeat 확인
→ crash 또는 health loss 시 bounded restart
→ Maestro 종료 시 graceful stop, 필요하면 exact child force stop
→ child Wait/join 완료
```

이 milestone의 가치는 제품 기능이 아니라 이후 모든 bootstrap milestone이 실행될 생존 경계를 만드는 데 있다. Maestro는 process lifecycle만 소유하고 Bridge 안의 domain decision에는 관여하지 않는다.

## 2. Authority와 범위 경계

이 명세는 다음 authority를 구체화한다.

- [`architecture.md`](../architecture.md) — Maestro/Bridge process topology와 in-process module 경계
- [`maestro.md`](../maestro.md) — Watchdog의 start/stop/restart와 exact process identity
- [`glossary-and-ownership.md`](../glossary-and-ownership.md) — Flow, Crew, Studio와 Maestro의 writer ownership
- [`code-structure-policy.md`](../code-structure-policy.md) — composition root와 source complexity 제한

B1의 ownership:

- Maestro만 Bridge process를 spawn, observe, stop, kill, wait와 restart한다.
- Bridge는 Flow, Crew와 Studio의 typed module root를 in-process로 조립한다.
- Flow/Crew/Studio root는 아직 domain lifecycle을 구현하지 않으며 서로의 state를 쓰지 않는다.
- Bridge가 여는 SQLite connection은 이후 owner별 repository를 조립하기 위한 infrastructure다. B1은 domain table을 만들지 않는다.
- OS service manager가 Maestro 자체의 생존을 맡는다. Maestro는 자기 자신을 daemonize하거나 이름으로 재기동하지 않는다.

## 3. Source와 dependency layout

최소 source boundary는 다음과 같다. 정확한 private file 분할은 구현자가 정할 수 있지만 package 책임은 합치지 않는다.

```text
cmd/maestro/          flags, logger와 maestro.Run exit mapping
cmd/bridge/           flags, logger와 bridge.Run exit mapping
internal/maestro/     child supervisor와 restart policy
internal/bridge/      Bridge bootstrap, SQLite lifetime와 module composition
internal/bridgewire/  parent-child control frame/command codec
internal/flow/        Flow typed bootstrap root
internal/crew/        Crew typed bootstrap root
internal/studio/      Studio typed bootstrap root
```

Dependency direction:

```text
cmd/maestro → internal/maestro → internal/bridgewire
cmd/bridge  → internal/bridge  → internal/bridgewire
                              → internal/flow
                              → internal/crew
                              → internal/studio
```

- `internal/maestro`는 `internal/bridge`, Flow, Crew, Studio 또는 SQLite driver를 import하지 않는다. Bridge는 executable protocol 뒤의 child다.
- Flow, Crew와 Studio package는 B1에서 서로 import하지 않는다.
- `cmd/*`는 flag parsing, dependency construction과 exit code mapping 외의 policy를 소유하지 않는다.
- `manager`, `common`, `utils`, `helpers` package나 모든 module을 감추는 generic lifecycle interface를 만들지 않는다.
- B1이 실제로 사용하지 않는 future API, RPC transport와 repository abstraction은 미리 만들지 않는다.

SQLite는 standard `database/sql` 뒤에서 CGo가 필요 없는 [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite)를 사용한다. M2-T02는 B0가 정한 Go version과 호환되는 dependency version을 `go.mod`/`go.sum`에 pin한다. ORM과 migration framework는 추가하지 않는다.

## 4. CLI와 path contract

정식 binary는 `maestro`와 `bridge`다.

```text
maestro --bridge-bin <path> --data-dir <path>
bridge --data-dir <path> --spawn-id <opaque-id>
```

### Maestro

- `--bridge-bin`이 있으면 shell을 거치지 않고 그 exact file을 실행한다.
- `--bridge-bin`이 없으면 Maestro executable과 같은 directory의 `IgorTheora` 또는 Windows의 `IgorTheora.exe`를 resolve한다.
- Bridge path는 spawn 전에 absolute clean path로 만들고 regular file인지 확인한다. PATH search, command string, shell expansion과 process-name lookup을 사용하지 않는다.
- `--data-dir`이 없으면 `os.UserConfigDir()` 아래 `igor-theora`를 사용한다. 상대 path가 들어오면 Maestro 시작 시 absolute path로 고정한다.
- Maestro는 resolved data directory와 새 `spawn_id`를 explicit Bridge argument로 전달한다.

### Bridge

- `--data-dir`과 `--spawn-id`는 Maestro가 전달하는 required child contract다.
- `spawn_id`는 16 random bytes를 lowercase hexadecimal로 encode한 정확히 32자리 값이다. Bridge는 `^[0-9a-f]{32}$`만 수락한다.
- Invalid spawn identity, invalid path와 unknown argument는 user-visible error와 nonzero exit로 거부한다.
- Bridge direct smoke run도 같은 argument contract를 사용한다. Production과 test 전용으로 다른 boot path를 만들지 않는다.
- Bridge가 직접 받은 OS interrupt도 control command·stdin EOF와 같은 idempotent shutdown 경로로 합류한다.

Build와 smoke output은 relay가 제공한 task tmp directory에 둔다. Repository root에 임의 `bin`, `dist`, `tmp` 또는 data directory를 만들지 않는다.

Compile gate와 실제 smoke artifact build는 구분한다.

```text
go build ./cmd/...
go build -o <task-tmp>/IgorTheoraMaestro[.exe] ./cmd/maestro
go build -o <task-tmp>/IgorTheora[.exe] ./cmd/bridge
```

`[.exe]`는 Windows에서만 붙는 platform suffix를 뜻한다. Acceptance smoke는 위 두 explicit artifact를 실행하며 Go build cache의 임시 executable에 의존하지 않는다.

## 5. Bridge bootstrap와 readiness

Bridge는 다음 순서를 지킨다.

```text
arguments validate
→ single protocol event serializer start
→ parent control reader / stdin EOF / OS interrupt watcher start
→ data directory prepare + runtime lease acquire
→ bridge.sqlite3 open + probe
→ Flow typed root construct
→ Crew typed root construct
→ Studio typed root construct
→ ready frame emit
→ heartbeat producer start
```

- `ready`는 SQLite probe와 세 module root construction이 모두 성공한 뒤에만 보낸다.
- Bridge는 initialization이 끝나기 전에도 matching shutdown command, stdin EOF와 OS interrupt를 수신할 수 있어야 한다.
- Pre-ready shutdown은 initialization context를 cancel하고 부분적으로 연 resource를 역순으로 닫으며 `ready`와 heartbeat를 발행하지 않는다.
- 중간 실패는 이미 연 resource를 역순으로 닫고 structured error를 stderr에 남긴 뒤 nonzero exit한다.
- Bridge composition root는 construction, shutdown ordering과 health aggregation만 수행한다. Flow/Crew/Studio의 domain decision을 대신하지 않는다.
- Shutdown은 idempotent하다. 여러 cancel 원인이 동시에 와도 resource close와 terminal frame은 한 번만 수행한다.
- `stopped` frame은 cleanup 완료를 알리지만 process 종료의 최종 증거는 Maestro가 소유한 `Wait` result다.

## 6. Parent-child control protocol

Maestro와 Bridge는 개발·정식 운영 모두 같은 변경본으로 빌드하며 함께 정상 종료한 뒤 재기동한다. 실행 중 한쪽만 교체하거나 서로 다른 변경본의 wire를 혼용하지 않는다. 고정 형식 version 필드와 호환 decoder는 두지 않으며, 각 frame은 명시된 필드만 허용한다.

Maestro와 Bridge는 OS pipe를 소유 경계로 사용한다.

```text
Maestro → Bridge stdin   newline-delimited JSON command
Bridge  → Maestro stdout newline-delimited JSON lifecycle event
Bridge  → stderr         structured application log
```

Shell, process-name lookup, localhost port discovery와 shared control file을 사용하지 않는다.

### Event

모든 event는 다음 세 필드의 envelope를 가진다.

```json
{"type":"heartbeat","spawn_id":"<opaque>","seq":3}
```

Event type:

| type | 의미 |
| --- | --- |
| `ready` | SQLite와 module wiring이 준비됐다. `seq`는 `0`이다. |
| `heartbeat` | 같은 spawn의 process health가 이어진다. `seq`는 엄격히 증가한다. |
| `stopping` | shutdown command를 수락하고 drain을 시작했다. |
| `stopped` | owned resource cleanup을 끝냈다. |

### Command

Command는 하나뿐이다.

```json
{"type":"shutdown","spawn_id":"<opaque>","reason":"maestro_stop"}
```

- Maestro는 `crypto/rand`로 최소 128-bit `spawn_id`를 만들고 모든 frame에서 일치 여부를 검사한다.
- `spawn_id`는 16 random bytes를 32자리 lowercase hexadecimal로 encode하며 다른 형식이나 길이는 만들지 않는다.
- Spawn의 첫 event가 `seq: 0`이고 이후 event는 엄격히 증가한다. 정상 initialization에서는 `ready`가 첫 event지만 pre-ready shutdown에서는 `stopping`이 첫 event일 수 있다.
- Spawn마다 새 stdout/stdin pipe와 spawn identity를 사용한다. PID가 재사용되어도 이전 child와 혼동하지 않는다.
- Unknown field/type, required field 누락, spawn mismatch, sequence regression, malformed JSON과 frame overflow는 health failure다.
- Caller cancellation과 control 처리가 경합해도 이미 판정한 malformed/mismatched command 오류를 정상 shutdown으로 낮추지 않는다. 정상 종료를 위해 로컬에서 input을 닫아 발생한 reader 종료는 외부 protocol failure와 구분한다. 정상 terminal event는 `stopping` → cleanup → `stopped` 순서이며 `stopped`만 단독 발행하지 않는다.
- 명시되지 않은 필드는 거부한다. 형식 alias나 optional compatibility field를 두지 않는다.
- 한 frame은 newline 포함 64 KiB 이하로 제한한다. Protocol/log pipe를 동시에 drain해 child가 backpressure로 멈추지 않게 한다.
- Bridge stdout에는 protocol 외 text를 쓰지 않는다. 사용자-facing log는 stderr로 보낸다.

Bridge stdout과 lifecycle `seq`에는 writer가 하나뿐이다.

- Heartbeat, shutdown, cleanup과 initialization 경로는 stdout encoder를 직접 호출하지 않고 단일 serializer에 event intent를 제출한다.
- Serializer만 다음 sequence를 할당하고 JSON encode, frame-size 확인과 stdout write를 수행한다.
- 각 frame은 다음 protocol-visible state transition 전에 완전히 write되어야 한다. Ordering이 필요한 caller는 serializer의 write outcome을 확인한다.
- Write failure는 runtime cancellation을 일으키며 이미 시작한 cleanup과 `Wait` evidence를 버리지 않는다.

Channel, mutex 등 serializer의 private mechanism은 구현자가 정할 수 있지만 stdout/sequence의 단일 직렬화 경계는 바꿀 수 없다.

B1 heartbeat는 Bridge process와 lifecycle event loop의 liveness만 증명한다. Flow 진행, NodeRun progress, provider/model health 또는 SQLite의 지속적인 semantic health를 증명하지 않으며 이후 Maestro stuck detection의 progress signal로 해석하지 않는다.

## 7. Maestro supervisor

### 7.1 Exact child identity

하나의 live child record는 최소한 다음을 함께 가진다.

```text
*exec.Cmd / *os.Process handle
pid
spawn_id
process-local generation
stdin/stdout/stderr pipe ownership
started monotonic time
last valid heartbeat monotonic time
```

Stop, kill과 wait는 이 record의 process handle에만 적용한다. `taskkill /IM`, `pkill`, process enumeration과 이름 기반 global kill은 금지한다.

Windows의 Maestro-owned Bridge는 `CREATE_NO_WINDOW`로 console을 상속하지 않는다. Operator console signal은 Maestro가 수락하고 private stdin의 matching shutdown command로 Bridge를 종료한다. 두 process가 같은 신호를 받아 Bridge의 input close와 Maestro의 command write가 경합하는 것을 막으며, command 오류 보존 규칙은 그대로 유지한다. Direct Bridge invocation의 OS interrupt 경로는 유지한다. 이는 descendant containment나 sandbox가 아니다.

기존 Unix runtime-lock 지원 build tag(`darwin`, `dragonfly`, `freebsd`, `linux`, `netbsd`, `openbsd`, `solaris`)에서는 `Setpgid: true`로 owned Bridge에 자기 PID의 process group을 부여한다. Maestro의 foreground group interrupt는 Bridge에 중복 전달되지 않고 기존 private pipe가 shutdown을 전달한다. `setsid`, foreground terminal 전환, group kill을 추가하지 않는다. Runtime lock 미지원 platform은 기존 fail-closed 경계를 유지하며 이 spawn 설정으로 새 platform 지원을 선언하지 않는다.

### 7.2 Lifecycle state

Supervisor state는 다음 최소 전이를 가진다.

```text
idle → starting → healthy
          │          │
          └ failure ─┴→ backoff → starting
                              └→ exhausted

starting/healthy/backoff/exhausted → stopping → stopped
```

- 한 generation에 child는 최대 하나다.
- 새 child는 이전 child의 terminal `Wait`와 pipe drain이 끝난 뒤에만 spawn한다.
- Maestro가 stopping으로 전이한 뒤 관찰된 child exit는 restart를 만들지 않는다.
- Exit code `0`도 Maestro가 shutdown을 요청하지 않았다면 unexpected exit다.
- Startup timeout, heartbeat timeout, invalid protocol과 unexpected pipe EOF는 child health failure로 분류하고 exact child를 정산한 뒤 restart policy에 전달한다.

#### T06의 사건 판정과 전달 순서

한 generation의 최초 판정은 Maestro의 단일 동기화 경계에서 확정한다. Error 값은 원인 payload이며 출처를 비교하는 수단이 아니다. Channel readiness와 로그 timestamp도 사건 순서의 정본이 아니다.

- 아직 판정이 없으면 먼저 parent cancellation의 현재 관찰 가능 여부를 확인한다. 이미 취소됐다면 callback 실행이 늦어도 operator 출처를 확정한다. 그렇지 않으면 해당 producer의 health/protocol/log/Wait 판정을 확정한다. 확정 후 다른 사건이 이를 소급해서 바꾸지 않는다.
- Protocol decoder의 오류·unexpected EOF와 실제 `Wait` 반환은 producer가 결과 channel에 보내기 전에 기록한다. Stderr의 실제 I/O 오류도 같은 경계를 사용한다. 독립 reader들의 OS 수준 사건 발생 시점을 추정하지 않으며, 이 경계에서 판정한 순서를 사용한다.
- Ready/heartbeat와 terminal/EOF/Wait producer는 기존 monotonic health deadline을 확인한다. Deadline과 같거나 늦은 health update는 healthy timestamp를 갱신하지 않고 timeout을 확정한다. Watcher가 늦어도 EOF/Wait가 이 deadline 위반을 덮지 않는다. Timeout의 restart timestamp는 만료된 deadline이며, 늦은 관찰·전달·cleanup 시간은 연속 healthy 기간에 더하지 않는다.
- 정상 terminal protocol은 process exit를 확정하지 않는다. 실제 `Wait`가 아직 판정되지 않은 동안 operator stop을 계속 수락한다. 정상 stderr EOF 역시 종료 판정이 아니다. 실제 Wait가 먼저 판정되면 나중 cancellation이 자연 종료를 graceful 성공으로 바꾸지 않는다.
- 관찰 루프의 모든 반환 경로는 최초 판정을 소비한다. 뒤에 들어온 protocol/log 오류와 Wait payload는 별도 정산 evidence로 보존한다. 따라서 operator가 먼저 판정된 경우 graceful 경로를 사용하면서도 독립 protocol 오류를 최종 오류로 반환할 수 있다. 이미 받은 Wait receipt가 있으면 shutdown write를 시작하지 않는다.
- Timeout watcher 종료와 generation close는 통지·goroutine 정리다. 이미 확정한 timeout 종류와 timestamp를 지우지 않는다. Stop/kill 요청과 protocol 판정의 기존 `afterStop`/`afterKill` provenance 및 실제 Wait 종료 원인 검증도 그대로 유지한다.

### 7.3 Default bounded policy

B1 default는 다음으로 고정한다. Internal tests는 clock과 duration을 주입할 수 있지만 bootstrap CLI에서 이 값을 임의로 약화하는 flag는 만들지 않는다.

| 항목 | 기본값 |
| --- | ---: |
| ready timeout | 10초 |
| Bridge heartbeat interval | 2초 |
| heartbeat timeout | 8초 |
| graceful shutdown timeout | 5초 |
| restart window | 60초 |
| automatic restart budget | window 안에서 3회 |
| backoff | 첫 세 failure에 250ms → 500ms → 1s |

초기 spawn 뒤 failure가 발생할 때마다 failure timestamp를 기록한다. Window 안의 첫 세 failure에는 replacement spawn을 허용하고 네 번째 failure에서는 새 child를 만들지 않는다. 즉 하나의 60초 window에서 initial spawn과 replacement를 합쳐 최대 네 generation이 실행될 수 있다.

판정 순서는 다음으로 고정한다.

```text
failure 발생
→ now - 60초보다 오래된 failure timestamp 제거
→ current failure timestamp 추가
→ count == 1: 250ms 뒤 replacement spawn
→ count == 2: 500ms 뒤 replacement spawn
→ count == 3: 1s 뒤 replacement spawn
→ count >= 4: replacement 없이 exhausted
```

Child가 60초 연속 healthy하면 이전 failure streak를 비우고 다음 failure는 첫 restart로 취급한다. Deadline과 health interval은 wall clock이 아니라 monotonic duration으로 판정한다.

### 7.4 Exhausted state

Restart budget이 소진되면 Maestro는 다음을 수행한다.

- `bridge_restart_exhausted` structured event에 generation, exit/health reason과 restart history를 남긴다.
- child가 없는 `exhausted` state로 살아 있으면서 새 automatic spawn을 중지한다.
- OS stop signal은 계속 수락하고 정상 종료한다.

B1은 exhausted incident를 의미적으로 복구하거나 durable Incident Room을 만들지 않는다. Manual recovery, persistent restart history와 Graph repair는 self-hosting 이후 Maestro incident milestone의 책임이다.

### 7.5 Failure classification과 process exit

| failure | Maestro 처리 |
| --- | --- |
| 알려지지 않은 Maestro argument 또는 explicit value가 invalid | spawn 없이 즉시 exit `2` |
| Bridge path가 없거나 regular file이 아님 | spawn 없이 즉시 exit `2` |
| `spawn_id` 생성 등 supervisor internal invariant 실패 | owned resource 정산 뒤 exit `1` |
| `exec.Start` 실패 | failure timestamp를 기록하고 bounded restart |
| Bridge initialization/data lease/SQLite probe 실패 | child failure로 정산하고 bounded restart |
| startup/heartbeat timeout | exact child를 stop/Wait한 뒤 bounded restart |
| malformed protocol, identity/sequence 위반 | exact child를 stop/Wait한 뒤 bounded restart |
| 요청하지 않은 child exit (`0` 포함) | bounded restart |
| Maestro operator stop | restart를 금지하고 graceful/force settlement |
| restart budget 소진 | child 없는 `exhausted` state로 Maestro 생존 |

`exec.Start`가 process를 만들지 못한 경우에도 생성한 pipe/resource를 닫고 하나의 failure로 계산한다. Regular-file preflight를 통과한 뒤 발생한 permission, transient filesystem 또는 executable load failure를 임의로 fatal configuration으로 재분류하지 않는다.

Process exit contract:

```text
Maestro 0 = operator stop 뒤 owned child settlement 완료
Maestro 1 = supervisor internal fatal 뒤 가능한 cleanup 완료
Maestro 2 = invocation 또는 spawn 전 configuration preflight 실패

Bridge  0 = shutdown command, stdin EOF 또는 interrupt 수락 뒤 cleanup 완료
Bridge  1 = startup/runtime/resource cleanup failure
Bridge  2 = direct invocation/argument validation 실패
```

Maestro는 child exit code를 자기 exit code로 그대로 투영하지 않는다. Child outcome은 위 restart state machine의 입력이고, `exhausted`에서 이후 operator stop으로 정상 settlement하면 Maestro는 `0`으로 종료할 수 있다.

## 8. Data directory와 SQLite

Bridge는 resolved data directory의 exclusive runtime lease를 얻은 뒤 같은 directory 아래 `bridge.sqlite3`를 연다. 하나의 canonical data directory에는 active Bridge를 하나만 허용한다.

- Directory가 없으면 생성한다. Unix에서는 `0700`을 요청하고 Windows에서는 현재 사용자 ACL을 상속한다.
- Bridge는 `bridge.lock` file에 non-blocking exclusive advisory lock을 얻고 lock handle을 전체 process lifetime 동안 유지한다.
- Lock file은 truncate 없이 open/create하고 OS lock을 얻은 뒤에만 metadata를 갱신한다. Release를 표현하려고 file을 삭제하지 않는다.
- Lock file의 존재나 기록된 PID만으로 ownership을 판단하지 않는다. Crash 뒤 남은 file은 stale owner가 아니며 OS lock 획득 성공 여부만 authority다.
- Lease metadata에 `spawn_id`와 PID를 bounded diagnostic으로 기록할 수 있지만 다른 process를 종료하거나 stale 여부를 판정하는 근거로 사용하지 않는다.
- 이미 다른 Bridge가 lock을 보유하거나 현재 platform에서 lock을 확실히 획득할 수 없으면 fail closed하고 `ready` 전에 exit `1`로 끝난다.
- Lease는 SQLite보다 먼저 얻고 graceful shutdown에서 SQLite와 module resource를 닫은 뒤 마지막에 release한다. Force kill과 crash에서는 OS가 handle을 회수해야 한다.
- `database/sql`과 pinned `modernc.org/sqlite` driver를 사용한다.
- `sql.Open` 성공만으로 ready가 되지 않는다. Context-bounded `PingContext`와 `PRAGMA user_version` query가 성공해야 한다.
- B1은 domain table, migration registry와 Flow/Crew/Studio repository를 만들지 않는다.
- Connection handle은 Bridge lifetime 동안 유지하고 graceful shutdown에서 heartbeat를 멈춘 뒤 닫는다.
- Maestro는 `bridge.sqlite3`를 열거나 수정하지 않는다. Bridge DB가 열리지 않아도 Maestro supervisor는 실패를 관찰하고 restart policy를 적용할 수 있어야 한다.
- Database path, DSN과 error는 structured log에서 진단 가능하게 하되 credential, 전체 environment와 민감한 query parameter를 출력하지 않는다.

Maestro 자체의 durable incident store는 B1에서 만들지 않는다. Bridge DB와 운명을 분리해야 한다는 원칙을 지키기 위해 임시로 그 DB를 공유하는 구현도 하지 않는다. Maestro A, Maestro B 또는 direct Bridge가 같은 data directory를 사용하더라도 Bridge lease가 두 번째 runtime의 readiness를 차단해야 한다.

## 9. Flow/Crew/Studio boundary skeleton

B1은 각 subsystem에 distinct typed root를 둔다.

```text
flow.Root
crew.Root
studio.Root
```

- 각 package는 자기 owner와 금지 책임을 package documentation에 명시한다.
- Bridge는 세 concrete typed root를 직접 조립한다. 공통 `Manager`, service locator나 map-of-components로 감추지 않는다.
- B1 root는 bootstrap construction/readiness에 필요한 최소 surface만 가진다. Goal/Graph, Agent registry, Room/model/Tool method를 빈 stub으로 미리 만들지 않는다.
- 세 root가 서로를 import하거나 다른 subsystem의 state를 변경하지 않는다.
- Resource를 실제로 소유하지 않는 root에 의미 없는 `Close` wrapper를 추가하지 않는다.

Bridge readiness는 세 boundary가 construction되었다는 사실만 포함한다. Domain health와 recovery는 해당 subsystem이 실제 동작을 얻는 후속 milestone에서 추가한다.

## 10. Structured logging

두 process는 Go standard `log/slog` JSON handler를 stderr에 사용한다. 별도 logging framework를 만들지 않는다.

모든 record는 최소한 다음 field를 가진다.

```text
time
level
component = maestro | bridge
event
pid
spawn_id / generation (child lifecycle 관련 record)
```

Stable event name:

```text
maestro_starting
bridge_spawned
bridge_ready
bridge_heartbeat
bridge_stopping
bridge_stopped
bridge_exited
bridge_health_failed
bridge_restarting
bridge_restart_exhausted
maestro_stopping
maestro_stopped
```

- Error는 prose 한 줄에 합치지 않고 `error`, `operation`, `reason` field로 남긴다.
- 전체 environment, command-line secret, control frame raw bytes와 unbounded child output을 log하지 않는다.
- Maestro는 Bridge stderr를 동시에 drain한다. 필수 B1 field를 가진 valid JSON object line은 newline을 포함해 byte-for-byte 자기 stderr로 pass-through한다.
- Malformed, required-field 누락 또는 oversized child log는 원문 전체를 중첩하지 않고 bounded excerpt와 reason을 가진 Maestro JSON diagnostic으로 다시 encode한다. Log 문제를 control protocol failure로 오인하지 않는다.
- Maestro의 `slog` handler와 child pass-through는 같은 single stderr line sink를 사용한다. 두 goroutine이 valid JSON line bytes를 서로 끼워 쓰지 않는다.
- Structured log의 timestamp는 운영 관찰값이며 control ordering의 정본이 아니다. Ordering은 generation, protocol `seq`와 process `Wait`로 판정한다.

## 11. Stop, crash와 cleanup safety

### Maestro stop

1. OS interrupt/termination을 받으면 restart scheduling을 먼저 막는다.
2. Live child가 있으면 matching spawn identity의 `shutdown` command를 한 번 보낸다.
3. Bridge terminal event와 process exit를 graceful timeout까지 기다린다.
4. Timeout이면 저장한 exact process handle만 kill한다.
5. stdout/stderr drain과 `Wait`를 끝내고 Maestro가 종료한다.

### Bridge stop

1. 새 heartbeat 발행을 멈춘다.
2. `stopping`을 보낸다.
3. module-owned resource를 역순으로 닫고 SQLite handle을 닫는다.
4. `stopped`를 보낸 뒤 stdout을 flush하고 exit `0`으로 끝낸다.

Safety invariant:

- `Wait`는 child generation마다 정확히 한 번 호출한다.
- Stop/kill/restart race가 두 child를 동시에 만들지 않는다.
- Kill 후에도 반드시 Wait해 OS process resource를 회수한다.
- Parent가 사라져 stdin이 EOF가 되면 Bridge는 orphan으로 남지 않고 graceful shutdown을 시작한다.
- Pipe reader goroutine은 generation settlement 뒤 남지 않는다.
- Shutdown 중 error가 있어도 가능한 cleanup을 계속하고 최종 outcome에 원인을 보존한다.
- Test는 이름 기반 global process kill을 사용하지 않고 자기가 spawn한 handle만 종료한다.

## 12. Acceptance criteria

B1은 다음이 모두 확인되면 완료다.

1. `go build ./cmd/...`로 command package들의 컴파일 가능함을 확인하고 `go test ./...`가 process fixture와 policy test를 통과한다. 실제 smoke binary는 §4의 explicit `-o` command로 생성한다. 이는 B1의 task-specific 검증이지 bootstrap 전체에 별도 CI/acceptance engine을 추가하는 것이 아니다.
2. Relay-provided tmp에 explicit `-o` command로 두 binary를 build한 뒤 Maestro 하나를 실행하면 exact Bridge child가 data-directory lease를 얻고 SQLite와 module wiring 뒤 `ready`를 보낸다. 같은 directory의 두 번째 Bridge는 ready가 되지 않으며 첫 Bridge 정산 뒤에는 lease를 얻을 수 있다.
3. Bridge가 같은 spawn identity로 증가하는 heartbeat를 보내며 Maestro는 다른 identity, sequence regression, malformed/oversized frame을 health failure로 처리한다. Concurrent heartbeat/shutdown fixture에서도 stdout frame과 `seq`가 단일 serializer 순서로 유지된다.
4. Pre-ready와 healthy 상태에서 Maestro를 stop하면 Bridge가 initialization을 취소하거나 SQLite를 닫고 종료하며 parent는 child를 Wait한다. Graceful timeout fixture는 저장된 process handle만 kill하고 orphan을 남기지 않는다.
5. Healthy Bridge를 소유한 process handle로 종료하면 Maestro가 이전 generation을 정산하고 backoff 뒤 다른 spawn identity의 Bridge를 시작한다.
6. Fake monotonic clock으로 restart mapping, 60초 window의 네 번째 failure가 추가 spawn 없이 `exhausted`로 전이함과 60초 연속 healthy reset을 기다림 없이 검증한다. Real process smoke는 짧은 startup/heartbeat/stop 경로만 확인하며 실제 60초 sleep에 의존하지 않는다.
7. Invalid Bridge path는 spawn 전 Maestro exit `2`, `exec.Start` failure와 Bridge data lease/SQLite probe failure는 bounded restart 입력이 된다. 모든 경우 user-visible structured error를 남기고 ready로 보고하지 않으며 process exit contract를 고정한다.
8. Bridge stdout의 모든 line은 control protocol JSON이고 두 process의 stderr log는 필수 field를 가진 JSON record로 parse된다. Valid child log는 byte-identical pass-through되고 invalid log만 bounded Maestro diagnostic으로 바뀐다. Protocol/log pipe를 동시에 대량 기록해도 deadlock이나 unbounded buffer가 없다.
9. Bridge direct smoke와 Maestro-owned smoke가 같은 Bridge boot path를 사용한다.
10. Flow/Crew/Studio root가 distinct package에 있고 Bridge만 세 root를 조립하며 Maestro와 subsystem package 사이에 금지된 import가 없다.
11. M1 §3의 정식 build/direct-run seam으로 checker를 실행해 B1 production/test source를 포함한 결과가 exit `0`인지 확인한다. Build 실패와 checker exit `1/2`는 gate 실패이며 `go run`의 exit로 대신하지 않는다. Soft warning을 유지하면 M1의 Reviewer 근거 계약을 따른다.
12. Repository root에 runtime data, built binary, scratch file와 orphan child process가 남지 않는다.

Process integration test는 `testdata`의 owned helper child 또는 build된 real Bridge를 사용하고, 각 test의 cleanup에서 exact child handle을 정산한다. Test timeout 자체가 system-wide process kill을 호출해서는 안 된다.

## 13. B2 handoff

B2 Flow Graph kernel은 다음 durable output을 소비한다.

- 실제로 분리된 Maestro/Bridge process boundary
- Bridge lifetime과 함께 열린 `bridge.sqlite3` infrastructure
- Bridge composition root에 연결된 distinct `flow.Root`
- process ready/heartbeat/stop/restart behavior
- structured process event와 exact child identity

B2는 Flow-owned schema와 Graph lifecycle만 추가한다. Maestro가 Graph table을 쓰게 하거나 Flow failure를 곧바로 process restart로 바꾸지 않는다.

## 14. Task decomposition

각 Task는 앞 Task의 executable boundary를 소비하므로 B1에서는 순차 실행한다. Process test는 가장 작은 failing owned-child fixture를 먼저 만든 뒤 구현한다.

§12는 milestone 전체의 완료 조건이다. 개별 Task에서는 아래 완료 경계에 해당하는 부분만 검증한다. 참조한 acceptance 항목에 후속 Task의 behavior가 함께 적혀 있어도 그 기능을 선행 구현할 의무는 없다. 단, 실제로 생성한 process·pipe·DB resource의 최소 cleanup과 기존 test 통과는 그 Task부터 보장한다.

- `M2-T01` — 두 binary entrypoint, source layout, typed Flow/Crew/Studio roots와 JSON logging baseline을 만든다. §2, §3, §4, §9–10 `{solo}`
- `M2-T02` — data directory·runtime lock, pinned CGo-free SQLite open/probe와 Bridge resource lifetime을 직접 호출 fixture로 구현·검증한다. §4–5, §8 `{solo}`
- `M2-T03` — bounded control protocol codec와 Bridge ready/heartbeat/shutdown loop를 direct Bridge fixture로 구현·검증한다. §5–6, §10 `{solo}`
- `M2-T04` — Maestro가 shell 없이 exact Bridge를 spawn하고 identity·protocol·stderr를 동시 관찰하며 취소·오류 시 exact child 종료, 단일 Wait와 pipe reader 정리를 보장한다. §4, §6, §7.1–2, §10, §12.2–3·8 `{solo}`
- `M2-T05` — T04의 settlement 위에 idempotent graceful stop, timeout force stop과 stop/exit race 처리를 완성한다. §7.2, §11, §12.4·12 `{solo}`
- `M2-T08` — §19 C-005에 따라 terminal protocol과 실제 process 종료를 구분하고 terminal-first 상태에서도 operator stop의 bounded settlement를 보장한다. T05 뒤·T06 앞에 실행한다. `{solo}`
- `M2-T06` — monotonic timeout, bounded backoff/restart window, stable reset과 exhausted-alive state를 구현한다. §7.2–4, §12.5–6 `{solo}`
- `M2-T07` — real binary end-to-end smoke, import boundary와 structural gate를 검증하고 B2 handoff를 publish한다. §12–13 `{solo}`
- `M2-T09` — §21 C-007의 Windows console stop 경합을 보완한다. T07 최종 smoke·handoff 앞에서 수행하며 기존 command 오류 보존·direct Bridge interrupt·parent EOF를 유지한다. `{solo}`
- `M2-T10` — §22 C-008의 Unix foreground group 신호 경합을 보완한다. T09 뒤·T07 최종 검증 앞에서 수행하며 Unix용 group interrupt·direct interrupt/EOF 회귀와 실행 platform 한계를 명시한다. `{solo}`

### Task별 완료 경계

| Task | 이번 Task의 산출물과 검증 | 후속 Task에 남기는 것 |
| --- | --- | --- |
| M2-T01 | Build 가능한 entrypoint, distinct typed roots, CLI validation과 JSON logging baseline. Provider·Graph method의 빈 stub은 만들지 않는다. | SQLite lifetime은 T02, Bridge protocol은 T03, spawn은 T04다. |
| M2-T02 | Data path, exclusive runtime lock, SQLite open/probe와 부분 초기화 cleanup을 직접 호출 fixture로 검증한다. 취소 가능한 initialization 경계를 둔다. | §12.7의 Maestro preflight/spawn/restart 검증과 §12.9의 실제 두 boot 경로 비교는 T04 이후다. |
| M2-T03 | Codec, Bridge 단일 serializer와 ready/heartbeat/shutdown을 direct Bridge fixture로 검증한다. Pre-ready cancel·stdin EOF와 DB/lock 해제를 포함한다. | §12.3의 Maestro health 판정과 §12.8의 child log pass-through는 T04다. |
| M2-T04 | Exact spawn, identity/frame 검증, stdout/stderr 동시 drain과 log sink. 정상 종료·오류·취소 fixture 모두 child handle 종료, 정확히 한 번의 Wait, pipe reader join을 보장한다. | Graceful command/deadline/race 정책은 T05, automatic replacement와 health deadline은 T06이다. 이 단계의 failure는 재시작 없이 정산해 반환할 수 있다. |
| M2-T05 | Shutdown command, graceful deadline, timeout kill, pre-ready/healthy stop과 중복 stop/exit race를 검증한다. 종료 deadline은 command 전송을 포함하며 막힌 write 때문에 force-stop 경로를 못 타서는 안 된다. | Restart/window/exhausted 동작은 T06이다. |
| M2-T08 | §19 C-005의 terminal-first·Wait-pending·operator cancel 경합을 실제 owned child fixture로 검증하고 bounded settlement와 기존 종료/오류 evidence를 함께 보존한다. 현재 source의 구조 gate 및 soft 유지 근거도 다시 확인한다. | T06 health timeout/restart나 새 process-control API는 추가하지 않는다. |
| M2-T06 | Monotonic startup/heartbeat timeout과 restart policy를 settlement에 연결한다. Fake clock으로 §12.5–6과 start failure budget을 검증한다. | 전체 real binary smoke와 문서 handoff는 T07이다. |
| M2-T07 | §12 전체의 real smoke·import boundary·구조 gate를 확인하고 B2 handoff를 공개한다. | Flow-owned schema와 실행 kernel은 B2다. |
| M2-T09 | Windows Maestro-owned Bridge의 console 상속을 분리하고 실제 두 binary console stop, direct Bridge interrupt와 parent EOF cleanup을 검증한다. | Descendant containment·service installer·Unix signal policy 변경은 포함하지 않는다. |
| M2-T10 | 기존 Unix 지원 범위에서 Bridge process group을 분리한다. Unix signal범위·direct interrupt/EOF·독립 EPIPE 보존 회귀와 fresh 구조 gate를 확인하고 native/compile-only 근거를 구분한다. | Group kill·session 분리·process-tree manager·새 OS 지원은 포함하지 않는다. |

## 15. Non-goals

- Goal, Task, Graph, Node, Edge, NodeRun 또는 Artifact schema
- Flow scheduling, retry/resume와 integration policy
- Agent, Role, Skill과 Tool Authority registry
- Room, provider/model invocation, Tool loop와 Git workspace execution
- Bridge HTTP API, UI, Chat, public health endpoint와 port allocation
- semantic stuck 판정, Conductor Agent, Incident Room와 dynamic Graph repair
- Maestro durable incident store, binary replacement와 rollback
- Plugin Manager 또는 external Plugin Host
- production daemon/service installer와 OS service registration
- existing Igor-* schema/API compatibility
- user-configurable supervisor policy surface

## 16. Risk notes

- **이름 기반 process 제어로 퇴행:** process handle, spawn identity와 private pipe를 함께 정본으로 사용한다.
- **Restart storm:** rolling window, monotonic backoff와 exhausted-alive state로 spawn을 bounded한다.
- **Pipe deadlock:** protocol과 stderr를 동시에 bounded drain하고 generation cleanup에서 goroutine을 join한다.
- **Composition root 비대화:** Bridge는 construction/health/shutdown ordering만 소유하고 subsystem domain decision을 받지 않는다.
- **SQLite가 ownerless shared store가 되는 위험:** B1은 connection lifetime만 만들고 domain table/repository는 후속 owner task에 남긴다.
- **Test orphan:** 모든 fixture는 returned process handle과 Wait receipt를 소유하며 global kill을 사용하지 않는다.
- **미래 descendant orphan:** B1의 exact-handle guarantee는 direct Bridge child까지만 적용된다. Studio가 Tool subprocess를 만들기 전 process group, Windows Job Object 또는 Studio-owned descendant registry/settlement 중 하나를 설계하며, Bridge force kill이 미래 실행 tree 전체를 자동 정리한다고 가정하지 않는다.

## 17. T04 복구 시 남은 정산 지적

AR의 T04 review round 2에서 다음 기존 계약 위반이 남았다. T04가 아직 미완료이므로 같은 Task에서 수정하며, T05 graceful deadline이나 T06 restart를 앞당기지 않는다. 위치는 보존된 `M2-T04-71f2d9f35641-repair-1` source 기준이다.

- **Protocol/log drain과 local close:** `internal/maestro/run.go:42`는 protocol result가 아직 channel에 게시되지 않았으면 parent reader를 먼저 닫는다. Child가 malformed frame을 쓰고 종료했지만 observer가 늦게 실행되는 경우, 아직 pipe 안에 남은 frame이 `os.ErrClosed`로 대체되어 invalid protocol evidence를 잃는다. Stderr의 이미 기록한 valid log도 같은 정리 순서의 영향을 받는다. Child 정산과 reader drain을 구분해 이미 쓴 bytes를 처리하고, 로컬 강제 close와 child EOF를 혼동하지 않는다. 완료 조건은 `Wait`가 먼저 관찰되고 reader가 지연되는 결정적 fixture에서 malformed evidence 및 valid log가 보존되고 정확히 한 번의 Wait와 reader join이 끝나는 것이다. Descendant process 관리 자체는 §16의 후속 범위로 유지한다.
- **Kill 요청과 실제 exit 원인:** 같은 파일 `:52`의 `waitSettlementError`는 Kill 반환이 nil이면 모든 Wait 오류를 버린다. Signal 전달 성공은 자연 종료와 경합한 process의 exit 원인을 증명하지 못한다. 특히 Unix의 아직 회수하지 않은 process를 대상으로 한 성공한 signal 요청과 자연 nonzero Wait 결과를 동일시할 수 없다. 완료 조건은 실제 Wait evidence를 보존하고, 예상한 kill에 의한 종료라고 확인할 수 있는 경우에만 해당 오류를 예상 정산으로 분류하는 것이다. 자연 nonzero exit와 kill 요청 경합을 검증하고 platform에서 실행하지 못한 경우 compile 또는 policy fixture를 실제 process 검증처럼 보고하지 않는다.

기존 §6·§10·§11의 evidence 보존·byte-identical log·단일 Wait 계약을 구체화한 것이며 새로운 기능이나 정책 상한을 추가하지 않는다.

## 18. T05 복구 시 남은 command 결과 판정 지적

T05의 `M2-T05-ed0399649cc7-repair-1`은 graceful command, deadline, force stop 및 여러 stop/exit race를 구현했지만 review round 2의 다음 지적이 남아 미완료다. 복구에서는 AR이 보존한 최신 carry를 검토·적용해 기존 산출물을 유지하고, 완료된 앞단계를 처음부터 다시 설계하지 않는다. 최종 검증은 수정 후 실제 tree에서 수행한다.

- **원인과 위치:** `internal/maestro/stop.go:77`의 `commandInterrupted`는 `commandDone`을 즉시 수신할 수 있는지로 계산된다. Write가 deadline 전에 독립적인 `EPIPE`, `os.ErrClosed` 또는 Windows broken-pipe 오류를 판정했어도 결과의 channel 게시만 늦으면 interrupted로 분류된다. 이후 clean terminal 또는 확인된 force kill 경로에서 실제 command 오류를 local-close 오류로 오인하여 지운다.
- **영향과 수정 범위:** §11의 shutdown 오류 보존 계약 위반이다. Write 결과의 판정과 stop 경계 결정을 같은 동기화 경계에서 순서화하고, 결과 전달 지연이 그 판정을 바꾸지 않도록 한다. Channel readiness만을 완료 여부의 대리값으로 사용하지 않는다. 정상 child 종료·force stop 때문에 발생한 알려진 pipe-close 오류만 기존 benign race 조건에 따라 처리하고, 독립적으로 판정된 command 오류는 로그와 최종 outcome에 보존한다.
- **완료 조건:** deadline 전에 독립적인 `EPIPE` 계열 오류의 판정을 끝낸 뒤 publication만 stop 경계 뒤로 지연하는 결정적 fixture가 force kill 뒤에도 해당 오류를 보존한다. Suppression 대상이 아닌 `io.ErrShortWrite`만으로 이 조건을 검증하지 않는다. 기존 healthy/pre-ready graceful stop, clean terminal/status-0 exit와 늦은 writer의 benign race, blocked write deadline, exact child Wait 및 reader/writer join도 유지한다. T06 restart policy는 추가하지 않는다.

## 19. C-005 — terminal-first 상태의 operator stop 보완

T05는 AR이 `9d474fb1ac5adc64582293d394143f0a1332ccf7`에 통합했다. 조율 세션의 검증과 독립 리뷰에서 아래 기존 T05 계약 미충족을 확인했고, 통합된 source에서도 재현했다. 완료 기록은 유지하고 새 `M2-T08`을 T06보다 먼저 실행한다.

- **위치·원인:** 위 commit의 `internal/maestro/run.go:199`, `awaitFirstOutcomeWithObservedHooks`가 terminal protocol을 직접 관찰하면 `ctxDone = nil`로 설정한다. 실제 `Wait`가 아직 없는데도 이후 operator cancellation을 받지 않는다.
- **재현과 영향:** `{terminal:true}`를 실제로 수신한 뒤 cancel하고 Wait 결과를 보류하면 observation이 반환되지 않아 `stopChild`의 graceful timer·force kill에 도달하지 못한다. 종료용 Wait 결과를 주어야 비로소 반환한다. Child가 `stopping`/`stopped`와 stdout EOF를 보낸 뒤 계속 살아 있는 경우도 동일하게 Maestro 중지와 child 정산이 막힌다. §5가 명시하듯 terminal frame/EOF는 process 종료의 최종 증거가 아니다.
- **근거:** 조율 세션과 독립 Reviewer가 별도 source snapshot의 단위 재현에서 같은 실패를 확인했다. 통합된 main에서도 동일 실패를 확인했으며 `run.go` blob은 `e1d8e739338336250892e1fa66f03158e06614d0`이다. 이 단계의 evidence는 단위 fixture이며 실제 child 재현을 수행했다고 주장하지 않는다.
- **수정 범위:** 이미 관찰한 자연 종료·protocol evidence를 보존하면서 operator stop과 bounded cleanup을 계속 수락한다. Terminal protocol과 실제 Wait의 역할을 분리하며, 자연 종료를 소급해서 operator 성공으로 바꾸지 않는다는 이유로 cancellation을 영구 비활성화하지 않는다. T06의 startup/heartbeat timeout을 앞당기는 작업이 아니다.
- **완료 조건:** valid terminal frame/EOF를 보낸 뒤 살아 있는 owned child를 만들고, operator cancel 뒤 정해진 graceful deadline 안에 필요한 exact-handle force stop·단일 Wait·reader/writer join이 완료됨을 확인한다. 이미 관찰된 실제 Wait의 자연 status-0·nonzero evidence, terminal-first 뒤 정상적으로 도착한 Wait evidence와 post-exit write 방지, §18의 독립 command 오류 보존, 기존 graceful/blocked-write 경합 검증을 함께 유지한다. Global kill이나 임의 process 이름 검색은 사용하지 않는다.
- **구조 검증:** 최종 source에 대해 M1 정식 build/direct-run gate를 수행한다. 현재 관찰 루프 70 logical lines, `run_test.go` 716 lines 및 terminal-first test 71 lines의 soft warning은 이전 645-line 파일에 대한 유지 승인으로 대체하지 않는다. 변경 책임에 맞게 구조를 정리하거나 실제 최종 finding별 독립 Reviewer 유지 근거를 남긴다. 상한·metric·예외 규칙을 완화하거나 줄 수만 맞추는 분할을 하지 않는다.

## 20. T06 복구와 C-006 — cancellation 출처 보존

T06은 아직 미완료다. AR이 보존한 최신 generation 2 carry에는 restart/health 구현과 검증 기록이 있지만, 공식 code review 진입 전에 checkpoint 용량 소진으로 정지했다. 복구에서는 기존 산출물과 고정 patch를 대조·보존하고 아래 결함을 수정한 뒤 최종 tree의 검증 및 AR 정식 review 경로로 진행한다. T06 전체를 처음부터 다시 설계하지 않는다.

- **위치·원인:** `M2-T06-e91db3b5eafc-repair-1`의 `internal/maestro/run.go:208`은 `errors.Is(observation.outcome, operatorCause)`로 operator cancellation의 출처를 판단한다. Slice 필드를 가진 값 타입 error는 `WithCancelCause`에 유효하지만 비교 가능한 error가 아니므로, parent cause가 그대로 전파되어도 이 판정이 false가 된다.
- **재현과 영향:** 조율 세션과 독립 Reviewer의 별도 단위 fixture에서 parent→health context의 cancellation 전파를 확인했으나 `operatorStop=false`, `gracefulRoute=false`였다. 이 observation은 graceful `stopChild` 대신 실패 정산 경로로 가므로 operator stop을 오분류한다. 검토 대상 `run.go` blob은 `ed107acf89cb6e22423d2f08aa1fe080ae6e49d9`다. 실제 child 재현을 수행했다는 주장은 아니다.
- **수정 범위:** cancellation을 발생·관찰하는 경계에서 출처를 보존하고, 원인 error는 별도 payload로 전달한다. Error 값의 비교 가능성, 문자열, wrapping/`Is` 관계를 출처의 대리값으로 사용하지 않는다. 내부 health timeout이 먼저 결정된 뒤 parent가 취소되는 경우도 소급해서 operator stop으로 바꾸지 않는다.
- **완료 조건:** non-comparable custom operator cause에서도 graceful stop과 matching command 경로가 유지된다. 원인 값이 같거나 wrapping 관계여도 먼저 결정된 internal health timeout의 출처가 유지되는 회귀를 함께 검증한다. 기존 timeout·restart/window·stable reset·exhausted-alive, C-005 terminal/Wait 및 독립 command 오류 검증을 보존한다. 같은 변경에서 `docs/inbox/separate-health-timeout-from-operator-cancellation.md`의 잘못된 cause 비교 권고도 실제 출처 계약과 맞춘다.
- **검증 경계:** 수정 후 실제 tree에서 targeted test, 전체 Go test/build와 정식 direct 구조 gate를 확인한다. 기존 체크 결과를 새 source의 검증으로 재사용하지 않으며, checkpoint 소진을 피하려고 모델·상한·완료 기록을 바꾸거나 검토를 생략하지 않는다. T07 전체 smoke/handoff와 후속 domain 기능은 이번 수정으로 앞당기지 않는다.

## 21. C-007 — Windows console stop의 중복 신호 경합

T07 real binary smoke에서 기존 정상 operator stop 계약의 공백을 확인했다. 완료된 T06 기록은 유지하며 보완 `M2-T09`를 T07 앞에 둔다.

- **위치·원인:** 기준 `7f9ae2c105d2e31e8c7beb7cfcec0a2897a11dad`의 `internal/maestro/process.go:startChild`는 Bridge가 Maestro console을 상속하게 한다. 두 CLI는 `signal.NotifyContext`를 등록하므로 같은 console stop을 동시에 받아 Bridge가 stdin을 먼저 닫을 수 있다.
- **반례·영향:** explicit `-o`로 만든 실제 Maestro/Bridge를 숨겨진 전용 console에서 기동한 뒤 그 console에만 `CTRL_BREAK_EVENT`를 보냈다. Bridge는 `reason=context_canceled`로 정상 정산했으나 Maestro의 shutdown write가 `The pipe is being closed`로 판정되어 `control_write_failure`, `maestro_failed`, exit `1`이 남았다. §7.5·§11의 정상 operator stop 경계를 어긴다. Process는 모두 소유 handle로 정산했다.
- **범위:** Windows Maestro-owned Bridge만 `CREATE_NO_WINDOW`로 spawn하여 console 신호를 받지 않고 private pipe command/EOF로 종료하게 한다. `stop.go`의 독립 command 오류 보존을 완화하지 않으며 direct Bridge interrupt를 제거하지 않는다. Unix process 동작, 후속 descendant containment와 service 설치는 변경하지 않는다.
- **Platform 근거:** Microsoft의 [process creation flags](https://learn.microsoft.com/en-us/windows/win32/procthread/process-creation-flags)는 `CREATE_NO_WINDOW`에서 console handle이 설정되지 않음을 명시한다. [GenerateConsoleCtrlEvent](https://learn.microsoft.com/en-us/windows/console/generateconsolectrlevent)는 호출자와 console을 공유하는 process에만 신호를 전달한다. 실제 pipe 동작은 별도 실행으로 검증한다.
- **완료 조건:** 실제 두 binary의 Windows console stop에서 Maestro exit `0`, Bridge의 matching `maestro_stop`, 단일 generation·Wait 및 reader join을 확인한다. Direct Bridge OS interrupt, 실제 Maestro 소실 뒤 Bridge handle 종료·동일 data directory 재획득, 기존 pre-ready/force-stop/독립 command 오류 회귀와 fresh direct 구조 gate를 통과해야 한다. Windows 실행을 Unix 실제 검증으로 주장하지 않는다.

## 22. C-008 — Unix foreground group interrupt 중복 전달

별도 M2 누적 마감 Reviewer의 R1(P2)을 조율 세션이 채택하여 보완 `M2-T10`을 T09 뒤·T07 앞에 둔다. 기존 후보와 T09/T07 증거는 보존한다.

- **위치·원인:** 후보 `58d943bf28d36b4840b1e65c487af4a161ca9192`의 `internal/maestro/process_other.go`는 모든 non-Windows에서 nil spawn attribute를 제공했다. Bridge가 Maestro의 process group을 상속하므로 terminal Ctrl+C가 두 CLI의 `signal.NotifyContext`에 전달된다.
- **반례·영향:** Maestro operator context 취소 → Bridge가 자기 취소 경로에서 stdin close → terminal 판정 전 Maestro shutdown write가 독립 EPIPE로 완료 → 정상 Bridge terminal/Wait 뒤에도 오류가 보존되어 Maestro exit `1`이 가능하다. §7.5·§11·§12.4의 정상 stop 계약 공백이며 Unix source와 OS 계약으로 입증한 interleaving이다. Unix native 재현을 수행했다는 주장이 아니다.
- **수정 범위:** 기존 Unix runtime-lock 지원 build tag에만 `Setpgid: true`를 제공한다. [Linux man-pages의 process group 계약](https://man7.org/linux/man-pages/man2/setpgid.2.html)과 Go `syscall.SysProcAttr`의 zero `Pgid` 계약에 따라 exec 전에 child 자신의 PID로 group을 분리한다. Windows `CREATE_NO_WINDOW`, direct Bridge interrupt, private stdin command/EOF 및 exact handle Kill/Wait는 유지한다. 독립 EPIPE를 숨기거나 process-tree manager·group kill·session 정책을 추가하지 않는다.
- **검증 경계:** Unix fixture는 자신이 만든 Maestro 전용 group과 Bridge group의 차이를 검사하고 해당 Maestro group에 SIGINT/SIGTERM을 전달한 뒤 matching `maestro_stop`, 단일 generation, Wait/reader join과 Maestro exit `0`을 확인한다. Direct Bridge interrupt/EOF·terminal ordering·lease 재획득 및 기존 독립 EPIPE 보존 fixture를 유지한다. Group signal은 사용자 foreground group이 아닌 test-owned unreaped Maestro group에만 보내며 cleanup은 exact process handle만 사용한다.
- **증거 한계:** native Unix 환경이 있으면 위 fixture를 실행한다. 없으면 사용 가능한 환경 확인, 지원 target의 source 선택·compile 결과와 native 미실행을 명확히 분리해 새 후보를 독립 재검토한다. Compile을 실제 signal 동작의 PASS로 기재하지 않는다. Windows 회귀와 fresh build/direct 구조 gate를 확인하되 이미 검토된 전체 suite를 새 변경 근거 없이 반복하지 않는다.
