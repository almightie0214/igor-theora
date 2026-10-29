## 6. Gate

### 6.1 정의와 판정

merge 조건의 기계 검사는 대상 프로젝트 루트에 커밋된 `theora.gate.json`으로 정한다. 언어별 빌드·테스트·형식 검사는 프로젝트가 정의하고, 엔진은 argv의 실행과 결과만 다룬다. gate 파일 변경은 Task spec이 요구할 때만 허용한다. 검사 정의를 후보의 변경으로 약하게 만들어 자기 검사를 통과할 수 없도록, 엔진은 다음 버전을 읽는다.

| 검사 | 정의를 읽는 commit | 실행 디렉터리·변경 경로 범위 |
| --- | --- | --- |
| 후보 gate | attempt의 `base_commit` | 후보 worktree, base..candidate |
| 병합 tree gate | 병합 직전 통합 head H | integration worktree, H..병합 commit N |

파일 읽기의 `gitops.ErrFileNotFound`만 정의 없음이다. 이때 gate run을 열지 않고 리뷰하며 capture·merge 결과에 `gate: "absent"`를 남긴다. 다른 읽기 오류는 오류이고, 파일이 있지만 파싱 실패·빈 commands이면 gate run을 열어 실패한다. 정의를 더하거나 지우는 Task에도 자기 base의 정의가 적용된다. gate가 없을 때 reviewer packet의 `Gate commands:`는 `(없음: theora.gate.json이 base에 없다)`, `Gate results:`는 `theora.gate.json 없음: 이 저장소에는 검사 명령이 없다. 검사 결과 없이 diff만으로 판정한다.`이며 implementer의 `# Gate output`은 생략한다. gate run이 없으면 통과 패키지 기억도 읽거나 쓰지 않는다.

후보 gate는 §3.5-2a 딸린 변경의 `[base]`·`[candidate]` 검사 쌍, gate 파일 명령, 별도 실행이 필요한 Task `checks`의 argv 순서로 실행한다. 같은 후보의 직접 Go 전체 검사로 충족할 수 있는 checks는 아래 §6.4에 따라 gate의 패키지 합집합에 편입한다. 검사 쌍은 서로 다른 tree와 기대 exit를 가지므로 합치거나 생략하지 않는다. 각 2a 항목의 같은 `check` argv를 `run`의 직접 명령 정책으로 검증하고 구현 명령 환경을 적용해 리터럴로 base tree와 후보 worktree에서 실행하며(`{affected}`도 치환하거나 생략하지 않는다), base tree는 후보 tree에서 모든 2a production 파일만 attempt base의 blob으로 바꾼 commit의 임시 detached worktree다(§9.3). gate 파일 명령과 Task checks에는 이 직접 명령 정책과 구현 환경을 확장하지 않는다. 후보 worktree를 되돌리거나 복구하지 않으므로 중단돼도 후보 내용은 바뀌지 않는다. `[base]`는 실제 nonzero 종료만 기대하고 `[candidate]`는 exit 0을 기대한다. base exit 0은 `regression check passes without fix`로 실패하며, base nonzero의 실패 종류는 엔진이 판정하지 않고 원문을 리뷰어에게 제공한다. 시작 오류·timeout·취소와 base worktree 생성·삭제 실패는 gate 실패다.

명령별 `CommandOptions.Dir`가 비어 있지 않으면 그 cwd를 쓰고, 비어 있으면 후보 cwd를 쓴다. affected 선택은 명령별 cwd와 무관하게 기존 후보 cwd에서 한다. 모든 명령은 같은 전체 deadline과 실행·기록·요약·원문 조회·진행 표시를 쓰며 첫 실패에서 멈춘다. 따라서 gate 파일 명령이 실패하면 뒤의 별도 `checks`는 실행하지 않는다. 합친 checks의 충족 여부는 해당 실제 Go 검사 결과로 판정하며 실패를 통과 근거로 쓰지 않는다. gate 정의가 없으면 검사 쌍과 `checks`도 실행하지 않으며 packet의 `Task checks:`에 `(gate 없음: 실행하지 않음)`을 붙인다. 병합 tree gate와 사람 쪽 `theora gate`는 gate 파일 명령만 실행한다. 후보 gate의 검사 입력 기록과 무변경 재사용 조건은 §4.8을 따른다.

