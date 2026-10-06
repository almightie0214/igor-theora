# Goal p2-ops 운영 evidence (DESIGN §16.7)

[OPERATOR-BRIEF](../OPERATOR-BRIEF.md)에 따라 운영 세션이 2026-10-06 13:19~14:20 (KST) Windows에서 `theora run`으로 Goal [`p2-ops`](../goals/p2-ops.json)를 끝까지 가져간 기록이다. 사용자 요청으로 `max_parallel_tasks` 4에서 gate 소요 시간과 flake를 함께 기록했다. 토큰·계정 id는 넣지 않았다.

## 환경

- OS: Microsoft Windows 11 Pro 10.0.26200. Go `go1.26.5 windows/amd64`. Git `2.54.0.windows.1`.
- 작업 브랜치 `core/p2` (upstream `origin/core/p2`), 시작 head `5182be15`, 끝 head `6d693288` (Task merge 7 + 운영 커밋 1).
- `.theora/config/theora.json`: `project.branch` `core/p2`, `max_parallel_tasks` 4, `max_fix_rounds` 3, `max_total_tokens` 1,000,000. 사용자가 미리 맞춰 두었고 세션은 바꾸지 않았다. 모델은 implementer·reviewer 모두 `gpt-6.1-sol` / `high`.
- 바이너리: 시작 시 `core/p2` `5182be15`로 `go build -o .theora/runtime/theora.exe ./cmd/theora`. run 도중에는 다시 빌드하지 않았다. 따라서 이번 run은 §16.7의 기능(upstream push, 변경 없는 fix round 등)이 **없는** 바이너리로 돌았다. 마무리 확인은 `6d693288`로 다시 빌드한 바이너리로 했다.
- 시작 gate (`5182be15`, 다른 부하 없음): exit 0, 51s.

## 결과 요약

| Task | 결과 | merged | 실패한 gate (원인) |
| --- | --- | --- | --- |
| unchanged-round | done, attempt 1 | `46a12daf` | r1 금지 식별자 `Helper` |
| log-compact | done, attempt 1 | `a0ad19f7` | r1 구조 hard (테스트 복잡도 25), r2 `Helper` |
| goal-update | done, attempt 1 | `fa92827a` | r1 `Helper` |
| upstream-push | done, attempt 1 | `a0118565` | r1 구조 hard, r2 `Helper` |
| goal-close | done, attempt 1 (needs_input 1회) | `4f3c877b` | r1 구조 hard 3건, r2 flake (아래) |
| ui-test-port | done, attempt 1 | `6d693288` | r1 구조 hard (테스트 복잡도 18), r2 `Helper` |
| 후속 `p2-ops-fix-1/timeout-margin` | done, attempt 1 (review 반려 1회) | `bc0427ab` | 없음 |

## gate 소요 시간과 병렬 (max_parallel_tasks 4)

gate run 21회 (merge 단계의 merged gate 포함). "동시 gate"는 그 gate와 시간이 겹친 다른 gate 수, "동시 agent"는 겹친 implement·review run 수다 (`runs` 표의 started_at·finished_at, 초 단위).

| 동시 gate | 횟수 | 소요 | 실패 (flake) |
| --- | --- | --- | --- |
| 0 | 11 | 52~79s | 5 (1) |
| 1 | 8 | 54~86s | 4 (0) |
| 2 | 2 | 73~82s | 1 (0) |

- 단독 기준 51s. 동시 gate 2개(Task 3개 병렬)에서 최대 86s, 기준의 약 1.7배. 길어지는 것은 `core/gitops`(48→55~76s)와 `core/engine`(43→48~66s) 패키지다.
- **병렬 4는 실제로 측정되지 않았다.** 이 Goal의 `deps`·`touches` 때문에 동시에 running인 Task는 최대 3개였다 (upstream-push와 unchanged-round가 `core/engine/fixture_test.go`를 공유해 직렬화, goal-close·ui-test-port는 deps 대기).
- flake 1건은 동시 gate 0, 동시 agent 0에서 났다. 원인 부하는 특정하지 못했다. 운영 세션의 `core.sqlite3` 집계 쿼리는 다시 재 보니 1s 안에 끝났고, gate run 323(13:45:50 시작) 전에 끝났으므로 원인이 아니다. 부하 없는 gate에서도 패키지 시간이 크게 흔들린다 (`core/engine` 43s(시작) ↔ 65s(최종), 둘 다 동시 실행 없음). 300ms 여유는 Windows의 자식 프로세스 시작 지연에 비해 너무 좁았다고 본다.
- **판정:** 3개 병렬까지는 부하로 인한 실패가 없었고 gate 시간도 90s 안이다. 병렬 4를 유지해도 된다. 다만 실제 4개 동시 실행은 `touches`가 겹치지 않는 Task가 4개 이상인 Goal에서 다시 확인해야 한다. 그때 동시 gate 3에서 flake가 나오면 브리프 4절대로 3으로 내린다.

