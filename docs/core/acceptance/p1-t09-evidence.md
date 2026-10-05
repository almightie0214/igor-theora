# P1-T09 실계정 수용 evidence

TASKS P1-T09 절차를 2026-10-06 (KST) Windows에서 수행한 기록이다. 토큰·계정 id는 제외했다.

## 환경

- OS: Microsoft Windows 11 Pro 10.0.26200. Go: `go1.26.5 windows/amd64`.
- 바이너리: `core/p1` head `f77f44d2`에서 `go build -o .theora/runtime/theora.exe ./cmd/theora`.
- `theora init --branch core/p1` (project = 이 checkout, role_contracts = 이 checkout의 `roles/`). `theora login` 후 브라우저 로그인.
- 설정 변경 (코드 변경 없음): `roles.implementer.model`과 `roles.reviewer.model`을 기본값 `gpt-5-codex`에서 `gpt-6.1-sol`로. effort는 기본값 `high` 유지. 이유는 아래 실패 1.
- `theora run` 프로세스 환경: `PATH`에 바이너리 디렉터리 추가, `GOCACHE=C:\Users\<user>\AppData\Local\go-build`. 이유는 아래 실패 2.
- Goal: [`p1-t09.json`](p1-t09.json). `theora goal add` exit 0.

## 결과 요약

| 항목 | 값 |
| --- | --- |
| Task 상태 | `done`, attempt 1 |
| merged_commit | `17090b8c3c1082fdcaa41e351bb61a523834871b` |
| merged commit author | `Theora Implementer` |
| implementer run 9 토큰 | input 607,871 / output 1,273 |
| reviewer run 12 토큰 | input 437,192 / output 534 |
| 실패한 run 포함 전체 토큰 | input 1,554,341 / output 3,409 |
| 성공 attempt 소요 (run 8 시작 → run 13 종료) | 2026-10-05T16:57:36Z → 17:01:25Z, 3분 49초 |
| 첫 `theora run` 시작 → merge 종료 (운영자 개입 포함) | 2026-10-06T01:50:29+09:00 → 02:01:25+09:00, 10분 56초 |
| `scripts/check.ps1` on `core/p1` head `17090b8c` | exit 0 (`core/**` logical lines 5332) |

## `theora status`

```text
ID                                 STATUS  ATTEMPT  STAGE  BLOCKED_REASON  MERGED_COMMIT
p1-acceptance                      done    -        -      -               -
p1-acceptance/graph-self-dep-test  done    1        -      -               "17090b8c3c1082fdcaa41e351bb61a523834871b"
```

## `git log core/p1 -3 --format='%H %an %s'`

```text
17090b8c3c1082fdcaa41e351bb61a523834871b Theora Implementer Add ParseGoalSpec self-dependency rejection test
f77f44d289ba6ba2227eb1d87e605ccfd803b3b9 almightie0214 Merge pull request #478 from almightie0214/p1/t08-config
886069018147a20da1df91b75ee572cc02e6481c Almightie feat(cli): enforce argument, answer, and log contracts
```

병합 커밋의 변경은 `core/graph/spec_test.go` 17줄 추가(`TestParseGoalSpecRejectsSelfDependency`)뿐이다. production 코드 변경 없음.

## run 목록 (`runs` table)

| run | attempt/round | stage | status | failure | tokens in/out | 시각 (UTC) |
| ---: | --- | --- | --- | --- | ---: | --- |
| 1 | a1 r1 | prepare | succeeded | | 0/0 | 16:50:30 |
| 2 | a1 r1 | implement | failed | provider_rejected | 0/0 | 16:50:30–16:50:31 |
| 3 | a1 r1 | prepare | succeeded | | 0/0 | 16:54:08 |
| 4 | a1 r1 | implement | succeeded | | 479,351/1,356 | 16:54:09–16:56:03 |
| 5 | a1 r1 | capture | succeeded | | 0/0 | 16:56:03 |
| 6 | a1 r1 | gate | failed | gate_failed | 0/0 | 16:56:03 |
| 7 | a1 r2 | implement | failed | needs_input | 29,927/246 | 16:56:03–16:56:14 |
| 8 | a1 r1 | prepare | succeeded | | 0/0 | 16:57:36 |
| 9 | a1 r1 | implement | succeeded | | 607,871/1,273 | 16:57:37–17:00:00 |
| 10 | a1 r1 | capture | succeeded | | 0/0 | 17:00:00 |
| 11 | a1 r1 | gate | succeeded | | 0/0 | 17:00:01–17:00:30 |
| 12 | a1 r1 | review | succeeded | | 437,192/534 | 17:00:30–17:01:23 |
| 13 | a1 r1 | merge | succeeded | | 0/0 | 17:01:23–17:01:25 |