Theora 소스의 직접 Go 명령은 엔진과 CLI의 조립 경계에서 §11.1의 `config.GoBuildArgs`로 준비한다. 실제로 실행하는 affected 선택 명령·파일 명령·독립 Task checks와 2a base/candidate 모두 포함하며 명령별 `CommandOptions.Dir`를 루트 선택에 반영한다. 후보·integration·base·build checkout을 서로 대신 쓰지 않는다. 원래 gate/checks argv로 영향 선택·포함 관계를 먼저 계획하고 `Options.Plan`이 반환한 최종 명령에 빌드 옵션을 적용한다. core/gate는 Go 판정이나 argv 변환·toolchain 탐색을 소유하지 않는다. 호출자가 연결한 GoRoot callback은 실제 affected·파일·checks·2a·Plan 뒤 최종 명령마다 같은 실행 파일·실제 cwd·자식 환경으로 §11.1의 toolchain root를 조회한다. gate는 반환된 GOROOT만 기존 항목과 중복 없이 자식 환경에 반영한다. 서로 다른 명령이나 cwd에 첫 조회 결과를 일괄 적용하지 않는다. 준비 실패는 gate 실패이며 사용자 옵션을 지우거나 루트를 비워 실행하지 않는다. 명령 결과에는 준비한 실제 argv를 기록하고, 합친 checks의 원래 argv와 실제 명령·원문 참조는 구별한다. 통과 패키지 재사용도 실제 명령 출력에서 유지하되 다른 root나 빌드 의미의 검사를 합치지 않는다. GOFLAGS나 저장 Go 설정이 있는 경우의 보수적인 checks 판정은 그대로다.

파일은 JSON 객체 하나이며, `commands`는 비지 않은 argv 배열의 배열이다. 선택 키는 argv 하나인 `affected`와 양수 duration인 `timeout`(기본 `30m`)이다. 모르는 키·null·추가 JSON 객체·빈 argv는 오류다. 셸 문자열로 해석하지 않고 지정 tree를 cwd로 명령을 차례로 실행하며, 첫 실행 오류나 기대 exit 불충족에서 멈춘다(gate 파일 명령은 exit 0). timeout은 명령마다 새로 보장하는 시간이 아니라 affected 선택을 포함한 전체 명령 목록의 한 deadline이다. timeout·취소 때 자식 process tree 전체를 끝내고 출력 핸들 대기도 제한한다. 프로세스 경계는 Unix 프로세스 그룹과 Windows Job object 또는 process group/tree kill로 구현한다.

`RunCommand`는 선택된 양수 `IdleTimeout`으로 무출력 시간을 제한할 수 있다. stdout·stderr의 비어 있지 않은 수신은 캡처 상한 뒤에도 활동 시각을 갱신하며 시작 시각부터 센다. 만료 경합에서는 최신 활동을 다시 확인하고, 만료·취소는 process tree를 끝낸 뒤 출력 drain과 타이머를 합류한다. 양수 무출력 한도와 총시간 0의 조합에는 총시간 기본값을 붙이지 않는다. 그 밖의 단일 명령과 gate 전체 deadline의 기본값은 유지한다. 시계는 호출자가 주입할 수 있다.

`gate.Start(ctx, dir, argv, env, out)`는 창 없는 배경 프로세스 tree를 시작하고 `*Background`를 돌려준다. cwd·허용 환경의 덮어쓰기·stdout/stderr를 받을 writer는 호출자가 정한다. 빈 argv·시작 실패는 오류다. `Done()` 채널은 launcher를 회수하고 출력을 drain한 뒤 닫혀 조기 종료를 알린다. 호출자는 모든 반환 경로에서 `Stop()`을 호출한다. Stop은 그룹 종료 → launcher 회수 대기 → 그룹 핸들 해제 순서이며, 프로세스의 exit 오류는 반환하지 않고 terminate·release 실패만 반환한다. 두 번째 Stop은 아무것도 하지 않고 nil이다.

`gate.StartPipe(ctx, dir, argv, env, stderr)`는 같은 배경 tree와 호출자가 닫을 stdin 쓰기·stdout 읽기 파이프를 반환한다. 허용 목록을 적용하지 않고 지정한 환경 전체를 쓰며 stderr는 지정 writer로 보낸다. 이때 `Done()`은 launcher 회수와 stderr drain을 알리고 stdout은 호출자가 읽는다. launcher를 회수해도 남은 자손이 파이프를 계속 쓸 수 있고 Stop은 그 자손까지 끝낸다. 시작 실패 시 만든 파이프와 프로세스 그룹을 정리한다. MCP command 서버는 이를 사용해 사용자 환경과 서버 설정 env를 전달한다(§13.5).