## flake와 후속 Goal

- goal-close r2 gate (run 323) 원문: `--- FAIL: TestTimeoutAppliesToWholeList (1.00s) command_test.go:96: report={Commands:[{Argv:[...gate.test.exe -test.run=TestHelperProcess -- delay 700ms] ExitCode:1 ... Duration:1.002196s}] Passed:false}, error=... context deadline exceeded`. goal-close는 `core/gate`를 바꾸지 않았다. `go test ./core/gate -run TestTimeoutAppliesToWholeList -count=10`은 단독으로 통과했다 (`ok ... 10.221s`).
- 원인: 700ms 명령 둘에 전체 timeout 1s라, 첫 명령이 프로세스 시작 지연을 포함해 300ms 여유 안에 끝나야 한다.
- 조치: 후속 Goal [`p2-ops-fix-1`](../goals/p2-ops-fix-1.json) (`6c098d24`)를 등록했다. 첫 review가 반려했다: spec에 세션이 예시로 적은 값(50ms·10s·3s)은 "명령마다 timeout을 새로 거는" 회귀를 잡지 못한다. round 2에서 그 회귀도 잡는 형태로 고쳐 done (`7d4e56bf`, `bc0427ab`).

## `theora gate` (최종, `6d693288`)

exit 0, 69s.

```text
argv: ["go" "build" "./..."]
exit code: 0
argv: ["go" "vet" "./..."]
exit code: 0
argv: ["go" "test" "./..." "-count=1"]
exit code: 0
ok  	github.com/almightie0214/igor-theora/cmd/structurecheck	15.373s
ok  	github.com/almightie0214/igor-theora/cmd/theora	16.030s
ok  	github.com/almightie0214/igor-theora/core/agent	3.854s
ok  	github.com/almightie0214/igor-theora/core/claude	0.606s
ok  	github.com/almightie0214/igor-theora/core/codex	1.754s
ok  	github.com/almightie0214/igor-theora/core/config	0.360s
ok  	github.com/almightie0214/igor-theora/core/engine	65.563s
ok  	github.com/almightie0214/igor-theora/core/gate	13.653s
ok  	github.com/almightie0214/igor-theora/core/gitops	63.235s
ok  	github.com/almightie0214/igor-theora/core/graph	0.264s
ok  	github.com/almightie0214/igor-theora/core/policy	1.471s
ok  	github.com/almightie0214/igor-theora/core/store	8.009s
ok  	github.com/almightie0214/igor-theora/internal/structurecheck	0.692s
argv: ["go" "run" "./cmd/structurecheck" "-root" "."]
exit code: 0
{"policy_digest":"42cd5d65d63f4f8d15f64a33f7161c6180c698d5afa87c8821ff49130cb2c206","root":".","summary":{"files":151,"functions":1349,"findings":8,"soft_warnings":8,"hard_findings":0,"blocking_findings":0,"exceptions":0,"complete":true}, ...}
```

## `theora status`

```text
ID                      STATUS  ATTEMPT  STAGE  BLOCKED_REASON  MERGED_COMMIT
p2-ops                  done    -        -      -               -
p2-ops/goal-close       done    1        -      -               "4f3c877bd0fd58f1a68df9e8f8855a6369175246"
p2-ops/goal-update      done    1        -      -               "fa92827ab56024af18d3367f2130be0ae0e475e5"
p2-ops/log-compact      done    1        -      -               "a0ad19f76aaf1e445236e2d60f364a5baf1e9656"
p2-ops/ui-test-port     done    1        -      -               "6d69328852107dabb690e89e324ec2ce913566d0"
p2-ops/unchanged-round  done    1        -      -               "46a12dafccd68bb915f5aee7ec367895df041e23"
p2-ops/upstream-push    done    1        -      -               "a011856504853c64dbafcdba6efab9ee789a7672"
ID                           STATUS  ATTEMPT  STAGE  BLOCKED_REASON  MERGED_COMMIT
p2-ops-fix-1                 done    -        -      -               -
p2-ops-fix-1/timeout-margin  done    1        -      -               "bc0427ab3605f2c45d387292d9898a74bc76e0b7"
```

## 사용량

```text
ID               RUNS  FAILED  INPUT     CACHED    OUTPUT
goal-close       14    3       8378965   7988480   23979
goal-update      10    1       3563072   3369344   14488
log-compact      13    2       2641013   2388736   10257
ui-test-port     12    2       1696698   1513600   5635
unchanged-round  9     1       2153258   1956352   8594
upstream-push    13    2       3597379   3353088   13779
TOTAL            71    11      22030385  20569600  76732
ID              RUNS  FAILED  INPUT    CACHED  OUTPUT
timeout-margin  10    1       1069654  923520  4658
TOTAL           10    1       1069654  923520  4658
```

