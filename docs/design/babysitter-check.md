# 방향 점검은 코드가 쌓인 뒤와 submit 직전에 한다 (babysitter-check)

babysitter 점검 시점을 "첫 쓰기·예산 33%·66%"에서 "이 run에서 200줄을 쓴 뒤"와 "submit을 받아들이기 직전" 두 번으로 바꾸고, 예산 시점을 없애며, reviewer와의 경계를 계약에 적는다. Jev는 점검 시점 결정에 쓰지 않는다.

## 0. 관측 (2026-10-12, 운영 DB 읽기 전용)

**사용자 요청 (2026-10-12).** "babysitter 개선도 넣어줄래? 지금 jev 판단 트리거가 영 별로인것 같기도 하고." 이미 알려진 증거(2026-10-11, G-82 T-168, watch run 1916…1985)는 이렇다. 점검 15번 중 14번이 `first_write`였고 그때 diff는 거의 비어 있었다. 2/3 예산 점검은 한 번도 열리지 않았다. 리뷰가 잡은 결함은 implement 후반에 쓰였다. nudge 2번은 둘 다 유효했고 ok 13번도 맞았다. 미뤄 둔 일은 둘이다. (1) capture 직전 점검을 하나 두고 reviewer와 경계를 정한다. (2) Jev를 앞단 거름망으로 써서 점검 run을 열지 정한다 (§17.35 사용자 결정 5).

**"Jev 판단 트리거"는 코드에 없다.** 점검 시점은 고정 규칙이고, 판단은 babysitter 역할 모델이 한다.
- 시점 판정은 `core/agent/watch.go:54-55`의 세 조건뿐이다: `first_write`(실행된 쓰기 하나), `budget_33`(`budgetTokens*3 >= MaxTotalTokens`), `budget_66`(`*3 >= *2`). 사용자가 말한 `budget_67`은 코드에서 `budget_66`이다. 반복 머리(`core/agent/loop.go:58`)와 종료 tool 앞(`loop.go:394-397`, `submit`·`ask_user`)에서 판정한다. 쓰기 표시는 `loop.go:374`이다.
- 점검 run은 `core/engine/watch.go:19-63`의 `watchCallback`이 연다. 모델은 `roles.babysitter`이고 운영 설정은 `gpt-6-astra` high, 대체는 `claude-opus-5-5`다. 점검 run 257개 중 226개를 astra가, 30개를 opus가 했다. 질문은 `roles/babysitter/agent.md`의 네 질문이고 임계값은 없다. 결과는 `ok`/`nudge` 둘 중 하나다.
- Jev(`judge`)를 부르는 곳은 둘뿐이다. 관련 파일 고르기(`core/engine/relevant.go:109` `Nouls`)와 curator다. `judge_usage.purpose` CHECK가 `relevant_files`·`curator`이다 (`core/store/schema.sql:60`). 운영 기록은 `relevant_files` 125행(요청 763), `curator` 14행(요청 64)이며 babysitter 기록은 0이다. 그래서 점검 결과와 짝지을 Jev 점수 분포도 없다.
- 그러므로 사용자가 "Jev 판단 트리거"라고 부른 것은 (a) 위의 고정 시점과 그 뒤 astra의 판단이거나, (b) §17.35 결정 5에서 미룬 Jev 거름망이다. 아래 1절이 (a)를, 3절이 (b)를 다룬다.

**실측.** `.theora/tmp/design-batch-20261012/babysitter-check/measure.py <첫 run id>`로 쟀다. 운영 DB를 `mode=ro`로 열었고, implement run의 tool_call·note, watch run의 result, 같은 attempt·round의 review result를 이었다. babysitter가 켜진 것은 run 1489부터이고, T-168은 run 1916부터다.