Windows 실행기는 창 표시와 소유자 수명 옵션을 독립적으로 받는다. `StartDesktop`은 창 표시와 소유자 수명을 둘 다 켜고, `Start`와 `StartPipe`는 창 없이 소유자 수명만 켠다. 소유자 수명은 Job object의 `KILL_ON_JOB_CLOSE`로 묶으므로 엔진 비정상 종료 때도 launcher의 자손까지 끝난다. Unix는 gate 명령과 같은 process group을 쓰며 Stop으로 끝낸다. Unix 엔진 강제 종료 뒤 그룹이 남을 수 있는 경계는 gate 자식과 같고, 배경 실행이 이를 확장하지 않는다.

병합 tree 검사·실패 뒤 round·재진입과 Goal review의 실행 순서는 §4가 정한다. Goal review run은 새 gate를 실행하지 않으므로 그 리뷰를 현재 main 전체의 새 gate 증거로 보지 않는다.

### 6.2 변경 영향 선택

명령의 정확한 인자 `{affected}` 하나를 선택 결과의 여러 인자로 펼친다. 이 자리가 있을 때만 대상 tree에서 `affected` argv를 먼저 실행하며, 변경 경로(이름 바뀜은 양쪽 경로)를 stdin에 한 줄씩 넣는다. stdout의 빈 줄을 뺀 각 줄이 인자다. 키 없이 자리를 쓰면 `gate.json: {affected} without affected` 오류다. 키와 자리 모두 없으면 선택 없이 명령을 실행한다.

선택 결과가 비면 자리 있는 명령만 실행하지 않고 `skipped: "no affected packages"`를 남겨 통과로 센다. 자리 없는 명령은 실행한다. 선택 명령의 실패나 stdout 잘림은 gate 실패이며 전체 테스트로 조용히 대체하지 않는다. run result의 `affected`는 200개까지 목록, 넘으면 개수다.

후보의 checks 합침은 선택 성공 뒤, 실제 명령을 실행하기 전에 확정한다. `Options.Plan`은 선택된 인자를 받아 그 run의 명령 목록과 추가 패키지를 돌려주며, 실행기는 기존 패키지 합집합 규칙으로 더한다. 원래 선택 명령의 출력은 그대로 기록하고 selector를 다시 실행하거나 deadline을 새로 열지 않는다. 실패·잘림에는 계획을 호출하지 않고, `All`은 추가 패키지를 무시하는 기존 계약을 유지한다. Go 포함 관계의 판정은 실행기가 아니라 엔진이 소유한다.

이 저장소의 [cmd/affected](../../../cmd/affected/main.go)는 다음 규칙을 쓴다.

- `go.mod`·`go.sum`·`theora.gate.json`·`cmd/affected/` 아래 변경이면 `./...` 한 줄이다.
- 경로는 가장 가까운 Go 패키지로 매핑한다. 삭제된 파일도 디렉터리로 판단하고, embed 자산·testdata도 같은 방식이다.
- 패키지 밖 경로는 각 패키지 `_test.go`의 문자열 리터럴과 맞춘다. 정확한 경로·파일 이름, 상위 디렉터리, 또는 같은 테스트 파일에 경로의 디렉터리 조각이 모두 있고 파일 이름에 맞는 `*` glob이 있으면 그 패키지를 고른다.
- `go list -deps -test -json ./...`의 역방향 import 그래프로 테스트 import를 포함해 전이 확장한다. `.go`가 하나라도 바뀌면 `./core/policy`를 더하고, 결과는 정렬·중복 제거한다.

### 6.3 이 저장소의 검사 구성

[theora.gate.json](../../../theora.gate.json)은 `go run ./cmd/affected`로 선택하고 다음 순서로 실행한다.

1. `go build ./...`
2. `go vet ./...`
3. `go run ./cmd/structurecheck -root .`
4. `go test {affected} -count=1 -timeout=45m`
5. `go run ./cmd/theora uicheck` (§14.2의 Jev 캡처 판정, Jev·브라우저 불가 시 SKIPPED)