캐시 적중 93.4% (p2-ops). `budget_exhausted` 0건.

## 사용 확인

- `theora ui` (`6d693288` 바이너리)를 띄우고 브라우저로 `http://127.0.0.1:7470/` 확인: Task 표에 p2-ops 6개 done, `/log/p2-ops/goal-close`, `/usage` 표시 (스크린샷은 운영 세션에서 확인, 저장소에 넣지 않음).
- §16.7-4: `/log/p2-ops/goal-close` 본문에서 `model_request` 186개 중 173개가 `instructions: same as first request`로 줄었다 (전문 4회).
- §16.7-6: UI가 실제 `127.0.0.1:7470`을 잡고 있는 상태에서 `go test ./cmd/theora -run TestUI -count=1 -v` → `TestUICancellationStopsServer`, `TestUIRefusesBusyPort`, `TestUITestsIgnoreRealPort` 포함 모두 PASS (`ok ... 0.543s`).
- §16.7-1(upstream push)·§16.7-2(변경 없는 fix round)는 이번 run 바이너리에 없었으므로 live로 확인하지 못했다. 다음 Goal run에서 확인한다. 이번 run의 병합은 세션이 마지막에 `git push`로 올렸다.
- provider를 바꾸지 않았으므로 live smoke는 돌리지 않았다.

## 개입 기록 (KST)

- 13:24 `goal add docs/core/goals/p2-ops.json`, `theora run` 시작.
- 13:47 goal-close r2 gate flake 확인 → 단독 10회 통과 → `p2-ops-fix-1` 작성·`goal add`·커밋 `6c098d24`.
- 13:52 goal-close `needs_input` ("허용 경로 밖 core/gate 테스트를 고쳐도 되나") → fix-1 병합(13:55)까지 대기 → `task answer p2-ops/goal-close "범위 밖이다. ... p2-ops-fix-1/timeout-margin이 고쳐 core/p2에 병합됐다. core/gate는 바꾸지 말고 goal-close 범위만 구현해 submit하라."` → done.
- 14:12 모든 Task done → run 종료(Ctrl+C) → `6d693288`로 재빌드 → gate·UI·usage 확인.

## 세션이 내린 결정

- goal-close needs_input: 범위 밖으로 답함 (브리프 4절, Task 허용 경로 밖). 답을 fix-1 병합 뒤로 미뤘다. 바로 답하면 새 attempt의 gate가 같은 flake를 다시 만날 수 있기 때문이다.
- fix-1 spec의 예시 값은 세션의 실수였다. reviewer가 잡아 round 2에서 고쳐졌다.
- upstream-push 대기(touches 겹침)와 역할 계약 공백(아래)에는 개입하지 않았다. blocked가 아니었고, 진행 중 attempt의 packet은 바뀌지 않기 때문이다.

## 드러난 제품 문제

1. **implementer 역할 계약에 정적 규칙이 없다.** gate 실패 10건 중 9건이 implementer가 미리 알 수 있는 규칙 위반이었다: `core/policy` 금지 식별자 `Helper`(`t.Helper()`) 5건(Task 6개 중 5개), 구조 검사 hard 상한(cyclomatic complexity 15) 4건. `roles/implementer`에는 둘 다 없다. 각 Task가 fix round 1~2개를 이것으로 썼다. 제안: 계약에 금지 식별자 목록과 구조 hard 상한을 적는다 (문서 변경).
2. `TestTimeoutAppliesToWholeList`의 시간 여유 (fix-1로 해결).
3. **입력 토큰은 요청 수 × 문맥 크기로 쌓인다.** implement 요청 396개, 요청당 입력 평균 49,499 토큰(최대 79,847), 합계 19.6M (비캐시 1.2M). 응답 하나에 tool 호출이 정확히 하나다 (`parallel_tool_calls:false`, §8.2). 또 `store:false`라 요청마다 대화 전체를 다시 보낸다. 문맥에 가장 많이 쌓이는 것은 `read_file`(115회, 943k자)이다. goal-close는 `needs_input` 답 뒤 implement를 처음부터 다시 했다 (run 336: 64요청, 3.38M 입력). 재개(§17.2)가 있었다면 줄었을 몫이다. 이번 Goal의 최대 문맥은 약 80k 토큰이라 400k자 상한(§7.5)에 닿지 않았다. 상한을 올리면(§17.1 초안) 긴 run에서는 요청당 입력이 그만큼 커진다.
4. UI 첫 화면에 대체가 끝난 옛 Goal(`p2-first`·`p2-fix-1`·`p2-fix-2`)이 blocked로 남아 있다. 이제 `theora goal close`로 닫을 수 있다 (사용자 데이터라 세션은 닫지 않았다).

## 넘긴 것

- `core/p2` → `main` PR 병합 (사용자).
- 위 1의 역할 계약 보강 여부, 위 4의 옛 Goal close 여부.
