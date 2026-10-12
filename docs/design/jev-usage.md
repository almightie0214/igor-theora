# 관련 파일은 Task가 짚은 파일로, Jev는 필요할 때만 (jev-usage)

운영 기록으로 잰 결과 Jev의 몫은 "Task 글이 이름 붙인 파일이 많을 때 순서 정하기"와 "아무 파일도 이름 붙이지 않았을 때 채우기"뿐이므로, 관련 파일 고르기를 이름 붙은 파일 우선으로 바꾸고 쓰지 않는 Jev `choice` 경로를 지운다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-12, 운영 DB 읽기 전용 사본)

**사용자 요청 (2026-10-12).** "jev 활용 개선도 넣어줘." 같은 말의 "지금 jev 판단 트리거가 영 별로"는 babysitter 트리거이며 Goal `babysitter-check`가 맡는다 (이 Goal 밖).

**지금 Jev를 부르는 곳 (코드 확인).** 하나뿐이다.
- 관련 파일 고르기 (§17.35-2): `core/engine/relevant.go:32` `selectRelevant` — Jev가 꺼져 있으면 섹션 자체가 없다(34행 `!e.judgeReady()`). `rankRelevant`(70행)가 테스트 아닌 코드 파일 후보 전부에 noul 하나씩을 묻고(40문항씩, 4개 동시), 점수 = noul + `pathBonus`(137행: 전체 경로 2, 파일 이름 1, 디렉터리 0.5)로 상위 10개(130행)를 고른다. 사용 판별 note는 `relevant_used.go:83` `recordRelevantUsed`(capture round 1).
- **Task별 교훈 유형 고르기(유형 조건 noul)는 만들어진 적이 없다.** §17.35 결정 1이 "전부 넣는다"로 정했고, 지금은 [p2-goal-branch 7절](p2-goal-branch.md)대로 `digest.md` 전체 + `touches` 경로가 맞는 쌍(`core/engine/lessons.go:141` `selectLessons`)이다. Jev가 없다.
- **curator의 finding 분류(Jev `choice`)는 p2-goal-branch 7-2로 이미 빠졌다.** curator는 슬롯 밖 digest run이며(`core/engine/curator.go:31`) Jev를 부르지 않는다 (`curator_judge_test.go:28`이 "curator must not classify with Jev"를 검사한다). 그런데 클라이언트 `codex.Judge.Choice`(`core/codex/judge.go:111-160`), `liveJudge.Choice`(`cmd/theora/judge.go:84`), engine `Judge` interface의 `Choice`(`core/engine/relevant.go:18`)와 그 테스트가 부르는 곳 없이 남아 있다.

**측정** (스크립트와 출력: `.theora/tmp/design-batch-20261012/jev-usage/` — `measure.py`·`pathonly.py`·`variants.py`·`jevonly.py`·`proposed.py`·`curator_agree.py`·`review_files.py`·`lessons_given.py`·`section_size.py`와 각 `.log`). 기간은 첫 `judge_usage` 행 2026-10-10 05:56Z부터 사본 시점 2026-10-12 07:04Z까지. "고친 파일"(정답)은 그 attempt의 round 1 implement가 성공한 `edit_file`·`write_file`로 다룬 후보 파일이다 (`relevant_files_used`의 `edited` ∪ `missed`, 123 attempt, 361개, attempt당 2.9).

| 항목 | 값 |
| --- | --- |
| `judge_usage` | relevant_files 125행·요청 763·입력 669만 토큰·**$0.281**, curator 14행(10-10~10-11, 옛 curator Goal)·$0.003. 하루 $0.06–0.21. 오류 행 0 |
| fail-open | Jev가 켜진 뒤 prepare 146개 중 섹션 124, 오류·60초 초과·`skipped` 0, note 없음 22(옛 `theora-lessons-*` curator Task). 401·월 상한 0 |
| 판정 시간 (prepare를 기다리게 함) | 중앙값 **8.2 s**, p90 37.7 s, 최대 56.5 s (상한 60 s). 후보 중앙값 236개 → 요청 6개 |
| 섹션 크기 | 중앙값 5,778자, 최대 8,363자 |
| 정밀도 (넣은 10개 중 고친 것) | **22.2%** (attempt당 2.2개). 읽거나 고친 것 36.9%. 고친 것이 하나도 없는 attempt 53/123 |
| recall (고친 후보 중 10개 안) | **75.6%** (오프라인 2026-10-10의 0.918보다 낮다). 순위별 고친 비율 1위 50% → 5위 15% → 10위 6% |
| 점수 구간별 고친 비율 | 경로 가산 ≥1(Task 글이 이름 붙인 파일) 564개 중 **47.9%**, 가산 <1(Jev만으로 들어간 파일) 666개 중 **0.5%**(3개) |

