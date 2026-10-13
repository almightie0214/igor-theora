# 끝난 Goal들의 측정 결과를 설계 문서에 적는다 (measure-notes)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적.** 사용자 백로그 5번 (2026-10-11): 설계가 "착륙 뒤 운영 세션이 이 절에 적는다"고 약속한 측정 결과가 문서에 없다. 운영 세션이 이미 잰 값을 그 절에 적어, 다음 설계(gate 동시 실행 상한, gopls `symbol` 도구 등)가 문서만 보고 판단할 수 있게 한다. main에는 엔진만 쓰므로 docs Task 하나로 넣는다.

**관측.** 모두 운영 세션이 잰 값이다. 근거 파일은 저장소 밖(`.theora/evidence/`)에 있고 문서에는 경로만 적는다.

- §17.36 (`docs/core/design/17-36-tool-batches.md`): "`batch` 집단이 implement run 30개 이상이 되면 … 이 절에 적는다. 줄지 않으면 문장을 뺀다." 2026-10-13 `calls_per_response.py` 결과 `batch`에서 function_call 응답이 있는 고유 implement run은 456개다(모델별 run 수는 중복 포함). 같은 모델의 `before` → `batch`:
  - gpt-6.1-sol (60 → 425 run): 호출 하나뿐인 응답 49% → 39%, 응답당 호출 3.10 → 3.57, run당 요청 20.8 → 12.5, 평균 입력 91k → 82k.
  - grok-4.7 (51 → 8 run): 49% → 48%, 2.04 → 2.10, 57.1 → 63.4.
  - claude-opus-5-5 (2 → 25 run): 62% → 58%, 1.66 → 1.68.
  - gpt-6-luna: `batch` run 없음.
- §17.41 (`docs/core/design/17-41-git-processes.md`): 후속(`p2-git-spawns-2`)의 측정을 "이 절에 적는다"고 했으나 없다. e42a6158에서 센 값: engine 테스트 git 22,496번 (기대 약 22,700), `e.repo`의 `gitops.Open` 446 → 9번, `check-ref-format` 1,735 → 926번 (`.theora/evidence/git-spawns-20261010/git-calls-by-site-e42a6158.txt`).
- slow-tests §5 (`docs/design/slow-tests.md`): 재측정 4708e030, 2026-10-13 13:51–13:56 KST (`.theora/evidence/gate-tests-20261013b/summary.txt`).
- test-wait §6 (`docs/design/test-wait.md`): 재측정 7a60f64d, 2026-10-13 17:01–17:12 KST (`.theora/evidence/gate-tests-20261013c/summary.txt`), 실제 gate는 운영 DB `runs`.

**결정.**
1. 1절의 문단 네 개를 각 절 끝(지정한 자리)에 그대로 넣는다. 다른 문장은 바꾸지 않는다.
2. §17.36의 문장은 둔다: 표본이 가장 큰 gpt-6.1-sol에서 호출 하나뿐인 응답이 줄었다.
3. 코드·테스트 변경은 없다.

## 1. 측정 결과를 적는다 (`measure-notes`, 문서만)

다음 네 문단을 지정한 자리에 넣는다. 문단 안의 숫자·경로·문구는 바꾸지 않는다 (줄바꿈은 각 파일의 기존 문단 형식을 따른다).

1. `docs/core/design/17-36-tool-batches.md`의 **측정.** 문단 바로 뒤:

   > **측정 결과 (2026-10-13, `calls_per_response.py`).** `batch`에서 function_call 응답이 있는 고유 implement run은 456개다(모델별 run 수는 중복 포함). 같은 모델의 `before` → `batch`: gpt-6.1-sol(run 60 → 425)은 호출 하나뿐인 응답 49% → 39%, 응답당 호출 3.10 → 3.57, run당 요청 20.8 → 12.5, 평균 입력 91k → 82k. grok-4.7(51 → 8)은 49% → 48%, 2.04 → 2.10, 57.1 → 63.4로 표본이 적다. claude-opus-5-5(2 → 25)는 62% → 58%, 1.66 → 1.68. gpt-6-luna는 `batch` run이 없다. 표본이 가장 큰 gpt-6.1-sol에서 묶음이 늘었으므로 문장을 둔다. run당 요청 수 감소에는 그 사이의 다른 변경(Task 크기, §17.35 이후 packet)도 섞여 있어 이 문장만의 효과로 보지 않는다.

2. `docs/core/design/17-41-git-processes.md`의 **후속** 목록 안 **측정.** 항목 바로 뒤 (같은 목록의 다음 항목으로):

   > - **측정 결과 (2026-10-10, e42a6158).** engine 테스트의 git 수는 24,909 → 22,496번이다 (74741009 대비 −20.2%, 호출처별 표 `.theora/evidence/git-spawns-20261010/git-calls-by-site-e42a6158.txt`). `e.repo`의 `gitops.Open`은 446 → 9번(wrapper fixture만), `check-ref-format`은 1,735 → 926번이다. 그 뒤의 감소는 테스트 쪽 Goal(lean-gate-tests, fake-git-tests, slow-tests, test-wait)의 몫이고 각 설계 파일에 적는다.

