# 실행 한도와 코드 규모 예산을 없앤다 (unbounded-runs)

모든 역할은 토큰·누적 실행 시간이나 코드 규모 예산 때문에 중단되지 않고, Jev 비용은 PC 전체 월 상한으로 관리한다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 9번이다. 사용자는 예산 체계 자체의 폐지를 요청했고 G-453의 규칙 변경 뒤 실제 제거를 진행하기로 했다. 추가 결정은 Jev 월 상한을 **PC 전체 합산 기본 $5**로 적용하는 것이다. 90% 알림·남는 한도의 기존 설정 화면 노출도 유지한다. 사양 변경이므로 defect_of는 없다.

토큰·누적시간 종료와 이월·승인, 코드 규모 예산·승인·Budget commit·theora.budget.json을 제거한다. 설정 역할·설계 대화·설계 검토·원인 판정·lane·압축 모두 같은 원칙이다. 사용자 정지·부모 취소, 실제 provider 컨텍스트 초과·장애, 무진전、선행이 적용한 attempt 정책과 기존 round 정책은 남긴다. context compaction·구조 하드 상한·사용량·캐시 유지 비용 예산도 유지한다. 명령 무출력 한도와 사람 답 대기는 각각 G-455·G-461 소유다.

판정 카드의 월 상한과 실행 설정의 수정 round 수를 편집할 수 있다. 월 상한 생략은 $5, 명시적 0은 상한 없음이다. 양수 상한의 90% 사건은 UTC 월마다 PC 전체에서 한 번 영속 기록한다. 상한 도달은 새 Jev 호출만 생략하고 Task·대화를 종료하지 않는다. 사용량 응답으로 추정한 비용에 대한 admission이므로 이미 시작한 배치·재시도가 $5를 넘을 수 있으며 외부 청구의 절대 상한을 보장하지 않는다.

### 확인과 책임

구현자가 리뷰 전에 임시 DB·홈, 가짜 시계·Git·전송·provider와 기존 HTTP/DOM fixture에서 해당 Task의 완료 조건 테스트를 구현한다. 전체 검사는 기존 base 정의의 gate가 한다. 추가 checks argv는 없다. 검토자는 후보에 묶인 gate 원문과 테스트 소스로 계약을 확인한다. 주요 판정은 종전 1,000,000 토큰·2시간 이후 정상 진행/취소, 사용량·캐시·대화 유지, 각 중간 main에서 증가 후보/이동한 main 병합, 두 프로젝트·대화·직접 호출의 PC 합계, 구 writer 늦은 기록/복귀, 90%·월 전환·중복·저장 실패, 설정 저장·재조회·입력 유지다. 삭제 기능의 문자열 부재 검사는 만들지 않는다.

착륙 뒤 운영자는 새 엔진·UI와 임시 프로젝트에서 긴 실행의 취소, 기존 작업 시작, PC 비용·설정·월 경고를 관찰한다. 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md), 화면 검수는 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)을 따른다. headless Chromium/Edge의 1440×900·1024×768·390×844 × 라이트/다크 캡처와 실행 revision·원문·확인/미확인 항목을 `.theora/evidence/unbounded-runs/`에 남긴다. 실제 휴대폰 수신·터치·IME·보조기기는 자동 통과로 주장하지 않는다. 이 운영 관찰은 사전 병합 조건이 아니다.

이번 판본은 설계 수정이다. 구현·후보 gate·위 운영 관찰은 실행하지 않았다. 과거 판본이 보고한 기준 검사 exit 0을 이번 후보의 증거로 쓰지 않는다.


이번 공동 개정은 전체안의 9번 독립 제거 책임을 복원한다. 완료된 jev-audit 및 모든 다른 done Task, 실행 중인 fresh-attempt/attempt-return의 Task 정의·후보는 보존한다. 기존 초기 준비·권한·독립 검토·엔진 착륙은 유지하며 새 Goal은 만들지 않는다.

### 전체안과 함께 확인할 Goal

상위 결과·분할의 기준은 https://github.com/almightie0214/igor-theora/issues/945 다. 2026-10-30 사용자는 전체 대조 보고서에 따라 새 Goal 없이 남은 사양·순서를 공동 수정하고, 완료 작업을 보존하도록 지시했다. 아래 목록은 함께 읽을 책임 문맥이며 실행 선행이나 새 실행 묶음이 아니다. 실제 등록 Goal·Task의 현재 사양을 읽고 이 전체 책임과 대조한다.

| 전체안 | 현재 Goal | 책임 |
|---|---|---|
| 1 | simplify-exec-control | 실행 선택·옛 계약 제거 |
| 2 | simplify-landing | upstream 착륙·로컬 origin |
| 3 | telegram-to-push | 알림 journal·기기별 전달·발신 |
| 4 | no-preempt | 빈자리 배정 |
| 5 | decide-and-record | 결정 기록·개발 도구/스킬 |
| 6 | advisor | 구현 중 판단·Task 입력·사람 답 대기 |
| 7 | escalate-chat | Task 대화·사람 답 접수 창구 |
| 8 | free-commands | Task 명령 승인 제거·실행 경계 |
| 9 | unbounded-runs | 시간/토큰·코드 예산 제거, PC 비용 정책 |
| 10 | fresh-attempt | 소모 실패 판단·다음 모델/대화·분할 |
| 11 | remove-coordinator | 조율자와 남은 한시 소비 제거 |
| 12 | operator-handbook | 최종 사용 안내와 공통 하네스 정리 |
| 13 | decision-view | 이미 기록된 결정/응답 관계의 조회·화면 |

closed로 대체된 fresh-perspective/no-run-limits/drop-maestro/operator-brief는 구현 대상이 아니며 각각 fresh-attempt/unbounded-runs/remove-coordinator/operator-handbook을 현재 소비자로 본다. 13번에서 이미 완료한 명시 원천·생산자·조회 보완은 5·6번에 다시 배정하지 않는다. 비용 판정/월 사건은 9번, 알림 전달은 3번, 실패 시도 전환은 10번, 조율자 제거는 11번이 소유한다. 이 Goal의 보존 문구로 다른 Goal이 제거한 기능을 다시 만들거나, 완료 Goal/Task를 수정·재구현하지 않는다. Task 결과의 이동·분할을 반영할 때 외부 소비자의 design/spec/deps를 함께 대조한다.

## 1. 부족한 것

코드 인용은 r2에서 직접 읽은 경로다. 이번 수정에서 `ca0d91cfdd62f6b864b7c4ff7ccd0db1bc1bbe37..HEAD`의 변경 경로와 작업 중 diff를 다시 확인했다. 조회 HEAD는 `6be60e8d3f746e77b52ebda3d54a8fa1264ec679`이며 변경 경로는 docs/design/fresh-attempt.md·docs/design/telegram-to-push.md뿐이고 작업 중 추적 파일 diff는 없었다. 아래 코드·현행 DESIGN 인용 경로는 바뀌지 않았다. 등록 사양은 코드와 구분하며 fresh-attempt는 이번에 goal show로 읽었다.

1-1. 공용 run이 전체 deadline과 매 요청 예산 검사를 만들고 checkpoint도 시간·토큰을 차감한다(`core/agent/loop.go:97–125`, `core/engine/chat_checkpoint.go:122–156`). 비서 승인 대기·정리자 계약도 run 예산을 요구한다(`docs/core/design/12-roles.md:162`, `226`). 담당: open-run.
1-2. 설정 기본과 구현 재진입은 한도·승인 배수·이월 산술을 소유한다(`core/config/config.go:83–93`, `126–130`, `core/engine/budget.go:59–110`). 담당: drop-run-allowance.
1-3. 규모 강제의 양쪽은 후보/병합 측정·자동 승인(`core/engine/line_budget.go:103–172`, `core/engine/line_merge.go:11–18`)과 저장소 정책 두 행이다(`core/policy/contracts_test.go:98–109`). 환경 파일이 없으면 정책은 기존 상한을 다시 읽는다(`core/policy/repository_budget.go:6–14`). 게시만 먼저 지우면 강제와 승인된 main이 갈라진다. 담당: drop-size-check → plain-merge.
1-4. Budget commit·후보 불변 검사·되돌리기 보호가 독립 경로로 남는다(`core/engine/merge.go:158–194`, `core/engine/line_scope.go:12–40`, `docs/core/design/10-cli.md:157–163`). TheoraRules와 회고 관측 연결은 재사용해야 한다(`cmd/theora/line_budget.go:10–38`, `docs/core/design/12-roles.md:246–257`). 담당: plain-merge·drop-budget-file.
1-5. graph와 store의 전이 검증도 예산 실패/승인을 생산한다(`core/graph/transition.go:194–222`, `core/store/tasks.go:298–316`). 담당: drop-grants.
1-6. 정책·역할·검토 문서가 표/패키지/줄 수 강제와 파일 보호를 계속 요구한다(`docs/core/design/01-scope.md:21`, `docs/core/design/03-budgets.md:5–11`, `71–72`, `docs/core/REVIEW-PROTOCOL.md:43`, `60`, `82`). 담당: 강제 문장은 drop-size-check, 파일 보호는 plain-merge, 정본 파일/파서는 drop-budget-file. 구조 규칙은 유지한다.
1-7. 월 admission은 프로젝트 합계이고 감사 writer는 응답 후 시각으로 기록한다(`core/engine/judge_usage.go:32–50`, `111–132`). 직접 전송과 임시 HOME의 uicheck가 따로 존재한다(`cmd/theora/judge.go:159–189`, `cmd/theora/uicheck.go:82–125`). 시각 하나로 새 중앙 기록 여부를 추정할 수 없다. 담당: jev-audit·jev-ledger·jev-spending.
1-8. 감사 행에는 호출 식별/기표 금액이 없고 기존 writer의 INSERT는 명시 열 목록이다(`core/store/judge_usage.go:12–18`, `42–45`, `core/store/schema.sql:93–98`). Open의 purpose 재구성은 SELECT *라 열 추가와 함께 고쳐야 한다(`core/store/judge_usage_rebuild.go:39–68`). 읽기 전용 경계는 schema를 변경하지 않는다(`core/store/read.go:15–18`, `30–55`). 담당: jev-audit.
1-9. 월 상한 float는 생략/0을 구별하지 않고 설정 저장도 필요한 두 값을 노출하지 않는다(`core/config/judge.go:12–33`, `core/config/limits.go:8–18`, `cmd/theora/console/views.js.d/34-accounts.js:44–50`). 담당: jev-spending·limit-settings.
1-10. journal은 key·project·seq와 기기 위치를 영속 소유한다(`cmd/theora/push_state.go:30–44`, `115–139`, `docs/core/design/19-notify.md:180–184`). 선행 G-456의 제공된 등록 사양/검토 지적에는 push-notices가 프로젝트 합산 비용 경고를 생산하고 notice-watch가 소비한다고 적혀 있다. 이는 착륙 동작의 증거가 아니다. r2의 G-456 카드 조회는 tool_denied로 실행되지 않았으며 우회하지 않았다. r2 재시작 뒤 두 생산자 경로 읽기도 파일 없음이었다. 이번 판본에서는 그 경로를 재인용하거나 새로 확인했다고 하지 않는다. 정확한 옛 키 문법은 아직 직접 확인하지 못했다. §5.2는 선행의 실제 생산자를 교체하고 그 키 생성 규칙을 그대로 인계하도록 정한다. 담당: jev-warning.
1-11. 현재 advisor와 fresh-attempt 사양의 예산 보존 문구를 최종 검토까지 고정하면, 전체안에서 독립인 9번이 6·10번 전체 완료를 기다리게 된다. 원인은 상위 책임보다 지역 보존 조건을 우선해 충돌을 직렬화한 것이다. 토큰/시간 제거는 그 전체 결과를 소비하지 않는다. 코드 예산 승인 제거는 fresh-attempt/attempt-return이 준비한 공통 소모 분류·실패 원천/소비 계약을 재사용하고, fresh-attempt/next-attempt가 이 Goal의 drop-grants를 실제 선행으로 소비한다. 공개 retry와 MaxAttempts의 최종 제거는 10번에 남긴다. 담당: open-run·drop-grants와 §3.1의 공동 개정.

## 2. run 수명과 사용량

공용 loop·checkpoint·압축·원인 판정·lane은 run 전체 시간제한 없이 취소 가능한 부모 context를 사용한다. 도구/HTTP 한 번의 I/O 제한·gate 전체 deadline·serve 준비 시간·무진전·사용자 정지·자식 취소/합류는 유지한다. 활성 토큰/누적시간 종료를 open-run에서 제거하고, 다음 drop-run-allowance에서 설정·이월 산술을 삭제한다. 중간에 남는 필드는 종료 권한이 없고 최종 삭제 키는 기존 unknown-key WARN/제외 규칙을 따른다. 무제한 숫자나 새 스위치를 만들지 않는다.

Input/CachedInput/Output·Tried·Refresh·실측 chars-per-token·현재 target·PriorTarget·대화/캐시 연속성을 남긴다. 한도용 stageSpent·소비 차감·재독 할인만 지운다. 실제 context 초과는 drop-grants에서 context_overflow로 분리하여 기존 graph.ConsumesAttempt와 준비된 실패 원천/소비 계약에 연결한다. 이 시점에는 MaxAttempts와 공개 task retry가 아직 있을 수 있다. 해당 현재 동작은 10번의 소유 Task가 제거할 때까지 유지하고, 9번이 먼저 없애거나 이미 없어진 것을 복원하지 않는다. drop-grants 뒤에는 새 budget_exhausted/line_budget 실패와 grant를 생산하지 않고 과거 저장 문자열·events와 blocked의 기존 restart는 읽을 수 있게 남긴다. 자동 상태 변경·닫힌 작업 재개는 하지 않는다.

## 3. 예산 폐지와 중간 실행 판본

### 3.1 다른 등록 사양과의 순서

open-run은 이미 완료된 decide-and-record/goal-review만 기존 선행으로 유지하며 advisor/goal-review와 fresh-attempt/goal-review를 기다리지 않는다. 그 Task는 공용 실행의 토큰·누적시간 종료 제거를 소유하고, 완료된 결정/경로 계약을 보존한다. advisor의 저장 질문 전환·fresh-attempt의 모델 순환 전체가 완료됐다는 가정은 하지 않는다.

기존 내부 제거 순서는 open-run → drop-run-allowance → drop-size-check → plain-merge → drop-grants → drop-budget-file이다. drop-grants는 plain-merge와 fresh-attempt/attempt-return을 직접 선행으로 둔다. 후자의 실제 소비 계약은 공통 소모 실패 분류·source 소유 검증과 준비 판본의 실패 요청/판단/적용 우선 판독이다. attempt-return은 switch_on_merge=true이므로 그 병합을 포함한 실제 실행 판본 뒤에 drop-grants를 시작한다.

fresh-attempt/next-attempt는 attempt-return과 이 Goal의 drop-grants를 직접 선행으로 둔다. drop-grants도 switch_on_merge=true이며 next-attempt는 예산 승인 없는 실패 계약과 context_overflow 분류가 실제 실행에 포함된 뒤 새 attempt 정책을 활성화한다. 이 순서는 이미 실행 중인 attempt-return의 정의·deps·후보를 바꾸거나 버리지 않는다.

MaxAttempts·공개 retry·모델 순환의 활성화/최종 제거는 10번 소유다. drop-grants 시점에 아직 있는 횟수/재시도 동작은 현재 의미를 보존하고, 10번은 그 뒤 코드 예산/승인을 재생성하지 않는다. 6번의 남은 질문 경로 제거도 이 Goal이 없앤 예산 승인까지 보존하라고 요구하지 않는다. 필요한 과거 기록 읽기와 남아 있는 비예산 막힘의 답 처리는 유지한다.

새 Goal을 만들거나 모든 Goal을 다시 직렬화하지 않는다. 이 공동 개정은 Goal spec·완전한 design·미완료 Task spec과 실제 deps에 함께 반영하며, 완료 Task의 등록 정의를 변경하지 않는다. 적용은 이 Goal의 옛 전체 리뷰 장벽 제거를 먼저 하고, 그 뒤 10번의 next-attempt 소비 edge를 추가해야 중간 그래프에도 순환이 없다.

