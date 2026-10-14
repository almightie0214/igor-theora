# Jev 파일 선택을 상위 5개로 줄이고 이름 신호 없는 전수 질문을 없앤다 (jev-cleanup)

엔진이 Jev를 부르는 두 곳(관련 파일 선택, lessons 유형 선택)을 2026-10-14의 라벨 측정에 맞춘다. 측정 결과 질문·state를 바꿀 근거는 없었고, 남은 문제는 셋이다: 이름 신호가 없을 때 코드 파일 300개를 전부 묻는 분기가 토큰·시간만 쓴다, 추천 목록이 길다, 40문항 배치가 순차라 느리다. 이 Goal은 그 셋과 문턱 기록만 고친다. 거의 모든 Task에 해당하는 lesson 유형 셋은 When 문장의 문제라 curator 쪽 후속으로 넘긴다 (사용자 결정 2026-10-14: 엔진이 선택률로 우회하는 규칙은 넣지 않는다). 사용자 결정 (2026-10-14): "상위 5개로 자르고 0-named 분기는 없애".

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14).** "지금 jev가 쓰이는 다른곳도 제대로 쓰이고 있는지 확인할 필요가 있겠어." 그리고 "다른곳에서 사용중인 jev에 대한 수정도 별도 goal로 진행하는게 좋겠어."

**감사 (2026-10-14, 코드 읽기).** 호출 지점은 둘이다: `relevant_files`(`core/engine/relevant.go:336`, prepare에서 이름 신호가 0개이거나 20개를 넘을 때)와 `lessons`(`core/engine/lessons.go:165`, 모든 attempt의 prepare). 둘 다 `codex.Judge.Nouls`(`core/codex/judge.go:47`)가 40문항 배치를 순차로 보내고, state는 `buildJudgeInput`(`core/engine/judge_input.go:134`)의 6,000자 Markdown 문자열 하나를 같이 쓴다. TypeSafe 문서 원칙(조건 하나의 noul, 이름 붙인 필드 state, 라벨로 잰 문턱, 영어, 병렬 fan-out)과 견주면 질문이 복합이고 state가 평문이며 문턱이 측정 없이 적혀 있고 배치가 순차다.

**측정 (2026-10-14, `.theora/evidence/jev-cleanup/measure.py`, 운영 DB 읽기 전용).** 감사의 추정을 그대로 믿지 않고 쟀다. lessons는 최근 Task 70개 × 유형 18개 = 1,260쌍을 sol이 같은 기준으로 라벨했고(양성 440), 파일은 attempt 39개 × 후보 약 55개(round 1 implement run의 `read_file`·`edit_file`·`write_file` 호출 인자에 나온 `.go` 파일을 양성으로 최대 15개, 그 밖의 `.go` 파일을 무작위 40개 음성; 호출의 성공 여부는 확인하지 않았다) 다. **실험 조건의 한계**: "지금 질문·state" 변형은 운영 `buildJudgeInput`의 블록별 예산·findings 블록을 재현하지 않고 같은 내용의 문자열을 6,000자에서 잘랐다 (findings는 표본에서 비어 있었다); "원칙대로 고친 것" lessons 변형은 조건 둘로 쪼갠 것이 아니라 질문 문장을 평서문 하나로 다시 쓰고 criteria를 뺀 것이며, 파일 변형만 read/change 둘로 쪼갰다. 이 조건은 평가 문서에도 그대로 적는다.

| 설정 | lessons AUROC | 파일 AUROC | 파일 recall@5 / @10 |
| --- | --- | --- | --- |
| 지금 질문·criteria, 평문 state (운영 블록 예산 미재현) | **0.953** | 0.936 | 0.53 / 0.76 |
| 고친 것 (lessons: 평서문 하나·criteria 없음; 파일: read/change 둘; 필드 객체; 메타 지시 제거) | 0.907 | 0.936 | 0.54 / 0.77 |
| 고친 것 + `work` 영어 번역 (30 Task 부분집합: 0.950 / 0.890 / 0.885) | 0.885 | — | — |

