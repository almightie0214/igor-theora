# p2-git-concurrency 측정

## 환경과 방법

- 측정일: 2026-10-11.
- 측정 head: `f98718721b80c6720f2e5b03de51c2f94acda5d8` (`Design p2-git-concurrency`).
- 의존 commit: `3de9b23f114dec175c9729fb372775f983dc7b36` 포함.
- `go env GOOS GOARCH GOVERSION` 원문 (exit 0):

```text
windows
amd64
go1.26.5
```

설계 §3의 명령을 `run` 도구로 각각 5회 독립 실행했다. 각 명령은 `-count=1`로 테스트 결과 캐시를 쓰지 않는다. 실행 순서는 engine 1–4, cmd/theora 1, engine 5, cmd/theora 2–5이다. 동시에 측정 명령을 실행하지 않는다. 측정 중 Go 소스는 변경하지 않는다. 테스트는 기존 임시 저장소·fixture를 사용한다.

아래 시간은 Go 출력의 **패키지 테스트 시간**이며, 빌드·프로세스 시작까지 포함한 전체 명령 wall-clock 시간은 도구 출력에 없으므로 측정하지 못했다. 패키지 시간을 전체 명령 시간으로 해석하지 않는다. 14분 패키지 제한 또는 도구 시간 제한에 걸린 회차는 성공·실패와 별도로 시간 초과로 기록한다. 이번에 관측된 개별 테스트의 30초 context 만료도 설계 담당 결정에 따라 별도 ‘시간 초과’로 분류하되, 측정 명령 자체의 14분 timeout과 구분한다.

## 회차별 결과

| 패키지 | 회차 | exit | 패키지 시간 (초) | 결과 | git 오류 메시지 | 원인 이름 |
| --- | ---: | ---: | ---: | --- | ---: | --- |
| core/engine | 1 | 0 | 272.473 | 통과 | 0 | 없음 |
| core/engine | 2 | 0 | 663.856 | 통과 | 0 | 없음 |
| core/engine | 3 | 0 | 530.582 | 통과 | 0 | 없음 |
| core/engine | 4 | 0 | 535.327 | 통과 | 0 | 없음 |
| core/engine | 5 | 0 | 585.884 | 통과 | 0 | 없음 |
| cmd/theora | 1 | 1 | 52.406 | 시간 초과: TestE2EMaestroRepliesToTell의 30초 context | 1 | timeout |
| cmd/theora | 2 | 0 | 30.250 | 통과 | 0 | 없음 |
| cmd/theora | 3 | 0 | 25.730 | 통과 | 0 | 없음 |
| cmd/theora | 4 | 0 | 22.717 | 통과 | 0 | 없음 |
| cmd/theora | 5 | 0 | 22.801 | 통과 | 0 | 없음 |

## 명령과 실제 출력

### core/engine 1–5

각 블록은 별도 `go test ./core/engine -count=1 -timeout=14m` 호출의 전체 출력이다.

```text
ok  	github.com/almightie0214/igor-theora/core/engine	272.473s

[exit 0]
```

```text
ok  	github.com/almightie0214/igor-theora/core/engine	663.856s

[exit 0]
```

```text
ok  	github.com/almightie0214/igor-theora/core/engine	530.582s

[exit 0]
```

```text
ok  	github.com/almightie0214/igor-theora/core/engine	535.327s

[exit 0]
```

```text
ok  	github.com/almightie0214/igor-theora/core/engine	585.884s

[exit 0]
```

### cmd/theora 1

명령: `go test ./cmd/theora -count=1 -timeout=14m`。 실패 진단과 최종 결과 원문 발췌 (앞의 provider·CLI INFO/WARN 로그는 생략):

```text
--- FAIL: TestE2EMaestroRepliesToTell (31.97s)
    tell_test.go:116: no reply: read run: context deadline exceeded
    tell_test.go:74: git rev-parse: context deadline exceeded (cause: timeout)
FAIL
FAIL	github.com/almightie0214/igor-theora/cmd/theora	52.406s
FAIL

[exit 1]
execute "go": exit status 1
```

### cmd/theora 2

명령: `go test ./cmd/theora -count=1 -timeout=14m`。 전체 출력:

```text
ok  	github.com/almightie0214/igor-theora/cmd/theora	30.250s

[exit 0]
```

### cmd/theora 3–5