attempt 번호는 끝까지 1이었다. attempt 안에서 세 run이 실패했고 각 원인은 다음과 같다.

1. **run 2 `provider_rejected`.** 기본 모델 `gpt-5-codex`에 provider가 HTTP 400을 반환했다. 본문: `{"detail":"The 'gpt-5-codex' model is not supported when using Codex with a ChatGPT account."}`. 이 본문은 events·runs·stderr 어디에도 기록되지 않아 별도 probe로 확인했다. 계정의 모델 카탈로그(`/backend-api/codex/models`)에서 `gpt-6.1-sol`을 확인하고 설정을 바꾼 뒤 `theora run`을 재시작했다. engine은 auth 파일 변경을 기다리며 admission을 멈춘 상태였으므로 프로세스를 종료하고 다시 시작했다.
2. **run 6 `gate_failed`.** `go build ./...` exit 1: `build cache is required, but could not be located: GOCACHE is not defined and %LocalAppData% is not defined`. DESIGN §6의 환경 변수 allowlist가 `LocalAppData`를 넘기지 않으므로 Windows에서는 운영자가 `GOCACHE`를 설정해야 한다. run 4의 implementer도 같은 이유로 자체 검증을 못 했다고 submit에 적었다.
3. **run 7 `needs_input`.** implementer가 round 2에서 `ask_user`로 GOCACHE 설정을 요청했다. `theora task answer`로 조치 내용을 답하고 `GOCACHE`를 설정한 환경에서 `theora run`을 재시작했다. 답변 원문은 run 7의 `note` 이벤트에 있다.

## `theora log p1-acceptance/graph-self-dep-test` 발췌

전체 출력은 6.78 MB(251줄, 최장 줄 235 KB)라 그대로 넣지 않았다. 아래는 run 머리글과 gate 결과·submit·ask_user·operator answer·submit_review 이벤트만 추린 것이다. 원문은 run id로 `theora log --raw --run <id>`를 요청하면 제공한다 (DB `.theora/data/core.sqlite3`).

