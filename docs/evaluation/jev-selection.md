# JEV 선택 평가 절차

정본: [jev-selection §5–7](../design/jev-selection.md). 계약 회귀 PASS, 실제 판정 품질 비교, 착륙 후 운영 관측은 **세 가지 다른 결과**다. 이 문서나 gate는 외부 요청을 승인하지 않는다.

## 0. 2026-10-14 라벨 측정

정본은 [jev-cleanup §0·2](../design/jev-cleanup.md)이다. 최근 Task 70개 × 교훈 유형 18개 = 1,260쌍(sol 라벨, 양성 440), 파일 attempt 39개 × 후보 약 55개를 측정했다. 파일 양성은 round 1 implement의 `read_file`·`edit_file`·`write_file` 인자에 나온 `.go` 파일 최대 15개, 음성은 그 밖의 무작위 40개다. 호출 성공 여부를 확인하지 않은 사용 대리 라벨이며 독립 사람 평가나 결함 예방의 증명이 아니다.

| 설정 | lessons AUROC | 파일 AUROC | 파일 recall@5 / @10 |
| --- | --- | --- | --- |
| 지금 질문·criteria, 평문 state (운영 블록 예산 미재현) | **0.953** | 0.936 | 0.53 / 0.76 |
| 고친 것 (lessons: 평서문 하나·criteria 없음; 파일: read/change 둘; 필드 객체; 메타 지시 제거) | 0.907 | 0.936 | 0.54 / 0.77 |
| 고친 것 + `work` 영어 번역 (30 Task 부분집합: 0.950 / 0.890 / 0.885) | 0.885 | — | — |

**측정한 문턱.** 교훈 0.7은 precision 0.91 / recall 0.71, 0.6은 0.83 / 0.83이며 Task당 유형 수 중앙값은 0.7에서 5(sol 라벨 6)다. 파일 0.5는 precision 0.98 / recall 0.37, 0.3은 0.93 / 0.52다. 기존 상수 0.7·0.5는 유지하며 최적값이나 보정된 정확도로 해석하지 않는다. 질문·criteria·state 형식·언어는 바꾸지 않는다.

**실험 조건의 한계.** 현재 질문 변형은 운영 `buildJudgeInput`의 블록별 예산·findings 블록을 재현하지 않고 문자열 전체를 6,000자에서 잘랐다(findings는 표본에서 비었다). lessons의 고친 변형은 조건 둘로 분리한 것이 아니라 평서문 하나·criteria 제거이며, 파일만 read/change 둘로 분리했다. 이 실험은 앞선 계약 export의 baseline 비교나 착륙 후 50 prepare 관측을 대신하지 않는다.

`explicit_constraint_violation`·`representation_misinterpretation`·`non_discriminating_tests`는 Jev 선택률 83~87%, sol 라벨도 91~100%였다. 문제는 넓은 When 문장이며 엔진에 always 규칙을 넣지 않는다. curator의 When 축소는 후속 작업이다. 사용자 결정(2026-10-14): 이름 신호 0개는 Jev 무호출·빈 추천·`no_targets`; 1~20개는 전부; 20개 초과는 정상·fallback 모두 finding 파일 먼저 최대 5개다.

**질문별 재측정 절차.** 승인받은 운영 세션이 `.theora/evidence/jev-cleanup/measure.py`를 기준으로 당시 source·Task/후보·라벨·digest·모델·변형 입력을 고정하고 같은 쌍의 원점수에서 질문별 AUROC·문턱별 precision/recall·파일 recall@5/@10을 다시 낸다. 스크립트와 운영 DB는 이 Task 밖의 운영 자료다. 새 질문/조건을 바꾸기 전에 새 표본을 분리하고 위 라벨 대리값·입력 미재현 한계를 보고한다. 실제 외부 실행은 §5의 별도 승인·비용 경계를 따른다.

