---
description: 완료된 Task를 같은 base에서 arm마다 다시 돌리는 A/B 비교의 구성(구현·리뷰어·도구·계약·심판)과 보고서·보존 ref를 설명한다
---

# A/B 비교

완료된 Task를 원래 구현이 시작된 commit에서 arm마다 다시 돌려 도구·역할 계약·리뷰어 효과를 판정하는 기능이다. 근거는 `docs/design/compare-ab.md`, DESIGN §4.3-5·§4.5·§10.7·§12.1, `docs/core/design/12-roles.md`이다. 설계의 출발점은 "lane(delegate)을 쓰는 것이 확실히 좋은지"였고, 쌓인 기록은 lane을 고른 Task가 원래 더 어려웠는지(선택 편향) 가를 수 없어서 같은 Task를 도구 유무로 다시 돌리는 장치가 필요했다. 설계 문서는 지금 비교를 만들어 돌리지는 않는다고 못 박았고, 이 위키는 실제 비교가 돌았는지 확인하지 못했다.

## arm이 정하는 것

비교 plan(`theora compare add`, `cmd/theora/compare.go`의 `parseComparePlan`·`validateComparePlan`·`parseCompareArm`)의 arm은 다음을 정한다.

- 구현 모델 사슬(`compare.role`, fallback 포함)
- 리뷰어 모델 사슬(적지 않으면 등록 시점 실행 설정의 reviewer로 고정)
- 구현자에게서 **뺄 도구**(`without`; `delegate`를 빼면 엔진의 Delegate 콜백도 두지 않는다)
- 역할 계약 폴더(`contracts`): 프로젝트 루트 기준 상대 폴더에서 `roles/implementer|reviewer|cause` 중 하나 이상을 digest(`sha256`)로 `.theora/compare/contracts/<digest>/`에 게시해 쓴다. 역할 폴더 선택에만 적용되고 `AGENTS.md` 하네스와 엔진 소유 tool 안내는 바뀌지 않는다 ([[roles-and-agent-loop]]).

비교 attempt 안의 모든 run(구현·lane·리뷰·원인 판정)과 인증 일시정지는 `attemptRole` 한 곳(`core/engine/compare.go`)이 고른 arm 설정을 쓴다. 이전에는 자리마다 따로 골라 일부 경로가 다른 설정으로 돌 수 있었기 때문이다.

## 실행 규칙

- 비교 Task(`Compare != ""`, `Isolated`)는 touches 배제를 건너뛴다. 같은 `Pair`의 ready arm은 남은 슬롯이 그 수 이상일 때만 같은 Tick에 모두 시작한다 ([[task-lifecycle]]).
- base는 `compare.base`로 고정되어 head sync나 capture sync를 하지 않는다. 소진 실패는 `graph.ChooseFailure`가 항상 재시도로 고르고(분할은 `split_compare`로 거부), 고정 arm 설정과 새 대화로 다음 attempt를 열며 일반 모델 회전은 하지 않는다(모델 계획의 `Reason`이 `compare`) ([[fresh-attempt]], `core/engine/model_turn.go`, `core/store/attempt_split.go`).
- 비교는 프로젝트 실행 선택에서 제외되고 자기 시작·종료만 가진다. 새 비교는 미선택으로 등록되며 프로젝트 자동시작에 끌려가지 않는다. `theora goal start|stop`과 콘솔 `/run/goal`이 `Store.SetGoalStopped`로 `goals.stopped`와 미완료 arm 선택을 함께 맞추고, 종료는 실행 중 arm을 일반 Task 정지처럼 paused로 둔다 ([[exec-control-selection]]).
- 리뷰를 통과하면 merge 없이 candidate를 `refs/theora-compare/<goal>/<task>`에 먼저 기록하고 `ReviewPassed`로 done 처리한다. ref 쓰기 실패는 완료를 막고, 완료 뒤에도 ref는 지우지 않으며 같은 Task의 새 통과 candidate가 덮어쓴다 (`core/gitops/compare_ref.go`, [[git-and-publishing]]).

## 심판(grade)

모든 비교는 두 arm 밖의 고정 심판 모델 사슬 하나를 가진다. arm이 리뷰 통과로 done이 되면 엔진이 슬롯 밖에서 `grade` run을 한 번 돌린다 (`core/engine/grade.go`의 `startGrade`·`executeGrade`). 보존 ref가 Task의 `merged_commit`과 일치할 때만 `.theora/worktrees/grade`에 candidate를 펼친다. 심판은 arm의 계약·`without` 없이, 이전 findings·dispositions·원인 판정 없이 처음 보는 리뷰를 하며 pass/changes_requested 모두 성공한 측정이다. 결과에 Git numstat의 변경 줄 합 `lines`를 기록한다. 실패·취소·재시작은 arm의 상태·결과·비용·시간을 바꾸지 않고, 심판 비용은 arm 장부에 별도 Grade로 기록되며 Jev 사용량·회고 지표에서 제외된다. 다른 실행 실패는 최대 두 번 시도하고 interrupted는 횟수에 넣지 않는다.

## 보고서

콘솔 비교 화면과 `/api/compare/report/<id>` JSON(`cmd/theora/compare_projection.go`, `console_compare*.go`, `console/views.js.d/36-compare.js`)은 다음을 보인다: arm 구성, 결과(자기 리뷰 통과·심판 통과·심판 blocking·r1 통과·round·질문·실패 종류·findings·원인 판정 미해결), 비용·시간(단계별 토큰과 캐시 적중·단계별 시간·lane·변경 줄), 기준 arm 대비 **쌍 비교**(심판 우세·같음·열세, round·시간·토큰의 중앙 차, 토큰 합 비율). 심판 토큰은 arm 비용과 따로 보인다. 예전의 고정 안내 기준과 `rule`은 없어졌다. 쌍 비교의 중앙값·합 비율·실제 화면 값은 서로 다른 세 쌍, 심판 사용량, 미완료 쌍, 짝수 쌍, 변경 줄 다중 관측 fixture로 검사한다(`cmd/theora/compare_projection_contract_test.go`, `console_compare_contract_test.go`, [[review-lessons]]의 L13793.0). 콘솔 비교 만들기 대화상자는 arm별 리뷰어·뺄 도구·계약 폴더와 비교의 심판을 받는다.