### 3.2 강제 소비자부터 제거

순서는 drop-run-allowance → **drop-size-check → plain-merge → drop-grants → drop-budget-file**다.

- drop-size-check는 repository의 줄/표/패키지 강제와 그것의 테스트 행을 먼저 제거한다. **같은 Task에서** prepare·candidate gate·병합 tree의 엔진 강제/새 line_grant 생산, 임시 상한 파일·환경 전달·packet을 제거한다. commitLineBudget 안의 병합 측정/자동 승인 호출도 이 Task에서 제거한다. 남길 것은 상한 없는 구조 관측·TheoraRules뿐이다. 아직 역사 grant를 게시하는 Budget commit·파일 불변·parser는 유지하므로 파일은 손대지 않는다.
- 이 Task가 구 실행기에서 제출·병합되는 동안은 구 실행기의 승인/게시 절차가 그대로 작동한다. 새 후보의 정책 소스는 예산 강제를 더 이상 요구하지 않지만 base의 gate 정의·구 실행기 제출 점검을 우회하지 않는다. Task 자체가 파일을 수정하지 않으므로 구 절차로 착륙할 수 있다.
- plain-merge는 강제가 제거된 뒤 역사 grant 게시·Git API·예산 파일 불변·되돌리기 예외를 제거한다. 이제 게시 소유자가 없어도 후보/병합 tree 어디에도 상한 소비자가 없다. 그 뒤 drop-grants가 사용하지 않는 도구·명령·전이·실패 생산을 제거한다.
- 마지막 drop-budget-file이 미사용 parser/DTO와 파일을 지우며 필요한 측정은 SourceLines로 정리한다. 파일 삭제 전에 실제 실행 revision R이 직접 선행의 merged_commit C를 포함하는지 현재 실행 관측으로 확인한다. main 파일·선행 done·바이너리 파일 경로는 대체 증거가 아니다. 미포함/unknown이면 구현을 진행하지 않고 기존 질문 경계로 안전 교체 필요를 알린다. 운영 DB나 바이너리를 개발 명령으로 바꾸지 않는다.

**중간 판본의 검사 계약:** drop-size-check 전에는 통합 head 상한+승인·Budget commit이 함께 남는다. 그 후보는 구 실행기의 같은 절차를 받는다. 그 Task 뒤에는 repository와 엔진에 새 규모 강제가 없고, 역사 증가분 게시만 잠시 남는다. plain-merge 뒤에는 강제와 게시 모두 없다. 각 구간에서 다른 Task의 증가 후보·새 표/패키지 후보·이동한 main 병합 tree를 fixture로 통과시켜, 구조 하드 상한 위반/실제 gate 실패/충돌/push 거절은 여전히 막힘을 확인한다. 설치 전 구 엔진이 계속 실행하거나 새 판본이 빠른 실패로 복귀해도 삭제 전까지 필요한 파일이 남는다. 파일 삭제 이후에는 그 제거 지원 코드를 포함하는 직전 실행 판본으로의 자동 복귀를 검사한다. 그보다 오래된 실행기로의 수동 다운그레이드는 지원하지 않는다.

상한 증액·대체 예산 파일·새 활성 스위치·gate 정의 약화로 전환을 풀지 않는다. theora.gate.json은 변경하지 않는다. 병합 tree gate의 base, 독립 검토, 충돌 round, 검증 기록, non-force push→성공 저장→done을 유지한다.

### 3.3 문서 소유

동작을 바꾸는 Task가 해당 DESIGN 절을 그 자리에서 현재 동작과 이유로 다시 쓴다. open-run은 §7.2·7.5·7.6·12.6·12.7·20.3의 활성 종료, drop-run-allowance는 §7.6·7.8·11.1·11.3·15.5의 설정/이월, drop-size-check는 §1.2·3.1·3.2 환경 예외·3.4·4.3-1·4.8·6.6·7.7·12.8 및 REVIEW-PROTOCOL §2·§4의 강제, plain-merge는 §3.1·4.3-6·4.8·9.3·9.4·10.3 되돌리기·11.3·14.1 및 REVIEW-PROTOCOL §3의 파일 보호, drop-grants는 §3.6·4.2·4.7·4.8·4.10·7.3·7.6·10.4·12.4·18.6·20.3을 맡는다. drop-budget-file은 §3.1·3.4·12.2의 남은 파일/parser 안내를 정리한다. 각 Task의 allowed·touches에 지정 장을 넣는다. 구조 상한·일반 테스트 규칙은 삭제하지 않으며 DESIGN에 날짜·이력·이 설계 링크를 넣지 않는다.

## 4. PC 전체 Jev 지출

병렬 준비: jev-audit는 독립 루트이며 nullable 감사 열만 준비한다. jev-ledger는 jev-audit와 drop-size-check를 직접 선행으로 둔다. drop-size-check의 switch_on_merge=true 및 실제 엔진 포함 판정 뒤에만 새 표를 추가한다. jev-spending 뒤 limit-settings와 jev-warning을 각각 직접 이어 병행한다. 두 Task는 같은 비용 계약을 소비하며 warning은 설정 화면/API를 기다리지 않는다. 예산 제거와 비용 가지가 모두 끝난 뒤 Goal 전체를 리뷰한다. drop-grants도 switch_on_merge=true로 표시하여 파일 삭제가 요구하는 실제 지원 판본 포함을 보장한다. 월 상한 적용은 예산 파일 전체 제거보다 먼저 배포될 수 있으며 기존 $5/명시 0·사용자 비용 확인·실패 정책을 유지한다.

### 4.1 기록 식별과 구 writer 공존

core/store가 홈 DB의 jev_spend 표 하나를 소유한다. kind는 usage/import/warning이고 키·UTC 기표시각·출처·input_tokens·estimated_usd·cap_usd를 둔다. 합계는 usage/import만, 월 사건은 `jev-warning:<UTC YYYY-MM>` 하나다. 프로젝트 FK·별도 전환 시각/cutover 행·새 패키지는 없다. 금액/토큰의 음수·비유한 값·잘못된 kind를 거부한다. 같은 키와 같은 비용 자료의 재기록은 멱등이고 다른 자료는 충돌 오류다.

프로젝트 judge_usage는 감사용으로 유지한다. 여기에 nullable spend_key·spend_at·estimated_usd를 추가한다. 셋 모두 없으면 구 writer/과거 행이고, 셋 모두 있으면 중앙 논리 호출과 연결된 감사 행이다. 부분 메타데이터는 거부/보고한다. 구 INSERT는 열을 명시하므로 새 열 기본 NULL로 계속 기록할 수 있다. 열 없는 DB의 읽기 전용 조사도 명시적으로 처리하며 schema를 고치러 열지 않는다. 쓰기 Open의 추가·purpose 재구성은 명시 열 복사로 바꾸고 id·다음 id·기존 행을 유지한다.

각 PC 비용 admission·비용 관찰은 등록 프로젝트와 홈 감사 DB의 **현재 UTC 월 기록을 매번 읽기 전용으로 조사**한다. 연결 행은 spend_at, 구 행은 at을 기표시각으로 쓴다. 중앙 키 없는 TypeSafe 행은 `정규 DB 절대 경로+행 id`에서 유일한 import 키를 만들고 처음 발견한 단가로 추정해 고정한다. 중앙 키 있는 행은 **그 spend_key 자체**로 사용량을 upsert한다. 이미 중앙에 있으면 더하지 않고 중앙 기록 실패 뒤 감사만 남았으면 그 금액/시각으로 채운다. 같은 DB의 홈/프로젝트 중복 경로·별칭은 정규화해 한 번만 읽는다. 이미 import한 행을 현재 단가로 다시 가격 매기지 않는다. 프로젝트 등록 해제 뒤에도 중앙 행은 남는다.

**시각으로 중앙 기록 여부를 추정하지 않는다.** 첫 새 CLI/uicheck가 실행된 뒤 구 엔진의 요청이 완료되어 새 at으로 구 행을 써도, 다음 관찰이 그 NULL 키 행을 import한다. 구 실행기로 자동 복귀해 새 구 행이 생겨도 같다. 새 중앙 호출과 감사 양쪽은 동일 키·시각·금액으로 연결하므로 구 행을 계속 조사해도 이중 합산하지 않는다. 조사 snapshot 뒤 커밋된 행은 다음 관찰에 포함된다. 이미 진행 중인 요청의 비용은 다음 admission 전까지 모를 수 있다는 §0 경계와 같다. 원본 읽기 실패/잘못된 행을 0원으로 숨기거나 불완전 합계로 새 Jev 요청을 보내지 않는다.

전환 전 기록이 없던 직접 uicheck 지출·비등록 프로젝트·외부 프로그램의 비용은 만들어 내지 않는다. 과거 구 행의 가격은 처음 import한 단가에 따른 추정임을 표시한다. 원본 DB를 수동 복사/이동하여 다른 정규 경로로 중복 등록한 자료의 자동 동일성 판정은 추가하지 않는다.

### 4.2 한 전송 경계

liveJudge snapshot의 실제 전송 경계가 PC admission과 기록을 소유한다. 호출 시작에 홈의 절대 DB 경로·설정·UTC 기표시각·단가를 잡고 논리 호출 키를 한 번 만든다. 호스트 공유 판정·설계 대화의 판정·직접 CLI·uicheck/보정 모두 이 경계를 지난다. uicheck는 임시 HOME 전 중앙 경로를 고정한다. 준비/readiness 조회만으로 지출 행을 만들지 않는다.

양수 상한 이상이면 전송 없이 기존 판정 불가 경계로 돌아간다. 원장/조사 오류도 새 전송을 생략한다. 비서 행동 검토의 판정 불가는 자동 허용이 아니라 기존 사람 승인이다. 로컬·채팅 방식은 달러 원장에 넣지 않는다. 이미 시작한 요청의 실패·취소·기존 Jev 재시도가 보고한 사용량도 모두 같은 논리 호출 금액에 합산한다. 네트워크 동안 SQLite transaction을 잡지 않는다.

응답 뒤 중앙 사용량과 90% 사건을 같은 홈 transaction으로 기록한다. engine의 프로젝트 감사 writer는 전송 snapshot이 제공하는 선택적 비용 메타데이터를 읽어 같은 spend_key·spend_at·estimated_usd를 기록한다. 이 읽기 계약은 engine이 정의하고 공급자인 cmd/theora가 만족하며 provider의 wire 사용량 구조에 홈 DB 개념을 넣지 않는다. 중앙 기록에 실패해도 전송을 다시 하지 않고 실패를 명시하며 감사에 같은 메타데이터를 남겨 다음 조사에서 채울 수 있게 한다. 실제 사용량 응답도 얻지 못했거나 어떤 DB에도 쓰지 못한 외부 청구까지 재구성하지 않는다. 사용량을 기록하지 못한 결과를 정상 기록으로 꾸미지 않는다. 401의 실제 자격 revision 판단은 유지한다.

## 5. 설정과 월 경고

### 5.1 기존 설정 확장

판정 카드 Jev 영역에 월 상한(USD)·PC 전체·UTC 월·추정 비용을 표시한다. 생략 $5/명시적 0과 유한한 0 이상 금액을 검증한다. 수정 round 수는 실행 설정에 양의 정수로 두고 측정 근거 없는 새 최대치는 만들지 않는다. 각각 다음 판정 호출·기존 round 판정 시점부터 적용한다.

기존 500ms 자동 저장 큐·직렬화·초안·오류·설정 잠금·부분 저장을 사용한다. 비용 증가/무제한 변경은 기존 비용 확인을 거치고 취소하면 저장하지 않는다. 판정 방식 폼과 금액 입력은 서로 미저장 값을 덮지 않으며 필드 생략은 저장 값을 유지한다. 프로젝트 감사 사용량 표시와 PC 전체 상한/비율을 구별하고 합계를 못 읽으면 미확인으로 보인다. 새 안내 영역은 settings다.

### 5.2 기존 경고 생산자의 교체와 사건 인계

jev-warning은 jev-spending의 월 원장/경고 사건·cap 계약을 직접 기다리고, 기존 telegram-to-push의 journal/키 인계 전체 완료 경계를 유지한다. limit-settings의 화면/API는 이 소비자의 입력이 아니므로 둘은 같은 비용 계약 뒤 병행할 수 있다. UI 종료·합류·마지막 사건 인계와 중복 방지는 아래 의무대로 보존한다.

양수 상한의 90% 이상에서 월 warning을 한 번 기록한다. import·상한을 낮춘 뒤 다음 관찰도 포함하고 반올림 전 금액으로 비교한다. 90% 미만·상한 0·로컬/채팅에는 새 사건을 만들지 않는다. 월 중 상한 변경은 같은 월 사건을 재발행하지 않고 다음 UTC 월만 새 키다.

jev-warning은 **telegram-to-push/goal-review 뒤**에 기존 push_notices.go의 프로젝트 합산 비용 판정 생산자를 홈 warning 소비자로 **교체**하고 notice_watch.go를 그 소비자에 연결한다. 새 비용 생산자를 옆에 추가하지 않는다. 일반 대화 알림·발신 worker·기기 만료/재시도는 그대로 재사용한다. push_notices.go·notice_watch.go·push_state.go와 그 계약 테스트를 이 Task allowed에 명시한다.

중앙 비용 사건의 키는 월 warning 키이고 PC 사건의 journal 출처는 빈 project 하나다(프로젝트 선택과 무관한 기존 홈 알림 형태). 선행이 쓴 옛 월 비용 사건의 project/key 쌍은 버리거나 새 사건으로 발행하지 않는다. 구현자는 착륙한 선행의 **기존 월 키 생성/판별 규칙을 그대로 읽어 재사용**하여 같은 UTC 월의 비용 사건을 모든 journal/영속 중복 집합에서 찾는다. 번역 본문·현재 등록 프로젝트 목록·시각 임계값으로 추측하지 않는다. 옛 사건이 있으면 UI journal 잠금 아래 새 PC 키를 같은 월의 중복 방지 별칭으로 영속 저장하고 새 seq·행·push를 만들지 않는다. 원래 사건·seq·project·기기 위치·숨김 상태는 그대로 남긴다. 키 집합만 남은 경우도 옛 키 문법에서 월을 확실히 읽어 같은 방식으로 연결한다. 옛 키를 식별할 수 없는 손상/읽기 오류는 성공이나 새 경고로 숨기지 않는다.

그 월 사건이 없으면 같은 잠금과 기존 save 경계에서 PC key·seq·행을 함께 저장한다. 별칭 저장 뒤/새 행 저장 뒤 중단과 재관찰 모두 중복되지 않는다. 홈 warning은 사건 발생 사실이고 journal은 전달 소유다. 두 저장소 사이의 정확히 한 transaction을 주장하거나 별도 전달 완료 상태를 추가하지 않는다. 홈 warning을 반복 읽어 journal의 멱등 writer로 완결한다. journal 저장 실패 시 소비 완료로 표시하지 않고 다음 기존 감시에서 다시 읽는다. UI가 꺼져 있는 동안 사건은 홈에 남는다.

UI 판본은 기존 종료·합류·교체 경계로 전환한다. 구 UI가 마지막으로 만든 월 경고까지 종료 뒤 journal에서 인계한 다음 새 소비자를 시작한다. 구 UI와 새 UI가 같은 홈 journal에 동시에 쓰는 새 경로는 만들지 않는다. 이미 존재하는 같은 월 경고는 비용 재계산·단가/프로젝트 등록 변경이 있더라도 다시 만들지 않는다. 이 인계 규칙과 실제 선행 키 원문·고정 fixture를 검토 입력으로 제출한다. 선행의 소스/키를 지금 확인했다는 주장은 하지 않는다.

## 6. 제외와 한계

max_attempts·공개 retry의 최종 폐지와 새 관점 활성화는 fresh-attempt 소유이며 이번에 중복 구현하지 않는다. 다만 drop-grants 시점에 아직 있는 현재 횟수/재시도 동작은 유지하고, 이미 제거됐다면 복원하지 않는다. 조율자 전체 제거·사람 답 대기·명령 실행/승인·Telegram 제거는 해당 Goal 소유다. 구조 하드 상한·import 방향·금지 어휘·Clock 주입·플랫폼 규칙·base gate·독립 검토·캐시 비용 예산은 유지한다.