build·vet·structurecheck는 전체를, 테스트만 영향 패키지를 검사한다. 기존 계약을 바꾸는 Task가 해당 테스트도 함께 고친다는 전제로 불필요한 실행을 줄인다. uicheck에는 `{affected}` 자리가 없으므로 변경 경로와 무관하게 매 gate가 돌린다: 콘솔 자산을 바꾸지 않은 Task도 후보 tree의 콘솔을 같은 화면으로 캡처해 판정하므로 선택 기준이 서지 않는다. 비용이 문제로 드러나면 실험 뒤 `affected`에 콘솔 경로 조건을 붙인다. 판정할 수 없는 환경에서는 SKIPPED exit 0이라 키·외부 서비스 상태가 병합을 막지 않는다(§14.2). import 밖 결합은 테스트의 경로 리터럴 매핑에 의존하므로 선택에서 놓친 실패는 그 패키지를 다음에 검사할 때 드러날 수 있다. 전체로 넓히려면 gate의 `{affected}`를 `./...`로 바꾼다.

구조 검사를 테스트 앞에 두어 구조 실패를 긴 테스트 뒤에 발견하지 않게 한다. 영향 패키지는 정확히 한 개의 직접 `go test` 명령으로 검사하며 `-count=1`과 패키지 timeout `45m`을 적용한다. affected 선택·build·vet·structurecheck·테스트·uicheck는 전체 `60m`을 공유하므로 각 패키지에 45분을 보장하지 않는다. 직접 검사 정의는 아래의 통과 패키지 재사용과 §4.8의 무관한 Go 실패 자동 재검사 조건을 충족한다. 선택·실패/취소 판정·출력 상한은 일반 gate 실행 경계를 그대로 쓴다.

`gofmt -l`은 위반에도 exit 0이므로 실패 판정으로 쓰지 않는다. 이 저장소의 structurecheck는 `go/format` 결과와 원문이 다르면 hard finding으로 보고한다. root 바로 아래 `.theora`·`.relay`와 검사 root가 아닌 `.git` 항목 보유 디렉터리의 하위는 제외한다. 구조 상한·정책 검사의 정본은 §3이다.

### 6.4 후보의 통과 패키지 재사용

엔진은 직전 후보 gate의 run id·base·candidate·report와 실행 root·raw 정의·기본 Go 설정 부재 여부를 성공·실패 모두 프로세스 메모리에만 기억한다. root·정의가 같고 이전과 현재 모두 GOFLAGS와 저장 Go 설정의 부재를 확인해야 빌드 의미를 같은 것으로 보아 재사용한다. 같은 base이고 직전 후보 이후 변경이 모두 `.go`이며, 정의에 직접 `go test`와 `{affected}` 검사 명령이 각각 하나이고 같은 명령일 때만 선택 범위를 줄인다. 복수 검사에서는 앞 명령의 실패로 뒤 검사가 실행되지 않을 수 있어 한 출력으로 전체 통과를 판단할 수 없기 때문이다.

명령 수와 마지막 완전한 `go test` 결과는 gate 파일 명령 구간에서만 고르며 앞의 `[base]`·`[candidate]` 검사 쌍과 뒤의 Task `checks`는 이 재사용 판정에서 제외한다. 선택 범위가 줄어도 검사 쌍과 별도 실행 checks는 이 패키지 기억으로 생략하지 않는다. 합친 checks가 요구한 패키지는 이전 round의 통과와 무관하게 현재 선택에 더한다. 직전 테스트가 skipped·출력 잘림·build/setup 실패·panic·timeout 없이 끝났을 때만 직전 후보..새 후보 diff로 선택한다. `ok\s+<import path>\s+[0-9.]+s` 줄이 있는 패키지만 통과로 인정하고, 직전 affected 중 통과하지 않았거나 결과가 없는 패키지는 선택에 더해 정렬·중복 제거한다. base 변경·비-Go 변경·불완전 출력이면 attempt 전체 diff를 쓴다. build·vet 등 자리 없는 검사는 매번 실행한다.

재시작·새 attempt·이어받기·reset은 기억 없이 시작한다. 병합 tree gate와 무변경 fix gate는 이 기억을 읽거나 바꾸지 않고, 후보 gate를 건너뛴 round는 기억을 그대로 둔다. 실제 빠진 통과 패키지가 있을 때만 result에 `skipped:{gate_run,packages,diff}`를 기록하고 요약 첫 줄에 `skipped N packages passed in gate run <id>: <목록>`을 넣어 reviewer와 로그가 생략 근거를 볼 수 있게 한다.