**Jev가 무엇을 더했나** (같은 123 attempt에 규칙만 바꿔 다시 셈, `variants.py`). "이름 붙은 파일" = Goal·Task spec에 전체 경로나 파일 이름이 있는 후보(`pathBonus` ≥ 1).

| 규칙 | recall | attempt당 항목 | 정밀도 |
| --- | --- | --- | --- |
| 지금 (Jev noul + 경로 가산, 상위 10) | 75.6% | 10.0 | 22.2% |
| 이름 붙은 파일 전부 (Jev 없음) | 82.0% | 5.5 | 43.4% |
| 이름 붙은 파일, 가산·경로 순 상위 10 (Jev 없음) | 65.4% | 4.1 | 46.9% |
| 이름 붙은 파일, 가산·경로 순 상위 20 (Jev 없음) | 77.3% | 5.2 | 44.0% |
| 지금에서 Jev만으로 들어간 항목을 뺌 | 74.8% | 4.6 | 47.9% |

- 이름 붙은 파일 수별 attempt: 0개 43, 1–3개 26, 4–10개 30, 11–20개 19, 20개 초과 5.
- **이름 붙은 파일이 10개를 넘는 24 attempt**(평균 17.5개, 고친 파일 197)에서 상위 10이 맞힌 수: Jev 순서 135, 가산·경로 순 105, 전부 넣으면 165. Jev의 실제 기여는 **여기, 많은 이름 중 순서 정하기**다.
- **Jev만으로 채운 항목**(지금의 spec 글로 다시 센 이름 붙지 않은 파일. 위 표는 기록된 점수 기준) 736개 중 고친 것 9개(1.2%), 읽은 것 107개. 이름 붙지 않았는데 고친 파일 65개 중 Jev가 10개 안에 넣은 것은 9개(14%).
- **이름 붙은 파일이 0개인 43 attempt** 중 41개는 코드 파일을 하나도 고치지 않았다 (문서·설계 Task). 나머지 2개(`fix-559-1/fix`, `p2-goal-branch/land-console`)의 고친 파일 9개 중 Jev가 5개를 넣었다 (noul 0.47–0.94). Task 글이 경로를 쓰지 않는 다른 프로젝트·사람이 쓴 Goal에서는 Jev가 유일한 신호다 (2026-10-10 오프라인: 경로 언급 0.723 vs Jev 0.918@10).
- 왜 오프라인보다 Jev의 몫이 작은가: 지금 Task 글은 설계 세션이 쓰며 Task 단락에 `touches`·변경 허용 경로·고칠 함수의 파일을 적는다. 이름 붙은 파일이 정답의 82%를 덮는다.

**도입 전후 탐색** (`measure.py` D. round 1 첫 implement run, 첫 쓰기 전).

| 구간 | 모델 | run | 첫 쓰기 전 호출 중앙값 / p90 | 그중 읽기 중앙값 | 첫 쓰기 전 과금 비율 | run당 과금 중앙값 |
| --- | --- | --- | --- | --- | --- | --- |
| 도입 전 | gpt-6.1-sol | 13 | 28 / 38 | 28 | 48.8% | 118,048 |
| 섹션 있음 | gpt-6.1-sol | 81 | 22 / 44 | 19 | 39.4% | 85,174 |

줄었지만 같은 날 교훈 주입(§17.35-1)·tool 묶음 호출(§17.36)·설계 문서형 Task spec이 함께 들어왔고 도입 전 표본이 13개라 관련 파일 섹션의 몫으로 떼어 낼 수 없다. 섹션이 없는 대조군(Jev 꺼짐)은 이 기간에 없었다.

