# Phase 2 1차 사용 확인 evidence (DESIGN §16.5)

[OPERATOR-BRIEF](../OPERATOR-BRIEF.md)에 따라 운영 세션이 2026-10-06 04:05~07:05 (KST) Windows에서 `theora run`으로 Goal `p2-first`를 끝까지 가져간 기록이다. 토큰·계정 id는 넣지 않았다.

## 환경

- OS: Microsoft Windows 11 Pro 10.0.26200. Go: `go1.26.5 windows/amd64`. Git `2.54.0.windows.1`.
- `core/p2`가 없어서 `main`(`e853048b`)에서 만들고 push했다.
- `.theora/config/theora.json` 수정 (브리프 1절에서 허용한 두 키만): `project.branch` `core/p1`→`core/p2`, `limits.max_fix_rounds` 2→3. 모델은 `gpt-6.1-sol` / `high` 그대로.
- 바이너리는 `go build -o .theora/runtime/theora.exe ./cmd/theora`. 처음에는 시작 시점의 `main` 코드로, 06:49에 `core/p2` head로 다시 빌드했다. `run` 프로세스의 `PATH` 앞에 `.theora/runtime`을 넣었다.
- Goal: [`p2-1.json`](../goals/p2-1.json), 그리고 후속 Goal [`p2-fix-1`](../goals/p2-fix-1.json)~[`p2-fix-5`](../goals/p2-fix-5.json).

## 결과 요약

| 항목 | 결과 |
| --- | --- |
| P2-T01 UI | `p2-first/ui` done (`13aa69cf`) |
| P2-T02 사용량 | `p2-first/usage` blocked(budget_exhausted) → `p2-fix-1/usage-store` (`7a27ac2a`) + `usage-cli` (`e6b1a242`) done |
| P2-T03 provider | `p2-fix-1/providers` blocked → `p2-fix-2/codex-auth` (`c6d922dd`) + `codex-xai` (`30f26377`) done, `p2-fix-2/routing` blocked → `p2-fix-3/routing-core` (`f08995cc`) + `routing-cli` (`b2feddd6`) done |
| P2-T04 Claude | `p2-fix-3/claude-encode` (`c6bc0938`) + `claude-decode` (`78d4141c`) done |
| 사용 확인 중 고친 것 | `p2-fix-4/git-ctx` (`cbb0ecf1`), `p2-fix-5/claude-empty-system` (`ea4c296d`), `p2-fix-5/xai-no-tools` (`ec60e152`) |
| `scripts/check.ps1` on `core/p2` `ec60e152` | 3회 연속 exit 0. `core/**` logical lines 5899 |
| `theora ui` | 표·Task log·`/usage` 확인 (아래) |
| `theora usage` | 표시됨. `CACHED`는 T02 반영 바이너리로 돈 run(p2-fix-4·5)에서 0이 아님 (아래) |
| `theora login --provider xai`·`claude` | 둘 다 exit 0 |
| `TestLiveSmokeXAI` | 처음 거부(400) → p2-fix-5 뒤 PASS |
| `TestLiveSmokeClaude` | 처음 거부(400) → p2-fix-5 뒤 PASS |

모든 Task는 attempt 1에 done이 됐다 (blocked된 원래 Task 셋은 각각 3 attempt 모두 budget_exhausted). 원래 `p2-first`·`p2-fix-1`·`p2-fix-2` 행은 브리프 4절대로 `blocked`/`pending`으로 남겼다 (DB를 고치지 않음).

## `scripts/check.ps1` (최종, 3회째)

```text
ok  	github.com/almightie0214/igor-theora/cmd/structurecheck	8.426s
ok  	github.com/almightie0214/igor-theora/cmd/theora	7.357s
ok  	github.com/almightie0214/igor-theora/core/agent	3.418s
ok  	github.com/almightie0214/igor-theora/core/claude	0.646s
ok  	github.com/almightie0214/igor-theora/core/codex	1.789s
ok  	github.com/almightie0214/igor-theora/core/config	0.459s
ok  	github.com/almightie0214/igor-theora/core/engine	33.063s
ok  	github.com/almightie0214/igor-theora/core/gate	5.250s
ok  	github.com/almightie0214/igor-theora/core/gitops	36.999s
ok  	github.com/almightie0214/igor-theora/core/graph	0.311s
ok  	github.com/almightie0214/igor-theora/core/policy	1.381s
ok  	github.com/almightie0214/igor-theora/core/store	4.141s
ok  	github.com/almightie0214/igor-theora/internal/structurecheck	0.488s
core/** logical lines: 5899
```