#### 같은 후보의 Task checks 충족

정의에 직접 `go test`와 `{affected}` 검사 명령이 각각 하나이고 같은 명령이며 전체 테스트를 실행할 때, 같은 후보·cwd·환경·빌드/실행 의미가 보장되는 Task checks만 그 전체 검사의 패키지 합집합에 편입한다. 로컬 명시 패키지·`./...`와 전체 검사에 포함됨이 확정되는 유효한 focused `-run`을 최소 해석 범위로 삼으며, 패키지를 생략한 `go test`는 현재 패키지 `.`로 다룬다. gate는 명시적인 `-count=1`로 신선하게 전체 검사를 실행해야 한다. count를 생략한 gate는 Go 결과 캐시를 허용하므로 checks의 신선 실행을 함의하지 않는다고 보수적으로 판단한다. check의 `-count`는 생략 또는 `1`만 해석하고, `-timeout`은 생략 시 Go 기본값 `10m`까지 포함해 실제 duration이 같아야 합친다. 따라서 gate의 `45m`과 check의 timeout 생략은 서로 다른 실패 조건으로 별도 실행한다. gate와 의미가 다른 race·tags·count·timeout·bench·args 등의 옵션, 임의 도구·셸·다른 cwd, 잘못되거나 해석을 확정할 수 없는 입력은 원래 argv로 별도 실행한다. gate 정의 없음·병합 tree에는 이 후보 전용 합침을 적용하지 않는다.

`GOFLAGS`가 비어 있지 않으면 상속 옵션과 명시 옵션의 우선순위 때문에 argv만으로 전체 검사·count·timeout의 유효값을 확정하지 않는다. 환경변수가 비어 있어도 Go는 기본 사용자 설정 파일의 저장값을 읽으므로, 자식과 같은 기본 사용자 설정 위치의 `go/env` 파일이 없음을 확인한 경우만 합친다. 설정 위치가 불명확하거나 파일이 존재하거나 조회가 실패하면 내용을 임의로 해석하거나 운영 환경을 바꾸지 않고 원래 checks를 별도 실행한다. 선택 결과는 실행 전에 로컬 패키지와 현재 module의 import path를 같은 패키지로 정규화하고 `./pkg/...` 및 현재 module의 하위 패턴도 패키지 선택으로 받아들인다. 지원 범위 밖의 import·파일 인자·옵션 등은 합침을 포기하고 원래 checks를 유지한다. 성공한 실제 명령을 제한된 Task check 문법으로 다시 해석해 실패로 바꾸지 않으며, 충족 판정은 계획 때 확인한 요구 패키지와 실제 결과 원문을 대조한다.

합침은 루트 module 하나로 import identity를 확정할 수 있는 범위에 한정한다. 실행 디렉터리와 그 조상에서 `go.work`가 없음을 확인하고, selector·gate 고정 패키지·check의 논리/실제 경로가 중첩 `go.mod`나 `vendor` 소유 경계를 지나지 않는지 확인한다. vendored 패키지는 중첩 `go.mod`가 없어도 의존 module의 canonical import path로 출력되므로 루트 상대 결과 키로 판정하지 않는다. workspace가 있거나 module/소유 경계를 지나거나 이 부재를 확인할 수 없으면 해당 checks를 실행 전에 원래 argv로 남긴다. 별도 module의 출력을 루트 module로 추정하지 않으며 workspace 지원을 위해 검증 범위를 넓히지 않는다.

원래 checks argv는 바꾸지 않는다. gate result는 합친 check마다 원래 argv, 이를 충족하는 실제 명령의 `output_event`, `fulfilled`를 같은 run·candidate에 연결한다. 실제 명령의 성공과 완전한 패키지 결과가 있을 때만 충족이며 실패·시작 오류·잘린/불완전 출력은 충족 근거가 아니다. 원래 argv를 따로 실행한 것처럼 exit 결과를 만들지 않는다. checks 변경은 원래 argv로 만든 `checks_key` 대조를 계속 거치며, 합친 checks의 근거도 현재 candidate·검사 입력에 맞는 성공 gate에서만 고른다(§4.8). 새 표·영구 캐시나 래퍼를 두지 않는다.

### 6.5 출력 요약과 진행

