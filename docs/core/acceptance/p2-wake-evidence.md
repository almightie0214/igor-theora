# Goal `p2-wake` (DESIGN §17.7·§17.8) 운영 증거

[OPERATOR-BRIEF](../OPERATOR-BRIEF.md) 6절에 따라 운영 세션이 2026-10-07 02:05~03:10 (KST) Windows에서 `theora run`으로 Goal [`p2-wake`](../goals/p2-wake.json)를 끝까지 가져간 기록이다. 설계 PR은 [#492](https://github.com/almightie0214/igor-theora/pull/492)(3차 리뷰 PASS, 상시 위임으로 세션이 병합)다.

## 환경

- 저장소 `I:\project\igor-theora`, 통합 브랜치 `core/p2`. 시작 head `a0785c24`, 종료 head `0c00001a`.
- 역할: implementer·reviewer·maestro 모두 Codex `gpt-6.1-sol` effort high, `service_tier: "priority"`.
- `limits`: `max_parallel_tasks` 4, `max_attempts` 3, `max_fix_rounds` 3, `tick_interval` 5s (설정 파일 값; 기본값은 engine-wake 뒤 60s).
- 운영 바이너리 교체는 §17.5 자동 재빌드 2회: `3cce5fad` → `07e8d044`(merge-dirty-input 병합 뒤) → `0c00001a`(engine-wake 병합 뒤). 둘 다 부모가 exit 3을 받아 자식을 다시 띄웠고 (`parent.restarts` 2), 사람이 개입하지 않았다.
- 설정 변경 1회 (등록 전, 02:00): `.theora/config/theora.json`에서 `limits.dirty_poll_interval`·`dirty_wait_limit`를 지웠다 (백업 `theora.json.bak-pre-17.7`). merge-dirty-input이 두 키를 exit 2로 거부하므로 자동 재빌드 뒤 자식이 기동하지 못하는 것을 막기 위해서다.

## 결과 요약

| Task | DESIGN | attempt | round | 비고 |
| --- | --- | ---: | ---: | --- |
| merge-dirty-input | §17.7 | 1 | 3 | gate-r1: 옛 오류 문구를 기대한 `TestStoreAnswerRequiresQuestionRunAndBlockedState`. review-r2: `stash` 답 수락 뒤 실행 전 재기동 시 답 유실 → r3에서 실행 기록으로 구분 |
| engine-wake | §17.8-1·2 | 1 | 3 | implement-r1은 재빌드로 `interrupted` → §17.2로 같은 attempt에서 이어짐. review-r1: 기존 CLI·UI 테스트가 production 7471에 접속. gate-r2: 임시 포트를 "`:0`으로 번호만 얻고 닫은 뒤 재bind"해 Windows에서 `TestRun*` 5개가 포트 충돌 → r3에서 listener 자체를 주입 |

Task 2개 전부 `done`. 병합 커밋: `8b0536cd`, `1f2ff0e8`, `07e8d044` (merge-dirty-input), `a1c74eb4`, `249776d8`, `0c00001a` (engine-wake).

## 검사

최종 `theora gate` (head `0c00001a`, 운영 엔진 pid 31824가 `127.0.0.1:7471`을 연 채로 실행, `.theora/gate-p2-wake.txt`):

```text
ok  	github.com/almightie0214/igor-theora/cmd/structurecheck	17.310s
ok  	github.com/almightie0214/igor-theora/cmd/theora	47.676s
ok  	github.com/almightie0214/igor-theora/core/agent	23.949s
ok  	github.com/almightie0214/igor-theora/core/claude	0.542s
ok  	github.com/almightie0214/igor-theora/core/codex	2.037s
ok  	github.com/almightie0214/igor-theora/core/config	1.085s
ok  	github.com/almightie0214/igor-theora/core/engine	156.207s
ok  	github.com/almightie0214/igor-theora/core/gate	14.531s
ok  	github.com/almightie0214/igor-theora/core/gitops	44.361s
ok  	github.com/almightie0214/igor-theora/core/graph	0.306s
ok  	github.com/almightie0214/igor-theora/core/policy	1.858s
ok  	github.com/almightie0214/igor-theora/core/store	15.997s
ok  	github.com/almightie0214/igor-theora/internal/structurecheck	0.719s
structurecheck: hard_findings 0, blocking_findings 0
gate exit: 0
```

엔진이 7471을 잡고 있는 상태에서 `cmd/theora` 테스트가 통과했으므로 §17.8-2 "테스트는 7471을 열지 않는다"가 실제로 지켜진다.

### 사용 확인: wake 실동작 (03:05 KST, `.theora/wake-probe.txt`)

운영 엔진(`0c00001a`)에 Python 소켓으로 접속 A를 유지하고 접속 B를 열었다 닫았다 (§17.8-2 "접속 한 건이 wake 한 건").

```text
held connection received b'\n' after 0.13s (tick ran on wake)
```

B의 접속이 tick을 당겼고, A가 그 tick 끝의 개행 바이트를 0.13초 안에 받았다 (§17.8-3의 서버 쪽). `tick_interval` 5s를 기다리지 않았다.

### 사용량 (`theora usage p2-wake`, `.theora/usage-p2-wake.txt`)

```text
ID                 RUNS  FAILED  INPUT     CACHED    OUTPUT
engine-wake        14    2       4988053   4749824   32086
merge-dirty-input  13    2       5996918   5705344   29484
TOTAL              27    4       10984971  10455168  61570
```

캐시 적중 95%. 사용량 경로 결함 징후 없음.

### UI 확인 (OPERATOR-BRIEF 6-2)

사람 몫. 이 Goal은 UI를 바꾸지 않았다 (§17.8-3 SSE는 범위 밖).

## 개입 기록 (KST)

- 02:00 설정에서 dirty 키 두 개 삭제 (위 환경).
- 02:05 `theora goal add docs/core/goals/p2-wake.json`.
- 그 뒤 사람의 answer·retry·tell 없음. Maestro 자동 run도 없었다 (`needs_input`·blocked가 발생하지 않음).

## 세션이 내린 결정

- §17.7 설계 PR을 쓰는 동안 메인 checkout에서 DESIGN을 고쳤고, 그것이 바로 §4.3-6-3의 dirty 대기를 일으켜 다른 세션의 `config-error-order` 병합을 약 30분 세웠다. 변경을 `.theora/wt/p2-design-17-7` worktree로 옮겨 풀었다. 이 사건이 §17.7의 동기를 실증한다.
- 설계 PR 리뷰는 새 컨텍스트의 서브에이전트 3회(1차 blocking 5, 2차 blocking 1, 3차 PASS)로 했고 수정도 서브에이전트가 했다. OPERATOR-BRIEF 6절 7·8의 첫 적용이다.

## 드러난 제품 문제

- Theora reviewer가 두 Task 모두에서 실제 결함을 잡았다 (재기동 시 stash 답 유실, 테스트의 production 포트 접속). 설계 리뷰 3회가 걸러내지 못한 것이고, 둘 다 "재기동"과 "운영 엔진과 gate의 동거"라는 운영 조건에서만 드러난다. 설계 리뷰 체크리스트(REVIEW-PROTOCOL)에 이 두 조건을 적을 만하다.
- gate-r2의 임시 포트 충돌은 Windows의 포트 재사용 특성이다. 이미 §16.7-6(7470)에서 같은 교훈이 있었는데 §17.8-2의 문장이 "임시 포트를 쓴다"까지만 적어 "listener를 넘긴다"는 구현 방식을 못 박지 않았다.
- `theora log` 출력이 run 하나에 600 KB를 넘는다 (tool_result 원문 포함). 사람이 실패 원인을 찾을 때 `--run` 없이 쓰기 어렵다.

## 후속: PR #494 1차 리뷰 blocking (03:15~03:40 KST)

`core/p2` → `main` PR #494의 새 컨텍스트 리뷰가 blocking 1건을 냈다: `engine-wake`가 들여온 테스트 경쟁. 빌드 goroutine이 `done`에 넣고 wake를 찌르는 순간 테스트의 `awaitBuild`가 `done`을 꺼냈다 되돌리는 중이면 `checkRebuild`의 비차단 select가 `default`로 빠지고 wake 토큰이 소모되며, 그 뒤 가짜 시계 advance가 `Clock.Wait` 전에 떨어지면 엔진이 영원히 대기한다 (`TestRebuildStopsActiveRun`, 1/5 재현, `main` 소스 0/10). production 결함이 아니다.

- 후속 Goal [`p2-wake-fix-1`](../goals/p2-wake-fix-1.json)/`rebuild-test-wake` (다른 운영 세션이 `2e5ce502`로 등록) — attempt 1, round 1, review pass, 병합 `bd520cc2`. 테스트가 빌드 완료 wake를 기다리도록 바꿨고 production 코드는 그대로다.
- 이 세션이 2분 뒤 같은 id의 goal 파일을 중복 커밋했다 (`50016de9`, `goal add`는 UNIQUE 제약으로 거부됨). `1a037b94`로 되돌렸다. 교훈: 후속 Goal을 넣기 전에 `theora status`와 `git log -- docs/core/goals/`를 본다 (병렬 세션).
- head `50b4d706` `theora gate` exit 0 (`.theora/gate-p2-wake-fix1.txt`), `go test ./core/engine/ -run TestRebuildStopsActiveRun -count=10` ok 15.447s.

## 넘긴 것

- §17.8-3 (엔진 → UI 신호, SSE)와 Telegram 어댑터(§17.8 "차후"): 대시보드 Task와 함께 §17.10으로.
- §17.9 (Goal 완료 → 리뷰 → PR → 병합을 Theora 안에서): 다음 설계 세션.