각 블록은 별도 `go test ./cmd/theora -count=1 -timeout=14m` 호출의 전체 출력이다.

```text
ok  	github.com/almightie0214/igor-theora/cmd/theora	25.730s

[exit 0]
```

```text
ok  	github.com/almightie0214/igor-theora/cmd/theora	22.717s

[exit 0]
```

```text
ok  	github.com/almightie0214/igor-theora/cmd/theora	22.801s

[exit 0]
```

## 기준선과 현재 관측

기준선은 이 Goal 설계 §0의 기존 gate·release·land 기록이다: 실패한 run 98개 중 git `exit status 128`로 실패한 run 16개 (약 16%). 이 문서의 독립 패키지 실행은 그 기록과 모집단·분모가 다르므로 단순 실패율 개선값을 계산하지 않는다.

engine 5회 통과, cmd/theora 4회 통과·1회 시간 초과 관측이다. 14분 패키지 timeout 또는 도구 timeout 회차는 0이다. cmd/theora 1회차의 원인 이름은 `timeout`이며 git 오류 메시지가 1건 보고됐다. **git `exit status 128`은 10회 전체에서 0건**이다. 모든 git 오류 메시지가 0건이었다거나 10회 모두 통과했다고 주장하지 않는다.

`cmd/theora/tell_test.go:35`의 30초 공유 context가 만료되어 reply 대기가 실패하고, 엔진 종료를 기다리는 defer에서 `git rev-parse`의 deadline 오류가 함께 보고됐다. `core/gitops/command.go:29–30,46–51`은 호출자 context 만료도 `cause: timeout`으로 분류한다. `core/gitops/repo.go:194–202`는 잠금 대기에도 호출자의 짧은 deadline을 적용하며, `:212–216`의 자식 실행도 같은 context를 사용한다. 따라서 해당 오류만으로 잠금 대기 중 만료인지 자식 실행 중 만료인지 구분할 수 없다. 또한 저장소 메타데이터 경합이나 잠금 교착을 입증하지는 못한다.

추가 조사로 실패한 테스트만 단독 실행했다 (5회 측정에 포함하지 않는다):

명령: `go test ./cmd/theora -run '^TestE2EMaestroRepliesToTell$' -count=1 -timeout=14m`。 전체 출력:

```text
ok  	github.com/almightie0214/igor-theora/cmd/theora	6.992s

[exit 0]
```

단독 실행의 통과는 앞선 timeout 관측을 없애거나 원인 수정을 증명하지 않는다. `tell_test.go:82–92`는 하나의 30초 context 아래 7회 tell·log·reply를 수행한다.

### 시간 초과 회차의 부하 상황과 한계

- cmd/theora 1회차는 engine 4회차가 종료된 뒤 실행했고, engine 5회차와 겹치지 않았다. 다른 측정 명령을 동시에 띄우지 않았다.
- 전체 cmd/theora 패키지를 기존 기본 병렬도 그대로 실행했다. 해당 테스트는 `tell_test.go:29`에서 `t.Parallel()`을 사용한다. 실패 실행에는 다른 테스트의 provider·CLI 로그도 함께 출력됐다.
- CPU·디스크 사용률, 다른 프로세스의 작업량, 당시 실행 중인 테스트 목록이나 각 tell round의 진행 시간은 계측하지 않았다. 따라서 호스트 부하 또는 패키지 내 경합이 원인이라고 확정하지 않는다.
- 패키지 전체 실행에서 이 테스트는 31.97초 후 context 만료를 보고했고, 추가 단독 실행은 패키지 시간 6.992초로 통과했다. 후속 전체 패키지 4회도 통과했지만, 이를 원인 수정의 증거로 쓰지 않는다.

### 설계 담당 결정 반영

운영자 답변(2026-10-11): 이 Goal의 목적은 git `exit status 128` flake 제거이며, engine 5/5·cmd/theora 4/5·git `exit status 128` 0회로 측정 확인됐다. cmd 첫 회차의 `TestE2EMaestroRepliesToTell` 30초 context 만료는 별도 ‘시간 초과’ 관측으로 기록하고, **이 Task에서는 `tell_test.go`를 고치지 않고 측정 문서만 제출**한다. 원인 조사는 **엔진 테스트 경량화 백로그**에서 다룬다.