| 항목 | run ≥1489 (2026-10-09~12) | run ≥1916 (T-168 이후) |
| --- | --- | --- |
| 점검 수와 trigger | 257: `first_write` 255, `budget_33` 2, `budget_66` 0 | 200: `first_write` 199, `budget_33` 1 |
| 결과 | ok 239, nudge 17 (**6.6%**), provider 실패 1 | ok 187, nudge 13 (6.5%) |
| nudge 뒤 10호출 안에 nudge가 가리킨 파일을 읽거나 고침 | 15/15 (파일 이름이 없는 2개 제외) | 11/11 |
| 점검 때까지 쓴 줄 비율 (그 run 전체 작성 줄 대비) | 중앙값 30%, round 1은 약 18%. 전체 작성 줄 중 점검 전은 15% | 중앙값 38% |
| 점검 전 tool 호출 | 중앙값 18, p90 41 | 중앙값 19 |
| 같은 attempt·round에서 같은 trigger가 다시 옴 (이어 간 run이 다시 셈, `measure.py`의 `repeated`) | 20 (235 round) | 14 (185 round) |
| implement run 과금 토큰 (예산 2,000,000) | p50 42,804 · p90 206,068 · p99 929,651. 1/3 이상은 377개 중 9개, 2/3 이상은 2개 | 1/3 이상 5개, 2/3 이상 0개 |
| 점검 비용 (과금) | 7.21M = implement 과금의 **19.9%**. 점검당 중앙값 25,670 | 5.52M = 23.5% |
| implementer 대기 | 합 3,505 s, 중앙값 12 s, p90 20 s | 합 2,817 s |
| round 1 review (attempt·round당 마지막) | 78개 중 changes_requested 18 (23.1%), findings 31 (0.40/review) | 58개 중 11 (19.0%), 12 (0.21) |

- **T-168.** `p2-goal-branch/goal-branch`는 1916~1985에 점검 15번을 받았다 (`first_write` 14, `budget_33` 1 = run 1916이며 그때 쓴 줄 0). nudge는 1929·1933이었고 다음 run 2003까지 더하면 16번이다. 사용자 수치와 같다.
- **nudge 17개를 읽고 나눈 결과.** (i) 쓴 코드가 Task 문장과 어긋남 8개 (1501, 1929, 1933, 2021, 2079, 2217, 2724, 3023). (ii) 충돌 해소에서 한쪽 의도를 잃음 3개 (1628, 1677, 2859). (iii) touches·허용 경로 밖 변경 3개 (2266, 2948, 3412). (iv) Goal이 금한 전체 패키지 테스트 실행 2개 (2362, 2657). (v) spec 항목 누락 1개 (1908). 모두 파일·줄·spec 문장을 가리킨다. (iv)만 run 중간에 의미가 있고, 나머지 15개는 submit 직전에 보아도 같은 지적이다.
- **점검이 놓친 것.** 점검이 `ok`였던 round의 review findings는 74개였다 (≥1916은 48개). round 1 findings를 읽어 보면 대부분 취소·재시작·오류 삼킴·경계 입력 같은 정확성 결함이다 (예: 3385 "취소된 context로 실패 note 기록", 2793 "C0 제어문자 URL 스킴", 2100 "재기동 뒤 curate run이 running으로 남음"). 이것은 네 질문(전제·범위·반례 반복·완료 기준 변질)의 대상이 아니라 reviewer의 일이다.
- **finding 파일이 언제 쓰였나 (파일 단위).** round 1에서 finding 파일을 이 run이 점검 뒤에 처음 쓴 경우 17, 점검 전 10, 이 run이 쓰지 않음 8이다 (≥1489). ≥1916만 보면 3 / 7 / 4다. "후반에 쓰였다"는 전체 기간에서는 맞고 최근 표본에서는 갈린다. 파일 단위라서 줄 단위의 시점은 모른다.
- **nudge의 효과.** nudge가 있었던 round 17개 중 review된 8개에서 changes_requested는 3개였다. nudge가 없던 round는 135개 중 41개였다. 표본이 작아 차이를 말할 수 없다. 켜기 전(<1489)의 round 1 changes_requested는 101개 중 26개(25.7%)였고, 켠 뒤는 23.1%다. 그 사이 gate·리뷰 프로토콜도 바뀌었으므로 인과를 단정하지 않는다.