3. `docs/design/slow-tests.md`의 5절, "착륙 뒤 운영 세션이 …" 문단 바로 뒤:

   > **측정 결과 (2026-10-13 13:51–13:56 KST, 4708e030, 엔진 쉬는 동안, `TMP=.theora\tmp`, `GOCACHE=.theora\gocache`; `.theora/evidence/gate-tests-20261013b/summary.txt`).** `go test ./core/engine` (shim): git 25,563 → 15,402 (−40%, 목표 13,000 이하 미달), leaf 합 2,278 → 1,565 s (−31%, 목표 1,300 s 이하 미달), 패키지 135 s. 전 패키지 gate: 187 → 192 s (목표 120 s 이하 미달), `core/engine` 182 → 186 s, `core/gitops` 151 → 76 s (−50%), CPU 평균 52%. 실제 git에 닿는 engine 테스트 수(AST)는 다시 세지 않았다. engine wall은 이 한 쌍의 표본에서 182 → 186 s였으나, 같은 코드가 빠른 회차·느린 회차로 번갈아 나와 wall 효과와 그 원인은 확정하지 않는다. 이 실행에서는 마지막 약 100 s 동안 남은 테스트가 기다리며(git 생성·polling) CPU가 평균 52%에 머물렀다. 원인 분석과 후속은 test-wait(`docs/design/test-wait.md`)다. gate 동시 실행 상한은 CPU가 포화되지 않아 보류한다.

4. `docs/design/test-wait.md`의 6절, **측정 방법.** 문단 바로 뒤:

   > **측정 결과 (2026-10-13 17:01–17:12 KST, 7a60f64d, 엔진 쉬는 동안; `.theora/evidence/gate-tests-20261013c/summary.txt`).** git (shim) 15,402 → 13,314 (−14%, 목표 12,500 이하 미달), 그중 `rev-parse --verify refs/remotes/fixture/main` 2,253 → 1,447 (목표 500 이하 미달). 직렬 구간: 첫 병렬 최상위 테스트가 2 s에 시작한다 (전 31–43 s), 병렬이 아닌 최상위 테스트 50 → 7. `.theora\tmp`에 남는 것은 매 실행 뒤 `theora-fixture`·`Test*`·`go-build`·`theora-hooks`·`run-*` 모두 0 (전 실행당 fixture 45). `core/engine` 단독은 같은 기계에서 빠른 회차·느린 회차가 번갈아 나오는 현상이 남아 같은 모드끼리 비교한다: shim 135 → 95 s (−30%), 느린 모드 약 155 → 124 s (3회 중앙값, 약 −20%; 목표 85 s 이하 미달). 전 패키지 gate 192 → 157 s (`core/engine` 152 s; engine의 병렬 구간이 바로 시작해 모든 패키지가 겹치므로 `core/gitops` 143 s가 함께 길다). 실제 엔진 gate(운영 DB): 착륙 전 마지막 gate 4084가 79 s(`core/engine` 73 s, 전 106–151 s), 착륙 뒤 gate 4097·4103·4107이 95·26·104 s다 (diff gate라 패키지 수가 달라 착륙 전 중앙값 약 145 s와 바로 비교하지 않는다).

**완료 조건.** gate exit 0. 네 파일에 위 문단이 지정한 자리에 있고 다른 줄의 변경이 없다 (`git diff`가 추가 줄만). 변경 허용 경로: `docs/core/design/17-36-tool-batches.md`, `docs/core/design/17-41-git-processes.md`, `docs/design/slow-tests.md`, `docs/design/test-wait.md`. touches: 같은 네 파일. deps: 없음.

## 2. 하지 않는 것

- 측정을 다시 하기. 값은 운영 세션이 이미 잰 것이다.
- gate 동시 실행 상한 결정과 gopls `symbol` 도구 설계. 이 문서들을 근거로 따로 정한다.
- 실제 gate 중앙값(착륙 뒤 10건)을 기다려 적기. 지금 엔진이 쉬고 있어 gate가 모이지 않는다; gate-cap을 정할 때 운영 DB에서 다시 읽는다.
- 근거 파일(`.theora/evidence/`)을 저장소에 넣기.

## 3. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `measure-notes` | 문서 | 0 | — |

- `measure-notes` brief — 왜: 설계가 착륙 뒤 적겠다고 한 측정 결과(§17.36 묶음 비율, §17.41 git 수, slow-tests·test-wait 재측정)가 문서에 없어 다음 결정이 근거를 찾을 수 없다. 무엇을: 운영 세션이 잰 값을 네 파일의 지정한 자리에 문단 하나씩 그대로 넣는다. 어떻게: 1절의 인용 문단 네 개를 붙여 넣고 다른 줄은 건드리지 않는다.
