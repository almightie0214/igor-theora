---
description: 다음 attempt packet의 `# Previous attempt` 절이 이전 diff 크기와 무관하게 작은 이유, 파일 목록·줄 수·patch 경로만 싣는 규칙, 엔진의 인계 구성과 patch를 못 읽을 때의 처리
---

# 이전 attempt 인계

attempt가 소진 실패로 끝나고 Task가 다시 시작되면 다음 attempt의 packet에 `# Previous attempt` 절이 붙는다. 이 절은 이전 attempt가 얼마나 많이 바꿨든 일정한 크기 안에 있다. diff 원문은 packet에 넣지 않고 patch 파일 경로만 주며, 구현자가 필요할 때 `read_file`로 읽는다.

## 왜 원문을 넣지 않나

사용자가 정한 방향은 Goal·작업 규모가 커져도 도구가 문제없이 돌아야 한다는 것이다. 예전에는 이 절이 이전 attempt의 salvage diff를 모델 창과 무관한 고정 상한(200KB)까지 그대로 실었다. 운영에서 react-console의 `goal-review` 수정 Task 세 번째 attempt 구현 첫 요청 본문 약 19만 자 가운데 이 절이 약 17만 자(diff 43개 파일)였고, 다음 run은 [[Goal-review-입력과-재시작]]의 크기 검사가 모델 호출 전에 `context_overflow`로 끝냈다. 압축은 첫 packet을 보호 구간으로 두므로(52만 토큰 창에서 보호 구간 한계는 약 13만 자) 첫 packet이 크면 구조적으로 압축이 성립하지 않는다. 수치는 설계 자료의 관측이며 이 위키를 쓰며 다시 재지 않았다.

구현자의 `read_file`은 절대 경로로 worktree 밖(`.theora/salvage/`)도 읽을 수 있어서([[파일-도구-경로-경계]]) 원문을 packet에 두지 않아도 읽는 길이 막히지 않는다.

## 절에 들어가는 것

`writePreviousAttempt`(`core/agent/packet.go`)는 다음만 쓴다.

- `Failure:`와 `Summary:`.
- `writePreviousSalvage`: patch가 있으면 `Salvage patch (input only; do not apply automatically; use `read_file` ...)`, `Path:`(절대 경로), `Changed files (N):`와 파일마다 `- <경로> (+추가 -삭제)`, 바이너리는 `(binary)`. 파일이 없으면 `Changed files (0): (none)`. patch가 없으면 `Salvage patch: (none)`만 쓴다.
- 구현자 packet에만 `Last gate output:`(리뷰어에게는 없다). gate 출력은 이미 gate 요약 경계를 거친 값이라 이 변경의 대상이 아니다.
- `Last findings`(참고용 이전 리뷰 지적).

구현자와 리뷰어 packet이 같은 `writePreviousAttempt`를 부르므로 리뷰어 쪽도 같이 작아졌다. 리뷰 diff 자체(`writeReviewDiff`)는 이 규칙 밖이다.

## 파일 목록은 한 번 훑어 만든다

`agent.SummarizePatch`(`core/agent/packet.go`)가 patch 파일을 열어 스트림으로 한 번 훑으며 `PatchFile`(경로·추가·삭제 줄·바이너리 여부) 목록을 만든다. patch 전체를 문자열로 읽지 않고 추가 git 호출도 하지 않는다. 줄은 앞 8192바이트만 보관해(`readPatchLine`) 압축된 번들 같은 매우 긴 줄도 오류나 큰 버퍼를 만들지 않는다. 헤더에서 이름 바꾸기·따옴표 경로·`/dev/null`을 해석하고 hunk 안에서만 `+`·`-` 줄을 센다. 파일이 없거나 디렉터리면 오류를 돌려준다.

## 엔진의 인계 구성

`historyBefore`(`core/engine/reset.go`)가 Task의 지난 run을 차례로 읽어 `agent.PreviousAttempt`를 채운다(`history`는 `before=0`). run 결과 JSON의 `salvage_patch`가 `historySalvage`로 기록되며 `salvage_patch`가 있는 가장 마지막 run의 값이 쓰인다. provider 실패 run(`provider_unavailable`·`provider_rejected`)은 `readProviderHistory`가 같은 키를 읽고, `interrupted` run은 건너뛴다. 경로 계산은 `loadHistorySalvage`가 한다: 상대 경로면 프로젝트 경로 기준 절대 경로로 바꾸고 `SummarizePatch`가 성공하면 `SalvagePath`·`SalvageFiles`를 채운다.

patch가 없거나 읽을 수 없으면(없는 파일·디렉터리·경로 계산 실패) `previous salvage patch unavailable` 경고를 남기고 경로 없이 진행한다. 이때 앞선 run의 오래된 patch 경로로 대신하지 않는다. 가장 마지막 patch가 못 읽히면 packet은 `Salvage patch: (none)`이다. patch 파일을 만드는 쪽은 `salvage`(`core/engine/reset.go`)가 `<project>/.theora/salvage/`에 쓰고 `gitops.Salvage`가 내용을 만든다 → [[Attempt-단계와-병합#재시작과 복구]].

새 설정 키·DB schema·호환 분기는 없다.

## 확인

`core/agent/contract_prior_attempt_test.go`(`TestPriorAttempt`)와 `core/agent/contract_packet_test.go`가 다음을 본다: 40개 파일·큰 patch에서 절이 8000바이트 미만이고 diff 원문 표식(`diff --git`·hunk 머리)이 없으며 파일 목록·줄 수·경로·`read_file` 안내가 있음, 구현자만 gate 요약을 받음, patch 없음·빈 patch·읽기 실패. `core/engine/contract_prior_attempt_test.go`(`TestPriorAttemptHistory`)는 엔진이 결과의 `salvage_patch` 경로를 그대로 전달하고 history가 추가 git 호출을 하지 않으며, 실제 구현자 요청이 원문 없이 경로를 받아 `read_file`로 patch를 읽을 수 있음, provider 실패 history, 못 읽는 patch의 경고, `historyBefore` 경계를 본다. 이 위키를 쓰며 테스트를 실행해 보지는 않았다.

## 하지 않은 것

압축 알고리즘, Goal review 크기 검사의 범위 확대(일반 Task 확대), gate 출력 요약 방식은 바꾸지 않았다. 관련: [[에이전트-루프#packet]], [[다음-attempt-모델-선택]].