**해석.** (1) `first_write`는 거의 모든 점검을 차지하고, 작성 줄의 15%만 쓴 시점에 연다. 방향을 볼 재료가 아직 적다. (2) 예산 시점은 예산 2,000,000 대비 run이 작아서 사실상 열리지 않는다 (1/3을 넘긴 run은 377개 중 9개). (3) nudge는 드물고(6.6%) 거의 다 받아들여졌다. 지적 대부분(15/17)은 diff가 다 있는 submit 직전에도 같은 내용이다. (4) 점검 비용이 implement 과금의 약 20%로 작지 않다. 점검 횟수를 늘리는 설계는 이 비용을 함께 본다.

## 1. 점검 시점 (고정 규칙, `core/agent`)

§17.28-2의 세 조건을 아래 둘로 바꾼다. 모두 implement run에서만 판정하고, `Spec.Watch`가 nil이면 지금처럼 아무것도 하지 않는다.

1. **`written_200`.** 이 run의 **작성 줄 수**가 200 이상이 된 뒤 처음 오는 반복 머리에서 판정한다 (지금 `first_write`와 같은 자리: `budget` 검사 다음, compaction 전).
   - 작성 줄 수는 실행된 쓰기의 합이다. `write_file`은 `content`의 줄 수(`strings.Count(s, "\n")+1`), `edit_file`은 `new`의 줄 수, `delete_file`은 1이다. 거부됐거나 결과가 `tool_error:`인 호출은 세지 않는다 (지금 `written` 판정과 같다).
   - 상수 `watchLines = 200`은 측정값이다. round 1 implement run 147개의 작성 줄 중앙값이 203이다. 이 문턱을 넘는 run은 쓰기가 있는 run 255개 중 85개이고, 넘는 시점은 그 run tool 호출의 중앙값 49% 지점이다.
2. **`submit`.** implementer가 `submit`을 부를 때 아래 둘 중 하나가 참이면 **submit을 받아들이기 전에** 판정한다. 이것이 capture 직전 점검이다.
   - 이 run에서 실행된 쓰기가 하나라도 있다 (loop 상태 값이라 compaction이 대화를 접어도 남는다).
   - 또는 이어 간 run(`Spec.Continued`)이고 worktree에 base 대비 변경이 있다. 판정은 `checkpointChangedFiles`(`core/agent/checkpoint_fields.go:16`)가 빈 목록이 아닌지로 한다. git 읽기가 실패하면 점검한다 (점검 자체가 fail-open이다). 쓰기 뒤 compaction을 거쳐 재시작한 run이 더 쓰지 않고 submit해도, 이 규칙으로 점검을 잃지 않는다. fix round의 새 run은 `Continued`가 거짓이라(`core/engine/attempt.go:167-169`가 `continuedFrom`을 0으로 돌린다) 앞 round의 쓰기로 점검하지 않는다.
   - 장치는 지금의 "종료 tool 앞 미결 점검"(`acceptTerminal`)을 그대로 쓴다. `ok`이거나 점검이 실패하면 submit을 받아들인다. `nudge`면 `tool_error: direction check pending; …`와 `# Direction check`를 붙이고 다음 요청으로 간다. 그 run에서 `submit` 시점은 소진됐으므로 다시 온 submit은 바로 받아들인다.
   - `ask_user`는 점검하지 않는다. 후보가 아니고, Maestro·운영자가 받는다.
