# Studio Tool broker

Studio는 native Tool 실행, 파일 관측, process lifecycle과 durable receipt를 소유한다. Crew snapshot의 immutable allowlist와 authenticated Lane/Run을 매 호출 확인한다. Bridge는 정상 admission·operator authority·Flow lease를 연결한다. 이 API는 OS sandbox가 아니다. [실행 권한 경계](agents-and-runtime.md#실행-권한-경계)를 따른다.

## 현행 모델 Tool

- `workspace.read`: workspace regular file의 전체 또는 `offset`/`limit` byte 범위를 반환한다. 원본 4 MiB, 모델 excerpt 32 KiB 상한이다. 명시 read는 동일 내용이어도 생략하지 않는다. 결과는 `size`, `truncated`를 표시한다.
- `workspace.write`: 새 파일을 create-only로 생성한다. 최대 4 MiB이며 없는 부모 directory를 workspace 안에 순서대로 생성한다. 기존 파일 수정은 patch 또는 승인된 process를 사용한다.
- `workspace.patch`: `files` 배열에 `path`, `operation` (`create`/`update`/`delete`)를 전달한다. `create`는 없는 부모 directory를 생성하고 `content`, `update`는 여러 `{old,new}` hunk를 사용하며 `delete`는 추가 내용을 받지 않는다. `old`는 문맥을 포함한 비어 있지 않은 exact byte 문자열이며 적용 시점에 정확히 한 곳과 일치해야 한다. SHA 입력이나 전체 read 증명은 요구하지 않는다.
- `source.read`: 같은 Run의 성공한 파일 Tool ID 또는 admitted `input:` source의 저장 당시 byte 범위를 반환한다. 현재 workspace와 혼동하지 않는다.
- `process.run`: 절대 `executable`과 명시 `args`를 받는다. 최대 256 args, arg별 32 KiB다. Shell은 shell executable/argv로 명시한다. CWD/scratch는 admission scope이며 host 환경을 상속하지 않는다. 명령별 wrapper 목록이나 추가 read 의식은 없다. 현재 승인 만료와 Run wall budget 중 먼저 도달한 시점에 중지한다. stdout/stderr는 각각 32 KiB로 제한·drain하며 JSON 결과에 exit code, 두 stream, truncation을 구분한다.

Patch 입력 JSON과 batch의 보유 before/after bytes 및 path overhead는 각각 4 MiB 이하다. 별도로 effect 전에 모든 create 부모가 새로 생기는 최악의 경우의 JSON 결과 크기를 계산한다. 기존·공유 부모도 보수적으로 포함하며, 전체 경로·상태와 실패 진단 여유가 native 결과 4 MiB에 들어가지 않으면 파일·디렉터리 생성 전에 거부한다. 파일별 결과는 모두 반환하며 일반 read의 32 KiB truncation으로 batch effect 목록을 잘라내지 않는다. 실패한 파일의 진단 문자열만 UTF-8 32 KiB로 제한하고 `error_truncated`로 표시한다. 전체 오류는 원 Tool receipt의 `Error`와 executor-return 기록에 보존한다. Native result 전체 상한은 4 MiB이고 provider wire/context budget은 별도로 적용된다. 숨은 step cap은 없다.

## 관측과 실패

Process 환경은 부모 환경을 일괄 상속하지 않는다. Windows에서는 Node/OpenSSL 초기화에 필요한 `SystemRoot`를 Windows API로 조회하여 dispatch intent에 기록하고 child에 전달한다. 부모의 같은 이름 값이나 임의 token/secret 환경 변수는 복사하지 않는다. 이 동작은 OS sandbox나 같은 사용자 credential 파일의 접근 차단을 뜻하지 않는다.

한 native executor는 폐기 가능한 한 파일 관측을 보유한다. 정규화 workspace/path, SHA-256, bounded 전체 byte를 기록하고 read 요청마다 실제 bytes로 재검증한다. mtime/size로 동일성을 추정하지 않는다. 성공 patch 뒤 결과 bytes로 관측을 갱신하고 process 전에는 무효화한다. SHA는 동일성 검사이지 모델 기억·열람·권한 증거가 아니다. 내부 계산은 추가 모델 호출이나 unchanged 안내를 만들지 않는다. 디스크 read가 사라진다는 보장은 없다.

Patch는 전체 batch 경로·구문·hunk를 effect 전에 검증한다. 이후 실패는 파일별 `applied`, `not_applied`, `effect_unknown`으로 구분하고 생성된 부모는 파일별 `directories`에 남긴다. `not_applied`는 해당 파일 미적용이며 부모 생성까지 없었다는 뜻이 아니다. 전체 원자성이나 rollback을 주장하지 않는다. 같은 `(Run, call ID)`/payload는 durable receipt만 재생하며 다른 payload는 충돌이다. 중단 intent는 unknown을 보존한다. 재시도는 관련 결과를 확인한 뒤 새 patch를 구성해야 한다.

## 실행 및 보안 경계

`ProcessToolAuthority`는 trusted composition 입력이고 모델 JSON이 아니다. 정상 ProcessApproval, 지원 profile/platform, 현재 operator policy 및 Flow lease를 spawn 전에 재확인한다. Allocator의 exact owned Git worktree만 특별히 허용하며 일반 Git directory를 임의로 채택하지 않는다. Reviewer의 직접 patch/process 호출도 거부한다. Git 통합·게시와 runtime 정본 mutation은 기존 owner 전용이다.

Trusted-local은 host 사용자 권한으로 실행하며 간접 파일 접근, Git metadata, 같은 사용자 credential, network를 격리하지 않는다. Patch의 path guard를 process sandbox로 주장하지 않는다. Windows Job Object와 Linux process group의 실제 보장 범위는 ProcessProfiles의 승인 notice를 따른다. Wait/exit, stream drain, descendant cleanup이 모두 확인돼야 settled가 되며 불명확 effect는 unknown으로 남는다. 취소·revocation은 resource release 증거가 아니다.

파일 Tool은 `os.Root` handle-relative 접근과 traversal/`.git`/symlink/reparse 방어를 사용한다. Update는 새 임시 파일을 sync/close한 후 directory entry를 교체하므로 외부 hardlink inode를 truncate하지 않는다. Task별 독립 worktree·단일 executor가 전제이며 hostile concurrent writer 격리, 비교 후 원자 CAS, 여러 파일 원자성, parent directory의 power-loss durability는 보장하지 않는다.

## Journal와 검증

`studio_tool_calls` 및 기존 `studio_process_calls`의 intent/receipt가 정본이다. 파일/process 간 call identity 이동을 거부한다. `ToolEffects`가 두 journal을 bounded 조회하고 `ReconcileToolEffects`가 trusted Flow quarantine port로 unknown을 전달한다. 캐시는 journal을 대신하지 않는다. Native history 검증과 progress/recovery도 두 journal을 사용한다.

검증은 `go test ./...`, `go test -tags theora_fixture ./internal/bridge -run TestDevelopment -count=1`, `go vet ./...`와 fresh `structurecheck -root .`다. `TestDevelopmentGeneralToolsFindingsFixPublication`은 local HTTP 모델의 multi-hunk patch, process CRUD, 명시 read, 후속 patch를 Implement와 Fix에서 실행하고 immutable candidate·3-way 준비·검토·exact local publication을 확인한다. 단계별 5 Tool 호출/6 model turn을 사용하며 실제 request byte와 fixture token 계량을 test log에 기록한다. 실사용 절감률은 주장하지 않는다. Windows symlink 생성 권한 부족은 해당 test만 SKIP한다.

## 파일 효과 확인과 같은 실행 재개

파일 receipt의 `FileEffect`는 `none`(변경 전 반환), `directories`(부모만 생성),
`files`(파일 효과 관측), `unknown`(쓰기·sync·close 또는 결과 기록 불확실)을
구별하고 이번 호출이 생성한 부모 목록을 보존한다. 알려진 부분 효과 뒤 Tool 실패는
`failed`이며 작업 성공으로 바꾸지 않는다. Write 실패의 모델 출력과 patch의 파일별
결과에도 부모 생성 사실을 포함한다. 기존 파일은 create-only로 계속 보호한다.

Studio는 `studio_file_executions`에 원 Tool 요청과 admitted workspace를,
`studio_file_boundaries`에 mkdir·file open·delete·rename 전 경계와 생성된 부모를
기록한다. 파일 executor가 반환한 뒤 `studio_file_returns`에 결과를 저장하고 나서
기존 Tool receipt를 게시한다. 중간 crash의 intent나 syscall 시작 기록만으로는
효과를 정산하지 않는다. 새 독립 저장소는 Studio가 기존 DB에도 멱등적으로 생성하며
기존 실행 row나 receipt를 변환하지 않는다.

정식 API `POST /api/run/file-tool/query`와 `/api/run/file-tool/confirm`은 기존 Run
query의 `Project`, `Goal`, Flow `Run`, Studio `Agent`, `Limit`에 `Call`을 더한다.
확인에는 query가 반환한 `OriginalDigest`도 필요하다. Bridge가 두 owner의 실행
identity로 Lane을 해석하고 Studio `ConfirmFileTool`에 위임한다. 모델 Tool이나
호출자가 전달한 오류 해석·파일 부재·임의 no-effect 주장은 확인 근거가 아니다.

확인은 원 요청 digest·Lane/Run/call/invocation·workspace와 **파일 executor의
실제 반환 기록**이 일치하고 결과가 알려진 효과를 가진 실패일 때만 가능하다.
`studio_file_confirmations`에 별도 원 receipt digest와 결과를 추가하며 원 receipt를
덮어쓰지 않는다. receipt 게시와 확인이 경합해도 원본을 유지한다. 동일 요청은
확인 projection만 재생하고 파일 I/O를 반복하지 않는다. Native replay·effect fence·
context와 token 관측은 이 projection을 소비한다. 확인 transaction이 commit된 뒤 기존
Studio availability 알림을 깨워 같은 Run의 대기 executor가 owner 검증을 다시 수행한다.
알림은 실행 권한을 새로 부여하지 않는다. Flow claim·slot·예산은 변경하지
않으며 같은 waiting NodeRun은 기존 Flow 일시정지 해제·claim admission 경로로
재개한다. 이 확인은 suspended/quarantined Flow 결과를 해제하는 권한이 아니다.

실행 반환 증거가 없거나 반환 자체가 `effect_unknown`이면 계속 격리한다. 현재 파일의
부재·일치, 오류 문자열, 프로세스 종료, lease 만료는 단독 정산 근거가 아니다.
`FileToolRecovery.MissingEvidence`는 부족한 요청/workspace/반환 증거를 표시한다.
파일 쓰기 후 crash나 성공 결과 게시 유실을 임의 성공 처리하는 경로는 제공하지 않는다.