1·2회째도 exit 0. p2-fix-4 전에는 같은 head 계열에서 3회 중 2회 exit 1이었다: `--- FAIL: TestRunWithOnlyXAIAuth (0.80s) / run_test.go:211: xai-only run: git worktree: exit status 1`.

## `theora status`

```text
ID                  STATUS   ATTEMPT  STAGE  BLOCKED_REASON      MERGED_COMMIT
p2-first            blocked  -        -      -                   -
p2-first/claude     pending  0        -      -                   -
p2-first/providers  pending  0        -      -                   -
p2-first/ui         done     1        -      -                   "13aa69cf66eef0b17ac4a8092a99507bacbac68a"
p2-first/usage      blocked  3        -      "budget_exhausted"  -

ID                    STATUS   ATTEMPT  STAGE  BLOCKED_REASON      MERGED_COMMIT
p2-fix-1              blocked  -        -      -                   -
p2-fix-1/claude       pending  0        -      -                   -
p2-fix-1/providers    blocked  3        -      "budget_exhausted"  -
p2-fix-1/usage-cli    done     1        -      -                   "e6b1a24200be47682513d1ff208b0ea3b92c1770"
p2-fix-1/usage-store  done     1        -      -                   "7a27ac2a3241e6250addddc2add4be267dd536b6"

ID                      STATUS   ATTEMPT  STAGE  BLOCKED_REASON      MERGED_COMMIT
p2-fix-2                blocked  -        -      -                   -
p2-fix-2/claude-decode  pending  0        -      -                   -
p2-fix-2/claude-encode  pending  0        -      -                   -
p2-fix-2/codex-auth     done     1        -      -                   "c6d922ddbb14af405ca55b4f1f8075332709e668"
p2-fix-2/codex-xai      done     1        -      -                   "30f26377fef4068d84d26b1639c03af3ba662e99"
p2-fix-2/routing        blocked  3        -      "budget_exhausted"  -

ID                      STATUS  ATTEMPT  STAGE  BLOCKED_REASON  MERGED_COMMIT
p2-fix-3                done    -        -      -               -
p2-fix-3/claude-decode  done    1        -      -               "78d4141cba69376cc67bbd21b86bf407125b46e7"
p2-fix-3/claude-encode  done    1        -      -               "c6bc0938f14c4723f9e236c23c1def5cac7f7f88"
p2-fix-3/routing-cli    done    1        -      -               "b2feddd62f991d286ea953889a1599182b370c79"
p2-fix-3/routing-core   done    1        -      -               "f08995cc028b5396a1c4093243c4cbbfa340d97e"

ID                STATUS  ATTEMPT  STAGE  BLOCKED_REASON  MERGED_COMMIT
p2-fix-4          done    -        -      -               -
p2-fix-4/git-ctx  done    1        -      -               "cbb0ecf17f310547483b7eb8c44a8074f16a4987"

ID                            STATUS  ATTEMPT  STAGE  BLOCKED_REASON  MERGED_COMMIT
p2-fix-5                      done    -        -      -               -
p2-fix-5/claude-empty-system  done    1        -      -               "ea4c296df80a0a38e8cca79ee58f70059907be82"
p2-fix-5/xai-no-tools         done    1        -      -               "ec60e152a7fafc0da82f1a7963850099d29212c8"
```

## `theora ui`

`theora ui --project I:\project\igor-theora`를 띄우고 내장 브라우저로 `http://127.0.0.1:7470/`을 열었다. `Run: stopped`, `Usage` 링크, 위 `status`와 같은 표(Task id는 링크)가 보였다. `p2-fix-3/claude-decode`를 누르면 아래 `<pre>`에 `run 89 p2-fix-3/claude-decode/a1/prepare-r1 [succeeded]`로 시작하는 log와 Attempt·Run 입력칸이 나왔다. `/usage`는 아래 `theora usage`와 같은 텍스트였다. 스크린샷은 운영 PC의 `.theora/operator/ui-status.jpg`·`ui-log.jpg`에 있다 (`.theora/`는 Git에 넣지 않는다).

## 사용량 (`theora usage`)

```text
ID             RUNS  FAILED  INPUT     CACHED   OUTPUT
p1-acceptance  13    3       1554341   0        3409
p2-first       17    5       19078756  0        48149
p2-fix-1       18    3       19584275  0        52899
p2-fix-2       20    4       18086026  0        56837
p2-fix-3       26    1       12400501  0        39500
p2-fix-4       7     0       1129144   1013248  2125
p2-fix-5       14    0       2234433   2041728  4603
TOTAL          115   16      74067476  3054976  207522
```