운영 DB·홈 설정·자격·바이너리를 개발 명령으로 편집하지 않는다. 역사 events/run/commit은 지우지 않고 과거 blocked를 자동 시작하지 않는다. 외부 청구 대사·응답 없는 전송의 정확한 비용·비등록 자료 수집·원본 DB 복사 동일성·더 오래된 판본으로의 임의 수동 다운그레이드는 제외한다. 선행 G-456 카드 조회 차단·실제 키 미확인은 §1-10과 §5.2의 구현/검토 확인으로 구별하며 다른 도구로 우회 조회하지 않는다.

이번 공동 개정은 미완료 사양의 보존 충돌과 실제 소비 순서를 함께 고친다. 완료 Task와 실행 중 fresh-attempt/attempt-return의 정의·후보는 보존한다. 명령 무출력/사람 답 대기·기존 결과·사용자 비용 선택은 바꾸지 않고, 아래 Task의 변경된 완료 조건·직접 선행·소비 계약을 적용한다.

## 7. Task

width: tasks 11 chain 6 start 1 review-deps 2

위 width는 등록 카드와 core/graph/width.go의 정의에 따른 로컬 정적 대조이며 save_draft 실행 결과를 주장하지 않는다.

1. **`open-run` — run의 토큰·누적시간 종료를 없앤다** (~230줄) — 읽기: 설계 §0·2·3.1, DESIGN §3·4.9·7.2·7.5·7.6·12.6·12.7·20.3 및 전체안의 9번 책임·§3.1의 공동 개정. 부족한 것: 1-1·1-11. 공용 loop·checkpoint·preflight·lane/원인 판정의 활성 종료를 제거하고 비서 승인 대기·압축·정리자 지시도 같은 수명으로 맞춘다. 현재 base의 실패 판단·attempt/모델/대화 동작을 보존한다. 아직 끝나지 않은 6·10번의 전체 결과를 요구하지 않는다. 완료 조건 테스트: TestRunLimits·TestAgentLoop·TestCompaction·TestDesignConversation에서 종전 토큰/시간을 넘는 진행·부모 취소/합류·무진전·실제 context 초과·checkpoint 사용량을 검사한다. 검토자는 9번의 독립 제거 책임과 완료된 결정 계약만 소비하는 직접 선행을 대조하며 새 스케줄러 정책은 만들지 않는다. 허용 경로: core/agent/loop.go, core/agent/compaction_run.go, core/agent/contract_, core/engine/stages.go, core/engine/chat_checkpoint.go, core/engine/contract_, roles/implementer/agent.md, roles/reviewer/agent.md, roles/cause/agent.md, roles/curator/agent.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md, docs/core/OPERATOR-BRIEF.md, docs/core/TESTS.md. touches: core/agent/loop.go, core/agent/compaction_run.go, core/engine/stages.go, core/engine/chat_checkpoint.go, roles/implementer/agent.md, roles/reviewer/agent.md, roles/cause/agent.md, roles/curator/agent.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md, docs/core/OPERATOR-BRIEF.md. deps: decide-and-record/goal-review. 소비 계약: 완료된 결정·경로 확장 기록을 보존한다. 미완료 6·10번 전체 리뷰는 이 Task의 입력이 아니다.
brief — 이유: 토큰·시간 제거를 후속 Goal의 예산 보존 때문에 늦추면 전체 단순화 순서가 뒤집힌다. 결과: 완료된 결정 계약 뒤에 공용 실행의 시간·토큰 종료를 없앤다. 방법: 실제 소비 선행만 유지하고 취소 가능한 공용 부모 context를 쓴다.

규칙: unbounded-runs 설계 §0·2·3.1·6·7과 위 DESIGN 절 및 지정 선행 사양을 읽고 해당 동작 절을 같은 Task에서 고친다. 이미 done인 결정 계약 뒤에 토큰·시간 제거를 시작한다. 현재 횟수 정책과 별도 코드 예산 제거를 이 Task로 끌어오지 않는다. 다른 I/O·gate·사람 답 대기·현재 attempt 정책은 바꾸지 않는다. 전체 검사는 gate가 한다. 임시 환경/주입 Clock을 쓰고 실행하지 않은 검사를 통과로 보고하지 않는다.

2. **`drop-run-allowance` — 실행 한도 설정과 이월 산술을 지운다** (~290줄) — 읽기: 설계 §2, DESIGN §3·7.6·7.8·11.1·11.3·15.5. 부족한 것: 1-2. max_total_tokens·max_run_duration·승인 배수·stageSpent 소비 차감을 제거하고 실제 사용량·PriorTarget·대화를 남긴다. 완료 조건 테스트: ContinuedBudget을 ContinuedUsage로 개명하고 RunLimits·Restart·SettingsReload·캐시 계약에서 긴 과거 run 뒤 재진입/전환/압축과 Tried·Refresh를 검사한다. 허용 경로: core/agent/types.go, core/agent/loop.go, core/agent/compaction_run.go, core/agent/contract_, core/config/config.go, core/config/contracts_test.go, core/config/unknown_contract_test.go, core/engine/budget.go, core/engine/attempt.go, core/engine/stages.go, core/engine/restart, core/engine/conflict.go, core/engine/merge_continue.go, core/engine/compare.go, core/engine/lanes.go, core/engine/types.go, core/engine/line_budget.go, core/engine/contract_, core/engine/contracts_test.go, cmd/theora/run.go, docs/core/design/07-agent.md, docs/core/design/11-config.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/agent/types.go, core/agent/loop.go, core/agent/compaction_run.go, core/config/config.go, core/engine/budget.go, core/engine/attempt.go, core/engine/stages.go, core/engine/restart_runs.go, core/engine/restart.go, core/engine/restart_stages.go, core/engine/conflict.go, core/engine/merge_continue.go, core/engine/compare.go, core/engine/lanes.go, core/engine/types.go, core/engine/line_budget.go, cmd/theora/run.go, docs/core/design/07-agent.md, docs/core/design/11-config.md, docs/core/design/15-engine.md. deps: open-run.
brief — 이유: 종료를 없앤 뒤 계산/설정이 남는다. 결과: 관측을 종료 권한으로 쓰지 않는다. 방법: 이월 계산만 걷고 대화/캐시를 유지한다.

규칙: unbounded-runs 설계 §2·6·7과 위 DESIGN 절을 읽고 변경 절을 같은 Task에서 고친다. 실제 사용량·캐시·대화 복원을 한도 산술과 구별한다. 전체 검사는 gate가 한다. 필요한 계약만 바꾸고 DESIGN §3.3을 지킨다.

3. **`drop-size-check` — 규모 강제를 게시보다 먼저 없앤다** (~290줄) — 읽기: 설계 §3.2·3.3, DESIGN §3·1.2·4.3-1·4.7·4.8·6.6·7.7·12.2·12.8, REVIEW-PROTOCOL §2·§4. 부족한 것: 1-3·1-6. repository 규모 강제와 엔진 prepare/gate/merge 강제·새 승인·환경 전달/packet을 함께 제거하되 역사 grant 게시·파일 불변·parser는 다음 Task까지 유지한다. commitLineBudget의 측정 호출도 제거한다. 완료 조건 테스트: CodeBudget의 강제 계약과 RepositoryPolicy의 PolicyLineBudget·PolicyTableCount 및 BudgetMeasurement의 PolicyUsesBudgetFile 행은 명시 폐지한다. Merge·MergedGate·Retro·Packet·GateEnvironment 계약에 증가 후보/이동한 main·역사 grant·구조 위반·gate 실패·TheoraRules/회고 관측을 검사한다. 허용 경로: core/policy/contracts_test.go, core/policy/source_contract_test.go, core/engine/line_budget.go, core/engine/line_merge.go, core/engine/line_packet.go, core/engine/attempt.go, core/engine/stages.go, core/engine/restart_stages.go, core/engine/scheduler.go, core/engine/retro_packet.go, core/engine/types.go, core/engine/contract_, core/engine/contracts_test.go, core/agent/packet.go, core/agent/contract_, core/gate/gate.go, core/gate/contracts_test.go, cmd/theora/line_budget.go, cmd/theora/run.go, cmd/theora/engine_host_contract_test.go, roles/implementer/theora.md, roles/reviewer/theora.md, roles/implementer/skills/gate-failure.md, roles/implementer/skills/store-and-config.md, docs/core/design/01-scope.md, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/06-gate.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/REVIEW-PROTOCOL.md, docs/core/OPERATOR-BRIEF.md, docs/core/TESTS.md. touches: core/engine/line_budget.go, core/engine/line_merge.go, core/engine/line_packet.go, core/engine/attempt.go, core/engine/stages.go, core/engine/restart_stages.go, core/engine/scheduler.go, core/engine/retro_packet.go, core/engine/types.go, core/agent/packet.go, core/gate/gate.go, cmd/theora/line_budget.go, cmd/theora/run.go, roles/implementer/theora.md, roles/reviewer/theora.md, roles/implementer/skills/gate-failure.md, roles/implementer/skills/store-and-config.md, docs/core/design/01-scope.md, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/06-gate.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/REVIEW-PROTOCOL.md, docs/core/OPERATOR-BRIEF.md. deps: drop-run-allowance.
brief — 이유: 소비자가 남은 채 게시를 지우면 중간 main이 막힌다. 결과: 모든 규모 강제가 먼저 사라지고 기존 검사는 남는다. 방법: 정책/엔진의 강제 소유를 함께 걷고 역사 게시는 유지한다.

규칙: unbounded-runs 설계 §3·6·7과 위 DESIGN 절/검토 절을 따른다. 같은 Task에서 §1.2 표 상한과 REVIEW-PROTOCOL의 강제 요구를 맞추되 파일 보호는 plain-merge 전까지 남긴다. 예산 파일·gate 정의를 고치지 않는다. 전체 검사는 gate가 한다. 구조 검사·TheoraRules·회고 관측은 유지한다.

switch_on_merge: true. 후속은 이 Task의 병합 commit을 포함한 실제 엔진에서만 시작한다. 원래 R/C 관측 원문 제출 의무도 유지한다.

4. **`plain-merge` — 예산 commit 없이 후보를 병합한다** (~230줄) — 읽기: 설계 §3.2·3.3, DESIGN §3·4.3-6·4.8·9.3·9.4·10.3·11.3·14.1, REVIEW-PROTOCOL §3. 부족한 것: 1-3·1-4·1-6. Budget commit·Git API·파일 불변·예산 전용 revert 보호를 제거한다. docs/design 보호·검증 기록·push는 유지하고 예산 파일은 아직 지우지 않는다. 완료 조건 테스트: Merge·MergedGate·FakeGitContract·GitSmoke·GoalRevert에서 증가 후보/움직인 head·충돌·실패 재진입·게시 결과를 검사하고 Budget commit/diff 전용 행은 명시 폐지한다. 허용 경로: core/engine/line_merge.go, core/engine/line_scope.go, core/engine/line_budget.go, core/engine/merge.go, core/engine/merge_gate.go, core/engine/compare.go, core/engine/stages.go, core/engine/capture_sync.go, core/engine/types.go, core/engine/fake_, core/engine/contract_, core/engine/contracts_test.go, core/gitops/budget_commit.go, core/gitops/revert.go, core/gitops/smoke_, cmd/theora/goal_revert.go, cmd/theora/goal_revert_test.go, roles/implementer/skills/engine-tests.md, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/09-git.md, docs/core/design/10-cli.md, docs/core/design/11-config.md, docs/core/design/14-checks.md, docs/core/REVIEW-PROTOCOL.md, docs/core/TESTS.md. touches: core/engine/line_merge.go, core/engine/line_scope.go, core/engine/line_budget.go, core/engine/merge.go, core/engine/merge_gate.go, core/engine/compare.go, core/engine/stages.go, core/engine/capture_sync.go, core/engine/types.go, core/gitops/budget_commit.go, core/gitops/revert.go, cmd/theora/goal_revert.go, roles/implementer/skills/engine-tests.md, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/09-git.md, docs/core/design/10-cli.md, docs/core/design/11-config.md, docs/core/design/14-checks.md, docs/core/REVIEW-PROTOCOL.md. deps: drop-size-check.
brief — 이유: 강제 제거 뒤 역사 게시와 보호만 남는다. 결과: 검증된 후보만 일반 병합한다. 방법: integrationCandidate와 기존 Git 경계의 예산 분기만 걷는다.

규칙: unbounded-runs 설계 §3·6·7과 지정 DESIGN/검토 절을 읽고 같은 Task에서 동기화한다. §10.3 되돌리기 보호 문장도 여기서 고친다. docs/design 보호·base gate·독립 검토·push 순서를 바꾸지 않는다. 전체 검사는 gate가 한다. 실제 Git은 기존 스모크 허용 파일만 쓴다.

5. **`drop-grants` — 예산 승인과 전용 실패 전이를 지운다** (~300줄) — 읽기: 설계 §2·3, DESIGN §3·4.2·4.7·4.8·4.10·7.3·7.6·10.4·12.4·18.6·20.3 및 직접 선행 fresh-attempt/attempt-return의 공통 소모·원천/소비 준비 계약. 부족한 것: 1-5·1-11. BudgetGrant·task grant·grant_budget·store 승인/UI를 없애고 실제 context 초과를 context_overflow로 구별한다. 역사 행/blocked는 읽고 기존 restart를 유지한다. 공개 task retry·MaxAttempts가 아직 있으면 10번이 제거할 때까지 현재 동작을 유지한다. 이번 Task가 그 제거를 대신하지 않고, 이미 제거된 것을 복원하지 않는다. 완료 조건 테스트: BudgetGrant 계약은 폐지하고 TaskActions·TaskCommands·Restart·RunLimits·RoleFiles·RoleInstructions·관련 콘솔 동작 계약에서 과거 blocked의 수동 restart·새 context 실패가 공통 소모/실패 원천·준비 소비로 연결됨·10번 활성화 전의 현재 횟수/retry와 활성화 뒤 새 attempt 계약 모두에서 동일 분류/한 번 처리됨을 검사한다. 준비 비트 0을 1로 바꾸거나 새 attempt 생산을 먼저 켜지 않는다. 허용 경로: core/graph/model.go, core/graph/transition.go, core/graph/contracts_test.go, core/store/budget.go, core/store/line_budget.go, core/store/tasks.go, core/store/contract_task_actions_test.go, core/store/retro_metrics.go, core/store/contract_retro_metrics_test.go, core/agent/types.go, core/agent/maestro.go, core/agent/loop.go, core/agent/compaction_run.go, core/agent/contract_, core/engine/budget_maestro.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/attempt.go, core/engine/restart_stages.go, core/engine/cache_refresh.go, core/engine/contract_, core/engine/contracts_test.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/ui.go, cmd/theora/console_api.go, cmd/theora/console_log_summary.go, cmd/theora/budget_contract_test.go, cmd/theora/language_log_contract_test.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console_route_, roles/maestro/agent.md, core/lang/, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/graph/model.go, core/graph/transition.go, core/store/budget.go, core/store/line_budget.go, core/store/tasks.go, core/agent/types.go, core/agent/maestro.go, core/agent/loop.go, core/agent/compaction_run.go, core/engine/budget_maestro.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/attempt.go, core/engine/restart_stages.go, core/engine/cache_refresh.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/ui.go, cmd/theora/console_api.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/console.js.d/50-detail.js, roles/maestro/agent.md, core/lang/en/detail.json, core/lang/en/talk.json, core/lang/ja/detail.json, core/lang/ja/talk.json, core/lang/zh-Hans/detail.json, core/lang/zh-Hans/talk.json, core/lang/zh-Hant/detail.json, core/lang/zh-Hant/talk.json, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md. 언어 영역은 detail·talk다. deps: plain-merge, fresh-attempt/attempt-return. 소비 계약: 예산 게시 제거 뒤, 실제 실행에 포함된 실패 source/공통 분류·판단/적용 우선 판독 준비를 재사용한다.
brief — 이유: 사용하지 않는 승인 표면이 남는다. 결과: 예산 승인을 요구하지 않고 현재 실패 정책과 과거 기록은 유지한다. 방법: graph/store의 공통 분류·전이와 기존 restart를 쓴다.