**curator 분류 정확도** (`curator_agree.py`, 옛 curator Goal 10개): Jev 후보 유형과 curator가 확정한 유형이 37개 중 31개(84%), 확률 0.7 이상은 28개 중 26개(93%) 일치. 오프라인(85%·95%)과 같다. 그러나 이 쓰임은 이미 없어졌다.

**새 자리 후보의 근거.**
- 리뷰 packet의 관련 파일 (`review_files.py`): Jev 도입 뒤 review finding 57개 중 55개가 후보 diff 안의 파일이고, 밖의 2개는 Jev 목록에도 없었다. reviewer가 diff 밖 파일을 놓쳐 생긴 지적의 근거가 없다.
- 실패 재시도 때 다시 고르기: 새 attempt는 이미 새 prepare에서 관련 파일과 교훈을 다시 고른다 (`selectRelevant`의 `a.round != 1 || a.conversation != nil`). 이어 가는 대화는 앞 대화에 이미 있다. 더할 것이 없다.
- 교훈 쌍 고르기 (p2-goal-branch 7-5): 쌍 38개, `touches`로 고른 쌍이 0개인 attempt 69/97, 쌍 상한 8,000자에 닿은 attempt 없음(교훈 본문 최대 19,534자 = digest 11,812 + 쌍 7,722). 고를 것이 아직 적고, 오프라인에서 Task spec으로 finding 카드를 직접 고르는 것은 약했다 (recall@5 0.34).

## 1. 관련 파일 고르기 규칙 (§17.35-2를 고친다)

**이름 붙은 파일**은 후보(지금 규칙 그대로: 확장자·테스트·vendor 등 제외) 중 `pathBonus`(Goal spec + Task spec)가 1 이상인 파일이다. 고르기는 다음 셋 중 하나다.

1. **이름 붙은 파일이 1–20개**: 그 파일 전부를 가산 내림차순·경로 오름차순으로 넣는다. **Jev를 부르지 않는다.**
2. **20개를 넘으면**: 이름 붙은 파일에만 지금과 같은 noul 질문을 보내고, 점수 = noul + 가산의 내림차순(같으면 경로 오름차순)으로 **상위 20개**를 넣는다.
3. **0개면**: 지금 규칙 그대로 후보 전부에 noul을 묻고 점수 상위 10개를 넣는다 (Jev가 유일한 신호인 경우).

- 측정 근거(`proposed.py`, 2의 Jev 순서는 기록된 상위 10을 앞에 두는 근사): recall **75.6% → 78.9%**, 항목은 이름 붙은 파일이 있는 attempt에서 10 → 평균 8.0, Jev 호출은 모든 attempt → 39%(1이 61%). 상한 10은 75.3%, 15는 76.5%, 30은 82.3%였다. 20은 섹션을 지금 최대 크기의 두 배 안(항목당 약 580자)에 두는 값이다.
- **Jev가 꺼졌거나 실패할 때 (fail-open).** 1은 Jev가 필요 없으므로 Jev가 꺼져 있어도 섹션을 만든다 (외부 전송 없음, `judge_usage` 행 없음). 2에서 Jev가 꺼져 있거나 오류·60초 초과·월 상한·401이면 가산·경로 순 상위 20개로 간다. 3에서는 지금처럼 섹션 없이 간다. 오류 WARN과 note `error`는 지금 규칙 그대로 남기되, 2의 fallback은 note에 `paths`도 함께 적는다.
- **600개 상한**은 Jev에 보내는 질문 수에만 적용한다: 3에서 후보가 600개를 넘으면 지금처럼 `skipped: "too_many"`. 1·2는 후보 수와 무관하다 (2에서 이름 붙은 파일이 600개를 넘으면 Jev 없이 가산·경로 순). 후보 0개는 `skipped: "none"` 그대로.
- **packet 머리줄**은 그대로 둔다 ("Candidates ranked by a classifier from the Task text. …"). 1의 경우도 "Task 글에서 고른 후보이며 저장소가 정답"이라는 뜻이 같다.
- **기록.** prepare note `relevant_files`에 `"named": <이름 붙은 파일 수>`를 더한다. 1의 `scores`는 가산 값, `requests`·`input_tokens`는 0이다. 다음 측정이 세 경우를 나눠 보는 데 쓴다. `relevant_files_used`는 그대로다.
- **§13.** Jev에 보내는 것은 같다(Task spec 첫 6,000 rune, 후보의 경로·선언 머리). 2에서는 이름 붙은 파일만 보내므로 줄어든다. `13-security.md` 9행에 "Task가 이름 붙인 파일이 1–20개면 보내지 않는다"를 더한다.