3. 같은 순간 둘이 다 참이면 점검은 한 번이고 trigger는 `written_200,submit`이다. 쉼표로 잇는 규칙은 지금과 같다. **run당 최대 2회**다.
4. **셈은 run 단위다 (지금과 같다).** 작성 줄 수와 소진 표시는 그 run 안에서만 센다. `Spec.Prior`의 호출은 세지 않는다. `Prior`는 fix round의 새 run에도 앞 round 대화로 들어오므로(`core/engine/stages.go:118`) 복원한 쓰기를 세면 새 round의 점검을 막는다. 같은 round 안에서 끊겼다 이어 간 run은 다시 셀 수 있다. 끊긴 뒤 다시 200줄을 쓰면 `written_200`이 다시 오고, `submit` nudge 직후 끊기면 이어 간 run의 submit이 다시 점검된다. 이 반복은 받아들이고 측정에만 남긴다 (`measure.py`의 trigger별 `repeated`).
   - 근거: 지금 규칙(첫 쓰기마다 점검)에서도 같은 round 반복은 20번/257번이었다. 새 규칙을 같은 기록에 적용하면 5번/329번이다. 반복을 막으려면 앞 run의 watch note를 읽어 소진 여부를 넘기는 engine→agent 경로가 필요하다. 그 경로가 반복 5번보다 크다.
5. **예산 시점(`budget_33`·`budget_66`)은 없앤다.** 0절대로 사실상 열리지 않는다. 오래 헤매는 run은 §7.6 무진전 판정이 맡는다.

**같은 기록에 새 규칙을 적용하면** (`sim2.py`, implement run 380개, ≥1489): `written_200` 85번, `submit` 244번(그중 이어 간 run의 worktree 규칙으로 든 것 포함), 합친 `written_200,submit` 0번, 합 **329번**이다. 지금은 257번이므로 **+28%**다. 200줄 점검 뒤 더 쓰지 않고 submit해도 submit 점검은 따로 온다. 같은 round 반복은 5번이다. 시뮬레이션의 worktree 변경 여부는 "같은 attempt의 앞 run이 쓴 적 있음"으로 근사했다. submit 점검은 diff 전체(최대 64 KiB)를 받으므로 점검당 비용도 오를 것이다. 이 값은 재지 않았다. submit 하나만 두면 244번(−5%)이다.

**engine (`core/engine/watch.go`).** `watchPacket`의 `Check %d of at most 3 per run.`을 `2`로 바꾼다. `# Task`에 `Allowed: %q`(`a.task.Allowed`) 한 줄을 더한다. reviewer packet에 있는 허용 경로를 babysitter도 보게 한다. 3/17 nudge가 touches를 근거로 했고, 2절의 경계가 이것을 쓴다. 그 밖의 engine 동작(예약 Goal, backoff, 10분 상한, fail-open)은 바뀌지 않는다.

## 2. reviewer와의 경계 (`roles/babysitter/agent.md`)

계약의 Trigger 문단을 바꾸고 경계 문단 하나를 더한다. 16,000자 안이며 지금 8,363자다.

- **Trigger 문단 (바꿈).** "written_200 means this run has written at least 200 lines; the Changes section now holds substantial work. submit means the implementer called submit: Changes is the complete candidate before capture, gate and review. Both may be combined. There are at most two checks per run."
- **경계 문단 (새로).** "Reviewer examines the whole candidate after the gate, with the gate result you do not have. Do not perform that review. At submit, ask the four questions of the complete diff and also check three things. (1) Every completion-condition test the Task names exists in the diff or the repository. (2) No change lies outside Touches and Allowed without a reason the Task or DESIGN §3.5 gives. (3) A conflict resolution keeps the intent of both sides. Do not search for general defects the Task does not name, such as error paths, cancellation or edge inputs; that is the reviewer's work. A concrete defect you happen to observe that contradicts a sentence of the Task is evidence for question 1 and may be nudged."
- 근거: 0절의 nudge 17개 중 (i)·(ii)·(iii)·(v) 15개가 이 범위 안에 있다. 놓친 round 1 findings는 대부분 이 범위 밖(일반 정확성)이며 reviewer의 몫으로 둔다. implementer 계약(`roles/implementer/agent.md` 15-17행)은 바꾸지 않는다. submit 거절은 이미 `tool_error`로 설명된다.

## 3. Jev 거름망은 쓰지 않는다

