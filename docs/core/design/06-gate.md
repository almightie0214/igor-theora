## 6. Gate

gate 명령의 정의는 대상 프로젝트에 커밋된 `theora.gate.json`이다 (§16.6). 읽을 commit에 파일이 없으면(`gitops.ErrFileNotFound`만 없음) gate run을 열지 않고 리뷰한다. capture·merge 결과에 `gate: "absent"`를 남기며, gate_skip 기억은 읽거나 쓰지 않는다. 파일이 있지만 파싱 실패·빈 commands면 gate run을 열어 실패한다. 각 명령을 대상 tree(worktree 또는 integration worktree)를 cwd로, gate 파일의 `timeout`(기본 30m) 안에 순서대로 실행한다. 하나라도 exit≠0이면 gate 실패이며 **남은 명령은 실행하지 않는다**. 각 명령의 stdout·stderr는 각각 1 MiB까지 캡처하고 잘렸음을 표시한다. 출력은 `events`에 `tool_result`로 넣는다. 파일로 쓰지 않는다.

선택 argv `affected`와 명령 인자 `{affected}`를 지원한다. 자리가 있으면 대상 tree에서 `affected`를 먼저 실행하고 base..대상 commit의 변경 경로(이름 바뀜은 양쪽 경로)를 stdin으로 한 줄씩 전달한다. Task의 기준은 attempt `base_commit`, 병합 tree는 fetch한 병합 직전 main head H다 (범위 H..병합 commit N). 마지막 `goal-review`의 슬롯 밖 Goal review run은 새 gate를 실행하지 않는다 (task-to-main §4). stdout의 비지 않은 줄들로 자리 하나를 여러 인자로 펼친다. 키 없이 자리를 쓰면 `gate.json: {affected} without affected` 오류다. 키와 자리 모두 없으면 기존 동작 그대로다.

후보 gate는 직전 후보 gate의 run id·base·candidate·report를 프로세스 메모리에만 기억한다 (통과·실패 모두). 같은 base이고 직전 후보 이후 변경이 모두 `.go`이며 gate 정의에 `go test` 명령과 `{affected}`를 쓰는 검사 명령이 각각 하나뿐이고 그 둘이 같은 명령일 때만 생략을 허용한다. 그 `go test` 명령이 skipped·출력 잘림·build/setup 실패·panic·timeout 없이 끝났을 때만 직전 후보..새 후보 diff로 선택한다. 복수의 테스트 또는 affected 검사 명령이 있으면 앞 명령의 실패로 뒤 검사가 미실행될 수 있고 하나의 통과 출력은 모든 검사에 대한 증거가 아니므로 attempt 전체 diff를 사용한다. `ok\s+<import path>\s+[0-9.]+s` 출력 줄이 있는 패키지만 통과 증거로 삼고, 직전 affected 중 통과하지 않았거나 출력이 없는 패키지를 선택 결과에 중복 제거·정렬하여 더한다. base 변경·비-Go 변경·불완전 출력이면 attempt 전체 diff로 돌아간다. 재시작·새 attempt·inherit·reset은 기억 없이 시작하며, 병합 tree gate와 무변경 fix gate는 이 기억을 읽거나 바꾸지 않는다. 후보 gate를 건너뛴 round는 기억을 그대로 둔다. build·vet·structurecheck는 매번 실행한다. 실제 빠진 통과 패키지가 있으면 result에 `skipped:{gate_run,packages,diff}`를 기록하고 출력 첫 줄에 `skipped N packages passed in gate run <id>: <목록>`을 넣어 reviewer packet·로그에 보인다 (없으면 둘 다 생략; 콘솔 패키지 수 표시는 그대로다).

이 저장소는 `go run ./cmd/gatetest -timeout=45m {affected}`로 선택 집합을 `go list`로 확장·중복 제거한 뒤, 나머지 패키지를 한 번의 go test로 검사하고 성공한 뒤에만 선택된 cmd/theora를 별도 한 번 검사한다. 선택되지 않은 패키지를 추가하지 않고, 목록 조회 실패·빈 확장 결과·어느 묶음의 실패도 실패다. 실제 go test의 argv·시작·종료·exit와 stdout/stderr를 기존 gate 출력 경로로 전달한다. build·vet·두 테스트 묶음·structurecheck는 총 60분을 공유한다. 공통 기본 30m와 취소·출력 계약은 그대로다. 이 도구 명령은 직접 go test가 아니므로 후보의 이전 통과 패키지 재사용과 untouched-package 자동 추가 재검사는 기존 조건대로 비활성화된다. 실패하면 일반 fix round에서 전체 affected를 재검사하며, 다른 프로젝트의 직접 go test gate는 바뀌지 않는다.

결과가 비면 자리가 있는 명령만 실행하지 않고 `skipped: "no affected packages"`를 기록하며 통과로 센다. `affected` 실패는 출력을 남기고 gate를 실패시킨다 (전체 테스트로 대체하지 않는다). run result의 `affected`는 200개까지 목록, 그보다 많으면 개수다. 콘솔 gate 행은 테스트 대상 패키지 수를 표시한다. 도는 gate 행 머리는 progress로 `단계/전체 명령 · 경과 · 패키지 n/m 완료 (실패 k) · <패키지> 결과 대기`를 붙인다.

엔진은 명령 결과를 끝나는 대로 `tool_result`로 쓰고, 도는 명령의 단계·`{affected}` 명령의 패키지 결과 줄 수·결과를 기다리는 첫 인자를 run의 `progress`에 덮어쓴다 (명령 시작과 새 결과 줄마다 한 번). 실행·출력·판정은 바뀌지 않는다.

환경변수: `PATH`, `HOME`, `USERPROFILE`, `SystemRoot`, `LocalAppData`, `TEMP`, `TMP`, `TMPDIR`, `GOPATH`, `GOCACHE`, `GOMODCACHE`, `GOFLAGS`, `GOTOOLCHAIN`, `GOPROXY`, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`만 상속한다. 그 밖은 전달하지 않는다 (`LocalAppData`는 Windows go build cache 기본 경로 유도용). 자식은 프로세스 그룹(Unix `Setpgid`, Windows Job object 또는 `CREATE_NEW_PROCESS_GROUP`+tree kill)으로 시작하고 timeout·취소 시 그룹 전체를 종료한다.

엔진이 돌리는 gate와 에이전트 `run` 도구에는 `TMP`·`TEMP`·`TMPDIR`을 run 전용 폴더 `<ProjectPath>/.theora/tmp/run-<id>-<종류>`로 바꿔 준다 (gate는 `gate`, 에이전트는 role 이름; run id가 0이면 기존 환경을 상속한다). run이 끝나면 결과와 관계없이 지우고, 엔진 시작 때 남은 `run-*`를 지운다. 테스트 임시 파일·`go-build` 작업 폴더가 강제 종료 뒤에 남지 않게 한다.