**DESIGN.** 새 규칙과 어긋나는 문장을 모두 고친다. `docs/core/design/17-35-lessons.md`: 사용자 결정 3(19행, "꺼져 있거나 … 실패하면 그 섹션 없이 진행" → 이름 붙은 파일 1–20개면 Jev 없이 섹션을 만들고, 2는 가산·경로 순 fallback, 3만 섹션 없이 진행), 17.35-2 "언제"(Jev가 꺼져 있어도 1은 만든다), "후보"(39행, 0개·600개 초과 생략 → 600개 상한은 Jev 질문 수에만, 위 규칙), "점수와 고르기"(위 1–3), "기록"(`named`), "사용 판별"(45행, "넣은 10개" → "넣은 파일"), "실패"(위 fail-open). `docs/core/design/17-44-judge-switch.md` 9행의 "활성이 아니면 … 관련 파일 섹션 없음(17.35-2) … 관련 파일 note는 없다" → "Jev가 필요한 경우(17.35-2의 2·3)만 판정 없이 간다: 2는 가산·경로 순, 3은 섹션 없음. 이름 붙은 파일 1–20개의 섹션과 note는 Jev와 무관하게 남는다". 그리고 17.35-5 끝에 0절의 측정 요약(표 둘과 결론 한 문단, 스크립트 위치)을 "결과 (2026-10-12)"로 적는다. 결정 5 "attempt 실패 예측에는 Jev를 쓰지 않는다" 등은 그대로다.

## 2. 쓰지 않는 Jev `choice` 경로를 지운다

- `core/codex/judge.go`의 `JudgeChoice`·`Choice`와 `core/codex/judge_choice_test.go`, `cmd/theora/judge.go`의 `liveJudge.Choice`, `core/engine/relevant.go`의 `Judge` interface `Choice` 줄, 테스트 fake의 `Choice` 메서드(`relevant_test.go`의 `testJudge`, `curator_judge_test.go`의 `choiceJudge`)를 지운다. `cmd/theora/judge_test.go` `TestRunJudgeFailsOpen`의 keyless `Choice` 단언 두 줄을 지운다 (`Nouls` 단언은 남는다).
- `curator_judge_test.go`의 `TestCuratorSpecShowsCandidateTypes`·`TestCuratorJudgeOffMidBatch`는 `choiceJudge` 대신 `testJudge`를 넣고 "curator가 판정 호출을 하지 않고(`calls == 0`) `judge_usage` 행이 없다"로 단언한다 (curator가 Jev를 쓰지 않는다는 지금 검사를 유지).
- `judge_usage.purpose`의 `'curator'` CHECK 값은 남긴다 (옛 14행이 있고, 표 정의를 바꾸면 migration이 필요하다).
- **DESIGN.** 17.35-3 클라이언트 문단의 `Choice` 문장과 §13 문장의 curator 후보 유형 부분, 17.35-4·17.44의 `Choice`·"curator 후보 유형" 언급 옆에 "(2026-10-12 jev-usage로 제거. 이력)" 한 줄, `05-storage.md` 73행의 "curator 후보 유형은 등록하는 Goal 하나에 한 행" → "curator 행은 2026-10-11까지의 이력이다". `13-security.md` 9행의 curator 전송 문장을 지운다.

## 3. 효과 지표를 어디에 남기나