규칙: unbounded-runs 설계 §2·3·6·7과 위 DESIGN 절/선행 계약을 읽고 같은 Task에서 고친다. UI 디자인 표준·UI/UX 원칙을 따른다. 예산 전용 경로만 폐지하고 준비된 공통 소모 분류·source 검증·같은-attempt continuation과 역사 로그 읽기를 유지한다. 실제 context 초과를 공통 분류에 추가하며 stage별 목록을 복제하지 않는다. 현재 횟수/retry를 10번보다 먼저 없애거나 이미 제거된 것을 복원하지 않는다. 전체 검사는 gate가 한다. 과거 DB 검사는 임시 DB에서 한다.

switch_on_merge: true. 후속은 이 Task의 병합 commit을 포함한 실제 엔진에서만 시작한다. 원래 R/C 관측 원문 제출 의무도 유지한다.

일반 실패 소유 보존: 현재 core/engine/line_budget.go의 failureEvent는 예산 처리와 일반 AttemptFailed/MaxAttempts 전달을 함께 소유한다. 예산 분기를 걷을 때 일반 실패 이벤트 조립은 허용된 기존 core/engine/attempt.go의 실제 실패 소유점으로 옮겨 보존하고 호출자를 연결한다. 새 wrapper나 별도 실패 분류를 만들지 않는다. 후속 파일 삭제가 일반 실패 전이를 함께 지우면 안 된다.

6. **`drop-budget-file` — 미사용 예산 파일과 파서를 지운다** (~240줄) — 읽기: 설계 §3, DESIGN §3·6.1·12.2·12.8·15.4. 부족한 것: 1-4·1-6. 실제 실행 R의 선행 C 포함을 편집 전/재진입 때 확인한 뒤 theora.budget.json·ReadBudget/ParseBudget·repositoryBudget과 미사용 예산 DTO를 지운다. 측정은 SourceLines와 SourceMeasurement 계약으로 남긴다. 완료 조건 테스트: BudgetMeasurement의 parser 계약은 폐지/SourceMeasurement로 개명하고 RoleFiles·RoleInstructions·Retro 계약에서 파일 없는 후보/병합·구조 측정·TheoraRules를 확인한다. 허용 경로: theora.budget.json, core/policy/budget.go, core/policy/repository_budget.go, core/policy/contracts_test.go, core/engine/line_budget.go, core/engine/types.go, core/engine/retro_packet.go, core/engine/contract_, cmd/theora/line_budget.go, cmd/theora/engine_host_contract_test.go, core/agent/contract_role_files_test.go, core/agent/contract_role_instructions_test.go, roles/designer/theora.md, roles/implementer/theora.md, roles/reviewer/theora.md, docs/core/design/03-budgets.md, docs/core/design/12-roles.md, docs/core/OPERATOR-BRIEF.md, docs/core/TESTS.md. touches: theora.budget.json, core/policy/budget.go, core/policy/repository_budget.go, core/engine/line_budget.go, core/engine/types.go, core/engine/retro_packet.go, cmd/theora/line_budget.go, roles/designer/theora.md, roles/implementer/theora.md, roles/reviewer/theora.md, docs/core/design/03-budgets.md, docs/core/design/12-roles.md, docs/core/OPERATOR-BRIEF.md. deps: drop-grants.
brief — 이유: 강제와 게시 제거 뒤 파일/파서만 남는다. 결과: 예산 파일 없이 gate와 구조 관측이 돈다. 방법: 지원 실행 판본을 확인하고 마지막 미사용 계약을 걷는다.

규칙: unbounded-runs 설계 §3·6·7과 위 DESIGN 절을 읽고 같은 Task에서 고친다. 실행 R/C 미확인을 선행 done으로 대신하지 않고 기존 질문 경계로 보고한다. 예산 파일 삭제는 여기서만, 대체 상한/파일·gate 약화는 없다. 전체 검사는 gate가 한다. 운영 자료는 직접 변경하지 않는다.

구조 분리 경로 갱신: 실제 소유 선언을 수정하는 `core/engine/deps.go`를 allowed/touches에 포함한다. 기존 파일에 남은 계약·상태·routing 책임의 경로는 유지한다. 결과·checks·deps·예산 정책은 바꾸지 않는다. 근거: feature-owned-files의 완료된 선언/쓰기 소유 분리와 path-audit-stage1·stage2의 실제 이동 심볼 대조.

소유 확인: drop-grants가 일반 failureEvent/AttemptFailed 조립을 기존 실패 소유점으로 옮겨 보존한 실제 source를 확인한다. core/engine/line_budget.go 삭제로 아직 10번이 제거하지 않은 MaxAttempts 전달이나 일반 실패·같은-attempt continuation이 사라지면 안 된다. 이미 이동한 소유를 다시 복제하지 않는다.

7. **`jev-audit` — 감사 행에 중앙 호출 식별을 붙인다** (~240줄) — 읽기: 설계 §4.1·4.2, DESIGN §3·5.1·5.2·5.5·12.9. 부족한 것: 1-7·1-8. judge_usage의 nullable spend_key·spend_at·estimated_usd와 선택적 읽기/쓰기·Open 보충/명시 열 재구성을 준비한다. 호출 생산자는 아직 바꾸지 않는다. 완료 조건 테스트: 새 TestJevAudit에서 열 없는 읽기 전용 DB·구 열린 연결 INSERT·새/구 writer 재open·부분 값 거부·동시 Open/실패 rollback·purpose 재구성의 id/다음 id를 검사한다. 허용 경로: core/store/schema.sql, core/store/store.go, core/store/judge_usage.go, core/store/judge_usage_rebuild.go, core/store/jev_audit.go, core/store/jev_audit_test.go, core/store/read.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/store/schema.sql, core/store/store.go, core/store/judge_usage.go, core/store/judge_usage_rebuild.go, core/store/jev_audit.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md. deps: 없음.
brief — 이유: 시각만으로 중앙 기록 여부를 알 수 없다. 결과: 새 호출은 원장과 연결되고 구 writer도 계속 쓴다. 방법: 기존 감사 표의 선택 열과 명시 열 INSERT를 쓴다.

규칙: unbounded-runs 설계 §4·6·7과 위 DESIGN 절을 읽고 같은 Task에서 고친다. 준비 API만 제공하고 생산자 연결은 다음 Task로 미룬다. 구 writer를 새 기록으로 추정하지 않는다. 전체 검사는 gate가 한다. 임시 DB와 실제 재open/rollback을 검사한다.

8. **`jev-ledger` — 홈에 월 지출과 경고를 기록한다** (~290줄) — 읽기: 설계 §4.1·5.2, DESIGN §3·5.1·5.2·5.5·12.9. 부족한 것: 1-7·1-10. 홈 jev_spend 표 하나와 usage/import의 같은 키 검증·월 합계·warning 원자 기록을 만든다. 시각 cutover는 만들지 않으며 새 호출 연결은 다음 Task다. 완료 조건 테스트: 새 TestJevSpend에서 재open·동시 writer·동일/다른 자료 키 충돌·UTC 월 경계·90%·0·비유한/음수·transaction 실패·구 행/연결 행의 멱등 합계를 검사한다. 허용 경로: core/store/schema.sql, core/store/jev_spend.go, core/store/jev_spend_test.go, core/store/changes.go, core/store/read.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/store/schema.sql, core/store/jev_spend.go, core/store/changes.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md. deps: jev-audit, drop-size-check.
brief — 이유: 프로젝트 합계는 PC 월 사건을 소유하지 못한다. 결과: 비용과 사건이 재시작/등록 해제에도 남는다. 방법: 기존 홈 Store transaction에 표 하나를 더한다.

규칙: unbounded-runs 설계 §4.1·5.2·6·7과 위 DESIGN 절을 읽고 같은 Task에서 고친다. 추가 표는 하나이고 새 저장소/worker는 만들지 않는다. 전체 검사는 gate가 한다. 응답뿐 아니라 재open의 영속 합계와 실패 rollback을 검사한다.

표 추가 경계: 직접 선행 drop-size-check의 switch_on_merge 실행 포함 검사가 끝난 뒤에만 시작한다. 새 표를 통과시키려고 예산 상한을 증액하거나 파일을 먼저 지우지 않는다.

9. **`jev-spending` — 모든 Jev 호출에 PC 월 상한을 적용한다** (~300줄) — 읽기: 설계 §4, DESIGN §3·11.4·12.9·14.2·15.5. 부족한 것: 1-7·1-9. liveJudge의 admission/결과와 engine 감사 메타데이터를 연결하고 현재 월 감사 재조사로 구 writer 늦은 행/복귀 행도 수집한다. 기본 $5/명시 0과 임시 HOME 전 경로 고정을 적용한다. 완료 조건 테스트: JudgeAdmission·JudgeSettings·uicheck와 새 TestJevCalls에서 두 프로젝트+직접 호출 합계, 새 CLI→구 엔진 늦은 완료→재관찰, 구 writer로 복귀, 중앙+감사 동시/반대 기록·중앙 실패 뒤 감사 채움, 단가 변경/월 전환/401/읽기 실패·진행 중 초과를 검사한다. 허용 경로: cmd/theora/judge.go, cmd/theora/jev_spend.go, cmd/theora/judge_contract_test.go, cmd/theora/jev_spend_test.go, cmd/theora/engine_host.go, cmd/theora/uicheck.go, cmd/theora/uicheck_contract_test.go, core/config/judge.go, core/config/config.go, core/config/contracts_test.go, core/engine/judge_usage.go, core/engine/types.go, core/engine/contract_judge_usage_test.go, core/engine/contracts_test.go, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/14-checks.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: cmd/theora/judge.go, cmd/theora/jev_spend.go, cmd/theora/engine_host.go, cmd/theora/uicheck.go, core/config/judge.go, core/config/config.go, core/engine/judge_usage.go, core/engine/types.go, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/14-checks.md, docs/core/design/15-engine.md. deps: jev-ledger.
brief — 이유: 프로젝트 admission과 시각 import는 직접/구 호출을 놓친다. 결과: 모든 새 판정이 같은 PC 합계를 본다. 방법: 전송 snapshot·호출 키·감사 재조사를 한 경계로 묶는다.

규칙: unbounded-runs 설계 §4·6·7과 위 DESIGN 절을 읽고 같은 Task에서 고친다. 비서 판정 불가를 자동 허용하지 않고 원장 오류로 요청을 재전송하지 않는다. 전체 검사는 gate가 한다. 실서비스·자격 없이 가짜 경계로 구/새 실행기 공존과 영속 합계를 검사한다.

10. **`limit-settings` — 남길 한도를 기존 설정에 보인다** (~260줄) — 읽기: 설계 §5.1, DESIGN §3·11.3·11.4·11.6·18.9·18.10, UI 디자인 표준·UI/UX 원칙. 부족한 것: 1-9. 월 상한과 max_fix_rounds를 부분 저장·재조회·자동 저장 큐에 연결하고 PC 비용 범위를 보인다. 월 상한 전용 /judge/cap과 기존 limits의 선택 필드를 사용하며 생략은 저장값 유지다. 완료 조건 테스트: ConsoleSettings·JudgeSettings·기존 계정/설정 DOM 계약에서 재로드·무효/생략/409 입력의 파일 보존·비용 확인 취소·늦은 응답/탭 이동 초안 유지를 검사한다. 허용 경로: core/config/limits.go, core/config/judge.go, core/config/contracts_test.go, core/config/settings_contract_test.go, cmd/theora/console_settings.go, cmd/theora/console_judge.go, cmd/theora/console_write.go, cmd/theora/judge_usage.go, cmd/theora/console_judge_contract_test.go, cmd/theora/console_write_contract_test.go, cmd/theora/console_account_, cmd/theora/console_route_settings_test.mjs, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/56-settings-save.js, cmd/theora/console/views.js.d/34-accounts.js, cmd/theora/console/views.js.d/36-compare.js, cmd/theora/console/views.js.d/26-usage.js, core/lang/, docs/core/design/11-config.md, docs/core/design/18-console.md, docs/core/TESTS.md. touches: core/config/limits.go, core/config/judge.go, cmd/theora/console_settings.go, cmd/theora/console_judge.go, cmd/theora/console_write.go, cmd/theora/judge_usage.go, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/56-settings-save.js, cmd/theora/console/views.js.d/34-accounts.js, cmd/theora/console/views.js.d/36-compare.js, cmd/theora/console/views.js.d/26-usage.js, core/lang/en/settings.json, core/lang/ja/settings.json, core/lang/zh-Hans/settings.json, core/lang/zh-Hant/settings.json, docs/core/design/11-config.md, docs/core/design/18-console.md. 언어 영역은 settings다. deps: jev-spending.
brief — 이유: 남는 한도가 파일 편집에 숨어 있다. 결과: 화면에서 비용 범위를 알고 바꾼다. 방법: 기존 부분 저장·설정 초안·직렬 큐를 확장한다.

규칙: unbounded-runs 설계 §5.1·6·7과 위 DESIGN 절·두 UI 기준을 읽고 같은 Task에서 동기화한다. 새 설정 탭·임의 최대치를 만들지 않는다. 전체 검사는 gate가 한다. DOM은 동작만 검사하고 모양은 착륙 뒤 REVIEW-PROTOCOL §8로 확인한다.

11. **`jev-warning` — 기존 월 경고를 중앙 사건으로 잇는다** (~280줄) — 읽기: 설계 §5.2, DESIGN §3·12.9·18.6·18.9·19.2·19.9·19.10, UI 디자인 표준·UI/UX 원칙. 부족한 것: 1-10. 기존 프로젝트 합산 생산자를 교체하고 옛 월 key/project를 PC warning 키에 영속 별칭 연결한다. 선행의 실제 키 원문/fixture도 제출한다. 완료 조건 테스트: 새 TestJevNotice와 기존 알림/푸시 계약에서 기존 월 경고가 있는/없는 journal·키 집합만 남음·등록 해제 출처·구 UI 종료 전 마지막 사건·전환 중단/재open·별칭/새 행 저장 실패·동시 프로젝트·단가/상한 변경·다음 월·기기 위치를 검사한다. 허용 경로: cmd/theora/judge_notice.go, cmd/theora/judge_notice_test.go, cmd/theora/push_notices.go, cmd/theora/push_notices_test.go, cmd/theora/notice_watch.go, cmd/theora/notice_watch_test.go, cmd/theora/push_state.go, cmd/theora/push_devices.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_events.go, cmd/theora/console_inbox.go, cmd/theora/console_write.go, cmd/theora/console_inbox_contract_test.go, cmd/theora/console_push_test.go, cmd/theora/push_devices_test.go, core/lang/, docs/core/design/12-roles.md, docs/core/design/19-notify.md, docs/core/design/18-console.md, docs/core/TESTS.md. touches: cmd/theora/judge_notice.go, cmd/theora/push_notices.go, cmd/theora/notice_watch.go, cmd/theora/push_state.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_events.go, cmd/theora/console_inbox.go, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json, docs/core/design/12-roles.md, docs/core/design/19-notify.md, docs/core/design/18-console.md. 언어 영역은 notice다. deps: telegram-to-push/goal-review, jev-spending.
brief — 이유: 두 비용 생산자와 서로 다른 사건 키는 중복 경고를 만든다. 결과: 같은 월 경고는 전환 전후 한 사건으로 남는다. 방법: 기존 UI journal writer·감시를 중앙 사건 소비자로 바꾸고 옛 키를 잇는다.

규칙: unbounded-runs 설계 §5.2·6·7과 위 DESIGN 절·두 UI 기준을 읽고 같은 Task에서 동기화한다. 선행 제목/제공 사양을 착륙 증거로 쓰지 않고 실제 비용 키 생성 규칙을 재사용한다. 일반 알림·발신 worker를 복제하지 않는다. 전체 검사는 gate가 한다. 영속 별칭/기기 위치를 검사하고 전송 수용과 실제 수신을 구별한다.

선행 소비 계약: jev-spending의 PC 비용 snapshot·월 원장/경고 사건·cap 의미와 telegram-to-push의 완료된 journal/키 인계 계약을 소비한다. 설정 화면/API는 소비하지 않는다. 기존 사건·seq·기기 위치 인계와 UI 종료/합류 의무는 유지한다.