```text
$ theora usage p2-fix-5
ID                   RUNS  FAILED  INPUT    CACHED   OUTPUT
claude-empty-system  7     0       1068678  975104   2339
xai-no-tools         7     0       1165755  1066624  2264
TOTAL                14    0       2234433  2041728  4603
```

§16.5-3은 "`theora usage p2-first`의 `CACHED`가 0이 아니다"이지만 `p2-first`~`p2-fix-3`의 run은 T02가 들어가기 전 바이너리(세션 시작 때 빌드)가 기록해 `cached_input_tokens`가 0으로 남았다. 같은 run의 `model_response` 이벤트에는 `"CachedInput":105600` 같은 값이 있다. 06:49에 다시 빌드한 뒤의 run(p2-fix-4·5)은 입력의 약 90%가 `CACHED`로 집계됐다. T02 결함이 아니라 판단해 후속 Goal을 만들지 않았다.

## live 테스트

```text
$ theora login --provider xai      → exit 0
$ theora login --provider claude   → exit 0
```

첫 실행 (`THEORA_LIVE=1`):

```text
=== RUN   TestLiveSmokeXAI
    options_test.go:146: provider_rejected (HTTP 400): {"code":"[redacted]","error":"Invalid request content: A tool_choice was set on the request but no tools were specified."}
--- FAIL: TestLiveSmokeXAI (0.93s)

=== RUN   TestLiveSmokeClaude
    client_test.go:91: provider_rejected (HTTP 400): {"error":{"message":"system.1: cache_control cannot be set for empty text blocks","type":"invalid_request_error"},"request_id":"req_011CfjpxvyUoZR8STQq5RBCH","type":"error"}
--- FAIL: TestLiveSmokeClaude (0.42s)
```

DESIGN §16.3(xAI: tools가 비면 `tool_choice` 생략)·§16.4(instructions가 비면 둘째 system block 생략)를 본문대로 고치고 p2-fix-5로 코드를 맞춘 뒤:

```text
=== RUN   TestLiveSmokeXAI
--- PASS: TestLiveSmokeXAI (1.08s)
ok  	github.com/almightie0214/igor-theora/core/codex	1.426s

=== RUN   TestLiveSmokeClaude
--- PASS: TestLiveSmokeClaude (1.41s)
ok  	github.com/almightie0214/igor-theora/core/claude	1.869s
```

두 거부 모두 smoke 테스트처럼 tools·instructions가 빈 요청에서만 생긴다. engine이 보내는 implement·review 요청은 둘 다 늘 갖고 있다.

## 개입 기록 (KST, 시각순)

- 04:05 시작 점검 → `core/p2` 생성·push, `theora.json` 두 키 수정, 빌드, `theora run` 시작. Goal은 이미 등록돼 있었다.
- 04:17 `p2-first/ui` needs_input: base에서 `TestSchemaMatchesDesign` 실패 (DESIGN §5에는 `runs.cached_input_tokens`가 있는데 `schema.sql`에는 없음, `06787965`에서 문서가 먼저 들어감) → TASKS P2-T01에 schema 한 줄을 옮김 (`8c208ad3`) → `task answer` "그렇게 하라, 한 줄만, migration은 T02" → 04:26 done.
- 04:32·04:40·04:48 `p2-first/usage` implement run 26·28·30이 모두 `budget_exhausted` (input 4,095,742·4,011,532·4,072,347 / 상한 4,000,000). salvage 패치는 셋 다 14개 파일 약 350줄로 구현이 거의 끝난 상태였다 → `blocked` 뒤 `p2-fix-1` 등록 (`usage-store` → `usage-cli` → `providers` → `claude`).
- 04:56·05:05 `usage-store`·`usage-cli` done.
- 05:14·05:19·05:27 `p2-fix-1/providers` run 44·46·48 `budget_exhausted` (≈4.03M, salvage 21개 파일 약 700줄) → `p2-fix-2` 등록 (T03을 셋, T04는 같은 규모라 둘로 미리 나눔).
- 05:39·05:46 `codex-auth`·`codex-xai` done.
- 05:47 `p2-fix-2/routing` needs_input: `agent.Spec.Provider`는 이미 provider 인터페이스 필드 → 결정 `Spec.ProviderName` (DESIGN §16.3·TASKS `3261d889`) → answer.
- 05:57·06:02·06:09 `p2-fix-2/routing` run 64·66·68 `budget_exhausted` (salvage 14개 파일 약 350줄) → `p2-fix-3` 등록 (`routing-core` → `routing-cli` → `claude-encode` → `claude-decode`).
- 06:16·06:24 `routing-core`·`routing-cli` done.
- 06:29 `p2-fix-3/claude-encode` needs_input: `core/policy`의 import 방향 목록에 `core/claude`가 없음 → 허용 (DESIGN §2.2의 `claude → codex`, `cmd/theora → claude`; TASKS P2-T04 `5a9d3856`) → answer. 06:37 done.
- 06:45 `claude-decode` done. `run` 정지.
- 06:47 check.ps1 exit 1 (`TestRunWithOnlyXAIAuth`, 3회 중 2회). 원인: `core/gitops` `execute`가 ctx 만료로 죽은 git의 오류에 `ctx.Err()`를 감싸지 않아 `DeadlineExceeded`가 사라짐 → `p2-fix-4` 등록, 바이너리 재빌드, `run` 재시작.
- 06:49 `theora login --provider xai`·`claude` exit 0. 06:50 live 둘 다 400 거부 → DESIGN §16.3·§16.4 수정, `p2-fix-5` 등록.
- 06:54·06:55·06:58 `git-ctx`·`claude-empty-system`·`xai-no-tools` done. live 재실행 둘 다 PASS. `run` 정지.
- 07:00 check.ps1 3회 exit 0, `theora ui`·`/usage` 확인.