**착륙 뒤 관측 (운영 세션).** 새 규칙 50 prepare의 `no_targets` 수·Jev 호출/토큰, 20개 초과 분기의 추천 5개 중 해당 attempt가 쓴 `Read ∪ Edited` 수, 대기 p50을 보고한다 ([jev-cleanup §3](../design/jev-cleanup.md#3-측정-운영-세션-착륙-뒤-50-prepare)). 아래 앞선 Goal의 독립 품질 비교 기준과 구별하며, 이 Goal은 관측값 보고만 요구한다. 오프라인 recall@5 0.53을 운영 사용 비율로 바꾸어 쓰지 않는다.

## 1. 현재 산출물과 한계

`core/engine/testdata/jev-selection/cases.json`은 개발용 12사례다. 원점검 source는 `dbe74401`; 원 prepare 4108(문서), 4186/4192(교훈 대조)를 참조하되 원문 복제는 아니다. Goal 수정 원 run 번호는 제공되지 않아 unknown이다. 파일·선언·finding·digest는 모두 축약된 합성 자료다. 운영 DB, 운영 digest, 키, provider를 읽지 않는다. `run-control/goal-review`, `line-budget/goal-review`, 문서/혼합/넓은 prefix/테스트, 0.09/0.49/0.5/0.51, 빈 추천 capture, 교훈 양성/음성, 꺼짐/답 누락을 실제 prepare에 넣는다. 각 implement는 실패하는 edit와 후보 밖 테스트 쓰기도 포함한다.

fixture 라벨은 작업 요구로 먼저 작성한 **계약 라벨 초안**이다. fake 점수가 실제 JEV의 판단을 증명하지 않는다. `raw-boundary`의 no_targets 빈 추천이나 fallback이 비적용 교훈을 주는 것까지 보고한다; 결과를 좋게 만들려고 라벨을 점수에 맞추지 않는다. 독립 품질 평가에 사용하려면 아래 사람 확인 절차와 새 평가용 사례가 필요하다.

긴 입력/이전 review/최신 빈 verdict/재시작 snapshot/조회 실패/timeout/401/월 상한/>20/>600은 앞선 Task의 `TestJudgeInput*`, `TestRelevant*`, `TestLessonsPickSnapshot`, `TestLessonsCriteria*`가 검사한다. 이 export의 작은 후보 universe를 그 분기까지 측정한 표본이라고 부르지 않는다.

현재 검증 원문은 `.theora/evidence/jev-selection-check/`에 있다:

- `manifest.json`: 고정 fixture 원문, 후보 universe, 라벨/근거, 합성 선언/digest.
- `candidate.json`: 테스트한 working tree source, 합성 base, Goal/Task/attempt, digest through, 실제 fake 경계의 정확한 state/전체 questions, prepare 입력/hash/원점수/선택/무호출 사유, capture 상태/네 배열, 최종 diff/후보 밖 파일/성공 도구 수.
- `offline-0.txt`: Python 손계산 단위 검사 원문.
- `offline-1.txt`: candidate 오프라인 집계 JSON 원문.

**이 계약 export의 실제 baseline/실제 JEV 응답/독립 평가/착륙 후 운영 표본은 수집하지 않았다. 이 비교의 파일·교훈 품질과 개선 효과는 `미검증`이다.** §0의 별도 라벨 측정은 입력 미재현 등의 한계를 가진 다른 실험이며 이 export의 응답으로 취급하지 않는다. 가짜 토큰 42와 주입 시계의 0 ms는 실측 비용/속도가 아니다. baseline의 과거 top-10 note로 없는 전체 질문·점수를 복원하지 않는다.

## 2. source 고정과 경계 export

candidate는 병합된 전체 commit SHA를, baseline은 `dbe74401`을 전체 SHA로 풀어 고정한다. fixture 원문과 그 SHA-256, exporter 수정본, export, 실행 명령/exit/플랫폼/Go 버전을 같은 evidence 디렉터리에 보관한다. source는 **선택 코드 판**, base는 **합성 후보 tree 판**이며 서로 다르다. 모델 alias `jev-latest`는 serving revision이 아니므로 revision 증거가 없으면 `unknown`이다.

현재 candidate의 무네트워크 export 명령(저장소 루트; `<candidate-sha>`는 실제 테스트한 source로 치환):

```text
go test ./core/engine -run '^TestJevSelectionCases$' -count=1 -v -args -jev-evidence=jev-selection-YYYYMMDD -jev-source=<candidate-sha>
```

`-jev-evidence`는 디렉터리 이름 하나만 받으며 repository `.theora/evidence/` 밑에 쓴다. 생략하면 일반 gate처럼 임시 fixture만 사용한다. Python이 있는 검증 세션에서는 `-jev-python=python`(또는 `python3`)을 추가하면 아래 두 오프라인 명령도 실행하고 stdout/stderr를 evidence에 남긴다. Python은 gate의 필수 의존성이 아니다.

**baseline export는 운영 세션 소유의 별도 읽기/검증 checkout**을 `.theora/evidence/jev-selection-YYYYMMDD/baseline-checkout/`에 준비해서 한다. 운영 엔진/DB를 시작하지 않는다. 현재 fixture 원문을 고정해서 넣고, 현재 test exporter를 그 source의 test API에 맞추어 이식한다. `newFixture`/`Deps.Git` 가짜를 사용하고 실제 `stage(...,"prepare", e.prepare)`를 실행한다. baseline source의 선택 함수/질문/임계값은 수정하지 않는다. 구판 fixture가 real Git만 지원하면 test 경계에 fake를 주입하는 adapter를 evidence에 남기고 실제 저장소/provider 대신 임시 fixture만 사용한다.

구판 note에는 `selection`, 전체 점수/hash가 없을 수 있다. fake `Nouls`에서 받은 state/questions와 반환한 scores를 export adapter가 저장하고, hash만 현재 canonical 방식으로 계산한다(정책 알고리즘은 계산하지 않는다). `relevant_files`/`lessons_given`의 실제 선택을 그대로 export한다. 구판의 무호출 분기는 explicit/none/too_many/꺼짐/오류를 관측한 실제 branch에서 표시하고, 구판의 빈 추천 capture note 누락은 `used` 없음으로 남긴다. candidate 기대 paths/문구 단언을 baseline에 복사해서 baseline 결과를 바꾸지 않는다. exporter 차이와 실제 무호출 여부를 사람이 검토한다. 같은 schema의 `policy: baseline`, `origin: fake`, `source: <dbe74401-full-sha>`인 `baseline.json`을 보관한다. 이 Task에서는 그 임시 checkout이나 과거 자료를 만들지 않았다.

실제 응답 수집 뒤에도 선택을 Python으로 재현하지 않는다. 각 frozen request의 입력 hash를 확인하는 fake Judge가 **그 실제 응답만 반환하도록** 해당 source의 임시 export adapter에 주입하고 다시 prepare/capture를 실행한다. 원 응답과 사용한 답의 일치 검토 후에만 export `origin: jev`를 붙인다. 실제 점수에는 개발 fake의 기대 paths 단언이 아닌 입력/기록 일치 단언을 적용한다. 원 fake export는 덮어쓰지 않는다. candidate 입력 점수에 구판 top-k와 새 하한을 적용한 counterfactual도 **구판 선택 경계의 별도 test adapter variant**로 export하고, 입력 개선과 하한 효과를 구분한다. variant production 알고리즘/변경 diff를 evidence에 보관한다. When 수정은 동일 digest의 질문 변경 비교에 섞지 않고 별도 variant로 수집한다.

## 3. 사람이 확인하는 라벨

manifest `candidates.files/lessons`에 당시 base의 코드 후보와 고정 digest 유형 전체를 명시한다. 공통 `file_labels/lesson_labels`와 case의 같은 이름 override를 합치며 **모든 후보**에 근거가 필요하다. 실제 평가에서는 점수/선택을 보기 전에 담당 사람이 당시 Task, 유효 findings, 필요한 호출·검증 관계를 읽고 라벨과 확인자/확인일/자료 source를 고정한다. 자동 라벨링·다른 모델의 cross-model review는 하지 않는다.

- 파일: `읽기 필요`(호출/계약 이해 필요), `수정 필요`(작업 대상), `무관`(구체적 관계 없음), `판정 보류`(자료 부족). 앞 두 라벨이 recall의 양성이다. 읽기/수정 종류는 원 manifest에 따로 유지한다.
- 교훈: `적용`(실제로 수행할 행위/지적 수정), `비적용`(다른 Task/인용/단순 경로 언급), `판정 보류`. 후속 finding이 없다는 이유만으로 모두 음성으로 만들지 않는다.
- 보류는 precision/recall의 분모에서 제외하고 전체/선택된 보류 수와 이유를 표시한다.
- 테스트·문서·새 파일은 후보 밖 열에 둔다. final diff/성공 도구 관측은 사용 대리 지표이지 위 사람 라벨을 대체하지 않는다.

알려진 33/7 점검 사례는 개발용이다. 새 `split: evaluation` 사례를 입력 문장/하한을 수정하기 **전에** 분리한다. 결과를 보고 튜닝하면 다음 독립 평가 세트가 필요하다.

## 4. 집계 schema·명령·열

`jev_selection.py`는 표준 라이브러리의 로컬 JSON 읽기/집계만 한다. 네트워크/키/운영 DB 기능과 선택 정책 복제가 없다. engine export 최상위는 `{source, policy, origin, revision, cases}`. case는 `{id, goal, task, attempt, base, digest, files, lessons, diff, outside, tool_counts}`. files/lessons에는 `{request, prepare, capture_status, used?}`가 온다. 두 prepare 모두 `selection/error/requests/input_tokens/ms`를 그대로 내보낸다. 교훈 사유는 `ranked/below_threshold/none/judge_off/judge_error/input_error`이며 기존 `fallback`은 원래 의미로 함께 남는다. 비용은 files/lessons를 섞지 않으며 구판에 없는 교훈 시간은 복원하지 않는다. request가 null이면 전송 hash를 꾸미지 않는다. prepare는 실제 note이고 request는 실제 경계의 `{state, questions}`다. questions는 Go `JudgeQuestion`의 `ID/Instructions/True/False`를 보관한다.

응답 파일은 다음 record의 JSON 배열이다(정확한 원 응답도 별도로 보관):

```json
[{"policy":"candidate","id":"case-id","kind":"files","model":"jev-latest",
  "question_hash":"sha256","input_hash":"sha256","answers":{"candidate-id":0.8},
  "origin":"jev","revision":"unknown","error":""}]
```

hash는 ID 순 정렬 질문의 Go canonical JSON SHA-256과 `state + newline + JSON` SHA-256다. 집계기는 case/model/hash와 engine 원점수 일치를 검사한다. 중복 case/응답/정책/선택, 후보 밖 라벨/질문, hash 불일치, 답 누락/NaN/비숫자/범위 밖 점수, 다른 base/digest는 exit 2다. 명시적인 배치 `error`의 부분 답은 유효 범위만 확인하고 불완전 비교로 남기며 빠진 답을 0으로 만들지 않는다. 응답 없음/fake/미완료/note 누락은 coverage에 남기고 품질을 미검증으로 만든다. `origin`은 서명이나 인증 증거가 아니라 운영자의 검토한 출처 선언이다.

```text
python -B -m unittest discover -s docs/evaluation -p test_jev_selection.py -v
python -B docs/evaluation/jev_selection.py --manifest .theora/evidence/jev-selection-YYYYMMDD/manifest.json --export .theora/evidence/jev-selection-YYYYMMDD/baseline.json --export .theora/evidence/jev-selection-YYYYMMDD/candidate.json --responses .theora/evidence/jev-selection-YYYYMMDD/responses.json
```

두 번째 stdout을 같은 디렉터리 `comparison.json`으로 저장한다. `--responses` 없이도 계약/coverage 집계 가능하지만 품질은 미검증이다. source별 export를 baseline/candidate로 나란히 보고, 누락된 정책을 실제 비교 완료라고 하지 않는다.

| 출력 | 의미 |
|---|---|
| quality_comparison / comparison_complete | 자료 충분 여부. 자료가 있어도 자동 채택 PASS가 아니라 운영자 판정 필요 |
| policies.source/origin/quality_by_kind/quality | 테스트 source, fake/실응답 여부, 파일/교훈별 품질 칸(그 선택의 실제 평가 응답 없으면 미검증) |
| groups (split/kind/category/name-branch) | 이름 0/1–20/>20, 문서/테스트/혼합/Goal 수정별 case 원개수 |
| metrics / totals (split/kind) | tp/fp/fn/tn/precision/recall micro 집계; 0 분모는 null, 정확도 0 또는 100%로 바꾸지 않음 |
| item_metrics (split/kind/id) | 파일/교훈 유형별 TP/FP/FN/TN, 양성 수=TP+FN, 음성 수=FP+TN, 보류 수 |
| held/held_selected, cases.held | 보류 개수/이유; 후보 밖 변경은 분모에 섞지 않음 |
| coverage | 모든 생략/실패/빈 추천/response_missing/note_missing/capture_pending/failed/interrupted/capture_note_missing/complete |
| edited_hit/missed/empty_missed, edited_recall | 기존 후보 코드의 성공한 쓰기 관측. 빈 추천 뒤 missed도 포함 |
| cases | case별 선택/FP·FN/보류/무호출 사유/분기/최종 diff/후보 밖 파일/성공 도구 수. 교훈 유형별 양성·음성은 manifest와 case별 지표로 확인 |
| cost.files/lessons.requests/input_tokens/ms | 파일·교훈 prepare note를 각각 집계한 중앙값/nearest-rank p90와 필드별 표본 n. 무호출의 실제 0도 포함하고 구판의 없는 값은 0으로 채우지 않음. 선택 rune 수·실제 실험 총 비용은 별도 export를 함께 보고 |

구판 note 누락을 추천 없음으로 소급하지 않는다. 모든 manifest 사례를 coverage 분모에 남긴다. missing prepare는 정확도 계산에서 제외하되 빠진 개수를 숨기지 않는다. 성공 capture의 네 배열만 edited recall에 넣으며 미완료/실패/기록 누락을 성공으로 세지 않는다.

## 5. 실제 요청의 승인과 채택 (§6.3)

운영 사용자/운영 세션이 **대상 자료, 모델, 전체 질문 수, 요청/토큰/비용 범위**를 확인하고 별도로 승인한 뒤 기존 JEV 클라이언트/실험 경로로 일회 수집한다. 코드/gate/이 문서에는 외부 실행 기능이 없다. 기존 키·401 중단·월 상한을 우회하거나 실험을 운영 `judge_usage`에 몰래 섞지 않는다. 별도 실험 사용량·비용/승인 기록을 evidence에 남기고 승인 상한에 도달하면 멈춘다. 같은 frozen case를 같은 수집 구간/모델/digest로 baseline/candidate에 적용한다. 알 수 없는 serving revision은 같은 revision이라는 **가정**이지 재현 보장이 아니다.

운영자는 다음 모두를 검토하여 채택/재설계를 보고한다:

1. 후보인 현재 finding 파일 모두 직접 전달(20개 초과 상한·손실 별도 보고).
2. 독립 평가 파일의 필요한 읽기/수정 recall이 baseline보다 낮아지지 않고 무관 추천 수가 감소. 모든 분기 원개수와 case별 손실을 함께 확인.
3. 같은 digest의 적용 교훈 recall이 낮아지지 않고 비적용 선택 감소. 유형별 양성/음성 수와 FP/FN을 제시. 0.7을 70% 정확도로 해석하지 않음.
4. 실제 요청/입력 토큰/선택 ms 중앙값·p90, implement에 넣은 rune 수를 병기. 이름 신호 0~20개 분기 파일 요청 0은 확정 조건이고 다른 속도/비용 개선은 실측 결과.
5. 빈 추천·생략·실패·기록 누락·미완료 capture·보류·후보 밖 사용을 모두 설명.

실응답 없으면 `미검증`, 기준 미달이면 `개선 확인 실패`. 하한을 낮추어 통과시키거나 추천 감소만으로 개선을 선언하지 않는다. 기준은 이 표본의 채택 조건일 뿐 모집단/통계 유의성/결함 예방의 인과 증명이 아니다.

## 6. 착륙 후 담당·표본·보고 (§6.4)

담당은 이 Goal을 운영하는 **사용자와 승인받은 운영 세션**이다. 자동 예약/백그라운드 재평가를 만들지 않는다. 사용자 요청의 후속 점검에서 완료된 새 round-1 파일 capture **50 attempt**, 교훈 prepare **30 attempt** 도달 여부를 확인한다. 표본 수는 충분성 보장이 아니다. 분기 표본이 없으면 해당 효과도 미검증이다.

읽기 전용 snapshot으로 운영 binary/source·baseline source·기간·모델·digest·분포를 고정한다. 파일은 선택 수/읽거나 수정 비율/edited recall/missed/생략 뒤 코드 사용/JEV 요청·시간·실패·coverage를 보고한다. 교훈은 선택 유형 수/본문 rune 수/후속 round-1 finding 유형과 받은 유형의 겹침/재발을 본다. **판정 뒤의 findings를 당시 입력에 소급하지 않는다.** 미선택 실패와 선택했지만 예방하지 못한 재발을 구분한다. Task 구성의 전후 차이 때문에 평균만으로 인과 효과를 주장하지 않는다.

원문·집계·보고는 `.theora/evidence/jev-selection-YYYYMMDD/`에 보관하고 `report.md`에 담당 세션, 승인 경계, 표본/분기 수, 검증/미검증 칸, 한계, 채택/재설계 판단을 쓴다. 사람이 확인한 결과를 [DESIGN §17.35-5](../core/design/17-35-lessons.md#1735-5-측정과-사용-판별-이-절이-병합된-뒤-첫-두-goal-운영-세션)와 Goal 정본에 연결한다. 지표 악화 사례는 다음 승인 비교에 추가하며 운영 자료/digest를 개발 Task가 수정하지 않는다.