이 결정에 따라 해당 회차의 exit 1과 `cause: timeout` 원문을 유지하면서 분류만 ‘시간 초과’로 표시했다. 테스트의 timeout·단언·병렬도나 production 동작을 변경하지 않았다.

## 구조 검사

명령: `go run ./cmd/structurecheck -root .`。 exit 0. 출력 중 summary 원문:

```json
{"files":627,"functions":5687,"findings":52,"soft_warnings":52,"hard_findings":0,"blocking_findings":0,"exceptions":0,"complete":true}
```

Go 소스 변경은 없다. gate 설정·설계 정본·운영 상태도 변경하지 않았다.

## 제출 뒤 gate 관측 (Round 2)

이 절은 엔진이 제공한 gate 결과와 추가 단독 조사이다. 위 head의 10회 측정에 포함하지 않는다. 추가 단독 실행 head는 `ca9f3c6b63ff4a5fcc6be815b2752dcc428cac01` (`git 동시성 Windows 10회 측정과 별도 timeout 관측 기록`)이며 측정 문서만 추가된 후보이다.

### 엔진이 제공한 결과

implementer가 실행한 전체 gate가 아니다. 제공된 명령별 결과:

- `go build ./...`: exit 0.
- `go vet ./...`: exit 0.
- `go test ./... -count=1 -timeout=25m`: exit 1. cmd/theora는 통과 (59.287초), core/gitops는 통과 (271.494초). core/engine과 core/gate에서 아래 실패가 보고됐다. 제공된 출력에는 git `exit status 128`이나 `cause:` 오류가 없다.

실패 진단 원문 발췌 (긴 tasks·logs·실행 경로 등은 생략):

```text
--- FAIL: TestE2ELandFixLimit (77.79s)
```

`fixture_test.go:383`의 `engine condition timed out`이다. 마지막 로그에서 `g1/fix-3`의 merge stage까지 진행했지만 착륙 종료를 기다리는 조건을 만족하지 못했다. `land_tasks_paths_test.go:53–60`이 이 조건을 기다리고, `fixture_test.go:371–385`의 `until`은 60초 타이머를 사용한다. 제공된 core/engine 패키지 결과는 실패, 630.146초이다.

```text
--- FAIL: TestTimeoutAppliesToWholeList (10.27s)
    --- FAIL: TestTimeoutAppliesToWholeList/shared_deadline (7.25s)
```

제공된 `command_test.go:111`의 report에는 첫 명령만 기록됐고 `ExitCode:-1`, `Duration:7.2478704s`였다. error에는 `context deadline exceeded`와 아래 원문이 함께 있었다:

```text
find suspended child thread: There are no more files.
TerminateProcess: Access is denied.
exit status 1
```

`command_test.go:98–114`의 shared deadline 입력은 첫 자식 delay 2초, 둘째 delay 6초, 전체 timeout 7초이며, 첫 명령 성공 후 둘째 명령 timeout을 검증한다. 이 gate 실행은 첫 명령의 시작 단계부터 그 기대를 만족하지 못했다. 제공된 core/gate 패키지 결과는 실패, 15.438초이다. 이를 git 저장소 경합 오류로 분류하지 않는다.

### 추가 단독 실행

두 명령을 서로 겹치지 않게 실행했다. 전체 gate를 재실행하거나 테스트 timeout·입력·단언을 변경하지 않았다. 아래는 각 호출의 전체 출력이다.

명령: `go test ./core/gate -run '^TestTimeoutAppliesToWholeList$' -count=1 -timeout=14m`.

```text
ok  	github.com/almightie0214/igor-theora/core/gate	10.017s

[exit 0]
```

명령: `go test ./core/engine -run '^TestE2ELandFixLimit$' -count=1 -timeout=14m`.

```text
ok  	github.com/almightie0214/igor-theora/core/engine	14.725s

[exit 0]
```

두 단독 실행은 통과했지만 gate 전체의 통과나 원인 수정을 증명하지 않는다. 엔진이 제공한 gate는 실패 상태로 기록한다. 이 문서 변경이 실행 계약을 바꾸지는 않았으며, 현재 증거로 수정할 production 원인이 확인되지 않았다. 운영자의 ‘측정 문서만 제출, 원인 조사는 엔진 테스트 경량화 백로그’ 결정에 따라 추가 관측을 기록하고 실행 코드·테스트는 변경하지 않는다.