- **콘솔·`theora usage`에 새 지표를 넣지 않는다.** 근거: (1) 필요한 기록은 이미 prepare note `relevant_files`(1절의 `named` 추가)와 capture note `relevant_files_used`에 있다. (2) 콘솔에서 보려면 events payload를 JSON으로 다시 합해야 하는데, 그것이 model-usage-fast가 지운 느린 형태다. (3) 이 수치가 바꾸는 것은 상수(상한 20·경우 나누기)이며 운영자의 실시간 조치가 아니라 설계 PR이다. Jev 요청 수·비용은 지금 `Jev (TypeSafe)` 행에 이미 있다.
- **다시 재기.** 이 Goal이 병합되고 새 규칙으로 round 1 capture가 50개 쌓이면 운영 세션이 `proposed.py`·`measure.py`를 `.theora/evidence/jev-<날짜>/`로 옮겨 다시 돈다: 세 경우별 recall·항목 수·정밀도, Jev 호출 비율·판정 시간. 1의 recall이 76% 아래로 내려가거나 3의 고친 비율이 계속 0이면 상수를 고치는 설계 PR을 낸다.

## 4. 하지 않는 것

- 리뷰 packet에 관련 파일 넣기 (finding 57개 중 diff 밖 2개, 그것도 목록 밖).
- Jev로 교훈 쌍 고르기·유형 조건 noul로 digest 줄이기 (쌍이 적고 상한에 닿지 않음. 카드 직접 검색이 약함. p2-goal-branch 7-5의 조건이 오면 다시 본다).
- 3(이름 0개)의 noul 문턱 (고친 5개가 0.47–0.94로 표본이 작다), 3을 코드 `touches`가 있는 Task로 좁히기 (해당 9 attempt 중 코드를 고친 것 1개, 근거 없음).
- 판정 질문·요약 문장 바꾸기, 경로 가산 값 바꾸기, 이름 붙지 않은 파일을 import 관계로 더하기 (오프라인에서 효과 없음).
- Jev로 attempt 실패 예측·gate·reviewer 대체 (§17.35 결정 5 그대로), babysitter 트리거 (Goal `babysitter-check`).
- Jev 전체 제거: 3과 2의 순서 정하기에서 측정상 몫이 있고, 다른 프로젝트처럼 경로를 쓰지 않는 Task 글에서는 유일한 신호다.

## 5. Task (Goal jev-usage)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다 (판정은 fake). §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다. `core/engine` 테스트는 지금 `relevant_test.go`의 `relevantFixture`를 쓰며, Goal `fake-git-tests`의 `fake-fixture`·`fake-convert`가 같은 파일을 옮기면 뒤에 병합되는 쪽이 맞춘다 (같은 파일 충돌은 충돌 round가 푼다). 고르기 규칙은 fixture 없는 순수 함수 테스트로 검사한다.