stdout·stderr는 명령마다 각각 최대 1 MiB를 캡처하고 잘림 여부를 남긴다. 상한 뒤에도 drain하여 자식이 출력 때문에 막히지 않게 한다. 엔진은 명령이 끝나는 대로 그 결과를 해당 gate run의 `tool_result` events에 쓰며 원문 파일을 중복 생성하지 않는다. run result에는 실제 명령별 argv·exit code·잘림 여부·`output_event`·통과 여부·요약을 넣는다. 합친 checks의 요약은 원래 argv와 충족 여부를 실제 명령·원문 참조에 연결하며, 별도 실행 결과와 구별한다. `output_event`는 그 run의 `tool_result`를 seq 순으로 나열한 1부터 시작하는 순번이다.

round 메시지·reviewer packet·다음 attempt packet·병합 tree round와 run result `output`은 [core/gate/text.go](../../../core/gate/text.go)의 같은 요약을 쓴다.

- 명령마다 argv·exit code·stdout/stderr 바이트 수·`read_output "gate-<run>-<n>"` 한 줄을 넣는다. 선택 표지와 기대 exit가 있으면 결과·요약에도 남긴다. 2a 검사 쌍에는 `[base]`·`[candidate]` 표지를 붙인다. 기본 기대는 exit 0이며 exit≠0 기대는 실제 명령의 nonzero exit만 충족한다. 시작 오류·timeout·취소는 기대 충족이 아니다. skipped와 gate 명령 실행 전 오류도 남긴다. `[base]` nonzero는 실패의 종류를 기계 판정하지 않으므로 발췌의 실패 이름·지점이 지적된 회귀인지 로딩·빌드 오류인지는 리뷰어가 판단한다.
- 실패 명령과 exit≠0을 기대한 명령에는 표시문 포함 최대 16 KiB의 발췌를 붙인다. 직접 `go test`이면 FAIL 블록과 이어진 들여쓴 단언, FAIL 줄, panic부터 두 번째 빈 줄 전까지, 패키지 머리·컴파일 오류·build failed 줄을 원래 순서로 고른다. 표시문 자리를 확보한 뒤 앞부터 줄 단위로 넣고 `[N more lines; read_output "gate-<run>-<n>"]`로 생략을 알린다.
- 고른 실패 줄이 없거나 다른 명령이면 상한 안의 출력은 전부, 넘으면 UTF-8 경계의 꼬리와 `[first N bytes omitted; read_output "gate-<run>-<n>"]`를 넣는다. 요약 전체를 64 KiB에서 다시 자르지 않는다. 원문은 캡처 상한이 적용된 events를 `read_output`으로 읽는다.

도는 명령의 진행은 run의 `progress` JSON `{step,steps,command,at,packages,done,failed,next}`에 명령 시작과 새 패키지 결과마다 덮어쓴다. `command`는 argv 앞 세 토큰, `at`은 그 단계 시작 시각이다. `steps`는 affected 선택을 포함한다. 자리 있는 명령의 stdout에서 서로 다른 `ok`/`FAIL`/`?` 패키지 요약 줄만 세며, 출력 캡처 상한 뒤에도 센다(4 KiB 넘는 한 줄은 제외). `packages`는 affected 수이고 `...` 패턴이 있으면 0이다. `next`는 수를 알 때 아직 결과가 없는 첫 affected 인자다. 이는 인자 순서의 결과 줄을 이용한 표시이지 실행 순서나 통과 근거가 아니다. 진행 콜백은 출력 drain을 막지 않고 직렬 전달되며 진행 표시 쓰기 실패는 gate 판정을 바꾸지 않는다. Task log는 result 전체 출력 대신 `affected`만 읽는다. 콘솔 머리 라벨은 §18에서 정한다.

### 6.6 자식 환경과 임시 자료

엔진 gate·에이전트 `run`·에이전트 git 읽기의 자식 환경은 `gate.Environment(overrides)` 하나가 아래 닫힌 이름 목록으로 만든다. 이름마다 부모 값을 그대로 읽고, 부모에 없는 이름은 건너뛴다. 접두나 패턴으로 고르지 않으므로 `LC_PROJECT_TOKEN` 같은 사용자 정의 이름은 섞이지 않는다. OS별 목록이나 분기는 없다.

목록에 넣는 기준은 OS나 로그온 세션이 정하는 시스템·사용자 폴더 위치, 사용자·컴퓨터 이름, locale·시간대, 셸·실행 파일 탐색 정보다. 특정 도구의 설정이나 자격으로 가는 통로는 넣지 않는다. 이름을 더할 때는 도구의 실패 여부가 아니라 이 기준으로 판단하고 이 표를 고친다.