엔진의 merge는 로컬 `core/p2`만 움직이므로 Task가 done될 때마다 세션이 `git push`했다.

## 세션이 내린 결정

- P2-T01: base의 schema/DESIGN 불일치 → T01이 컬럼 한 줄을 맞춘다 (근거: DESIGN §5가 이미 컬럼을 명시, T02 migration은 그대로).
- P2-T02·T03: 같은 지점에서 3연속 `budget_exhausted` → Task 분할 (브리프 3절 "구현 난이도"). 예산 키(`max_total_tokens`)는 브리프가 허용한 두 키 밖이라 바꾸지 않았다.
- P2-T04: 실패 전에 미리 둘로 나눴다. 이미 분할된 앞 Task들이 모두 4M 근처에서 끊겼고 T04 가이드도 350줄이라 같은 결과가 예상됐다. 두 조각 모두 attempt 1에 끝났다.
- P2-T03 routing: `Spec.ProviderName` (근거: 기존 `Spec.Provider` 인터페이스 필드와 이름 충돌, 허용 경로 안의 가장 작은 변경).
- P2-T04: policy import 방향 목록 추가 허용 (근거: DESIGN §2.2).
- §16.5: live 거부 본문대로 §16.3·§16.4를 고친다 (브리프 6절 4).
- §16.5-3 `CACHED`=0: 옛 바이너리 탓이며 T02 결함 아님 (위 사용량 절).

## 드러난 제품 문제 (이 PR에서 고치지 않음)

1. **run당 토큰 예산이 cached 입력을 전액 센다.** implement 요청 하나가 약 106k 입력이고 그중 약 99%가 cache 적중인데, `max_total_tokens`(4M)는 Input을 그대로 더해 40번 남짓 요청하면 끊긴다. 250줄 이상인 Task는 사실상 한 run에 끝나지 않았다 (9 run이 3.99M~4.10M에서 끊김). 예산을 `Input - CachedInput + Output`으로 세거나 상한을 올리는 설계 결정이 필요하다.
2. **예산 소진 attempt가 같은 일을 처음부터 반복한다.** 세 attempt 모두 salvage 패치에 거의 같은 구현을 남겼지만 다음 attempt는 그것을 쓰지 않는다.
3. **engine의 merge가 원격에 push되지 않는다.** 운영자가 Task마다 `git push`해야 했다.
4. **`theora log` 출력이 너무 크다.** 요청마다 instructions 전체를 남겨 한 Task log가 수 MB이고, UI `<pre>`도 약 1.4M px 높이가 된다.
5. **UI 표가 5초마다 다시 그려져** 링크 element가 교체된다 (자동화 도구의 ref가 무효가 됨). 사람이 쓰는 데는 지장이 없다.
6. **ctx 만료로 죽은 git 명령의 오류에서 ctx 오류가 사라졌다** (p2-fix-4로 고침). 그 전에는 Ctrl+C가 prepare 도중에 오면 취소가 아닌 git 실패로 보였을 수 있다.

## 사용자 몫으로 남은 것

없음. (Codex·Claude·xAI 자격은 이미 있었고 브라우저 로그인은 필요 없었다.)