1. **`named-files` — 관련 파일을 이름 붙은 파일부터 고르고 Jev는 순위가 필요할 때만 부른다** (약 150줄) — 1절. 완료 조건 테스트: `TestRelevantPickNamed`(순수 함수, fixture 없음: 이름 붙은 파일 3개 → 그 3개가 가산 내림차순·경로 오름차순이고 판정 필요 없음, 21개 → 그 21개만 판정 대상이고 상한 20, 0개 → 후보 전부가 판정 대상이고 상한 10, 0개이고 후보 601개 → `too_many`), `TestRelevantFilesNamedWithoutJudge`(Jev가 꺼진 fixture에서 Task spec이 파일 둘을 이름 붙이면 섹션에 그 둘이 있고 판정 호출·`judge_usage` 행이 없으며 note `named` 2·`requests` 0), `TestRelevantFilesNamedFallback`(이름 붙은 파일 21개 이상에서 판정 오류 → 가산·경로 순 상위 20개 섹션, note에 `error`와 `paths`, WARN 한 줄), 기존 `TestRelevantFilesPacketSection`은 1의 경우(이름 붙은 f11·f10만, 판정 호출 0)로 기대값을 고치고 같은 테스트 안에 판정 경로 기대값(이름 0개 spec → 지금의 상위 10 순서·점수)을 남긴다, 그 밖의 `TestRelevantFiles*`·`TestJudge*` 통과. 변경 허용 경로: `core/engine/relevant.go`, `core/engine/relevant_test.go`, `core/engine/judge_live_test.go`(기대값만), `docs/core/design/17-35-lessons.md`(사용자 결정 3·17.35-2·17.35-5), `docs/core/design/17-44-judge-switch.md`(9행), `docs/core/design/13-security.md`(9행), `theora.budget.json`. touches: `core/engine/relevant.go`, `docs/core/design/17-35-lessons.md`, `docs/core/design/17-44-judge-switch.md`, `docs/core/design/13-security.md`. deps: `run-control/control-default`.
   brief — 왜: 운영 기록에서 관련 파일 10개 중 실제로 고친 것은 22%이고, 고친 파일의 대부분은 Task 글이 이미 이름 붙인 파일이었다. Jev만으로 넣은 파일은 1%만 고쳤고, 판정은 prepare를 중앙값 8초·p90 38초 기다리게 한다. 무엇을: 이름 붙은 파일이 1–20개면 Jev 없이 그 파일들을, 20개를 넘으면 Jev로 그중 20개를, 0개면 지금처럼 Jev로 10개를 넣는다. Jev가 꺼져도 이름 붙은 파일 섹션은 만든다. 어떻게: `rankRelevant`의 후보·가산 계산 뒤를 세 경우로 나누는 순수 함수(예: `relevantPick(candidates, text) (pool []string, limit int, judge bool)`) 하나와 그 호출부를 고치고, `selectRelevant`의 `judgeReady` 조기 반환을 판정이 필요한 경우로 옮기며, note에 `named`를 더한다.

2. **`drop-choice` — 쓰지 않는 Jev choice 판정 경로를 지운다** (약 −150줄) — 2절. 완료 조건 테스트: `core/codex`·`core/engine`·`cmd/theora`의 Go 파일(테스트 포함)에 `JudgeChoice`·판정 `Choice` 메서드가 없다(구현자가 `git grep -n "JudgeChoice\|) Choice(" -- core cmd`로 확인해 submit에 원문을 적는다), `TestCuratorSpecShowsCandidateTypes`·`TestCuratorJudgeOffMidBatch`가 `testJudge`로 판정 호출 0·행 0을 단언, `TestRunJudgeFailsOpen`·`TestJudgeNoulBatches`·`TestJudgeErrorCarriesKeyRevision` 통과. 변경 허용 경로: `core/codex/judge.go`, `core/codex/judge_choice_test.go`(삭제), `cmd/theora/judge.go`, `cmd/theora/judge_test.go`, `core/engine/relevant.go`(interface 줄만), `core/engine/relevant_test.go`(`testJudge.Choice`만), `core/engine/curator_judge_test.go`, `docs/core/design/17-35-lessons.md`, `docs/core/design/17-44-judge-switch.md`, `docs/core/design/13-security.md`, `docs/core/design/05-storage.md`(73행), `theora.budget.json`. touches: `core/codex/judge.go`, `cmd/theora/judge.go`, `core/engine/relevant.go`, `docs/core/design/17-35-lessons.md`, `docs/core/design/17-44-judge-switch.md`, `docs/core/design/13-security.md`, `docs/core/design/05-storage.md`. deps: `named-files`.
   brief — 왜: curator의 Jev 후보 유형 분류는 p2-goal-branch 7-2로 빠졌는데 클라이언트·interface·테스트가 부르는 곳 없이 남아 읽는 사람과 리뷰를 헷갈리게 한다. 무엇을: `Choice` 판정 경로 전부와 그 테스트를 지우고, curator가 Jev를 쓰지 않는다는 검사는 남긴다. 어떻게: 정의와 fake 메서드를 지우고 컴파일이 가리키는 곳을 고친다. `judge_usage`의 `'curator'` 값과 옛 행은 그대로 둔다.

이 Goal은 Goal `run-control` 뒤에 한다 (사용자 결정 2026-10-12): `named-files`가 `run-control`의 마지막 Task `run-control/control-default`에 cross-goal 의존한다. 같은 파일을 고칠 수 있는 Goal `fake-git-tests`와는 의존을 두지 않고 뒤에 병합되는 쪽이 맞춘다.
