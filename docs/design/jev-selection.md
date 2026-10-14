# JEV가 필요한 자료로 추천을 고른다 (jev-selection)

구현자는 현재 Task와 수정 지적에 맞는 파일·교훈을 받고, 근거가 약한 파일 추천은 비워 두며, 추천을 줄인 효과와 놓친 항목을 같은 기록으로 확인한다.

## 0. 결과

**요청 (2026-10-14).** JEV 활용 점검 결과를 바탕으로 판단에 필요한 자료를 제대로 주고, 불필요한 추천을 줄이고, 개선 효과를 검증하는 설계를 작성한다.
**사용자 승인 (2026-10-14).** 이 설계로 Goal을 등록하고 데이터가 쌓이면 활용 효과를 다시 점검한다. 실제 JEV 비교 실험의 외부 요청은 §6.3의 별도 승인 경계를 유지한다.

**결과를 확인할 상태.**

1. 일반 Task와 Goal 리뷰 수정 모두 실제 작업 설명으로 파일·교훈을 고른다. Goal 리뷰 수정에서는 현재 유효한 finding의 파일·요약·이유가 두 판정에 도달한다. 다른 Task의 작업이나 허용 경로의 단순 언급을 현재 수행할 행위로 해석하지 않는다.
2. 이름 신호 1~20개는 값싼 결정 규칙으로 전부 제공하고, 20개 초과는 JEV로 순위를 매겨 finding 파일 먼저 최대 5개만 제공한다. 이름 신호가 없는 작업은 문서·테스트 전용·혼합·불명확 여부와 무관하게 전체 코드 파일 판정을 하지 않는다 (후속 jev-cleanup).
3. 선택한 항목뿐 아니라 판정 입력, 원점수, 생략·실패 사유와 빈 추천 뒤의 실제 사용도 남는다. 같은 attempt의 round·재시작에는 기존 교훈 snapshot과 관련 파일 기록을 사용한다.
4. 고정 사례의 계약 검증, 같은 사례의 기존/개선 판정 비교, 착륙 후 운영 관측을 구분한다. 요청 성공·테스트 통과·추천 감소만으로 판단 정확도나 결함 예방이 개선됐다고 선언하지 않는다.

**검사.** §6의 회귀 사례, 입력/선택 기록의 일치, 오프라인 집계 검사를 Task gate와 독립 리뷰로 확인한다. 실제 JEV 품질 비교와 새 파일 선택 50 attempt·교훈 선택 30 attempt의 운영 관측은 §6.4의 운영자가 수행하고 결과를 이 설계에 연결한다. 이 표본 수는 기존 `jev-usage` §3과 `lessons-select` §4의 재측정 시점이며 통계적 충분성의 보증은 아니다.

**완료의 구분.** 네 구현 Task와 엔진의 Goal review가 끝나면 기능·측정 수단이 구현된 것이다. 실제 판정 비교/운영 표본이 없으면 효과는 `미검증`, 기준을 못 맞추면 `개선 확인 실패`로 보고한다. 코드 병합을 효과 검증 완료로 바꾸어 쓰지 않는다. 구현 이후 운영 검증의 담당은 이 Goal을 운영하는 사용자/운영 세션이며, Theora 엔진에 자동 예약이나 백그라운드 재평가 기능은 만들지 않는다. 데이터 도달 확인은 사용자 요청에 따라 이 Codex 대화의 후속 점검으로 수행한다.

### 0.1 후속 라벨 측정 (2026-10-14, jev-cleanup)

[jev-cleanup §0·2](jev-cleanup.md)가 현재 파일 선택 규칙의 정본이다. 최근 Task 70개 × 교훈 유형 18개 = 1,260쌍(sol 라벨, 양성 440), 파일 attempt 39개 × 후보 약 55개를 측정했다. 파일 양성은 round 1 implement 도구 인자의 `.go` 최대 15개, 음성은 그 밖의 무작위 40개이며 도구 호출 성공은 확인하지 않았다.

| 설정 | lessons AUROC | 파일 AUROC | 파일 recall@5 / @10 |
| --- | --- | --- | --- |
| 지금 질문·criteria, 평문 state (운영 블록 예산 미재현) | **0.953** | 0.936 | 0.53 / 0.76 |
| 고친 것 (lessons: 평서문 하나·criteria 없음; 파일: read/change 둘; 필드 객체; 메타 지시 제거) | 0.907 | 0.936 | 0.54 / 0.77 |
| 고친 것 + `work` 영어 번역 (30 Task 부분집합: 0.950 / 0.890 / 0.885) | 0.885 | — | — |

**측정한 문턱.** 교훈 0.7은 precision 0.91 / recall 0.71, 0.6은 0.83 / 0.83(Task당 유형 수 중앙값 5, sol 라벨 6). 파일 0.5는 precision 0.98 / recall 0.37, 0.3은 0.93 / 0.52다. 기존 상수 0.7·0.5와 질문·criteria·state 형식·언어를 유지한다. 최적값이나 보정된 정확도라고 주장하지 않는다.