§17.35 결정 5가 미룬 "좁은 Jev 판정으로 점검 run을 열지 정하기"는 채택하지 않는다.
- 엔진 결정은 측정한 고정 규칙으로 한다는 사용자 원칙이 있다. 점검을 열지 말지는 엔진 결정이다.
- 판정 대상인 nudge가 17개뿐이라 거름망의 놓침(열지 않은 점검에서 나왔을 nudge)을 잴 수 없다.
- 점검 수를 줄이는 일은 1절의 고정 시점이 맡는다. 비용이 문제라면 시점 하나(예: `written_200`)를 끄는 쪽이 더 단순하다.

## 4. 효과 지표와 측정

측정 스크립트는 이 초안의 작업 폴더에 있는 `measure.py`다. 새 trigger에 맞게 이미 고쳤고, Task가 아니라 운영 세션의 일이다.
- **trigger별 집계.** 쉼표로 이은 trigger(`written_200,submit`)는 각 성분의 분모와 분자(nudge)에 한 번씩 센다.
- **반복.** 같은 attempt·round에서 같은 성분이 두 번 이상 온 것만 `repeated`로 센다. `written_200` 뒤 `submit`은 의도한 두 점검이라 반복이 아니다.
- **검증.** `python -I measure.py --selftest`가 메모리 DB 표본(의도한 두 점검, 이어 간 run의 submit 반복, 합친 trigger, nudge 수용, round 1 review)으로 trigger별 점검 수·nudge·반복·비용·review 수를 단언한다.
- **운영.** 운영 세션이 스크립트를 `.theora/evidence/babysitter-check/`로 옮긴다. 착륙 뒤 첫 watch run id부터 첫 100 점검을 잰다 (지금 속도로 약 하루). 결과를 §17.28-6에 적는다.

| 지표 | 기준값 (≥1489 / ≥1916) | 기대 |
| --- | --- | --- |
| 점검당 nudge 비율 (trigger별) | 6.6% / 6.5% | `submit` 점검이 기준 이상이다. `written_200`은 따로 본다 |
| 점검 때까지 쓴 줄 비율 중앙값 | 30% (round 1 약 18%) / 38% | `written_200`은 정의상 200줄 이상, `submit`은 100% |
| 같은 round 같은 trigger 반복 (`repeated`) | 20 / 14 | 받아들인다. 수백 점검당 한 자리 수(시뮬레이션 5/329) |
| nudge 뒤 가리킨 파일을 다룸 | 15/15 / 11/11 | 유지 |
| round 1 review changes_requested · findings/review | 23.1%, 0.40 / 19.0%, 0.21 | 낮아지는지 본다. 표본이 작고 다른 변경이 섞이므로 목표 수치는 두지 않는다 |
| 점검 비용 / implement 과금, 대기 합 | 19.9%, 3,505 s / 23.5%, 2,817 s | 점검 수 +28%와 점검당 비용 상승만큼 오른다. 수치로 보고한다 |

**판단.** 100 점검 뒤 `written_200` nudge가 0이면 그 시점을 없애자고 제안한다. `submit` nudge가 3% 미만이고 round 1 changes_requested가 기준보다 낮지 않으면 submit 점검을 없애자고 제안한다. 둘 다 사용자에게 수치와 함께 묻는다. 문턱 200도 같은 측정의 "넘는 run 수·넘는 시점"으로 다시 본다.

## 5. DESIGN에 쓰는 것