```text
run 1 p1-acceptance/graph-self-dep-test/a1/prepare-r1 [succeeded]
run 2 p1-acceptance/graph-self-dep-test/a1/implement-r1 [failed]
run 3 p1-acceptance/graph-self-dep-test/a1/prepare-r1 [succeeded]
run 4 p1-acceptance/graph-self-dep-test/a1/implement-r1 [succeeded]
2026-10-05T16:56:03Z tool_call submit {"summary":"Add ParseGoalSpec self-dependency rejection test","tests_run":["go test ./core/graph -run ^TestParseGoalSpecRejectsSelfDependency$ -count=1 — exit 1: GOCACHE and %LocalAppData% undefined; tests did not run.","go build ./... — exit 1: build cache unavailable.", ...]}
run 5 p1-acceptance/graph-self-dep-test/a1/capture-r1 [succeeded]
run 6 p1-acceptance/graph-self-dep-test/a1/gate-r1 [failed]
2026-10-05T16:56:03Z tool_result argv=[go build ./...] exit=1 stderr=build cache is required, but could not be located: GOCACHE is not defined and %LocalAppData% is not defined
run 7 p1-acceptance/graph-self-dep-test/a1/implement-r2 [failed]
2026-10-05T16:56:14Z tool_call ask_user {"question":"Round 2 gate도 코드 컴파일 전에 실패했습니다: `GOCACHE is not defined and %LocalAppData% is not defined`. 관리형 run/gate 실행 환경에 쓰기 가능한 Go 빌드 캐시 경로를 `GOCACHE`로 설정한 뒤 gate를 재실행해 주시겠습니까? ..."}
2026-10-05T16:57:22Z note {"operator_answer":{"Answer":"운영자 조치: theora run 프로세스 환경에 GOCACHE=...\\go-build 를 설정하고 run을 재시작했다. gate 명령과 Task 범위는 그대로이며, 환경 변수 전달 외에 아무것도 바꾸지 않았다. ..."}}
run 8 p1-acceptance/graph-self-dep-test/a1/prepare-r1 [succeeded]
run 9 p1-acceptance/graph-self-dep-test/a1/implement-r1 [succeeded]
2026-10-05T17:00:00Z tool_call submit {"summary":"Add ParseGoalSpec self-dependency rejection test","tests_run":["go test ./core/graph -run ^TestParseGoalSpecRejectsSelfDependency$ -count=1 — passed (exit 0)","go build ./... — passed (exit 0)","go vet ./... — passed (exit 0)","go test ./... -count=1 — all packages passed (exit 0)","go run ./cmd/theora structurecheck — report summary: complete=true, hard_findings=0, blocking_findings=0, soft_warnings=2; tool output was truncated","git diff --check — passed (exit 0)", ...]}
run 10 p1-acceptance/graph-self-dep-test/a1/capture-r1 [succeeded]
run 11 p1-acceptance/graph-self-dep-test/a1/gate-r1 [succeeded]
2026-10-05T17:00:30Z tool_result argv=[go build ./...] exit=0
2026-10-05T17:00:30Z tool_result argv=[go vet ./...] exit=0
2026-10-05T17:00:30Z tool_result argv=[go test ./... -count=1] exit=0 (전 패키지 ok)
2026-10-05T17:00:30Z tool_result argv=[theora structurecheck] exit=0 summary={"files":117,"functions":1040,"findings":2,"soft_warnings":2,"hard_findings":0,"blocking_findings":0,"exceptions":0,"complete":true}
run 12 p1-acceptance/graph-self-dep-test/a1/review-r1 [succeeded]
2026-10-05T17:01:23Z tool_call submit_review {"verdict":"pass","findings":[],"summary":"실제 diff와 DESIGN 및 P1-T09의 해당 Task를 대조한 결과, 변경은 core/graph/spec_test.go의 요청된 TestParseGoalSpecRejectsSelfDependency 추가에만 한정되며 production 코드는 바뀌지 않았습니다. ... 리뷰어가 검사를 직접 실행하지는 않았으며 ..."}
run 13 p1-acceptance/graph-self-dep-test/a1/merge-r1 [succeeded]
```

run 13 result: `{"heads_tried":["f77f44d2..."],"expected_old":"f77f44d2...","new":"17090b8c..."}`.

## 수용 중 드러난 제품 문제 (이 PR에서 고치지 않음)

1. provider 거부의 HTTP 상태·본문이 어디에도 남지 않는다. run 2는 `failure=provider_rejected`만 있고 stderr 경고도 "run theora login"만 안내해 실제 원인(모델명)과 다르다.
2. `init` 기본 모델과 DESIGN §11의 `gpt-5-codex`가 ChatGPT 계정에서 거부된다. 사용자 지시: 기본값을 `gpt-6.1-sol` / `high`로.
3. README 시작 절에 Windows `GOCACHE` 설정 안내가 없다. 기본 allowlist로는 `go`가 캐시 위치를 찾지 못한다.
4. `theora run`을 강제 종료하면 `.theora/data/run.lock`이 남고, 다음 `run`은 pid 생존 여부를 보지 않고 거부한다. 수용 중 세 번 수동으로 지웠다.
5. implementer가 `run`으로 실행한 `go run ./cmd/theora structurecheck` 출력이 64 KiB 상한에 잘려 exit 상태를 못 봤다고 submit에 적었다. gate 쪽은 1 MiB 상한이라 전체가 남았다.