## open-run의 같은 원인 범위

같은 원인 경로: core/engine/answer_wait.go의 continueAnswerWait도 run MaxRunDuration timeout·차감·budget_exhausted:limit를 생산한다. open-run은 이 run 누적시간 제한도 공통 loop/checkpoint와 함께 제거한다. 사람 답의 limits.human_wait 기한과 사용자 취소/합류·캐시 유지 비용은 그대로 둔다.


## 완료된 알림 Goal의 전체 참조 자료

G-456 등록 design은 보충문만 남았으므로, 완료 Goal/Task를 수정하지 않고 원래 기본 본문(3af2cc20a)과 후속 보충(b25412f1f)을 이곳에 함께 보존한다. 아래는 G-456의 과거 계약을 읽기 위한 인용이며 이 Goal에 그 구현을 새로 배정하거나 과거 검사 결과를 현재 통과로 주장하지 않는다. G-476은 비용 생산자 교체와 사건 키 인계만 소유하며 전송/구독/journal 구현은 재사용한다.

### 기본 본문 — 고정 발행 3af2cc20a

> # Telegram 알림을 기기별 PWA 푸시로 바꾼다 (telegram-to-push)
> 
> 사용자는 설치한 Theora 웹 앱에서 기기마다 알림을 켜고 끄며, 대화의 새 답·승인 요청과 운영 알림을 받고 원래 화면으로 이동한다.
> 
> ## 0. 결과
> 
> 원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 3번을 현재 코드로 검토하고 초안을 만드는 것이다. Telegram·보고자 경로를 PWA Web Push로 바꾸되 새 Go 모듈을 넣지 않는다. 사양 변경이므로 defect_of는 두지 않는다.
> 
> 사용자 결정:
> - 본문 없는 push를 유지한다. PC에서 내용을 읽지 못하면 ‘Theora에 새 알림이 있습니다’라는 일반 알림을 표시한다.
> - 알림 설정에는 ‘이 기기에서 알림 받기’, ‘이 기기 알림 끄기’, ‘테스트 알림’을 둔다. 여러 기기를 동시에 구독할 수 있고 각 기기에서 자기 구독만 켜고 끈다. 다른 기기를 원격 관리하는 목록은 만들지 않는다.
> - 실제 폰의 설치·권한·잠금 화면 수신 확인은 반영 후 사용자가 자기 환경에서 진행한다. 기종·OS·일정·증거 제출을 등록 전 필수 조건으로 요구하지 않는다. 이 확인은 미실행으로 남기며 자동 검사나 Goal 완료로 실제 수신 성공을 주장하지 않는다.
> - 이슈에서 승인된 조율자 넘김의 푸시 공백을 유지한다. 이 Goal 뒤에는 자동 넘김 분석 대화를 새로 만들지 않고 현재 사람 넘김은 받은편지함에 남긴다. 향후 7번의 escalate 대화 생성은 이 Goal에서 구현하지 않는다.
> 
> 관찰 가능한 결과:
> 1. 기기 A·B가 서로 독립된 구독을 갖는다. A의 끄기·읽기·구독 만료가 B의 구독과 처리 위치를 바꾸지 않는다.
> 2. 모든 대화의 새 완료 답·표시 안내·오류와 활성 비서 승인 요청을 알린다. 자기 입력·스트리밍 조각·사용자 중지 자체는 알림으로 만들지 않는다. 엔진이 만든 전달 대화의 첫 입력도 새 메시지다.
> 3. Jev의 양수 월 상한에 대한 90% 도달은 UTC 월별 한 사건으로 알린다. 상한 기본값·설정 화면 변경은 9번의 범위이며 이 Goal은 현재 설정된 상한을 읽는다. 부모의 반복 실패와 §19.6의 비사용자 엔진 정지도 알린다. 기존 받은편지함과 Goal issue 사본은 유지한다.
> 4. push는 VAPID 인증된 빈 HTTP 본문이다. service worker가 같은 출처의 `/api/notices`를 읽어 알림을 표시하고, 클릭하면 출처 프로젝트를 포함한 대화·설정·보드 화면으로 간다. 조회 실패에도 알림은 표시한다.
> 5. Telegram 송수신·설정 경로와 보고자 실행·설정·전용 표를 제거한다. 기존 대화·초안·Goal·Task·run·events·사용량 및 대화 생성 중복 방지 기록은 잃지 않는다.
> 
> 검증:
> - 검토 전: 구현자가 임시 HOME·임시 DB·가짜 HTTP 경계·주입 시각/ticker로 §8의 계약 테스트를 수행한다. 전체 검사는 gate가 한다. 기존 theora.gate.json의 build·vet·affected 테스트·구조 검사·uicheck를 바꾸지 않는다. 별도 Task checks는 []다. 이 설계 대화에서는 빌드·테스트·gate를 실행하지 않았다.
> - 착륙 뒤 화면: 운영 세션이 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 신판본 UI를 1440×900·1024×768·390×844와 라이트·다크로 확인한다. [UI 디자인 표준](../../docs/core/ui-design-standard.md)·[UI/UX 원칙](../../docs/core/uiux-principles.md)의 영향 범위와 미확인 항목을 revision·환경·캡처와 함께 `.theora/evidence/telegram-to-push/`에 남긴다.
> - 착륙 뒤 실제 수신: 사용자가 자기 폰·Tailscale HTTPS 환경에서 여러 기기, 한 기기만 끄기, 앱 종료 상태, PC 조회 실패의 일반 알림, 클릭 이동을 확인한다. 아직 미확인이다.
> 
> ## 1. 부족한 것과 근거
> 
> checkout main의 직접 확인 기준은 `f64834385cfa6af68bddae8ec6f5cc6aff141979`다. 아래 파일을 이 판본 수정 전에 직접 다시 확인했다.
> 
> 1-1. 설치 manifest는 scope `/`, standalone이다(`cmd/theora/console_manifest.go:12–22`). 그러나 DESIGN은 worker를 두지 않는다(`docs/core/design/18-console.md:28`). 설치 자산을 재사용하고 push-only worker를 더한다.
> 1-2. 알림 데이터·화면은 Telegram 하나다(`cmd/theora/console_settings.go:101–112`, `cmd/theora/console/views.js.d/44-settings.js:11`). 기기별 구독·journal·발신/조회 격리가 필요하다. control 보유 GET 진입점은 `cmd/theora/ui.go:85–92`이고 일반 조회에는 control이 없다(`cmd/theora/console_api.go:108,288`). 새 상태 소유 GET은 그 진입점에서 연결한다.
> 1-3. DataVersion·60초 안전망·자동 넘김 생성·전송이 Telegram 감시에 묶여 있다(`cmd/theora/ui_lifecycle.go:334–355,357–415`). 감시 하나를 재사용한다.
> 1-4. 새 대화/전달의 삭제 표식은 telegram_messages에 쓴다(`core/store/assistant.go:133–177`). 넘김 생성과 소유 표식도 같은 표에 쓰며(`core/store/assistant.go:180–219`, `core/store/design_chats.go:565–579`), 엔진 소유 확인·지시 기록도 이 표를 쓴다(`core/engine/assistant.go:172–196`). 전환 중 reader/writer의 저장 사실을 분리하면 중복 방지와 권한이 깨진다.
> 1-5. 자동 넘김 생성은 telegramBot 메서드다(`cmd/theora/handover_chat.go:40–50`). 생성은 제거하되 기존 대화·소유 권한·받은편지함은 유지한다.
> 1-6. 보고자는 별도 job·예약 run을 열고(`core/engine/brief.go:30–71`), Open은 예약 Task를 만들며(`core/store/store.go:58–64`), 설정에도 포함된다(`core/config/config.go:72–80`). 실행·설정 소비자를 먼저 없앤다.
> 1-7. 콘솔 일반 사건 요약이 보고자 패키지를 부른다(`cmd/theora/console_log_summary.go:490–508`). 필요한 요약을 옮긴 뒤 패키지를 지운다.
> 1-8. Jev는 월 상한에서 차단·경고하지만 90% 알림은 없다(`core/engine/judge_usage.go:111–132`). 비용 산정과 UTC 월 집계를 재사용한다.
> 1-9. UI가 polling·알림의 시작·취소·합류를 소유한다(`cmd/theora/ui_lifecycle.go:63–67,79–100`). 삭제 계약의 선언 파일도 필요하다: `cmd/theora/contracts_test.go:810,817,826`, `core/engine/contracts_test.go:264`, `core/store/contract_telegram_chat_test.go:12`.
> 1-10. Tailscale HTTPS는 평문 HTTP UI에 전달되고(`docs/core/design/18-console.md:15–17`, `cmd/theora/ui_lifecycle.go:68–70`), 기존 Origin 판정도 `.ts.net`에는 HTTPS를 명시한다(`cmd/theora/ui.go:96–101`). backend scheme·TLS·전달 헤더로 앱 origin을 만들면 안 된다.
> 1-11. Open은 schema 적용 뒤 보충 변경을 실행하고(`core/store/store.go:44–64`), 새 등록 경로의 기존 DB도 연다(`cmd/theora/project_registry.go:172–182`). 중간 VIEW가 없는 DB도 최종 Open으로 직접 이전해야 한다. drop-notice-tables가 해결한다.
> 1-12. Open은 호출마다 전체 schema를 적용하며(`core/store/store.go:44–54`) 그 안에는 두 전용 표 생성문이 있다(`core/store/schema.sql:64–70`). 외부 프로젝트 쓰기는 새 Store.Open을 호출한다(`cmd/theora/console_project_detail.go:123–128,151–171`). 자동 빠른 실패 복귀도 직전 바이너리를 띄운다(`docs/core/design/15-engine.md:38–40`). 따라서 이미 열린 연결의 SQL만 맞아서는 부족하다. 최종 TABLE을 다시 여는 직전 지원 판본의 schema 설치·보충 변경도 전용 표·VIEW·trigger·예약 행을 재생성하지 않도록 먼저 준비해야 한다. notice-open과 drop-notice-tables가 함께 해결한다.
> 
> 외부 프로토콜 근거는 [WebKit iOS Web Push](https://webkit.org/blog/13878/web-push-for-web-apps-on-ios-and-ipados/), [표시 요구](https://webkit.org/blog/12945/meet-web-push/), [RFC 8030](https://www.rfc-editor.org/rfc/rfc8030), [RFC 8292](https://www.rfc-editor.org/rfc/rfc8292)다. 실제 폰의 Tailscale 백그라운드 연결은 측정하지 않았다.
> 
> ## 2. 소유권·저장·기기별 대상
> 
> 새 core 패키지·역할·Go 모듈은 만들지 않는다. consoleControl이 홈 기기 설정·journal·HTTP 전송·감시를 소유한다. core/store는 대화/승인 조회와 대화 표식 transaction을 소유한다.
> 
> - 홈 `config/push.json`: VAPID P-256 개인 키와 구독 배열. 구독은 id·origin·endpoint·시작 journal 번호다. id는 정규화한 origin과 endpoint의 SHA-256이다. 개인 키·endpoint는 자격 자료이며 공개 응답·로그·오류에 넣지 않는다. 브라우저에는 공개 키와 자기 id만 준다. payload 암호화용 p256dh·auth는 저장하지 않는다.
> - 홈 `data/push.json`: 단조 증가 seq, `(project,event key)` 중복 방지 집합, journal, 기기별 발신 위치. 행은 `seq,key,project,title,body,url,target`이다. target은 빈 문자열이면 전체 활성 기기, 아니면 구독 id 하나다. 일반 사건은 전체, 테스트는 요청 기기다. target은 서버가 정한다.
> - 사건 key·seq·본문·target을 한 파일 교체로 저장하고 성공한 뒤 전송한다. 구독 시작 번호는 설정 등록에 함께 저장한다. 활성 구독 재요청은 시작 번호를 밀지 않고 해제 후 재등록은 그 이후부터 받는다. 등록 전 답은 소급 발송하지 않는다.
> - 디렉터리 0700·파일 0600·고유 임시 파일+rename과 UI 소유 mutex를 쓴다. 네트워크 동안 전역 설정 잠금을 잡지 않는다. 손상·I/O 실패는 빈 값으로 덮지 않는다. journal 정리 worker·자동 만료·측정하지 않은 상한은 넣지 않는다.
> 
> 조회·발신은 같은 대상 판정을 쓴다. 기기 d의 후보는 등록 시작 번호와 처리 위치 뒤이며 `target=='' || target==d`인 행이다. 다른 기기용 본문·url을 반환하거나 전송 계기로 쓰지 않는다.
> 
> 검사에서 journal 현재 번호 J를 고정한다. 기기 위치 S 이후 J까지 대상이 없으면 push 없이 위치만 J로 저장한다. 대상이 있으면 빈 push 한 번을 보내고 수용될 때만 J로 저장한다. 실패는 전진하지 않는다. 제외된 seq는 대상이 바뀌지 않으므로 건너뛸 수 있다. J 이후 새 사건은 다음 검사 대상이다. A 테스트만으로 B를 깨우지 않는다.
> 
> 브라우저 표시 위치와 서버 발신 위치는 별개다. notices GET은 journal·발신 위치·다른 기기·받은편지함 숨김·unread를 바꾸지 않는다. 서비스 수용 뒤 기록 전 중단은 재전송될 수 있고 안정된 tag로 중복 표시를 줄인다. 정확히 한 번 수신을 보장하지 않으며 서비스 수용은 폰 수신 성공이 아니다.
> 
> ## 3. 외부 origin·구독·전송 HTTP
> 
> ### 외부 앱 origin
> 
> push_origin.go의 한 함수가 모든 push GET/POST와 VAPID sub의 origin을 정한다. 기존 Host·Funnel 검사를 통과한 포트 없는 `.ts.net` Host는 `https://<정규화한 Host>`다. backend TLS·URL scheme·Forwarded·X-Forwarded-Proto·X-Forwarded-Host·본문 origin을 근거로 쓰지 않는다. DNS 이름은 소문자로 정규화하고 허용 Host 집합은 넓히지 않는다.
> 
> 로컬 HTTP 콘솔은 유지하지만 이번 폰 push의 구독 origin은 아니다. 로컬 GET /api/push는 supported=false·비활성 상태만 주고 다른 origin 구독은 보이지 않는다. 로컬의 다른 push 경로는 부작용 없이 409다. HTTP 주소를 VAPID sub로 쓰거나 로컬 브라우저 push 지원을 더하지 않는다.
> 
> 공통 Host/Origin/Funnel과 민감 GET/설정 POST의 Sec-Fetch-Site 검사를 적용한다. Origin이 있으면 canonical HTTPS origin과 같아야 하며 공통 판정이 허용하던 로컬 Origin을 `.ts.net` 구독 origin으로 저장하지 않는다. Origin 생략은 기존 정책을 유지한다. 기기 id로 접근 권한을 넓히지 않는다.
> 
> ### 경로
> 
> - `GET /api/push?device=<id>`: 공개 키와 해당 origin의 자기 상태. device 생략은 미등록. endpoint·개인 키·다른 기기 목록은 주지 않는다.
> - `POST /settings/push/subscribe {endpoint}`: 검증·baseline 동기화 뒤 origin+endpoint별 멱등 등록하고 `{device,after}`를 준다. 활성 구독의 재요청은 시작 위치를 바꾸지 않는다.
> - `POST /settings/push/unsubscribe {device}`: 해당 origin의 그 구독만 해제한다. 없음은 멱등 성공, 다른 origin은 404다. 해제를 저장하고 진행 중 기기 전송을 취소·합류한 뒤 응답한다. 늦은 결과가 구독을 살리거나 재등록 상태를 덮지 못한다. 브라우저는 서버 해제 뒤 unsubscribe하고 실패를 구분한다. 이미 수용된 push는 회수하지 못한다.
> - `POST /settings/push/test {device}`: 해당 id로 target을 고정한 새 테스트 사건을 기록하고 같은 빈 push 경로를 쓴다. target·origin을 입력으로 받지 않으며 발신·조회 모두 격리한다. 성공은 서비스 수용이다.
> - `GET /api/notices?device=<id>&after=<seq>`: 시작 시 journal 번호 J를 고정하고 기기의 시작 위치/after 이후 J까지 대상 행만 준다. through=J는 제외된 행도 포함한다. 공개 행은 `seq,key,project,title,body,url`이며 다른 기기 target은 노출하지 않는다. 음수·비정수·J 초과·중복/미지 query는 400, 없거나 다른 origin 기기는 404다. 사라진 대화/출처는 안전한 현재 화면 이동으로 처리하며 GET으로 승인·완료·읽음을 처리하지 않는다.
> 
> GET은 ui.go의 control 보유 분기에서 control의 읽기 handler로 연결하고 쓰기는 기존 action 경계를 쓴다. 전역 상태를 새로 숨겨 넣지 않으며 응답은 no-store다.
> 
> ### 빈 전송
> 
> 표준 crypto/ecdsa·elliptic·rand·sha256·encoding/json·base64·net/http로 VAPID를 만든다. ES256 aud는 endpoint origin, exp는 RFC 8292의 24시간 이내, sub는 canonical HTTPS 앱 origin, 서명은 고정 폭 R||S base64url이다. 본문 길이는 0이고 TTL은 RFC 8030의 정수 헤더다. 새 포맷·SDK는 없다.
> 
> endpoint는 자격정보·fragment 없는 절대 https와 기본 포트이며 `fcm.googleapis.com`, `updates.push.services.mozilla.com`, `push.apple.com`의 하위 host만 받는다. IP literal·임의 host·로컬/사설 주소·redirect를 거부하고 실제 dial에서도 주소를 검사한다. endpoint가 섞인 오류/응답 본문은 노출하지 않는다. 2xx만 수용, 404/410은 그 구독만 해제, 다른 실패는 위치를 유지하고 기존 감시의 다음 깨어남에 시도한다. UI ctx·기존 10초 HTTP 경계를 쓰며 새 즉시 재시도 루프는 없다.
> 
> ## 4. 사건과 감시
> 
> design_notices.go는 저장된 완료 턴·활성 비서 승인을 읽는다. 완료는 answer·notice·error·delivery의 기존 판정과 맞추고 unread와 무관하다. 낮은 turn id의 늦은 완료를 놓치지 않도록 key 집합을 쓴다. 승인은 run/seq, 답과 엔진이 만든 전달 첫 입력은 turn id로 구별한다. 자기 입력·스트리밍·steered·사용자 중지는 제외한다. 과거 자동 분석 글을 소급 알리지 않고 조율자 넘김만으로 push하지 않는다. 향후 escalate 생성은 구현하지 않는다.
> 
> 제목/요약은 기존 한 줄 미리보기를 재사용하고 project를 포함한 콘솔 상대 링크를 쓴다. 승인 현재성을 표시 전 조회에서 확인하며 클릭으로 결정하지 않는다. target은 생성 후 바꾸지 않는다.
> 
> Jev 방식·cap>0에서 시작/등록 프로젝트를 경로로 중복 제거해 기존 JudgeTotals의 UTC 월 TypeSafe 입력 합과 Cost를 쓴다. cost>=0.9*cap이면 홈 key `judge-90:<UTC 월>`을 한 번 기록한다. 재시작·설정 변경·다른 프로젝트 commit으로 같은 월 사건을 늘리지 않는다. cap=0·로컬/채팅은 제외하고 상한 기본값·강제는 바꾸지 않는다.
> 
> 부모 restart_failing 시작 시각과 §19.6 비사용자 정지는 홈에서만 만든다. 실패 횟수 갱신은 같은 사건이다. 정상화는 기존 받은편지함 표시만 유지한다.
> 
> 기존 감시를 notice_watch.go로 옮겨 noticeCommits 소비자 하나를 유지한다. 실제 commit·DataVersion·목록 변경·기존 60초 안전망·홈 run.state를 재사용한다. 초기 완료 답은 baseline이며 새 사건만 기록한다. 조회/저장 실패한 출처는 완료로 확정하지 않고 다음 깨어남에 처리한다. 기기/출처 실패는 다른 대상을 막지 않는다. ctx 취소 뒤 전송·감시·store를 합류하고 새 UI를 띄운다. DB transaction에서 네트워크를 기다리지 않는다.
> 
> ## 5. 폰과 설정
> 
> `/push-worker.js`는 scope `/`의 push·notificationclick만 맡고 fetch 가로채기·오프라인/API 캐시는 없다. 기능 탐지·공개 키·worker 준비를 클릭 전에 끝내며 권한은 ‘이 기기에서 알림 받기’의 직접 조작 안에서 요청한다. 홈 화면 설치·미지원·권한 거부·서버 등록 실패·브라우저 해제 실패를 구분한다. 로컬 HTTP는 미지원 상태이며 세 버튼·자기 상태 외의 목록·이름 입력을 만들지 않는다.
> 
> 서버 등록 뒤 device·after를 origin별 IndexedDB에 저장한다. 저장 실패를 성공으로 표시하지 않고 서버 구독을 해제한다. 재방문은 상태를 대조하되 동의 없이 구독을 만들지 않는다.
> 
> worker는 event.waitUntil 안에서 자기 device·위치로 notices를 읽고 push 처리를 직렬화한다. 자기 대상 행의 showNotification을 모두 완료한 뒤 응답 through를 저장하며 미표시 행을 넘지 않는다. tag는 origin·project·key로 안정되게 만든다. 빈/중복 push·조회/DB 오류에도 일반 알림 한 번을 표시하고 조회 불가 알림은 /design으로 이동한다. 플랫폼 표시 실패를 수신 성공으로 저장하지 않는다.
> 
> 클릭은 같은 origin의 허용 콘솔 상대 주소만 기존 창 이동·focus 또는 새 창으로 연다. 외부·scheme-relative·javascript 주소는 거부한다. 설정은 기존 작은 라벨 버튼·상태·오류 표현을 따른다.
> 
> ## 6. 대화 표식·Open 준비·최종 전환
> 
> ### 표식 이름 전환
> 
> chat-marks는 별도 물리 표에 일회 복사하지 않고 기존 telegram_messages의 record-only 표식을 읽는 chat_marks VIEW와 INSTEAD OF INSERT trigger를 더한다. 열은 key·goal_id·task_id·at이며 at은 sent_at 투영이다. chat_id=0·message_id=0인 유효한 newchat·forward·handover·handover-chat·handover-told key만 대상이다. 전송용·잘못된 key를 소유 증거로 승격하지 않는다. 같은 투영을 최종 이전에도 쓴다.
> 
> 모든 해당 reader/writer를 논리 이름으로 바꾸고 trigger는 원래 물리 표에 쓴다. 구 직접 writer와 새 API는 같은 committed 사실을 본다. 이중 쓰기·두 복사본·주기 동기화·판본 플래그는 없다. VIEW RowsAffected에 기대지 않고 같은 immediate writer transaction에서 key 존재를 확인한 뒤 plain INSERT한다. VIEW에 UPSERT를 붙이지 않는다. 기존 입력 우선·삭제 뒤 재생성 거부·실패 rollback·첫 생성 하나를 유지한다.
> 
> ### 채널과 역할 제거
> 
> push 연결 뒤 Telegram polling·발신·설정·등록 seed·자동 넘김 생성을 제거한다. 잠금과 일반 settings handler·consoleRoleName·받은편지함 책임은 consoleControl/콘솔에 남긴다. 기존 넘김 대화와 소유에 따른 tell은 유지한다. 다음으로 보고자 job·도구·필수 검사·설정·계약을 제거한다. 필수 역할은 구현자·검토자·조율자이며 선택 역할 상속은 그대로다. engine 필드와 모든 어댑터는 함께 바꾸고 일반 로그 요약은 콘솔에 옮긴 뒤 core/briefer를 지운다. 운영 설정·자격·DB는 도구로 직접 편집하지 않는다.
> 
> ### 최종 TABLE을 다시 여는 준비 판본
> 
> 물리 전환 전에 별도 notice-open Task를 착륙한다. 이 Task는 실제 전환을 하지 않지만 **매 Store.Open의 설치 소유 전체**를 준비한다.
> 
> 1. 기존 schema.sql에서 telegram_messages·briefings의 DDL을 분리해 notice_schema.sql에 둔다. 공통 schema.sql에는 전용 표·chat_marks VIEW/trigger를 재생성하는 문장을 남기지 않는다. 별도 스크립트는 준비 기간의 비최종 DB를 여는 데만 쓴다.
> 2. Open은 immediate transaction 안에서 객체 종류를 먼저 확인한다. chat_marks가 정상 TABLE이면 공통 schema만 적용하고 전용 스크립트·VIEW/trigger 설치·addBriefTask를 모두 건너뛴다. 표식과 대화 자료를 그대로 두고 일반 쓰기를 허용한다.
> 3. chat_marks가 아직 TABLE이 아닌 초기/기존/VIEW 상태는 준비 기간의 기존 설치 방식으로 연다. 전용 DDL·VIEW/trigger·보고자 예약 행 생성에 필요한 모든 효과를 이 판정과 **같은 transaction**에서 수행한다. addBriefTask는 같은 transaction을 받도록 분리하고 무조건 실행되는 보충 변경 목록에서 뺀다. 별도 transaction의 늦은 설치가 최종 전환 뒤 옛 객체를 만들 수 없게 한다.
> 4. 공통 DDL·보충 변경 중 다른 곳에서도 전용 표·VIEW/trigger·예약 행을 설치하지 않는지 전부 확인한다. 객체 판정과 설치는 잠금 안에 있으므로 준비 Open이 먼저면 그 설치가 끝난 뒤 최종 변환하고, 최종 변환이 먼저면 준비 Open은 TABLE을 보고 전용 설치를 하지 않는다.
> 
> 이 준비는 버전 번호·이중 reader가 아니라 한 Open 소유점의 실제 객체 판정이다. 최종 전환 뒤 공유 UI의 외부 프로젝트 쓰기와 자동 실패 복귀 자식이 **새 연결을 열어도** 정상 동작해야 한다. 이미 열린 연결에서 SQL만 통하는 것으로 준비 완료를 판정하지 않는다.
> 
> 준비 Task는 최종 TABLE 형태의 임시 DB를 실제 준비 Open으로 새로 열고 일반 대화 쓰기·표식 쓰기·닫기·재open을 수행한다. 최종 Task는 준비 착륙본의 Open 설치 절차를 고정한 테스트 전용 fixture를 사용해 최종 변환 → 준비 판본의 새 Open 설치 및 일반 쓰기 → 최종 Open 순서를 실제 SQLite 연결들에서 검사한다. fixture와 선행 준비 착륙본의 schema/설치 절차 대응을 구현자 요약에 제시하고 검토자가 대조한다. 현재 Open을 호출하는 대용 함수를 직전 판본 검사라고 부르지 않으며 구 생산용 설치기를 최종 제품에 남기지 않는다. 이 검사는 이전 바이너리 프로세스를 실행한 스모크라고 주장하지 않는다.
> 
> ### 활성화 조건
> 
> 최종 Task의 구현·활성화 전에 조율자가 홈 엔진·공유 UI·최종 교체 때 보관되어 자동 복귀할 직전 실행 파일이 notice-open 준비를 포함하는 판본임을 확인한다. 실행 revision·설치된 실행 파일과 준비 착륙본의 포함 관계를 기록하고 Task done·시간 경과만으로 추정하지 않는다. 준비 전 직접 writer가 남거나 복귀 대상이 준비되지 않았으면 ask_user로 올려 활성화를 요청하고 전환을 강행하지 않는다. 임의 kill·수동 DB 편집은 하지 않는다. 이 관측은 프로세스 조건이지 모든 DB가 중간 판본에서 열렸다는 조건은 아니다.
> 
> ### 최종 자료 전환
> 
> 최종 Open은 같은 immediate transaction에서 정본 CREATE TABLE보다 먼저 객체를 판정한다.
> 
> | 출발 상태 | 판정 | 동작 |
> | --- | --- | --- |
> | 초기 DB | chat_marks·telegram_messages 없음 | 최종 물리 chat_marks와 공통 schema를 만든다. |
> | 중간 미실행 기존 DB | chat_marks 없음·telegram_messages TABLE | 중간 VIEW를 설치하지 않고 같은 유효 표식 투영으로 직접 이전한다. 나중에 재등록된 DB도 포함한다. |
> | 중간 VIEW DB | chat_marks VIEW·telegram_messages TABLE | 같은 투영으로 이전하고 전환 VIEW/trigger를 제거한다. |
> | 최종 DB | chat_marks TABLE·telegram_messages 없음 | 표식·메타를 다시 쓰지 않고 멱등 적용한다. 남은 briefings 정리도 표식을 초기화하지 않는다. |
> 
> 자료 이전은 chat_marks_data 생성·투영 복사·VIEW/trigger 제거·chat_marks 이름 전환·전용 두 표 제거·Telegram kind 일반화·관련 최종 schema 적용을 같은 transaction에서 한다. VIEW와 충돌하는 CREATE TABLE을 먼저 실행하지 않는다. 필요한 열 부재·잘못된 객체 조합·chat_marks TABLE과 telegram_messages TABLE 동시 존재는 변경 없이 오류다. 실패는 DDL·자료·kind를 모두 rollback한다.
> 
> 최종 Task는 notice_schema.sql과 준비 기간 전용 설치 경로를 제거한다. 다만 직전 준비 바이너리는 이미 설치된 TABLE을 새로 열 때 해당 경로를 실행하지 않으므로 옛 표를 다시 만들지 않는다. 네 출발 상태는 등록 목록/중간 실행 이력이 아닌 DB 객체로 판정하며 최종 reader/writer는 chat_marks 하나만 쓴다. 중간 바이너리 선실행이나 상시 이중 조회를 요구하지 않는다.
> 
> 준비 판본에서 전환 전에 열어 둔 연결의 전환 후 조회/plain INSERT 검사도 유지한다. 별도로 전환 뒤 준비 판본의 **새 연결 설치·쓰기·닫기 후 최종 재open**을 검사해 객체 조합·표식이 유지됨을 확인한다. 최종 변환 중 실패 뒤에도 준비 Open과 최종 Open 양쪽으로 재시도할 수 있어야 한다. 지원하지 않는 준비 전 바이너리의 수동 재기동과 지원하는 직전 준비 바이너리의 자동 복귀를 혼동하지 않는다.
> 
> 대화·첨부·초안·Goal·Task·run·events·사용량·기존 번호는 유지한다. 최종 fresh DB에는 보고자 예약 행을 만들지 않고 과거 id·brief stage는 이력 조회에 필요한 범위만 둔다. 기존 번호를 다시 매기지 않는다.
> 
> ## 7. 제외와 변경 경계
> 
> advisor·escalate 생성·조율자 제거·상한 기본값 5달러·예산 폐지·승인 명령 제거는 제외한다. G-455·G-451이 같은 파일을 바꿀 수 있으므로 새 base를 다시 읽고 지운 기능을 되살리지 않는다. 없는 교차 의존은 만들지 않는다.
> 
> payload 암호화·새 모듈·Funnel/공개 인터넷·임의 endpoint·오프라인 앱·다른 기기 원격 관리는 제외한다. 클릭으로 승인·답변·Task 실행을 하지 않는다. Telegram /status·보고자를 복제하지 않고 홈 telegram.json도 자동 삭제하지 않는다. README·운영 브리프는 채널·역할 안내만 맞추고 위키는 편집하지 않는다.
> 
> 줄 수는 측정치가 아닌 분할 추정이다. 신규 제어 로직을 Task당 약 300줄 이하로 나누고 이동·기계적 삭제는 따로 표시한다. 모든 중간 착륙은 빌드·실행 가능해야 하며 예산 파일은 바꾸지 않는다.
> 
> ## 8. Task
> 
> 공통: 전체 검사는 gate가 한다. checks는 모두 []다. 지정 DESIGN 절은 같은 Task에서 현행 규칙·이유로 고친다. 새 계약은 TESTS.md에 등록하고 입력 변형은 기존 검사에 합친다. 선언 파일까지 허용한 제거 전용 계약만 지우며 일반 약속을 약화하지 않는다. 금지 어휘의 새 이름과 t.Helper()를 추가하지 않는다.
> 
> 1. **`push-wire` — 빈 Web Push 전송을 더한다** (약 220줄). 읽기: 이 설계 §2–§3, DESIGN §3·§13.2–§13.4·§19.4. 부족한 것: 1-2. 완료 조건: TestPushWire는 공개 키로 VAPID 서명·aud·exp를 검증하고 빈 본문·TTL·목적지/redirect 거부·2xx/404/410/일시 실패·취소·비밀 비노출을 가짜 transport로 구별한다. 허용 경로: cmd/theora/push_wire, cmd/theora/push_keys, docs/core/design/13-security.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/push_wire.go, cmd/theora/push_keys.go, docs/core/design/13-security.md, docs/core/design/19-notify.md. deps: 없음. checks: []. §19.9에 빈 전송, §13.2·§13.4에 자격과 발신 경계를 쓴다. 내부 전송 구현만 만들고 새 도구·수출 API는 만들지 않는다.
> 
> brief — 이유: 인증과 목적지 제한을 한 경계에서 지킨다. 결과: 표준 인증의 빈 push를 보낸다. 방법: 기존 HTTP 방식과 표준 암호 라이브러리를 쓴다.
> 
> 2. **`push-devices` — 기기별 구독을 저장한다** (약 300줄). 읽기: 이 설계 §2–§3, DESIGN §3·§11.6·§13.3·§18.2·§18.11·§19.9. 부족한 것: 1-2·1-10. 완료 조건: TestPushDevices는 두 기기의 등록/해제·멱등성·origin 분리·재open·손상/저장 실패 보존과 A 테스트 뒤 B 일반 조회에서 A 행이 빠지고 through는 전진함을 검사한다. TestConsolePushAPI는 TLS 없는 backend와 .ts.net Host에서 HTTPS origin을 모든 경로가 공유함, 전달 헤더가 origin을 바꾸지 못함, 로컬 HTTP의 상태 조회/나머지 거부, 엄격한 입력·Host/Origin/Fetch-Site·비밀 비노출을 검사한다. 허용 경로: cmd/theora/push_state, cmd/theora/push_devices, cmd/theora/push_origin, cmd/theora/console_push, cmd/theora/console_write.go, cmd/theora/console_api.go, cmd/theora/ui.go, docs/core/design/11-config.md, docs/core/design/13-security.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/push_state.go, cmd/theora/push_devices.go, cmd/theora/push_origin.go, cmd/theora/console_push.go, cmd/theora/console_write.go, cmd/theora/console_api.go, cmd/theora/ui.go, docs/core/design/11-config.md, docs/core/design/13-security.md, docs/core/design/18-console.md, docs/core/design/19-notify.md. deps: push-wire. checks: []. ui.go의 control 보유 GET 분기에 읽기 handler를 연결한다. §19.10에 target·through·구독/HTTP, §11.6·§13.3·§18.2·§18.11에 파일과 외부 origin을 쓴다. journal 저장·조회·테스트는 연결하되 대화 감시는 다음 Task다.
> 
> brief — 이유: 발신뿐 아니라 조회도 기기별로 격리해야 한다. 결과: 외부 HTTPS origin별 구독과 기기 전용 테스트를 저장한다. 방법: consoleControl과 홈 파일 교체·같은 대상 판정을 쓴다.
> 
> 3. **`push-notices` — 새 대화와 운영 사건을 모은다** (약 280줄). 읽기: 이 설계 §4, DESIGN §3·§5.2·§11.4·§19.1·§19.6·§20.1. 부족한 것: 1-3·1-8. 완료 조건: TestPushNotices는 프로젝트별 같은 번호·낮은 turn id의 늦은 완료·답/안내/오류/승인과 제외 입력·동일 반복 실패·UTC 월/90%·양수/0 cap·프로젝트 합산·재open 중복 방지·저장 실패를 구별한다. 일반 사건의 target은 전체로 고정한다. 허용 경로: core/store/design_notices, cmd/theora/push_notices, cmd/theora/push_state, cmd/theora/console_design.go, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: core/store/design_notices.go, cmd/theora/push_notices.go, cmd/theora/push_state.go, cmd/theora/console_design.go, docs/core/design/19-notify.md. deps: push-devices. checks: []. §19.11에 사건 key·원천·Jev 기준을 쓴다. 기존 미리보기를 재사용하고 상한 강제·기본값은 바꾸지 않는다.
> 
> brief — 이유: 콘솔의 모든 새 답과 운영 사건을 원천으로 삼아야 한다. 결과: 출처와 안정된 key가 있는 알림을 만든다. 방법: 저장된 턴·승인·비용 집계와 부모 상태를 읽는다.
> 
> 4. **`notice-watch` — 알림 감시에 기기별 발신을 연결한다** (이동 외 약 250줄). 읽기: 이 설계 §2–§4, DESIGN §3·§18.3·§19.9–§19.11·§15.6. 부족한 것: 1-3·1-9. 완료 조건: TestPushWatch는 commit/DataVersion·출처 추가/제거·안전망·실패 재검사·기기별 독립 진행·재시작 위치 유지·수용 뒤 기록 실패·끄기 경합·ctx 취소/합류를 검사한다. A 전용 행만 있으면 B를 보내지 않고 B 위치만 검사 끝으로 전진하며 뒤의 일반 사건은 B에 보내는 경우를 포함한다. 허용 경로: cmd/theora/notice_watch, cmd/theora/push_send, cmd/theora/push_devices, cmd/theora/ui_lifecycle.go, cmd/theora/console_write.go, docs/core/design/03-budgets.md, docs/core/design/15-engine.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/notice_watch.go, cmd/theora/push_send.go, cmd/theora/push_devices.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_write.go, docs/core/design/03-budgets.md, docs/core/design/15-engine.md, docs/core/design/19-notify.md. deps: push-notices. checks: []. 감시를 이동하여 noticeCommits 소비자 하나를 유지하고 이 단계에서는 Telegram polling·발신을 유지한다. §19.12·§3.2·§15.6에 소유·합류를 쓴다.
> 
> brief — 이유: 엔진 정지 중에도 알리고 감시를 중복 생성하지 않는다. 결과: UI 감시 하나가 기기별로 발신한다. 방법: 기존 commit·버전·안전망을 이동한다.
> 
> 5. **`push-device-ui` — 알림 받기와 클릭 이동을 붙인다** (약 280줄). 읽기: 이 설계 §3·§5, DESIGN §3·§18.2·§18.9·§18.11·§19.9–§19.12, UI 디자인 표준 §3·§5·§9, UI/UX 원칙 5·7–10. 부족한 것: 1-1·1-2. 완료 조건: TestConsolePush는 console_browser_test.go runner로 console_push_test.mjs를 실행해 직접 조작 전 권한 미요청·허용/거부/미지원/저장 실패·기기별 끄기·A 테스트 뒤 B의 일반 push 조회에서 A 테스트 미표시와 through 저장·worker 재시작·빈/중복/조회 실패의 일반 알림·표시 뒤 위치 저장·push 직렬화·안전한 클릭 이동을 검사한다. 모양 sweep은 하지 않는다. 허용 경로: cmd/theora/console/push-worker.js, cmd/theora/console/console.js.d/66-push.js, cmd/theora/console/views.js.d/44-settings.js, cmd/theora/console_manifest.go, cmd/theora/console_api.go, cmd/theora/console_push, cmd/theora/console_browser_test.go, cmd/theora/console_push_test.mjs, core/lang/, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/console/push-worker.js, cmd/theora/console/console.js.d/66-push.js, cmd/theora/console/views.js.d/44-settings.js, cmd/theora/console_manifest.go, cmd/theora/console_api.go, docs/core/design/18-console.md, docs/core/design/19-notify.md, core/lang/en/settings.json, core/lang/ja/settings.json, core/lang/zh-Hans/settings.json, core/lang/zh-Hant/settings.json, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json. deps: notice-watch. checks: []. 문구 영역은 settings·notice다. §18.2·§18.9·§18.11·§19.10에 push-only worker·설정·표시 위치를 쓴다. Telegram 설정은 제거 Task까지 남기며 실제 폰 수신은 착륙 뒤 미확인 관찰이다.
> 
> brief — 이유: 수신 내용과 관리 동작이 실제 기기를 따라야 한다. 결과: 자기 구독 세 버튼과 알림 클릭 이동을 제공한다. 방법: 같은 출처 worker·IndexedDB·기존 설정과 탐색을 쓴다.
> 
> 6. **`chat-marks` — 대화 생성 기록을 전송 기록에서 떼어낸다** (약 280줄). 읽기: 이 설계 §6, DESIGN §3·§5.1·§5.5·§12.6·§19.4·§20.1·§20.5·§20.12. 부족한 것: 1-4. 완료 조건: TestChatMarks는 옛 형식 표식을 가진 DB에 view를 설치한 뒤 별도 연결의 옛 writer가 새 key를 쓰면 새 API가 읽고, 새 API의 insert는 옛 reader가 읽음을 newchat/forward/handover/handover-chat/handover-told별로 검사한다. 두 연결의 중복 생성·기존 입력 우선·삭제 뒤 재요청·재open·실패 rollback·VIEW RowsAffected에 기대지 않는 판정을 포함한다. 기존 DesignTurns·NewChatChoice·엔진 넘김 소유 계약은 같은 권한을 지킨다. 허용 경로: core/store/chat_marks, core/store/schema.sql, core/store/store.go, core/store/assistant.go, core/store/design_chats.go, core/store/telegram.go, core/store/contract_design_turns_test.go, core/store/contract_assistant_decisions_test.go, core/engine/assistant.go, core/engine/contract_assistant_handover_test.go, cmd/theora/handover_chat.go, cmd/theora/telegram_assistant.go, cmd/theora/telegram_notices.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/store/chat_marks.go, core/store/schema.sql, core/store/store.go, core/store/assistant.go, core/store/design_chats.go, core/store/telegram.go, core/engine/assistant.go, cmd/theora/handover_chat.go, cmd/theora/telegram_assistant.go, cmd/theora/telegram_notices.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md. deps: 없음. checks: []. §5.1·§5.5에 같은 물리 표의 view/insert trigger·writer transaction, §12.6·§19.4·§20.1·§20.5·§20.12에 논리 표식 소유를 쓴다. 일회 복사·별도 물리 표·이중 쓰기를 넣지 않고 모든 해당 reader/writer를 함께 바꾼다.
> 
> brief — 이유: 구 UI와 새 엔진이 다른 표식 사실을 보면 안 된다. 결과: 논리 이름을 바꿔도 저장 사실은 하나다. 방법: 기존 물리 표 위의 쓰기 가능한 view와 writer transaction을 쓴다.
> 
> 7. **`drop-telegram` — Telegram 송수신과 자동 넘김 생성을 걷어낸다** (제어 변경 약 220줄, 나머지 삭제·이동). 읽기: 이 설계 §6–§7, DESIGN §3·§10.1–§10.2·§11.5–§11.6·§12.4·§12.6·§13·§15.2·§15.6·§18.2·§18.6·§18.9·§18.11·§19·§20.1·§20.2·§20.9·§20.12. 부족한 것: 1-3·1-5·1-9. 완료 조건: 기존 ConsoleChat·ConsoleSettings·ConsoleInbox·ProjectAdd·ExecutionRequests·PushWatch가 범위 잠금·입력·등록·받은편지함·push를 유지하고 human 넘김이 받은편지함에 남음을 검사한다. TelegramBinding·TelegramNotices·TelegramConversation·TelegramChat·HandoverNotice·HandoverChat의 제거되는 전용 계약만 삭제하며 일반 약속을 남긴다. 허용 경로: cmd/theora/telegram, cmd/theora/handover_chat.go, cmd/theora/handover_chat_contract_test.go, cmd/theora/handover_notice_contract_test.go, cmd/theora/contracts_test.go, cmd/theora/console_inbox_contract_test.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_settings_http.go, cmd/theora/console_roles.go, cmd/theora/notice_watch.go, cmd/theora/console_write.go, cmd/theora/console_settings.go, cmd/theora/console_assistant_settings.go, cmd/theora/console_chat.go, cmd/theora/console_design.go, cmd/theora/console_design_choices.go, cmd/theora/project_registry.go, cmd/theora/issue_notice.go, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/40-accounts.js, cmd/theora/console/views.js.d/34-accounts.js, cmd/theora/console/views.js.d/44-settings.js, core/store/assistant.go, core/store/telegram.go, docs/core/design/10-cli.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md, roles/designer/agent.md, roles/maestro/agent.md, README.md, docs/core/OPERATOR-BRIEF.md. touches: cmd/theora/telegram.go, cmd/theora/telegram_assistant.go, cmd/theora/telegram_brief.go, cmd/theora/telegram_notices.go, cmd/theora/telegram_poll.go, cmd/theora/telegram_settings.go, cmd/theora/telegram_status.go, cmd/theora/handover_chat.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_settings_http.go, cmd/theora/console_roles.go, cmd/theora/notice_watch.go, cmd/theora/console_write.go, cmd/theora/console_settings.go, cmd/theora/console_assistant_settings.go, cmd/theora/console_chat.go, cmd/theora/console_design.go, cmd/theora/console_design_choices.go, cmd/theora/project_registry.go, cmd/theora/issue_notice.go, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/40-accounts.js, cmd/theora/console/views.js.d/34-accounts.js, cmd/theora/console/views.js.d/44-settings.js, core/store/assistant.go, core/store/telegram.go, docs/core/design/10-cli.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md, roles/designer/agent.md, roles/maestro/agent.md, README.md, docs/core/OPERATOR-BRIEF.md. deps: push-device-ui, chat-marks. checks: []. ui_lifecycle.go의 polling 시작·합류도 이 Task에서 제거한다. 일반 settings handler·consoleRoleName·받은편지함 책임과 범위 잠금만 콘솔로 옮긴다. §19.4·§19.5·§20.1의 채널/자동 생성과 열거한 나머지 DESIGN 절의 Telegram 참조를 현행화한다. 자격 파일·운영 DB를 직접 지우지 않는다.
> 
> brief — 이유: 대체 경로가 착륙한 뒤 기존 채널을 끊는다. 결과: 콘솔·PWA와 받은편지함만 남긴다. 방법: 호출·route·polling을 제거하고 콘솔 책임은 옮긴다.
> 
> 8. **`drop-brief-run` — 보고자 run과 전용 도구를 걷어낸다** (제어 변경 약 150줄, 나머지 삭제). 읽기: 이 설계 §6, DESIGN §3·§4.5·§7.2·§7.3·§7.7·§12.1·§12.5·§15.5. 부족한 것: 1-6. 완료 조건: ProviderAdmission·SettingsReload·RoleTools·RoleInstructions·기존 교체/종료 계약으로 세 필수 역할의 시작/대기와 남는 background job 취소·합류를 확인한다. BriefRun의 최상위 선언과 보고자 전용 도구/언어 사례만 삭제한다. 허용 경로: core/engine/brief.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/provider.go, core/engine/settings.go, core/engine/stages.go, core/engine/types.go, core/engine/contracts_test.go, core/engine/contract_brief_test.go, core/engine/contract_provider_errors_test.go, core/engine/contract_settings_reload_test.go, core/engine/contract_rebuild_pending_test.go, core/engine/role_language_contract_test.go, core/agent/brief.go, core/agent/types.go, core/agent/packet.go, core/agent/loop.go, core/agent/schema.go, core/agent/text_reply.go, cmd/theora/run.go, cmd/theora/engine_host.go, cmd/theora/model_roles.go, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/brief.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/provider.go, core/engine/settings.go, core/engine/stages.go, core/engine/types.go, core/agent/brief.go, core/agent/types.go, core/agent/packet.go, core/agent/loop.go, core/agent/schema.go, core/agent/text_reply.go, cmd/theora/run.go, cmd/theora/engine_host.go, cmd/theora/model_roles.go, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md. deps: drop-telegram. checks: []. §4.5·§7.2·§7.3·§7.7·§12.5·§15.5의 보고자 실행 규칙을 제거한다. 기존 미완료 brief run은 재실행하지 않고 interrupted 이력으로 닫는다. engine 역할 필드를 삭제하면 model_roles 등 모든 소비자를 같은 Task에서 바꾼다. 설정 타입과 로그 요약의 남은 소비자는 다음 Task에서 제거한다.
> 
> brief — 이유: 요청 채널이 없어진 보고자 job은 필요 없다. 결과: 세 필수 역할로 실행하고 보고자 run을 더 열지 않는다. 방법: scheduler·agent dispatch·슬롯과 그 어댑터를 함께 바꾼다.
> 
> 9. **`drop-brief-role` — 보고자 설정을 지우고 로그 요약을 옮긴다** (이동 외 약 220줄). 읽기: 이 설계 §6, DESIGN §3·§1.1·§2.1–§2.2·§11.1–§11.2·§12.1·§18.6·§18.9. 부족한 것: 1-6·1-7. 완료 조건: ConfigParsing·RoleConfiguration·ConfigWrites에서 남은 briefer 키는 모르는 키로 버리고 나머지 설정/상속은 유지한다. EventSummary 계약을 콘솔로 이동해 명령 exit·사용량·note·원문 연결을 검사하고 ConsoleSettings의 일곱 역할 편집을 유지한다. BriefPacket·BriefReads·BriefTell 전용 계약은 삭제한다. 허용 경로: core/config/config.go, core/config/context.go, core/config/roles.go, core/config/contracts_test.go, core/config/settings_contract_test.go, core/briefer/, roles/briefer/, cmd/theora/model_roles.go, cmd/theora/console_roles.go, cmd/theora/run.go, cmd/theora/console_log_summary.go, cmd/theora/console_event_text, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/views.js.d/12-names.js, cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/views.js.d/32-roles.js, cmd/theora/console/views.js.d/14-base.js, docs/core/design/01-scope.md, docs/core/design/02-dependencies.md, docs/core/design/03-budgets.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, docs/core/TESTS.md, README.md, docs/core/OPERATOR-BRIEF.md. touches: core/config/config.go, core/config/context.go, core/config/roles.go, core/briefer/, roles/briefer/, cmd/theora/model_roles.go, cmd/theora/console_roles.go, cmd/theora/run.go, cmd/theora/console_log_summary.go, cmd/theora/console_event_text.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/views.js.d/12-names.js, cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/views.js.d/32-roles.js, cmd/theora/console/views.js.d/14-base.js, docs/core/design/01-scope.md, docs/core/design/02-dependencies.md, docs/core/design/03-budgets.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, README.md, docs/core/OPERATOR-BRIEF.md. deps: drop-brief-run. checks: []. §1.1·§2.1–§2.2의 역할/패키지/import, §3.2·§3.4의 패키지 참조, §11.1–§11.2·§12.1의 설정, §18.6의 요약 소유·§18.9의 역할 표를 바꾼다. 과거 역할명 번역과 일반 로그는 유지하며 단순 패키지 개명으로 남기지 않는다.
> 
> brief — 이유: 보고자 삭제가 일반 로그·설정을 깨뜨리면 안 된다. 결과: 보고자 설정 없이 남은 역할과 로그를 쓴다. 방법: 필요한 요약만 콘솔로 옮기고 전용 패키지를 지운다.
> 
> 10. **`notice-open` — 최종 표를 다시 여는 경로를 준비한다** (약 200줄). 읽기: 이 설계 §6, DESIGN §3·§5.1–§5.2·§5.5·§15.2·§15.6. 부족한 것: 1-12. 완료 조건: TestNoticeOpen은 실제 준비 Open으로 초기/기존/VIEW DB를 열어 기존 약속을 유지하고, 최종 chat_marks TABLE fixture에는 새 연결로 Open·일반 대화/표식 쓰기·닫기·다시 Open을 수행해 표식이 남고 두 전용 표·VIEW/trigger·보고자 예약 행이 다시 생기지 않음을 자료와 객체 상태로 확인한다. 준비 Open과 TABLE 전환의 순서 경합을 두 연결·명시적 transaction 신호로 검사해 판정 뒤 늦은 전용 설치가 없음을 확인한다. 허용 경로: core/store/store.go, core/store/schema.sql, core/store/chat_marks.go, core/store/briefings.go, core/store/notice_open, core/store/notice_schema.sql, docs/core/design/05-storage.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/store/store.go, core/store/schema.sql, core/store/chat_marks.go, core/store/briefings.go, core/store/notice_open.go, core/store/notice_schema.sql, docs/core/design/05-storage.md, docs/core/design/15-engine.md. deps: drop-brief-role. checks: []. 전용 DDL을 공통 schema에서 분리하고 매 Open의 객체 판정·전용 설치·VIEW/trigger·조건부 예약 행 생성을 같은 immediate transaction에 둔다. 무조건 보충 목록에서 addBriefTask를 빼며 최종 TABLE이면 그 효과 전부를 건너뛴다. 아직 물리 표를 전환/삭제하지 않는다. §5.1·§5.2·§5.5와 §15.2·§15.6에 새 연결·지원 직전 판본의 저장 계약을 쓴다.
> 
> brief — 이유: 직전 UI와 복귀 자식도 최종 DB를 새로 열 수 있어야 한다. 결과: 최종 TABLE에서 옛 설치를 되풀이하지 않는 준비 판본을 만든다. 방법: Open의 설치 소유 전체를 잠금 안의 객체 판정으로 묶는다.
> 
> 11. **`drop-notice-tables` — 전용 표를 없애고 기존 대화를 이어 쓴다** (약 290줄). 읽기: 이 설계 §6–§7, DESIGN §3·§5.1–§5.2·§5.5·§10.1·§15.2·§15.6·§20.1·§20.9–§20.10. 부족한 것: 1-4·1-6·1-9·1-11·1-12. 완료 조건: TestNoticeDataChange는 초기 DB·중간 VIEW 없는 기존 DB·VIEW DB·최종 TABLE DB를 준비하고, 중간 미실행 DB의 다섯 유효 표식/메타·삭제 후 중복 거부·소유/지시 읽기·번호/대화/실행/사용량·재open·SQL 실패 rollback을 검사한다. 최종 전환 → 고정한 준비 Open 설치 fixture의 새 연결/일반 대화·표식 쓰기/닫기 → 최종 재Open 순서를 검사해 객체 조합과 표식이 유지됨을 확인한다. 준비 Task의 실제 Open 검사 근거와 fixture/선행 착륙본 대응을 검토자에게 제공하며 이전 바이너리를 실행했다고 주장하지 않는다. 전환 전 열어 둔 새 API 연결의 전환 후 조회/plain INSERT도 유지한다. TestNoticeOpen의 준비 판본 재열기 약속은 이 계약의 교차판본 입력으로 통합하고 중복 최상위 선언만 제거한다. fresh Goal 등록·일반 대화 검사를 유지하고 Briefings·TelegramChatLookup·AssistantQuotaTelegram의 제거 전용 사례만 지운다. 허용 경로: core/store/schema.sql, core/store/store.go, core/store/chat_marks.go, core/store/notice_data, core/store/notice_open, core/store/notice_schema.sql, core/store/telegram.go, core/store/briefings.go, core/store/brief_tell.go, core/store/assistant.go, core/store/design_choices.go, core/store/design_unread.go, core/store/design_chats.go, core/store/contract_briefings_test.go, core/store/contract_telegram_chat_test.go, core/store/contract_design_turns_test.go, core/store/contract_assistant_decisions_test.go, core/store/contract_quota_storage_test.go, core/engine/contract_assistant_quota_test.go, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console_chat_test.mjs, cmd/theora/console_unread_test.mjs, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md, roles/implementer/skills/store-and-config.md. touches: core/store/schema.sql, core/store/store.go, core/store/chat_marks.go, core/store/notice_data.go, core/store/notice_open.go, core/store/notice_schema.sql, core/store/telegram.go, core/store/briefings.go, core/store/brief_tell.go, core/store/assistant.go, core/store/design_choices.go, core/store/design_unread.go, core/store/design_chats.go, cmd/theora/console/design.js.d/00-templates.js, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, roles/implementer/skills/store-and-config.md. deps: notice-open, chat-marks. checks: []. 먼저 조율자가 엔진·공유 UI·최종 교체의 복귀 대상 실행 파일에 notice-open 준비가 포함됐음을 관측한다. 미확인이면 ask_user이며 강행하지 않는다. 같은 immediate transaction에서 네 출발 상태를 판정·이전하고 준비 기간의 전용 DDL/설치 경로를 제거한다. 중간 바이너리 선실행이나 상시 이중 조회는 없다. §5.1–§5.2·§5.5·§10.1·§15.2·§15.6·§18.9·§18.11·§20.1·§20.9–§20.10을 함께 고친다. 운영 DB를 직접 수정하지 않는다.
> 
> brief — 이유: 기존 DB와 직전 지원 판본의 재열기를 함께 지켜야 한다. 결과: 네 출발 상태가 같은 최종 표에 수렴하고 재설치로 되돌아가지 않는다. 방법: 준비 판본 활성화 뒤 원자 이전과 새 연결 순환 검사를 수행한다.

### 후속 보충 — 고정 발행 b25412f1f

> # Telegram 알림을 기기별 PWA 푸시로 바꾼다 — 등록 설계 보충
> 
> 기본 설계는 docs/design/telegram-to-push.md의 §0–§8 전체이며 그대로 적용한다. 이 보충은 2026-10-27 사용자가 승인한 전달 턴 출처 변경을 §4·§6 및 관련 미완료 Task에 반영한다. 아래 명시한 부분만 기본 설계보다 우선하며 나머지 결과·경계·의존·검사·활성화 조건을 대체하거나 축소하지 않는다. 설계 파일의 등록 당시 경로 목록은 다시 쓰지 않고 현재 등록 Task의 allowed/touches를 적용한다.
> 
> ## §4 사건 출처 보충
> 
> telegram-to-push/push-notices 검토 지적 1의 원인은 삭제 방지 표식을 실제 생성 대상 턴의 출처 증거로 사용한 것이다. core/store/assistant.go의 addInputChat은 원본 chat/turn key를 저장하지만 생성된 대상 턴의 출처를 연결하지 않았고, 일반 입력의 수용 경계는 newchat:·carried:를 허용했다. 따라서 삭제 후 같은 접미를 가진 사용자 입력을 접두와 삭제 표식으로 판정해서는 안 된다.
> 
> 전달 첫 입력 알림은 전용 생성 시점에 기록된 실제 대상 chat/turn 출처 사실만 근거로 한다. AddTopicChat의 깨끗한/오염 입력과 AddForwardChat의 버튼 keep=false/도구 keep=true를 함께 조사하고 실제 새 대상 생성과 같은 writer transaction에서 별도 출처 사실을 저장한다. 기존 입력 우선 반환에는 출처를 소급 기록하지 않는다. 일반 입력의 콘솔 turnInput과 store AcceptDesignTurn 등 모든 수용 경계에서 newchat:·carried:를 handover:·forward:와 함께 중복 조회 전에 거부한다. 전용 생성과 기존 자료 조회는 유지한다.
> 
> 과거 DB 및 출처를 기록하지 않는 이전 writer가 만든 출처 불명 턴은 전달 첫 입력 알림에서만 제외한다. 완료 답·안내·오류는 기존 완료/제외 규칙대로 계속 알린다. 본문·번호·시각·접두와 삭제 표식 조합으로 출처를 추측하거나 과거 사용자 입력에 출처를 소급 부여하지 않는다. 기존 대화 내용을 삭제·재작성하지 않는다. 넘김 생성·권한 확대나 넘김 자체 push를 추가하지 않는다. 일반 사건 target, 프로젝트별 사건 key, baseline, 운영 사건과 감시 분리는 기존 설계를 유지한다.
> 
> ## §6 단일 저장 사실과 이전 보충
> 
> 기존 다섯 종류의 표식과 newchat 삭제 중복 방지 key의 의미는 바꾸지 않는다. 별도 알림 출처는 기존 chat_marks 논리 경계와 단일 물리 저장소에 최소 추가 key로 저장한다. 새 표·복사본·이중 쓰기·판본 플래그를 만들지 않는다. 새 유효 key의 VIEW 투영과 INSERT 검증을 일치시키며 기존 표식·메타와 구 직접 writer의 동작을 보존한다. 전송 행이나 잘못된 key는 출처로 승격하지 않는다.
> 
> 기존 VIEW는 CREATE VIEW IF NOT EXISTS만으로 갱신되지 않는다. push-notices에서 Open의 설치·기존 VIEW 갱신을 같은 immediate transaction으로 원자 처리한다. DESIGN §5.1–§5.2·§5.5의 파싱되는 schema와 §20.1·§20.5·§20.12 및 §19.11을 동작 변경과 같은 Task에서 현행화한다. done인 chat-marks는 변경하지 않는다. 최종 물리 TABLE 전환은 push-notices에서 앞당기지 않는다.
> 
> notice-open은 새 출처의 유효 투영·INSERT 검증·기존 VIEW 갱신과 초기/기존/VIEW/최종 TABLE 재열기 보존을 포함한다. 실제 준비 Open의 새 연결에서 일반 대화·표식 쓰기 후 닫기·재Open에도 출처와 메타가 유지되어야 한다. 최종 TABLE에서 전용 표·VIEW/trigger·보고자 예약 행을 다시 설치하지 않는 잠금 경계는 그대로다.
> 
> drop-notice-tables는 초기/중간 미실행/VIEW/TABLE 네 출발 상태의 원자 이전에서 기존 다섯 표식과 새 대상 chat/turn 출처·메타를 함께 보존한다. 유효 투영·직접 이전·최종 INSERT 검증은 같은 사실을 보존한다. 최종 전환 → 고정한 준비 착륙본 설치 fixture의 새 연결/일반 쓰기/닫기 → 최종 재Open 검사에 출처 보존을 포함한다. fixture와 실제 준비 Open의 대응을 검토자에게 제공하며 이전 바이너리 실행을 주장하지 않는다. 준비 판본 활성화와 엔진·공유 UI·자동 복귀 실행 파일 포함 관계 관측, 실패 rollback, 기존 자료·번호 보존 조건은 그대로 유지한다. 운영 DB 수동 변경은 없다.
> 
> ## §8 관련 Task와 검증 보충
> 
> 현재 등록된 push-notices, notice-open, drop-notice-tables spec과 allowed/touches가 위 보충의 구현 분담이다. 다른 Task 및 done인 chat-marks의 등록 내용은 변경하지 않는다.
> 
> push-notices: TestDesignNotices는 삭제된 실제 전달 표식과 같은 접미의 사용자 입력 미알림, 새 실제 대상만 첫 입력 알림, 출처 불명 턴의 완료 출력 유지, 깨끗한/오염 주제·버튼/도구 전달을 검사한다. TestDesignTurns·TestConsoleChat은 두 예약 접두를 기존 request_id 중복 조회 전에 거부하고 전용 생성·기존 조회를 유지하는지 검사한다. TestChatMarks·TestNewChatChoice는 기존 입력 우선과 삭제 후 중복 거부를 유지하며 무소급·두 연결 중복 생성·출처 기록 실패 시 대화/턴/첨부/삭제 표식의 전체 rollback·옛 VIEW 갱신·잘못된 key 거부·재Open을 검사한다. TestPushNotices의 원래 사건·비용·재open·저장 실패 조건은 유지한다.
> 
> notice-open: TestNoticeOpen에 새 출처와 메타의 실제 준비 Open 새 연결 쓰기·재열기 보존을 포함한다. drop-notice-tables: TestNoticeDataChange에 네 상태의 직접 이전과 교차판본 새 연결 순환의 출처·메타 보존을 포함한다. 지정된 중복 최상위 계약 통합 외에 일반 테스트를 삭제·skip하거나 단언을 약화하지 않는다.
> 
> 구현자는 작성·변경한 계약과 gofmt·해당 패키지 structurecheck를 실행하고 결과를 기록한다. checks는 []이며 전체 검사는 gate가 한다. 독립 검토를 거친다. 이 등록 보충은 사용자 판단과 재개 지시의 반영이며 구현·검증·병합 완료 증거가 아니다. 실제 폰 수신과 착륙 뒤 화면 확인은 원래 설계대로 미확인이다.