| 범주·출처 | 이름 |
| --- | --- |
| Windows 로그온 환경 블록의 시스템·프로필·셸 | `ALLUSERSPROFILE APPDATA LOCALAPPDATA ProgramData ProgramFiles ProgramFiles(x86) ProgramW6432 CommonProgramFiles CommonProgramFiles(x86) CommonProgramW6432 SystemDrive SystemRoot windir ComSpec PATHEXT HOMEDRIVE HOMEPATH USERPROFILE USERNAME USERDOMAIN COMPUTERNAME PUBLIC OS PROCESSOR_ARCHITECTURE PROCESSOR_IDENTIFIER NUMBER_OF_PROCESSORS` |
| POSIX.1-2024 Base Definitions 8장의 사용자·locale | `HOME LOGNAME SHELL TZ LANG LANGUAGE NLSPATH LC_ALL LC_COLLATE LC_CTYPE LC_MESSAGES LC_MONETARY LC_NUMERIC LC_TIME` |
| 같은 기준의 POSIX 밖 사용자 이름·glibc locale 범주 | `USER LC_ADDRESS LC_IDENTIFICATION LC_MEASUREMENT LC_NAME LC_PAPER LC_TELEPHONE` |
| freedesktop XDG Base Directory 명세의 기본 디렉터리 | `XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_STATE_HOME XDG_RUNTIME_DIR XDG_CONFIG_DIRS XDG_DATA_DIRS` |
| 실행 공통 | `PATH TEMP TMP TMPDIR` |
| 명시적 예외: Theora 개발 Go toolchain | `GOPATH GOROOT GOCACHE GOMODCACHE GOFLAGS GOTOOLCHAIN GOPROXY` |
| 명시적 예외: 네트워크 접근 | `HTTPS_PROXY HTTP_PROXY NO_PROXY SSL_CERT_FILE` |
| 호출자 전용: candidate gate 예산 | `THEORA_BUDGET_FILE` |