- **§17.28 (`docs/core/design/17-28-babysitter.md`).**
  - 배경의 "세 번 이하"를 "두 번 이하"로 고친다.
  - 사용자 결정 (1)에 "(2026-10-12 개정: 17.28-6)"을 붙인다.
  - 17.28-2의 시점 목록을 1절 규칙으로 바꾼다 (`written_200`·`submit`, 이어 간 run의 submit 판정, run 단위 셈과 받아들이는 반복, 예산 시점 없음, run당 최대 2회). "종료 tool 앞의 미결 점검"은 `submit`에만 두고 `ask_user`는 뺀다.
  - 17.28-3 재기동 문단(43행)의 "복원한 run은 자기 run의 trigger를 다시 센다"에 "`submit`은 worktree 변경으로도 열린다. 같은 round 반복은 받아들이고 17.28-6의 측정에 남긴다"를 더한다.
  - 17.28-3 packet의 "최대 3회"를 2로 고치고 `Allowed`를 더한다.
  - 17.28-1 계약 요약에 경계 문단(2절) 한 줄을 더한다.
  - 새 소절 **17.28-6 측정과 시점 개정 (2026-10-12)**: 0절 표와 nudge 분류의 요지, 1절 규칙의 근거(203줄, 85/255, 329 대 257, 반복 5), 3절 결정, 4절 지표와 측정 방법을 쓴다. 17.28-4의 측정 문단 끝에 "결과는 17.28-6"을 단다.
- **§7.2 (`docs/core/design/07-agent.md` 34행).** `submit/ask_user → 미결 방향 점검`을 `submit → 방향 점검(§17.28-2)`으로 고친다.
- **§17.35 결정 5 (`docs/core/design/17-35-lessons.md` 21행).** "babysitter 앞단 거름망은 §17.28-4 운영 측정 뒤 따로 설계한다"를 "babysitter 앞단 거름망은 §17.28-6에서 채택하지 않았다 (고정 시점)"로 고친다.
- §3.1 상한: `core/agent`는 예산 조건을 지우고 줄 셈을 더하므로 순증이 작다 (약 +15줄). 막히면 `theora.budget.json`을 측정값으로 올린다.

## 6. 하지 않는 것

- Jev나 다른 모델의 호출마다 판정으로 점검을 열지 정하지 않는다 (3절).
- 점검 모델·역할·권한(`ok`/`nudge`)·fail-open·backoff·예약 Goal은 바꾸지 않는다.
- 문턱 200과 시점 둘을 설정 값으로 만들지 않는다. 상수이며 4절의 측정으로 고친다.
- 줄 단위로 finding과 점검 시점을 맞대는 측정은 하지 않는다. 파일 단위로 충분하다.
- 점검 비용 자체를 줄이는 일(trace·diff 64 KiB 상한 조정, 캐시)은 4절 측정 뒤 따로 본다.
- 점검 결과를 콘솔에 따로 보이지 않는다. 지금처럼 note와 다음 `model_request`로만 보인다.