- 질문을 쪼개고 state를 객체로 바꾸면 lessons는 **나빠지고**(한 유형은 sol 4% 대 Jev 90%로 오탐), 파일은 같다. 영어 번역은 효과가 없다. 그러므로 질문·state·언어는 바꾸지 않는다.
- 문턱. lessons 질문 0.7은 precision 0.91 / recall 0.71, 0.6은 0.83 / 0.83이며 Task당 유형 수 중앙값은 0.7에서 5 (sol 라벨은 6). 파일 0.5는 precision 0.98 / recall 0.37, 0.3은 0.93 / 0.52. 지금 값(0.7, 0.5)은 측정 안에서 정당하다.
- 점화율. `explicit_constraint_violation`·`representation_misinterpretation`·`non_discriminating_tests`는 Jev 83~87%, sol 라벨도 91~100%다. 즉 When 문장이 모든 Task에 해당하도록 쓰여 있어 **묻는 의미가 없다**. Jev의 잘못이 아니라 digest의 문장이다.
- 0-named 파일 분기(후보 278~292, 80K 토큰, 7~14 s, prepare의 약 13%)는 최근 두 번 결과가 비어 있었고(최대 p 0.12·0.27), 감사에서 추천 파일 중 실제 편집된 것이 0/100(10 attempt)이었다. 수정 round 27개에서 finding이 지목한 파일은 중앙값 1개인데 실제 고친 파일은 3개라, finding 파일만 주는 것은 모자라지만 긴 목록이 쓸모 있다는 근거도 없다 (recall@5 0.53, @10 0.76). 사용자 결정: 추천은 상위 5개, 0-named 분기는 없앤다.

**관측할 결과.**
1. 이름 신호(finding 파일·touches·spec이 경로로 언급한 파일을 합친 `pick.named`)가 0개인 Task에서는 Jev를 부르지 않고 추천 목록이 비며 note `selection`이 `no_targets`다. 1~20개면 지금처럼 Jev 없이 그대로(최대 20개). 20개를 넘으면 지금처럼 Jev로 순위를 매기되 **상위 5개**만 넣는다 (finding 파일은 먼저 고정하되 5개 안에서).
2. `Judge.Nouls`의 40문항 배치가 4개까지 동시에 간다.
3. 문턱 0.7(lessons)·0.5(파일)과 위 측정 표가 `docs/evaluation/jev-selection.md`에 "측정한 값"으로 적힌다. 질문별 재측정 절차(이 스크립트)가 그 문서에 있다.

**확인 방법.** 4절의 완료 조건. 착륙 뒤 3절.

## 1. 부족한 것

1-0. 이름 신호 0개 분기가 전 파일을 묻고(`relevant.go:84-131`, `:144-147`, `relevantTargets`가 `pick.direct`를 못 만들면 전체 후보) 상위 10개, 20개 초과 분기는 상위 20개를 넣는다 (`relevantPaths`, `:212`). 1-1. 배치가 순차다 (`judge.go:57-68`; 17-35-2는 4 동시). 1-2. 문턱 0.5·0.7이 "측정 안 함" 또는 옛 측정으로 적혀 있다 (jev-selection §3.3, `types.py` 3점 훑기).

## 2. 설계

### 2-0. 파일 선택 (`core/engine/relevant.go`)

`relevantTargets`가 돌려준 `pick.named`(finding 파일 + touches + spec 경로 언급, `relevant.go:175-186`)가 0이면 Jev를 부르지 않고 `note.Selection = "no_targets"`, 추천 목록은 빈 채로 끝낸다 (`pick.direct`가 비어도 spec 언급 파일이 있으면 1~20개 분기다) (packet의 관련 파일 절은 비거나 생략된다, 지금의 `judge_off`와 같은 표시). `pick.pool`이 20개를 넘는 분기는 지금처럼 Jev 점수 + 경로 가산으로 정렬하되 `pick.limit = 5`다. finding 파일은 먼저 고정하고 5개를 넘으면 finding 파일만 5개까지다. 판정 꺼짐·오류의 fallback도 같은 상한 5개(finding 파일 먼저, 그다음 이름 순)다. 1~20개 분기는 바꾸지 않는다 (Jev 없이 목록 그대로, 20개까지). 문턱 0.5 상수와 `too_many`(600 초과) 판정은 코드에 남지만 0-named 분기가 없으므로 닿지 않는 경로는 지운다. note의 `candidates`·`probabilities` 기록은 그대로다.

### 2-1. lessons 선택은 바꾸지 않는다

질문·criteria·문턱 0.7·정렬·fallback 모두 지금 그대로다. 거의 항상 뽑히는 유형 셋(`explicit_constraint_violation`·`representation_misinterpretation`·`non_discriminating_tests`)은 sol 라벨도 91~100%라 선택 질문이 아니라 digest의 When 문장이 넓은 것이다. 이 Goal은 그 사실을 2-3의 평가 문서에 적어 두고, When 문장을 좁히는 일은 curator 계약(§17.35) 후속에 넘긴다.

### 2-2. 배치 병렬 (`core/codex/judge.go`)

`Nouls`가 40문항 배치를 최대 4개 동시에 보낸다 (goroutine + 세마포어 채널 + `sync.WaitGroup`. 새 의존성 없음). DESIGN §3.2(`03-budgets.md:23`)의 동시성 허용 목록에 `core/codex`의 Nouls 배치 병렬(요청 4개 상한, 호출 안에서 끝나는 goroutine)을 예외로 적는다. 첫 오류에서 나머지를 취소하고 완료된 요청의 사용량만 더한다 (지금의 계약과 같다). 응답 합치기는 ID 기준이라 순서와 무관하다.