Go·네트워크 변수는 OS 표준 범주가 아니라 Theora 자신의 gate와 네트워크 접근에 필요한 예외다. 호출자 덮어쓰기는 목록에 있는 같은 이름의 부모 값을 대신하며, 목록 밖 이름은 덮어쓰기로도 넣지 않는다. 실행별 `TMP`·`TEMP`·`TMPDIR`도 이 경계를 쓴다. Windows 환경 이름은 대소문자를 가리지 않으므로 `LOCALAPPDATA`를 포함한 각 이름은 표에 한 번만 두고 자식에도 중복해 넣지 않는다. 에이전트 git 읽기는 이 환경 뒤에 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`을 붙인다.

명시적으로 선택된 구현 명령 환경은 위 목록에 엔진이 만든 `GIT_TERMINAL_PROMPT=0`, 빈 `credential.helper`를 지정하는 `GIT_CONFIG_COUNT`·`GIT_CONFIG_KEY_0`·`GIT_CONFIG_VALUE_0`, run 임시 영역의 빈 폴더를 가리키는 `GH_CONFIG_DIR`을 더한다. 폴더 생성 실패는 실행 전 오류이며 명령 종료 뒤 제거한다. 부모 Git 설정 변수나 GH 토큰은 상속하지 않는다. 사용자 홈과 SSH 접근을 새로 차단하지 않으며 모든 HTTPS 인증의 차단을 보장하지 않는다. 이 선택이 없는 gate·비서 명령의 환경은 그대로다.

목록 밖 값은 provider 키·토큰 등 자식에 필요 없는 사용자 정의 비밀이 새지 않게 넘기지 않는다. 제외 범주와 한계는 다음과 같다.

- 터미널·화면 변수(`TERM`, `COLUMNS`, `LINES`, `DISPLAY`, `WAYLAND_DISPLAY` 등): 자식은 tty나 화면이 없는 배경 프로세스다.
- 인증 agent 변수(`SSH_AUTH_SOCK`, `GPG_AGENT_INFO` 등): 사용자 자격으로 가는 통로다.
- 도구별 위치 변수(`DOTNET_*`, `NUGET_*`, `NODE_*`, `PYTHON*` 등): 도구는 위 OS 범주로 기본 위치를 찾는다. 사용자가 이런 변수로 위치를 바꿔 둔 경우에도 자식은 기본 위치를 쓴다는 한계가 있다.

MCP 서버의 사용자 환경과 설정 env(§13), 엔진 자신의 git·`gh` 실행(`gitops`)에는 이 목록을 적용하지 않는다.

`THEORA_BUDGET_FILE`은 부모 환경에서 상속하지 않고 엔진이 candidate gate 자식에만 넣는다. 저장소 정책 검사는 그 파일의 main 상한+승인 증가분을 읽으며, 변수가 없으면 `ReadBudget(root)`를 쓴다. 병합 tree gate는 tree 안의 예산 파일을 읽는다. 예산 측정·승인·병합은 §3.1이 정한다.

엔진 gate와 에이전트 `run` 도구의 `TMP`·`TEMP`·`TMPDIR`은 `<ProjectPath>/.theora/tmp/run-<id>-<종류>`다(gate는 `gate`, 에이전트는 역할 이름). id가 0이면 별도 폴더 없이 기존 환경을 쓴다. run이 끝나면 성공·실패와 무관하게 지우고, 엔진 시작 때 남은 `run-*`를 지운다. 삭제 실패는 WARN 뒤 다음 시작 때 다시 정리하고 다른 항목은 건드리지 않는다. 생성 실패는 명령 실행 전 오류다. 강제 종료로 테스트 임시 자료와 go-build 작업 폴더가 쌓이지 않게 실행 수명에 묶는다.

2a base worktree는 `<ProjectPath>/.theora/tmp/run-<gate run>-gate-base`에 `Git.AddWorktree`로 만들고 `Git.RemoveWorktree`로 지운다. 이 경로는 일반 임시 디렉터리 삭제로 처리하지 않는다. 엔진 시작 정리도 남은 `run-*-gate-base`에 같은 `RemoveWorktree`를 사용해 §9.3의 소유 표식·등록 검사를 지키고 지정 경로만 제거한다. 저장소 전체의 worktree 등록을 건드리는 `git worktree prune`은 쓰지 않는다. 실행 시 생성·삭제 실패는 gate 실패이며 시작 정리 실패는 WARN 뒤 다음 시작에 재시도한다.

### 6.7 CLI와 초안

`theora gate [--all]`은 cwd 또는 `--project`의 현재 tree 정의를 같은 core/gate 실행기로 실행한다. 명령별 argv·exit·출력을 쓰며, 모두 통과하면 exit 0, 실행·선택 실패면 exit 1, 파일 읽기·파싱 오류면 exit 2다. 파일이 없으면 `theora.gate.json 없음: 검사 없음` 한 줄과 exit 0이며 검사를 실행한 성공은 아니다.

정의가 유효하면 실행 앞뒤에 `revision: <HEAD 40자> <clean|dirty>`를 쓴다(Git 밖이면 `none`, 확인 실패면 `unknown`). affected를 사용하면 `테스트 대상 N개 패키지`도 출력한다. `.theora/config/theora.json` 없이도 실행할 수 있고 이때 branch는 main이다. 선택 입력은 `project.branch` upstream과 HEAD의 merge-base..HEAD 변경에 staged·unstaged·미추적 경로를 더한다. upstream이 없고 affected를 쓰면 `--all`을 쓴다. `--all`은 선택 명령을 실행하지 않고 자리를 `./...`로 펼친다. 사람 쪽 gate 증거의 revision 대조는 §14를 따른다.

`theora run`은 통합 head의 정의가 없으면 INFO `gate: none`으로 시작을 허용한다. 아래 표지가 있으면 정의를 두라는 WARN을 한 번 남기지만 자동 생성·commit하지 않는다. 파일이 있고 틀리면 exit 2다.

`theora project add`는 정의가 이미 있으면 그대로 두고, 없으면 첫 일치 표지의 초안을 기본 timeout `30m`으로 만든다. 여러 언어의 검사를 추측해 합치지 않는다.

| 표지 | 초안 commands |
| --- | --- |
| `go.mod` | `go build ./...`, `go vet ./...`, `go test ./... -count=1` |
| `Cargo.toml` | `cargo build`, `cargo test` |
| `package.json`의 `scripts.test` | `npm test` |
| `pyproject.toml` | `pytest` |
| 해당 없음 | 만들지 않고 `gate 없음: 검사를 두려면 theora.gate.json을 commit하라 …` 안내 |

lint·format 도구는 프로젝트마다 달라 초안에 넣지 않는다. 생성 결과는 확인 후 commit하도록 안내한다.