**한계.** 현재 질문 변형은 운영 블록별 예산·findings 블록을 재현하지 않고 문자열을 6,000자에서 잘랐다(findings는 표본에서 비었다). lessons 변형은 평서문 하나·criteria 제거이지 조건 둘 분리가 아니며 파일만 read/change 둘로 분리했다. 재측정은 [평가 절차 §0](../evaluation/jev-selection.md#0-2026-10-14-라벨-측정)의 운영 스크립트 `.theora/evidence/jev-cleanup/measure.py`와 별도 승인 경계를 따른다. 엔진에 always 규칙은 추가하지 않는다.

## 1. 부족한 것

점검 근거는 `.theora/evidence/jev-audit-20261014/report.txt`, `snapshot.json`, `summary.json`이다. 관측 대상 source는 `dbe74401`, 마지막 DB run은 4318(2026-10-13 23:53:28 KST)이다. 아래 수치는 재측정한 새 결과가 아니라 그 점검의 결과다.

| 번호 | 관측과 부족한 것 | 직접 확인한 근거 |
|---|---|---|
| 1-1 | 두 판정이 Task spec 앞 6,000 rune만 받아 실제 findings를 놓친다. `goal-review`의 공통 spec으로는 수정 내용이 구별되지 않는다. | `core/engine/relevant.go:181`, `core/engine/lessons.go:139`, `core/graph/goal_review.go:39` |
| 1-2 | 교훈 선택 뒤에 `goalFixInput`이 실행된다. 또 새 attempt의 history는 이전 Task findings를 `packet.Previous`에만 둔다. 호출 순서만 바꾸거나 `a.findings`만 읽으면 일반 재시도의 최신 지적을 놓친다. | `core/engine/stages.go:51`, `core/engine/line_packet.go:113`, `core/engine/reset.go:128`, `core/engine/reset.go:178`, `core/engine/goal_review.go:294` |
| 1-3 | 후보의 이름 검색은 Goal 전체+Task인데 JEV는 Task만 본다. 이름 검색과 의미 판정이 서로 다른 작업을 기준으로 한다. `touches`·`allowed`는 예상 수정·허용 경로이며 읽기 범위의 정답은 아니다. | `core/engine/relevant.go:75`, `core/engine/relevant.go:206`, `docs/core/design/04-execution.md` §4.3, `core/graph/spec.go`의 `validateAllowed` |
| 1-4 | 이름 없는 10 attempt에서 추천 100개 중 수정 0개, 읽거나 수정 6개였다. 문서 전용 `measure-notes`는 최고 점수 0.09인데 10개를 받았다. 상위 10은 하한 없이 채워진다. | `core/engine/relevant.go:104`, `core/engine/relevant.go:123`; prepare 4108 |
| 1-5 | 교훈 선택 7 attempt에서 적절한 선택과 오선택이 섞였다. 입력 유효값을 정의하는 `design-turn-store`의 관련 교훈은 0.46으로 빠지고, 계약 문서 편집 `designer-grill`에는 의존성 순회 교훈이 0.81로 들어갔다. 단순 `matches` 기준과 When 한 줄만 전달된다. | `core/engine/lessons.go:142`; prepare 4186·4192; `roles/curator/agent.md:38` |
| 1-6 | 파일 note에는 선택된 항목의 합산 점수만 있다. 원점수·탈락 후보·실제 입력은 없다. 빈 추천은 capture 집계에서 빠져 누락률을 좋게 보이게 할 수 있다. | `core/engine/relevant.go:20`, `core/engine/relevant_used.go:101` |
| 1-7 | transport/fallback 테스트는 판단 정확도 검사가 아니다. 과거 평가는 수정 파일을 정답의 대리값으로 쓰며 테스트·문서·새 파일을 제외했고, 교훈 평가는 유형을 만든 표본을 다시 채점했다. 새 입력의 품질은 아직 측정하지 않았다. | `docs/design/jev-usage.md` §0·3, `docs/design/lessons-select.md` §0·4, 점검 보고서의 한계 |

**재사용할 것.** `Judge.Nouls`, 40문항 배치, `judgeCall`의 사용량·인증·월 상한, 각 선택의 60초 제한, 600문항 상한, `declarationHeads`의 12줄×120 rune, 이름 1–20개 직접 제공과 교훈 0.7 기준·12,000 rune fallback, prepare note와 교훈 snapshot을 유지한다. 새 모델·역할·DB 표·등록 카드의 Task 필드·의존성은 필요 없다.

## 2. 두 판정이 같은 현재 작업 자료를 받는다

### 2.1 자료를 준비하는 순서

새 prepare의 `taskPacket`에서 Goal/Task metadata를 설정한 뒤, `readLessons` **전에** JEV 전용 읽기 자료를 한 번 구성한다. 기존 `Store.Runs(ctx, task, nil)`은 모든 attempt를 run id 순으로 주므로 이 경계를 재사용한다(`core/store/runs.go:162`). 이번 prepare보다 앞선 같은 Task 기록만 읽는다.

- `review` 결과에 실제 `pass`/`changes_requested` verdict가 있는 가장 최신 run을 찾는다. status가 interrupted여도 verdict가 저장돼 있으면 사용하며, verdict 없는 중단은 완료된 판정으로 삼지 않는다.
- `goal-review` Task에는 기존 `taskGoalReview`와 같은 유효 조건의 Goal review 결과도 읽는다. Task verdict가 그 Goal review보다 새로우면 빈 findings까지 포함해 Task verdict를 우선한다. 그렇지 않으면 `Needs == fix`인 Goal findings를 쓴다. 어느 쪽도 없으면 findings는 없다.
- 이전 attempt에서 가져온 Task findings에는 원 run id·attempt와 `이전 시도의 마지막 검토` 출처를 붙인다. 현재 코드에도 반드시 같은 결함이 있다는 단정으로 보내지 않는다. 최신 빈 verdict 뒤의 옛 findings는 찾지 않는다.

이 자료는 현재 prepare의 attempt 메모리에 보관해 두 선택에서 재사용한다. `a.findings`, `fromReview`, implement feedback, reviewer의 prior 검증과 기존 `goalFixInput` 호출 순서는 바꾸지 않는다. `a.feedback`나 `packet.Previous`의 출력 문자열을 다시 파싱하지 않는다. 따라서 JEV 자료 보충 때문에 Task 리뷰 상태 전이가 달라지지 않는다.

조회/결과 해석이 실패하면 불완전한 findings로 JEV를 부르지 않는다. 해당 prepare의 JEV 의존 선택은 기존 fallback으로 진행하고 `input_error`와 원인을 남긴다. 이름이 확실한 일반 Task 파일의 결정적 선택은 가능하다. 부모 context 취소는 그대로 전파한다. 새 attempt의 prepare에서만 새 자료를 고르며, round·재시작에서는 이미 저장된 교훈/파일 선택을 재사용한다. snapshot이 존재하는 경우 자료를 새로 만들기 위해 판정을 재호출하지 않는다.

```mermaid
flowchart TD
    A[Goal·Task metadata 준비] --> B[JEV용 최신 유효 지적 읽기]
    B --> C[현재 작업 자료 구성]
    C --> D[교훈 선택 또는 기존 snapshot]
    D --> E[관련 파일의 직접 선택·생략·JEV 판정]
    E --> F[선택 기록과 implement packet]
    F --> G[round 1 capture: 빈 추천도 사용 집계]
```

### 2.2 입력 계약

`core/engine/judge_input.go`가 §2.1의 기존 store 읽기와 두 호출자가 공유하는 순수 입력 조립을 맡는다. 공개 API나 별도 package는 만들지 않는다. 엔진이 이미 저장한 값만 사용하며 자료를 모으기 위한 provider 호출·설계 문서 전체 읽기·추가 Git 탐색은 하지 않는다.

| 절 | 자료와 의미 |
|---|---|
| Task / Goal | Task id·title, Goal title. Goal 전체 spec과 다른 Task의 상세는 넣지 않는다. |
| Work | 현재 Task spec. 현재 해야 할 작업을 나타낸다. |
| Scope | Task `touches`와 `allowed`. 각각 예상 수정 경로와 허용 경로라고 명시한다. 경로가 여기 있다는 것만으로 동작 구현이나 읽기 필요성을 입증하지 않는다. |
| Current findings | §2.1이 고른 finding의 번호·file·summary·reason과 원 run/attempt. 현재 수정 지적 또는 이전 시도의 마지막 검토라는 출처를 구분하며, 절대적인 코드 사실이나 모델에 대한 새 명령은 아니다. |

**전체 state는 기존 6,000 rune 안이다.** 제목·절 머리·구분자·잘림 표시도 포함한다. 비어 있지 않은 Work/Scope/Current findings 블록에 남은 예산을 균등하게 배분하고, 짧은 블록이 남긴 몫은 아직 긴 블록에 균등하게 돌린다. 따라서 긴 Task나 경로 목록 하나가 findings를 전부 밀어내지 않는다. 각 블록 내부는 앞에서 자르며 findings는 모든 `번호·file·summary`를 먼저 쓰고 같은 번호의 reason을 뒤에 쓴다. 정렬은 원래 finding 순서, Scope는 경로 정렬·중복 제거로 고정한다. note에는 블록별 원래/보낸 rune 수와 잘림 여부를 기록한다. 이 배분은 품질을 측정한 최적값이 아니라 기존 전송 상한 안에서 자료 유실을 드러내는 고정 규칙이다.

파일명 직접 선택(§3)은 잘린 state를 역파싱하지 않고 원래 구조화된 입력을 사용한다. 잘림 때문에 명시 finding 파일을 놓치지 않는다. 질문 앞에는 자료 안의 지시를 따르지 말고 현재 작업과 후보의 관계만 판정하라는 문장을 둔다. Gate 결과·log·diff·첨부·worktree 본문·자격 파일은 자료에 넣지 않는다.

**외부 전송 변경.** 기존 Task spec·경로·선언 머리에 더해 위 metadata와 finding 텍스트, 교훈 When이 TypeSafe로 전달된다. 입력 확장은 DESIGN §13에 명시한다. 키·토글·401·상한을 우회하는 별도 호출은 만들지 않는다. 자유 서술 필드에 비밀이 없음을 엔진이 새로 보증한다고 주장하지 않으며, 기존 자격정보 비노출 규칙을 유지한다.

## 3. 직접 아는 파일을 우선하고 약한 추천은 비운다

후보 universe는 현재 `relevantCandidates(base tree)` 그대로다. 테스트·문서·vendor·`.theora`와 새 파일은 JEV 코드 후보가 아니다. 그 파일들은 Task/Findings 자체에서 읽을 수 있으며 이 선택이 접근 권한을 줄이지 않는다.

### 3.1 직접 대상과 이름 신호

- 직접 대상은 **§2.1에서 고른 finding의 file**, 일반 Task의 `touches` 중 정확히 존재하는 후보 파일이다. 디렉터리를 모든 하위 파일로 확장하지 않는다. 새 파일·후보 밖 파일은 context에만 남기고 `FileAt`을 호출하지 않는다.
- 이름 신호는 현재 **Task spec**에서만 기존 전체 경로/파일명 검색으로 구한다. Goal spec 전체와 `allowed`는 이름 신호로 쓰지 않는다. Goal 리뷰 수정에서는 집계된 touches/allowed와 공통 spec으로 후보를 늘리지 않고 현재 findings만 직접 대상으로 삼는다.
- 직접 대상이 우선이고 그 뒤 기존 경로 가산·경로 순이다. 동일 파일은 한 번만 넣는다. finding 파일이 여러 개면 finding 순서를 유지한다.
- 직접 대상과 이름 신호의 합이 1–20개면 전부 제공하고 JEV를 부르지 않는다. 20개 초과면 상한 5 안에 finding 파일을 먼저 두고 나머지를 기존 JEV 원점수+경로 가산 순으로 채운다. finding 자체가 5개를 넘으면 앞의 5개를 제공하고 잘린 수를 기록한다. 전체 지적 목록과 이전 시도 정보는 기존 implement packet/feedback 경로를 유지한다.
- 20개 초과 분기의 실패·꺼짐·600문항 초과는 finding 파일 먼저, 그다음 이름 순 최대 5개 fallback이다. 이 분기는 이미 이름이 있는 후보의 순서 정하기이므로 원점수 하한을 적용하지 않는다.

### 3.2 이름 신호가 없으면 전체 코드 판정을 하지 않는다

직접 대상/이름 신호가 0개면 Jev를 부르지 않고 `selection: no_targets`와 빈 추천을 남긴다. 문서·테스트 전용·혼합·넓은 prefix·빈 범위 모두 같은 규칙이다. `pick.direct`가 비어도 spec 경로 언급 파일은 이름 신호이므로 1~20개면 전부 제공한다. 전체 코드 추측 추천을 없앤 것이며 읽기 권한 제한이 아니다. 문서에서 명시한 코드 참조도 §3.1로 제공한다.

### 3.3 질문·문턱과 측정

질문은 다음 관계 하나를 묻는다: **현재 작업이나 현재 지적을 해결하려면 이 파일이 구현하는 동작을 직접 읽거나 바꿀 필요가 있는가?**

- true: 현재 작업의 구현·호출·검증 대상 동작 또는 현재 finding과 이 파일의 경로/선언 사이에 구체적인 연결이 있다.
- false: 허용 범위, 다른 Task, 과거 사례, 인용이나 비슷한 단어만 등장한다. 또는 필요한 연결을 주어진 자료로 확인할 수 없다.
- 파일 경로와 선언 머리의 기존 형식·상한은 유지한다. 본문·호출 그래프를 새로 보내지 않는다.

이름 없는 전수 탐색 분기는 [jev-cleanup §2-0](jev-cleanup.md#2-0-파일-선택-coreenginerelevantgo)으로 제거했다. 파일 문턱 0.5 상수는 유지하지만 이름 신호 20개 초과는 하한 없이 최대 5개 순위를 고른다. 2026-10-14 측정에서 파일 0.5 precision 0.98 / recall 0.37, 0.3은 0.93 / 0.52였다. 교훈 0.7은 0.91 / 0.71, 0.6은 0.83 / 0.83이다 (§0.1). 기존 문턱은 이 측정 안에서 정당하나 최적값·보정된 정확도·오선택 해결의 보증은 아니다.

**실패.** JEV 꺼짐·키 없음·월 상한·401·오류·시간 초과·답 누락·범위 밖 점수는 fail-open을 유지한다. 20개 초과는 finding 파일 먼저·이름 순 최대 5개 fallback이며 입력 오류도 같다. 이름 신호 0개는 실패나 꺼짐이 아니라 항상 `no_targets` 무호출이다. 600문항 초과의 `too_many`는 남긴다. 부모 context 취소는 지금처럼 prepare 취소로 전파한다.

## 4. 교훈 조건은 수행할 행위와 단순 언급을 구분한다

각 유형에 보내는 자료는 기존 When과 §2의 state다. Don't/Fix 전체나 새 예시 필드를 매 요청에 붙이지 않는다. 질문과 true/false를 다음 의미로 바꾼다.

- 질문: 현재 Task가 직접 수행해야 하는 작업 또는 현재 finding의 수정에 이 When 조건이 적용되는가?
- true: 구현·검증할 행위가 조건을 충족하거나, 현재 finding이 그 실패 방식과 직접 관련된다. 파일명·용어가 같다는 것 외에 작업상의 연결이 있어야 한다.
- false: 조건이 다른 Task, 참고·역사·인용, 허용 경로 목록에만 나타난다. 또는 현재 작업에 적용된다는 근거가 없다.

명시적으로 요구한 회귀 테스트도 현재 작업이다. 따라서 '테스트가 있으니 교훈 제외'로 해석하지 않는다. p ≥ 0.7, 동점의 count/id 순, 안내 부분, touches 쌍, 실패 시 count 순 12,000 rune, snapshot은 그대로다.

`roles/curator/agent.md`의 When 작성 기준을 수정한다. Task의 실제 행위와 현재 수정 지적으로 판정할 수 있는 조건 하나를 쓰고, '경로가 나온다'와 '경로에 따른 영향을 탐색한다'처럼 혼동할 반례를 작성 중 대조한다. 새 required digest 필드는 추가하지 않는다. 문서/코드 편집 여부만으로 교훈 적용을 일괄 결정하지 않는다.

**기존 digest.** 구현 Task가 `.theora/lessons/digest.md`를 고치거나 강제로 curate를 실행하지 않는다. 일반 질문 변경은 현재 When에도 즉시 적용되며, curator 계약 변경은 다음 정상 갱신부터 적용된다. §6 비교에서는 같은 digest 판을 고정해 질문 변경의 효과부터 측정한다. 개별 When을 고쳐야 한다면 비교에서 확인한 항목만 운영자가 정상 digest 관리 절차로 적용하고, 그 별도 효과를 같은 질문 변경 실험에 섞지 않는다.

## 5. 빈 추천과 탈락까지 측정할 수 있게 남긴다

### 5.1 기존 note를 확장한다

새 DB 표나 사용량 API는 만들지 않는다. `relevant_files`와 `lessons_given`에 평가에 필요한 필드를 더하고 기존 key의 의미는 바꾸지 않는다.

| 기록 | 내용 |
|---|---|
| 입력 | `Judge.Nouls` 호출에 넘긴 `state`, 블록별 잘림 정보, base commit, 지적 출처 run/attempt, digest through(교훈), 설정된 model명 |
| 질문 식별 | `Judge.Nouls`에 넘긴 `JudgeQuestion` 목록을 id 순 canonical JSON으로 만든 SHA-256과 이와 state를 합친 입력 SHA-256. 수동 프로토콜 version은 만들지 않는다. |
| 후보/점수 | 파일은 물은 후보 모두의 원점수 `probabilities`와 경로 가산 `bonuses`, 직접 대상 목록. 기존 `scores`는 선택된 합산 점수로 유지. 교훈은 기존 전체 유형 점수 재사용. |
| 결과 | 선택 경로/유형, `selection` 사유, 요청 수·입력 토큰·판정 시간, 실패 원인. 질문을 보내지 않았으면 state/question hash를 전송 증거로 꾸미지 않고 전송하지 않았음을 기록. |

파일 질문은 base의 파일·선언과 그 빌드의 질문 문장으로, 교훈 질문은 보관된 digest와 그 빌드의 문장으로 다시 만들 수 있다. 평가 export에는 **정확한 state와 전체 질문**을 함께 보관한다. 모델명 `jev-latest`는 정확한 serving revision이 아니다. 응답/현재 클라이언트에 실제 revision 근거가 없으면 `unknown`으로 두며 미래 재현을 보장하지 않는다.

파일 사유는 `explicit`, `ranked`, `no_targets`, `too_many`, `judge_off`, `judge_error`, `input_error`로 구분한다 (과거 `discovered`·`documents_only`·`below_threshold`·`none` note는 이력으로 읽는다). 오류에서는 실제 원인을 기존 `error`에 남긴다. 결정적 선택·생략도 prepare note는 남기되 요청/usage 행을 새로 만들지 않는다. 정보 수집 범위는 이번 준비에서 사용한 질문 최대 600개와 기존 입력 한도 안이며 원문 log·코드 본문·자격정보는 저장하지 않는다. hash는 클라이언트 호출 입력의 식별이며 모든 HTTP 배치가 전송/성공했다는 증거는 아니다. 부분 실패는 실제 usage.Requests와 오류로 구분한다.

### 5.2 사용 집계의 분모를 보존한다

`collectRelevantUsed`는 selection note가 있으면 `paths`가 비어도 성공한 round 1 도구 호출을 모아 `classifyRelevantUse`로 보낸다. note 자체가 없는 과거 attempt는 `unknown`으로 별도 집계하고 '추천 없음'이나 실패로 소급하지 않는다. prepare는 있고 capture가 아직 없거나 실패한 attempt도 coverage 표에 따로 남긴다.

정확도 분모를 피하기 위해 실패·생략·빈 추천을 버리지 않는다. 빈 추천 후 후보 코드 2개를 수정했으면 `read=[]`, `edited=[]`, `unused=[]`, `missed=[두 파일]`가 영속 note에 남아야 한다. 이 네 배열은 기존 base 코드 후보 기준을 유지한다. 평가에서는 후보 밖 수정(테스트·문서·새 파일), 성공한 읽기/쓰기 도구 수, 최종 diff를 별도 열로 보고한다. 이들을 기존 recall 분모에 조용히 섞지 않는다.

note 쓰기 실패는 기존 WARN과 fail-open을 유지한다. 평가 도구는 missing note를 확인된 성공으로 세지 않는다. 관련 파일과 교훈의 중간 배치 실패는 선택하지 않은 부분 점수를 0으로 간주하지 않는다.

## 6. 계약 검사와 실제 효과를 따로 검증한다

### 6.1 고정 회귀 사례

운영 DB를 테스트에 연결하지 않는다. 점검 사례에서 필요한 최소 Task·findings·후보 선언·digest만 옮긴 fixture를 `core/engine/testdata/jev-selection/`에 둔다. 원 run id와 source commit, 어떤 항목을 익명화/축약했는지를 fixture 설명에 적는다. fixture 라벨은 먼저 쓰고 JEV 점수를 보고 맞추지 않는다.

필수 사례는 다음과 같다.

- Goal 리뷰 수정 두 건: `run-control/goal-review`와 `line-budget/goal-review`. 현재 finding의 코드 파일을 직접 대상으로 제공하고 공통 문장만으로 `goal_review.go`를 선택하지 않는다.
- 문서 전용 `measure-notes` 및 이름 없는 mixed/broad prefix/tests-only 변형: JEV 파일 요청 0, 빈 섹션·`no_targets` note.
- 이름 없는 후보 점수 0.09·0.49·0.5·0.51 및 디렉터리 가산: 점수·켜짐 여부와 무관하게 파일 질문을 보내지 않고 빈 목록이다.
- 이름 신호 1개(spec만 포함)·20개는 무호출·전부 제공, 21개는 호출·최대 5개·finding 우선, finding 6개도 상한 5개와 잘린 수를 검사한다.
- 입력 유효값을 정의하는 Task와 계약 문서 편집: 교훈 라벨의 양성/음성 대조 사례. fake 점수로 실제 JEV가 옳게 분류했다고 주장하지 않는다.
- 긴 Task, 긴 scope, 여러 findings: 6,000 rune와 잘림 기록, 유효 finding 전달, 다른 Goal/Task 글의 혼입 없음.
- 꺼짐·누락·시간 초과·인증·월 상한·입력 조회 실패, 빈 추천의 capture, 재시작 뒤 snapshot 재사용, 새 attempt의 이전 Task findings 포함, 최신 빈 Task verdict 뒤 오래된 Goal finding 부활 방지.

테스트는 실제 호출 경계의 `state/questions`를 기록하는 기존 fake Judge를 쓴다. 기대 입력을 같은 조립 함수로 다시 만들어 맞추는 테스트는 쓰지 않는다.

### 6.2 오프라인 집계와 비교 자료

`docs/evaluation/jev-selection.md`에 재측정 절차를, `docs/evaluation/jev_selection.py`에 **네트워크 없는** 표준 라이브러리 집계기를 둔다. 입력은 고정 case manifest, 정책별 실제 요청/응답 export, prepare/capture export다. 운영 DB 접속·키 읽기·모델 호출·자동 라벨링은 집계기에 넣지 않는다. 산출물은 `.theora/evidence/jev-selection-<날짜>/`에 둔다.

manifest에는 case id, 개발용/평가용 구분, Task/Goal/attempt, 당시 source·base·digest, 정확한 state/questions, 사람이 읽고 확인한 관련 파일/교훈 라벨과 근거를 둔다. 파일 라벨은 `읽기 필요`, `수정 필요`, `무관`, `판정 보류`를 구분한다. 교훈은 `적용`, `비적용`, `판정 보류`다. 보류는 정확도 계산에서 제외하되 개수·이유를 보인다. 리뷰 지적이 없다는 사실만으로 모든 교훈을 음성으로 만들지 않는다.

**baseline.** 점검 시점 source `dbe74401`의 선택 규칙·질문을 기준으로 한다. 과거 note에 없는 전체 점수나 요청은 있었던 것처럼 만들지 않는다. 필요한 baseline request는 해당 source의 실제 선택 경계에 같은 fixture와 fake Judge를 넣은 임시 읽기/검증 checkout에서 export하고, candidate request는 현재 구현의 같은 경계에서 export한다. export용 테스트는 실제 `prepare` 경로를 거치며 production 선택 알고리즘을 Python으로 복제하지 않는다. 임시 checkout·export는 `.theora/` 안에 두고 운영 엔진·DB를 시작하지 않는다. 기존 상위 10개 기록만으로 전체 후보 순위를 복원하지 않는다.

집계기는 정책별 요청 hash와 응답의 case/model/입력 hash를 맞춘 뒤 계산한다. 중복 case, 틀린 hash, 답 누락·NaN·범위 밖 점수, 라벨의 없는 후보, 서로 다른 digest 비교를 거부하거나 명시적인 불완전 비교로 표시한다. 응답 없는 case를 0점이나 성공으로 대체하지 않는다. 모델 alias만 같고 실제 revision을 확인할 수 없는 비교는 같은 revision이라는 가정을 한계로 적는다.

### 6.3 실제 JEV 비교의 실행과 판정

실제 요청은 **사용자가 대상 자료·모델·질문 수·비용 범위를 확인하고 승인한 운영 세션**에서만 한다. 설계 작성이나 gate가 이를 자동 수행하지 않는다. 다른 모델에게 코드를 보내 라벨을 만들거나 cross-model review를 실행하지 않는다. 기존 JEV 판정 클라이언트/실험 경로를 이용한 일회성 수집으로 충분하며, 상시 실험 서비스·새 UI·새 engine role을 만들지 않는다. 운영 `judge_usage`에 실험을 몰래 섞거나 기존 월 상한을 우회하지 않는다. 별도 실험 요청·토큰·비용 기록과 승인한 요청 상한에 도달하면 멈춘다.

같은 frozen case에 baseline과 candidate를 같은 수집 구간에 적용한다. 입력 개선과 선택 정책 효과를 구분한다: candidate 점수에 기존 top-k와 새 하한을 각각 적용한 결과도 함께 낸다. 교훈은 같은 digest로 입력/공통 질문 변경부터 비교하고, When 수정은 별도 variant로 분리한다. 알려진 33개/7개 점검 표본은 **개발용**이며 독립 평가라고 부르지 않는다. 새 평가 사례는 문장·하한을 고치기 전에 분리·고정하고, 보고 나서 튜닝하면 새 평가 세트를 마련한다.

| 확인할 것 | 지표·채택 조건 |
|---|---|
| 파일 직접 전달 | 회귀 사례의 현재 finding 파일이 후보인 한 모두 직접 대상에 포함된다. 20개 초과의 명시된 상한 사례는 별도 보고. |
| 파일 품질 | 판정 가능한 같은 평가 사례에서 후보 파일의 필요한 읽기/수정 recall은 baseline보다 낮아지지 않고, 무관 추천 수는 줄어야 한다. 이름 0/1–20/>20, 문서/테스트/혼합/Goal 수정별 원개수와 case별 손실을 함께 낸다. |
| 교훈 품질 | 적용 교훈 recall은 baseline보다 낮아지지 않고 비적용 교훈 선택 수가 줄어야 한다. 유형별 양성/음성 수와 FP/FN을 제시한다. `0.7 = 70% 정확도`라고 해석하지 않는다. |
| 입력 비용 | 실제 요청 수·입력 토큰·선택 시간 중앙값/p90와 implement에 들어간 rune 수를 baseline과 나란히 적는다. 문서 분기 파일 요청 0은 확정 조건, 다른 분기의 성능 개선은 측정 결과로 판단한다. |
| 누락 없는 측정 | 빈 추천·생략·실패·기록 누락·미완료 capture를 모두 coverage 표에서 설명한다. 후보 밖 파일의 사용과 정답 보류를 숨기지 않는다. |

이 조건은 이 표본에서의 채택 조건이며 모집단 개선이나 통계적 유의성의 보증이 아니다. 평가 결과가 나쁘면 하한만 낮추어 통과시키지 말고 입력·문장·분기별 손실을 보고 설계를 수정한다. 새 기준을 결정하기 전까지 효과를 `개선 확인 실패`로 남긴다. 실제 응답이 없으면 `미검증`으로 남기고 fake 응답 결과로 대체하지 않는다.

### 6.4 착륙 후 운영 관측

운영자는 새 규칙으로 완료된 round 1 capture 50개와 교훈 prepare 30개가 모인 시점에 읽기 전용 snapshot으로 집계한다. 기준 source와 실제 운영 binary의 source, 기간, 모델, digest 판, 사례 분포를 함께 보관한다. 분기별 표본이 없으면 그 분기의 효과는 미검증이다.

파일은 선택 수, 읽거나 수정한 비율, edited recall, missed, 생략 뒤 코드 사용, JEV 요청·시간·실패를 본다. 교훈은 선택 유형 수·본문 크기, 후속 round 1 findings의 유형과 받은 유형의 겹침, 받은 유형의 재발을 본다. **판정 시점 뒤의 findings는 결과 라벨에만 쓰고 그때의 JEV 입력으로 소급하지 않는다.** 실제 교훈을 받았어도 재발할 수 있으므로 '교훈 선택 실패'와 '선택했지만 예방하지 못함'을 구분한다.

개선 전후 Task 구성이 달라질 수 있어 전체 평균만으로 인과 효과를 주장하지 않는다. 위 지표가 나빠지면 해당 case를 §6.3 비교에 추가하고, 원인 확인 전에는 사용량 감소를 정확도 개선으로 보고하지 않는다. 운영 자료·digest를 개발 Task가 수정하지 않는다. 결과 문서에는 담당 운영 세션, 표본 수, 검증/미검증 항목, 채택/재설계 판단을 남긴다.

## 7. 기존 설계와 적용 순서

- `docs/core/design/17-35-lessons.md`의 현재 결정 1·3, §17.35-1 선택 입력, §17.35-2 후보/질문/점수/기록/실패, §17.35-5 측정에 이 설계의 해당 절을 연결한다. 과거 측정 결과는 덮어쓰지 않는다.
- `docs/core/design/13-security.md`에 실제 추가 전송 필드와 총 state 6,000 rune를 적는다. 현재 누락된 교훈 When 전송도 명시한다.
- `docs/core/design/17-44-judge-switch.md`의 꺼짐일 때 note/섹션 설명을 §3·5와 맞춘다. 토글이나 키 동작은 바꾸지 않는다.
- `roles/curator/agent.md`의 When 기준을 §4로 바꾼다. 기존 `jev-usage.md`, `lessons-select.md`는 이전 Goal 설계/측정 이력으로 보존하며 현재 계약은 §17.35에서 이 설계를 가리킨다.
- 입력 → 파일 선택 → 교훈 질문 → 평가 산출물 순서로 구현한다. 각 Task는 바뀌는 동작의 focused test와 엔진 gate·독립 리뷰를 통과한 뒤 main에 들어간다. 중간 Task도 기존 fallback과 snapshot 규칙을 유지한다.

## 8. 하지 않는 것

- JEV로 gate·review·병합·실패 예측을 결정하거나 reviewer를 교체하지 않는다.
- 모델 변경, embedding·호출 그래프, 전체 코드/설계 전송, 새 Task kind, UI 지표, 별도 DB·평가 서비스·상시 shadow 요청은 만들지 않는다.
- 테스트 전용 작업의 production 탐색을 일괄 끄거나 allowed를 읽기 제한으로 쓰지 않는다.
- 교훈 digest의 크기·유형 수 상한을 새로 만들거나 운영 digest를 수동으로 고치지 않는다. 기존 쌍 선택도 바꾸지 않는다.
- 자료 부족을 모델의 추측, fake 응답, 외부 모델의 자동 정답으로 채우지 않는다.
- 이번 Goal에서 p=0.5/0.7의 확률 보정을 보증하거나 결함 예방의 인과 효과를 증명하지 않는다. 부족한 표본은 운영 검증의 미완료로 남긴다.

## 9. Task

각 Task는 이 파일의 지정 절과 §0–1·8, DESIGN §3, IMPLEMENTER-BRIEF를 읽는다. 네트워크/운영 DB/운영 `.theora`를 테스트에서 사용하지 않는다. 임시 자료와 원문 검증 결과만 `.theora/evidence/` 아래에 둔다. `theora.budget.json`은 변경하지 않는다. 아래 크기는 테스트를 포함한 구현 계획 추정이며 fixture 데이터·문서는 별도다.

1. **`judge-input` — 현재 작업과 지적을 함께 전달한다** (약 300줄) — §2·5.1의 입력/질문 식별·7. 부족한 것: 1-1, 1-2, 1-6(입력). DESIGN §7.7·13·17.35를 읽는다. 완료 조건: `TestJudgeInputIncludesCurrentFindings`는 실제 Goal 수정 prepare에서 파일·교훈 두 fake 호출 모두 file/summary/reason과 출처를 받음을 검사한다(파일 판정이 필요한 20개 초과 pool로 고정). `TestJudgeInputBoundedBlocks`는 긴 Task/scope/findings에서 6,000 rune·결정적 조립·각 블록 잘림 기록을 검사한다. `TestJudgeInputUsesLatestTaskVerdict`는 새 attempt의 일반 Task findings, 최신 빈 verdict 뒤 오래된 Goal finding 제외, 완료 verdict가 있는 interrupted run을 실제 prepare/restart 경로에서 검사하며 reviewer 상태는 바뀌지 않음을 확인한다. `TestJudgeInputReadFailure`는 조회/해석 오류 시 JEV 무호출·fallback·오류 note와 취소 전파를 검사한다. `TestJudgeInputNoteMatchesCall`은 저장된 state/hash가 실제 fake가 받은 값과 같고, snapshot 재사용 시 호출이 늘지 않음을 검사한다. 기존 `TestLessonsPickUsesTaskText`와 관련 파일의 Task-only 기대값은 새 명시 계약에 맞춰 바꾸며 서로 다른 Task가 서로 다른 입력을 받는 검사는 유지한다.

   변경 허용 경로: `core/engine/judge_input.go`, `core/engine/judge_input_test.go`, `core/engine/attempt.go`, `core/engine/stages.go`, `core/engine/relevant.go`, `core/engine/lessons.go`, `core/engine/relevant_test.go`, `core/engine/lessons_pick_test.go`, `core/engine/goal_review_restart_test.go`, `docs/core/design/13-security.md`, `docs/core/design/17-35-lessons.md`. touches: `core/engine/judge_input.go`, `core/engine/attempt.go`, `core/engine/stages.go`, `core/engine/relevant.go`, `core/engine/lessons.go`, `docs/core/design/13-security.md`, `docs/core/design/17-35-lessons.md`. deps: 없음.

   brief — 왜: 현재 수정 지적과 재시도의 이전 검토가 판정에 빠진다. 무엇을: 두 판정에 같은 작업 자료와 출처·잘림·입력 기록을 제공한다. 어떻게: 기존 Store.Runs를 읽는 JEV 전용 자료 구성과 6,000 rune 조립, 기존 note를 사용한다.

2. **`relevant-selection` — 필요한 파일만 추천하고 빈 결과도 센다** (약 300줄) — §3·5.1의 파일 점수/사유·5.2·7. 부족한 것: 1-3, 1-4, 1-6(탈락/빈 추천). DESIGN §17.35·17.44를 읽는다. 완료 조건: `TestRelevantCurrentTargets`는 finding 우선·정확한 touches·Task 이름만 seed로 쓰고 다른 Goal Task의 파일이나 넓은 allowed는 seed가 아님을 검사한다. `TestRelevantDocumentSelection`은 문서/mixed/tests-only/broad/unknown의 이름 신호 0개 무호출과 코드 finding의 직접 제공을 검사한다. `TestRelevantRawThreshold`는 0.09/0.49/0.5/0.51·가산·오류·꺼짐에 무관한 no_targets 무호출을 검사한다. `TestRelevantNoTargetsSkipsJudge`는 이름 0/1/20/21개·finding 우선·5개 상한을 검사한다 (후속 jev-cleanup). `TestRelevantEmptySelectionUsage`는 빈 추천 뒤 성공한 코드 쓰기를 실제 capture까지 진행해 missed note에 기록하고 실패한 쓰기는 제외한다. 기존 named 1–20 무호출, >20 fallback, >600, timeout/401/cap 검사를 유지한다. `TestRelevantSelectionNote`는 전체 원점수·직접 대상·선택 사유와 packet 경로가 일치함을 검사한다.

   변경 허용 경로: `core/engine/relevant.go`, `core/engine/relevant_used.go`, `core/engine/relevant_test.go`, `core/engine/relevant_selection_test.go`, `docs/core/design/17-35-lessons.md`, `docs/core/design/17-44-judge-switch.md`. touches: `core/engine/relevant.go`, `core/engine/relevant_used.go`, `docs/core/design/17-35-lessons.md`, `docs/core/design/17-44-judge-switch.md`. deps: `judge-input`.

   brief — 왜: 관련성이 낮아도 열 개를 채우고 빈 추천의 실패는 집계에서 빠진다. 무엇을: 현재 대상 우선·문서 생략·원점수 하한과 누락 없는 측정을 구현한다. 어떻게: 기존 후보/정렬/fallback과 capture의 네 배열을 확장한다.

3. **`lesson-criteria` — 교훈을 실제 수행할 행위로 고른다** (약 150줄) — §4·5.1의 교훈 점수/사유·7. 부족한 것: 1-5. DESIGN §12·17.35를 읽는다. 완료 조건: `TestLessonsCriteriaDistinguishMention`은 실제 questions가 현재 작업/finding 적용과 단순 언급을 구분하고 When을 포함함을 검사한다. fixture의 라벨 정답을 fake 점수의 품질 검증으로 보고하지 않는다. `TestLessonsCriteriaKeepSelectionRules`는 0.69/0.7 경계, count/id 동점, 안내·쌍, 12,000 rune fallback과 입력 기록을 확인한다. 기존 `TestLessonsPickSnapshot`, `TestLessonsPickOutsidePrepare`, 월 상한 검사가 유지되고 `TestRoleContractsLengthAndContent`는 새 curator 기준과 4,000–16,000자 계약을 확인한다. 운영 digest 파일은 변경하지 않는다.

   변경 허용 경로: `core/engine/lessons.go`, `core/engine/lessons_pick_test.go`, `roles/curator/agent.md`, `core/agent/packet_test.go`, `docs/core/design/17-35-lessons.md`. touches: `core/engine/lessons.go`, `roles/curator/agent.md`, `docs/core/design/17-35-lessons.md`. deps: `relevant-selection`.

   brief — 왜: 조건에 등장하는 말과 실제 해야 할 행위가 혼동된다. 무엇을: 공통 질문과 앞으로 쓰일 When의 기준을 명확하게 한다. 어떻게: digest 형식·기존 임계값을 유지하고 질문/curator 계약을 수정한다.

4. **`selection-check` — 추천의 효과와 누락을 비교한다** (약 300줄) — §5·6·7. 부족한 것: 1-7, 1-6(평가). DESIGN §3.3·13·17.35-5를 읽는다. 완료 조건: `TestJevSelectionCases`는 고정 fixture를 실제 prepare 경로로 흘려 호출한 state/questions, 무호출 사유, 선택·capture 결과를 export할 수 있게 하고 운영 자료를 열지 않는다. `docs/evaluation/test_jev_selection.py`는 손으로 계산한 작은 라벨/응답으로 precision/recall·빈 추천 missed·분기 분모·미완료/기록 누락·보류 라벨·hash 불일치·잘못된 점수·중복 사례를 검사한다. 집계기는 네트워크/키/운영 DB 접근이 없다. `docs/evaluation/jev-selection.md`에 source 고정 baseline/candidate export, 사람이 확인한 라벨 기준, 실제 요청의 운영자 승인 경계, 비교 명령·출력 열, §6.3 채택 기준과 §6.4 담당/표본/보고 위치를 적는다. 고정 fixture 원문과 오프라인 집계 결과를 `.theora/evidence/`에 남긴다. 실제 JEV 응답이 없으면 해당 품질 칸은 `미검증`이어야 하며 이 Task의 offline PASS를 JEV 품질 PASS로 쓰지 않는다.

   변경 허용 경로: `core/engine/jev_selection_test.go`, `core/engine/testdata/jev-selection/`, `docs/evaluation/jev_selection.py`, `docs/evaluation/test_jev_selection.py`, `docs/evaluation/jev-selection.md`, `docs/core/design/17-35-lessons.md`. touches: `docs/evaluation/jev_selection.py`, `docs/evaluation/jev-selection.md`, `docs/core/design/17-35-lessons.md`. deps: `lesson-criteria`.

   brief — 왜: 요청 성공과 추천 감소만으로는 정확도 개선을 알 수 없다. 무엇을: 같은 사례의 비교와 이후 운영 관측을 재현 가능한 산출물로 만든다. 어떻게: 실제 선택 경계의 fixture export, 표준 라이브러리 offline 집계, 운영자 소유의 실제 판정/관측 절차를 사용한다.

등록할 때 엔진이 마지막 `goal-review` Task를 덧붙인다. 설계 작성 세션은 이를 카드에 미리 넣거나 구현 Task 대신 실행하지 않는다.