### 2-3. 문턱과 측정의 기록 (`docs/evaluation/jev-selection.md`, `docs/design/jev-selection.md` §3.3, `docs/design/lessons-select.md`)

0절의 표와 문턱별 precision/recall을 적고 "측정 안 함"을 지운다. 코드의 상수는 바뀌지 않는다 (0.7, 0.5). 재측정 절차: `.theora/evidence/jev-cleanup/measure.py`를 평가 문서가 가리킨다 (스크립트는 Task 밖, 운영 세션 자료).

### 2-4. 바꾸지 않는 것

질문 문장, criteria, 메타 지시, state 형식과 언어 (측정에서 바꾸면 나빠지거나 같았다). 파일 문턱 0.5와 lessons 선택 전체(문턱 0.7 포함). 1~20개 분기.

## 3. 측정 (운영 세션, 착륙 뒤 50 prepare)

| 지표 | 기준 | 기대 |
| --- | --- | --- |
| `no_targets` prepare 수, Jev 호출 수와 토큰 | 0-named 13%, 80K/호출 | Jev 호출은 20개 초과 분기뿐 |
| 20개 초과 분기의 추천 5개 중 그 attempt가 쓴 수: note의 `|Read ∪ Edited|` (`relevant_used.go:137`) | — (오프라인 recall@5 0.53은 다른 지표라 참고값) | 보고만 한다 |
| 20개 초과 분기 대기 p50 | — | 배치 병렬 뒤 수치 |

## 4. Task

1. **`jev-measured`** — 2-0, 2-2, 2-3. 완료 조건:
   - `TestRelevantNoTargetsSkipsJudge`(core/engine, fake judge): 이름 신호 0(touches·finding 없음, spec 언급 없음) → Jev 호출 없음, `selection` `no_targets`, 추천 비어 있음; spec 언급만 1개 → 호출 없이 그 1개; 21개 → 호출 있고 추천 5개, finding 파일이 먼저; finding 파일 6개면 그 5개; 20개 → 호출 없이 20개 그대로. `core/engine/testdata/jev-selection/cases.json`의 0-named 사례와 `TestJevSelectionCases`, `judge_input_test.go:373`의 21개→20개 단언(`TestJudgeInputReadFailure`)을 새 규칙에 맞게 고친다. `judge_live_test.go:86`·`judge_usage_test.go:47,133`은 0-named fixture로 판정을 유발하므로 이름 있는 후보 21개 fixture로 바꿔 인증·월 상한 경로를 유지하고, 꺼짐·오류 때의 추천 기대값은 fallback 5개(finding 파일 먼저, 그다음 이름 순)로 고친다. 기존 `TestRelevantRawThreshold`·`TestRelevantCurrentTargetsRankedAndFallback`·`TestRelevantDocumentSelection`(`relevant_selection_test.go`)과 `TestRelevantFilesPacketSection`(`relevant_test.go`)의 0-named·상위 10/20 기대를 이에 맞게 고친다.
   - `TestNoulsConcurrentBatches`(core/codex, httptest): 200문항(5배치) → 처음 4요청을 handler가 붙들고 있는 동안 5번째 요청이 오지 않고, 하나를 풀면 온다; 응답 순서가 뒤집혀도 ID로 합쳐짐; 한 배치 오류 → 나머지 취소·완료분 사용량만 합산·오류 반환. 기존 `TestJudgeNoulBatches`(`judge_test.go:33,50`)는 handler 기록을 mutex로 보호하고 도착 순서 대신 집합으로 비교하도록 고친다.
   - 문서 셋에 0절 표와 문턱 문장이 있고 "측정 안 함"이 없다.
   - 변경 허용 경로(접두사): `core/engine/relevant`, `core/codex/judge`, `core/engine/testdata/jev-selection/`, `core/engine/judge_input_test.go`, `core/engine/jev_selection_test.go`, `core/engine/judge_live_test.go`, `core/engine/judge_usage_test.go`, `docs/core/design/07-agent.md`(§7.7 `# Relevant files`를 "이름 신호 0개면 절 없음; 1~20개면 Jev 활성 여부와 무관하게 전부; 20개 초과면 정상·fallback 모두 최대 5개"로), `docs/core/design/13-security.md`(0-named 전송 문장 제거), `docs/core/design/17-35-lessons.md`(문턱·동시 요청 문장), `docs/core/design/17-44-judge-switch.md`(12행의 20개 fallback·0-named 계약), `docs/core/design/03-budgets.md`(§3.2 동시성 예외 한 줄), `docs/evaluation/jev-selection.md`, `docs/design/jev-selection.md`, `docs/design/lessons-select.md`, `docs/core/design/17-35-lessons.md`(문턱·동시 요청 문장), `core/policy/`(상한만). touches: 같은 파일.

Task가 하나이므로 goal-review는 붙지 않는다.
