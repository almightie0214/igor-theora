# Studio Tool broker

Studio는 native Tool 실행, 파일 관측, process lifecycle과 durable receipt를 소유한다. Crew snapshot의 immutable allowlist와 authenticated Lane/Run을 매 호출 확인한다. Bridge는 정상 admission·operator authority·Flow lease를 연결한다. 이 API는 OS sandbox가 아니다. [실행 권한 경계](agents-and-runtime.md#실행-권한-경계)를 따른다.

## 현행 모델 Tool

- `workspace.diff`: Reviewer의 고정 base/candidate를 비교한다. `path`(전체는 빈 문자열), byte `offset`/`limit`으로 읽으며 임의 ref나 process 실행은 허용하지 않는다.
- `workspace.read`: workspace regular file의 전체 또는 `offset`/`limit` byte 범위를 반환한다. 원본 4 MiB, 모델 excerpt 32 KiB 상한이다. 명시 read는 동일 내용이어도 생략하지 않는다. 결과는 `size`, `truncated`를 표시한다.
- `workspace.write`: 새 파일을 create-only로 생성한다. 최대 4 MiB이며 없는 부모 directory는 기존 경로 검사를 통과한 뒤 순차 생성한다. 기존 파일 수정은 patch 또는 승인된 process를 사용한다.
- `workspace.patch`: `files` 배열에 `path`, `operation` (`create`/`update`/`delete`)를 전달한다. `create`는 `content`를 사용하며 없는 부모 directory도 생성한다. `update`는 여러 `{old,new}` hunk를 사용하며 `delete`는 추가 내용을 받지 않는다. `old`는 문맥을 포함한 비어 있지 않은 exact byte 문자열이며 적용 시점에 정확히 한 곳과 일치해야 한다. SHA 입력이나 전체 read 증명은 요구하지 않는다.
- `source.read`: 같은 Run의 성공한 파일 Tool ID 또는 admitted `input:` source의 저장 당시 byte 범위를 반환한다. 현재 workspace와 혼동하지 않는다. Reviewer의 same-Run receipt, gate 출력과 bound implementation process 조회는 [Reviewer 읽기 계약](reviewer-packet.md)을 따른다.
- `process.run`: 절대 경로 또는 서버 PATH에서 찾을 단순 실행 파일 이름인 `executable`과 명시 `args`를 받는다. 상대 경로와 현재 디렉터리의 묵시적 탐색은 거부한다. 새 process dispatch에서 이름을 절대 경로로 해석하고 그 경로·파일 해시를 receipt에 기록한다. 원 요청 digest는 입력 이름을 유지하며 같은 호출의 receipt replay는 PATH를 다시 검색하거나 실행하지 않는다. 최대 256 args, arg별 32 KiB다. Shell은 shell executable/argv로 명시한다. CWD/scratch는 admission scope이며 host 환경을 상속하지 않는다. 명령별 wrapper 목록이나 추가 read 의식은 없다. 현재 승인 만료와 사용자 취소에 따라 중지한다. Run 시간 예산은 없다. stdout/stderr는 각각 32 KiB로 제한·drain하며 JSON 결과에 exit code, 두 stream, truncation을 구분한다.

Patch 입력 JSON과 batch의 보유 before/after bytes 및 path overhead는 각각 4 MiB 이하다. 파일별 결과는 모두 반환하며 일반 read의 32 KiB truncation으로 batch effect 목록을 잘라내지 않는다. Native result 전체 상한은 4 MiB이고 provider wire/context budget은 별도로 적용된다. 숨은 step cap은 없다.

Process의 실행 CWD는 승인된 Workspace다. Git Workspace는 allocator 소유권 검증을 거치며, 소유권 증거가 없는 Workspace는 상위 Git metadata를 거부한다. Scratch는 실행 CWD가 아니므로 원본 저장소의 `.theora/scratch` 아래에 둘 수 있다. Scratch의 절대 경로·디렉터리 존재·상위 디렉터리 링크 검사는 유지하며, 승인에 고정된 경로와 Flow 자원 범위 검증도 그대로 적용한다.

## 관측과 실패

모델 응답 수신과 Tool 처리 완료는 별개다. malformed 인자·알 수 없는 Tool·Crew 권한 거절은 원 응답 identity에 거절/미실행 처리 결과를 연결하고, 같은 loop의 다음 요청에 교정 입력을 넣는다. 빈 temporary ceiling은 Crew denial이다. broker 미연결·상충 Tool 정의와 process 승인·profile·directory 사전 검증 실패는 Studio 구성 오류이며 모델에게 같은 인자를 고치라고 반복하지 않는다. 이 경로를 근거 없는 효과 정산 대기로 바꾸지 않는다. `tool_processing_uncommitted`는 실제 처리 결과 또는 실행 intent의 저장이 확정되지 않은 경우에만 사용한다. 그 밖의 미분류 실행 오류는 실제 단계와 안전한 오류 범주를 보존해 `execution_investigation_required` 또는 구체적인 `runtime_*` 결과로 마감하고 공통 조사에 연결한다. 실제 unknown 효과와 저장 실패는 처리 완료가 아니다.


Process 환경은 부모 환경을 일괄 상속하지 않는다. Windows에서는 Node/OpenSSL 초기화에 필요한 `SystemRoot`를 Windows API로 조회하여 dispatch intent에 기록하고 child에 전달한다. 부모의 같은 이름 값이나 임의 token/secret 환경 변수는 복사하지 않는다. 이 동작은 OS sandbox나 같은 사용자 credential 파일의 접근 차단을 뜻하지 않는다.

한 native executor는 폐기 가능한 한 파일 관측을 보유한다. 정규화 workspace/path, SHA-256, bounded 전체 byte를 기록하고 read 요청마다 실제 bytes로 재검증한다. mtime/size로 동일성을 추정하지 않는다. 성공 patch 뒤 결과 bytes로 관측을 갱신하고 process 전에는 무효화한다. SHA는 동일성 검사이지 모델 기억·열람·권한 증거가 아니다. 내부 계산은 추가 모델 호출이나 unchanged 안내를 만들지 않는다. 디스크 read가 사라진다는 보장은 없다.

Patch는 전체 batch 경로·구문·hunk를 effect 전에 검증한다. 이후 실패는 파일별 `applied`, `not_applied`, `effect_unknown`으로 구분한다. 전체 원자성이나 rollback을 주장하지 않는다. 같은 `(Run, call ID)`/payload는 durable receipt만 재생하며 다른 payload는 충돌이다. 중단 intent는 unknown을 보존한다. Write의 경로 검사·부모 생성·파일 open이 정상적으로 실패하면 `failed`이며, 파일을 연 뒤 write·short write·sync·close 오류는 `effect_unknown`이다. 부모만 생성되고 파일 생성이 실패하면 기존 오류 결과에 `parent directories were created`를 남긴다. 부모 전체 목록이나 별도 DB·정산·복구 경로를 추가하지 않는다. 재시도는 관련 결과를 확인한 뒤 새 patch를 구성해야 한다.

## 실행 및 보안 경계

`ToolEffectAuthority`는 trusted composition 입력이고 모델 JSON이 아니다. File write/patch는 실제 effect와 durable receipt 저장 전체에 Flow operation을 예약하며, Process는 정상 ProcessApproval, 지원 profile/platform, 현재 operator policy 및 Flow lease를 spawn 전에 재확인한다. Allocator의 exact owned Git worktree만 특별히 허용하며 일반 Git directory를 임의로 채택하지 않는다. Reviewer의 직접 patch/process 호출도 거부한다. Git 통합·게시와 runtime 정본 mutation은 기존 owner 전용이다.

Trusted-local은 host 사용자 권한으로 실행하며 간접 파일 접근, Git metadata, 같은 사용자 credential, network를 격리하지 않는다. Patch의 path guard를 process sandbox로 주장하지 않는다. Windows Job Object와 Linux process group의 실제 보장 범위는 ProcessProfiles의 승인 notice를 따른다. Wait/exit, stream drain, descendant cleanup이 모두 확인돼야 settled가 되며 불명확 effect는 unknown으로 남는다. 취소·revocation은 resource release 증거가 아니다.

파일 Tool은 `os.Root` handle-relative 접근과 traversal/`.git`/symlink/reparse 방어를 사용한다. Update는 새 임시 파일을 sync/close한 후 directory entry를 교체하므로 외부 hardlink inode를 truncate하지 않는다. Task별 독립 worktree·단일 executor가 전제이며 hostile concurrent writer 격리, 비교 후 원자 CAS, 여러 파일 원자성, parent directory의 power-loss durability는 보장하지 않는다.

## Journal와 검증

`studio_tool_calls` 및 기존 `studio_process_calls`의 intent/receipt가 정본이다. 파일/process 간 call identity 이동을 거부한다. `ToolEffects`가 두 journal을 bounded 조회하고 `ReconcileToolEffects`가 trusted Flow quarantine port로 unknown을 전달한다. 캐시는 journal을 대신하지 않는다. Native history 검증과 progress/recovery도 두 journal을 사용한다.

새 Project source의 `source.read` 범위·UTF-8·현재 source 검증 실패도 같은 intent와 failed receipt로 저장한 뒤 loop가 소비한다. 저장 실패는 처리 완료가 아니며 기존 intent와 cursor를 보존한다. 공개 API에서 과거 성공 receipt를 다시 열 때는 현재 source authority를 재확인하고, 거절 결과로 원 성공 receipt를 덮어쓰지 않는다. 이미 소비한 native history의 원 receipt 재생은 새 원문 열람과 구분한다.

검증은 `go test ./...`, `go test -tags theora_fixture ./internal/bridge -run TestDevelopment -count=1`, `go vet ./...`와 fresh `structurecheck -root .`다. `TestDevelopmentGeneralToolsFindingsFixPublication`은 local HTTP 모델의 multi-hunk patch, process CRUD, 명시 read, 후속 patch를 Implement와 Fix에서 실행하고 immutable candidate·3-way 준비·검토·exact local publication을 확인한다. 단계별 5 Tool 호출/6 model turn을 사용하며 실제 request byte와 fixture token 계량을 test log에 기록한다. 실사용 절감률은 주장하지 않는다. Windows symlink 생성 권한 부족은 해당 test만 SKIP한다.