## 7. Task (Goal babysitter-check)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`watch-triggers` — 방향 점검을 200줄 뒤와 submit 직전에 하기** (약 300줄, 대부분 테스트) — 1·2·5절.
   - 완료 조건 테스트 (core/agent):
     - `TestWatchTriggersOnWrittenLinesAndSubmit`가 `TestWatchTriggersOnFirstWriteAndBudgetThirds`를 대체한다. scripted provider로 다음을 확인한다. 1줄 `edit_file` 뒤에는 점검이 없다. 누적 200줄이 되는 `write_file` 뒤 다음 요청 전에 `written_200` 점검이 한 번 있고 그 뒤로는 없다. 거부된 쓰기와 `tool_error` 쓰기는 세지 않는다. `submit`은 받아들이기 전에 `submit` 점검을 받는다. `nudge`면 submit 출력이 `directionPending`이고 마지막 item이 `# Direction check`이며 다음 submit은 점검 없이 받아들여진다. `ok`면 그대로 받아들여진다. 한 응답에서 200줄을 넘기며 submit하면 점검은 한 번이고 trigger는 `written_200,submit`이다. 쓰기 없이 submit하면 점검이 없다. `ask_user`에는 점검이 없다. `MaxTotalTokens`를 작게 둬도 예산 점검이 없다. reviewer·maestro·briefer와 `Watch` nil에서는 호출이 없다.
     - `TestWatchSubmitAcrossRoundsAndContinuation`: (a) 새 fix round(`Continued` 거짓)는 `Prior`에 앞 round의 250줄 쓰기가 있어도 작성 줄을 0부터 센다. 이 run에서 200줄을 쓰면 `written_200`이 오고, 쓰지 않고 submit하면 점검이 없다. (b) 이어 간 run(`Continued` 참)에서 worktree에 base 대비 변경이 있으면, 이 run이 쓰지 않고 submit해도 `submit` 점검이 한 번 있다. 변경이 없으면 점검이 없다. (c) 쓰기 → compaction(checkpoint가 쓰기 호출을 접음) → 이어 간 run → 쓰기 없는 submit에서도 `submit` 점검이 한 번 있다. (d) 같은 round 둘째 run의 재시작: 첫 run이 200줄을 쓰고 `written_200`을 받은 뒤 끊기고, 이어 간 run이 20줄만 쓰고 submit하면 `written_200`은 없고 `submit`만 온다. (e) `submit` nudge 직후 끊긴 뒤 이어 간 run이 다시 submit하면 `submit` 점검이 한 번 더 온다 (받아들인 반복, 1절 4항).
     - 바뀐 trigger에 맞춰 고친 `watch_edges_test.go`의 예산 관련 테스트가 통과한다.
     - `packet_test`의 babysitter 계약 문자열에 `written_200`·`submit`이 있다.
   - 완료 조건 테스트 (core/engine): `TestE2EWatchRunDuringImplement`. packet에 `submit`·`Check 1 of at most 2`·`Allowed:`가 있다. `nudge`면 첫 submit이 거절되고 두 번째 submit에서 `# Direction check`를 본 뒤 병합까지 간다.
   - 변경 허용 경로 (카드 `allowed`와 같은 목록, 접두사): `core/agent/watch.go`, `core/agent/watch_test.go`, `core/agent/watch_edges_test.go`, `core/agent/watch_trace_test.go`, `core/agent/loop.go`, `core/agent/packet_test.go`, `core/engine/watch.go`, `core/engine/watch_test.go`, `roles/babysitter/agent.md`, `docs/core/design/17-28-babysitter.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-35-lessons.md`, `theora.budget.json`. 새 core/agent 테스트는 `core/agent/watch_test.go`에 둔다.
   - touches: `core/agent/watch.go`, `core/agent/loop.go`, `core/engine/watch.go`, `roles/babysitter/agent.md`, `docs/core/design/17-28-babysitter.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-35-lessons.md`.
   - deps: `run-control/control-default`, `fake-git-tests/fake-convert`. `run-control/control-default`는 Goal `run-control`의 마지막 Task다. 사용자 결정(2026-10-12)으로 이 Goal은 run-control 뒤에 한다. `core/engine/watch_test.go`의 fixture를 `fake-git-tests`의 `fake-fixture`·`fake-convert`가 바꾸므로 그 뒤에 고친다. watch 테스트는 worktree의 실제 git diff를 쓰므로 `newGitFixture` 쪽에 남는다 (fake-git-tests 4-2 (ii)).
   - brief — 왜: 점검 257번 중 255번이 첫 쓰기에서 열려 작성 줄의 15%만 본다. 예산 시점은 예산 2M 대비 run이 작아 열리지 않는다. 무엇을: 시점을 "이 run에서 200줄을 쓴 뒤"와 "submit을 받아들이기 직전" 둘(run당 최대 2회)로 바꾸고, 계약에 reviewer와의 경계를 적고, packet에 허용 경로를 보인다. 어떻게: agent의 쓰기 표시를 이 run의 작성 줄 수로 바꾼다. 지금의 종료 tool 앞 점검 장치를 `submit` 시점으로 쓰고, 이어 간 run은 worktree 변경으로도 submit 점검을 연다. 같은 round 반복은 받아들인다. 예산 조건을 지운다. engine packet은 두 줄을 고친다.

이 Goal은 Goal `run-control`의 마지막 Task(`run-control/control-default`, 사용자 결정 2026-10-12)와 `fake-git-tests/fake-convert`(Goal fake-git-tests)에 의존한다. Jev의 다른 쓰임은 Goal `jev-usage`가 맡는다.
