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


병렬 재설계 초안: 원본 snapshot의 결과·검사·권한을 보존한다. 적용은 goal-done-switch/goal-review 완료와 해당 기능의 실제 실행 포함, 독립 설계 리뷰, 사용자 등록 승인 뒤다. 실제 적용 전 전체 역참조·미착수 상태·snapshot hash를 재확인한다. 아래 r2/r5 등 과거 검토 관측은 companion 명세의 원본 snapshot을 인용한 것이다. 그 관측 안의 새 ID는 원본과의 대응 이름이며 새 Goal의 등록/구현/검사 완료를 주장하지 않는다.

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
1-11. r2에서 직접 조회한 G-461 advisor 등록본은 blocked-reply의 Retry 또는 grant·core/store/budget.go와 drop-question의 한도 승인 보존을 요구하고 G-460 decide-and-record도 scope-by-decision의 예산 불변을 유지한다. 이번에 직접 조회한 G-464 fresh-attempt/drop-attempt-limit은 MaxFixRounds·provider·무진전·구조·캐시 비용·코드 예산 보존을 명시하고 attempt-return도 line_budget.go·실패/재진입 경계를 소유한다. 이 Goal은 공개 task retry를 없애고 restart는 유지한다. 단순 파일 겹침뿐 아니라 보존/폐지라는 상반된 완료 조건과 최종 검토의 순서가 필요하다. 담당: §3.1과 open-run의 세 Goal 최종 검토 선행, §2·drop-grants의 선행 실패 정책 보존. 이 항목은 저장소 동작이 아니라 등록 사양 관찰이다.

## 2. run 수명과 사용량

공용 loop·checkpoint·압축·원인 판정·lane은 run 전체 시간제한 없이 취소 가능한 부모 context를 사용한다. 도구/HTTP 한 번의 I/O 제한·gate 전체 deadline·serve 준비 시간·무진전·사용자 정지·자식 취소/합류는 유지한다. 활성 토큰/누적시간 종료를 open-run에서 제거하고, 다음 drop-run-allowance에서 설정·이월 산술을 삭제한다. 중간에 남는 필드는 종료 권한이 없고 최종 삭제 키는 기존 unknown-key WARN/제외 규칙을 따른다. 무제한 숫자나 새 스위치를 만들지 않는다.

Input/CachedInput/Output·Tried·Refresh·실측 chars-per-token·현재 target·PriorTarget·대화/캐시 연속성을 남긴다. 한도용 stageSpent·소비 차감·재독 할인만 지운다. 실제 context 초과는 drop-grants에서 새 실패 context_overflow로 분리하고 **선행 fresh-attempt의 공통 소모 분류와 실패 판단 경계**에 연결한다. 선행이 제거한 MaxAttempts·공개 task retry를 복원하지 않고 새 attempt/모델/대화·사람 답/분할·같은-attempt continuation 계약을 유지한다. 과거 budget_exhausted/line_budget 저장 문자열·events는 읽으며 새로운 해당 실패나 grant는 만들지 않는다. 과거 blocked는 선행 착륙 뒤에도 남는 기존 restart로 사람이 다시 시작할 수 있고 자동 상태 변경·닫힌 작업 재개는 하지 않는다.

## 3. 예산 폐지와 중간 실행 판본

### 3.1 다른 등록 사양과의 순서

open-run은 **advisor/goal-review·decide-and-record/goal-review·fresh-attempt/goal-review 모두 done 뒤**에만 시작한다. 등록된 세 Goal은 수정하지 않는다. 원인은 예산 보존을 약속한 등록 작업과 최종 검토를 모두 닫기 전에 폐지를 병행할 수 있게 둔 것이다. 보존 Task 몇 개나 touches 잠금만 기다리는 것으로 해결하지 않는다.

advisor의 blocked-reply·drop-question, decide-and-record의 scope-by-decision은 각 최종 검토까지 승인/불변을 유지한다. fresh-attempt의 attempt-return·drop-attempt-limit도 자체 최종 검토가 끝날 때까지 코드 예산을 유지한다. 그 뒤 이 Goal이 명시적인 후속 사양 변경으로 토큰/누적시간·코드 규모의 승인/불변을 폐지한다. 다른 Goal의 완료 조건을 충돌 round에서 무시하거나 폐지한 경로를 복원하게 하지 않는다.

이번에 읽은 fresh-attempt의 루트 attempt-advice는 advisor·decide-and-record·escalate-chat·free-commands의 최종 검토에 의존하고, cycle-notice는 telegram-to-push/goal-review도 기다린다. 나머지는 drop-attempt-limit을 거쳐 goal-review로 이어지며 unbounded-runs 역방향 선행은 없다. 따라서 기존 선행들 → fresh-attempt 최종 검토 → unbounded-runs라는 순서는 순환하지 않는다. open-run 카드에 세 최종 검토를 실제 deps로 적고 뒤의 모든 제거 Task를 그 사슬에 연결한다. closed 선행을 done으로 간주하지 않는 DESIGN §4.9도 유지한다.

선행 변경 뒤의 base를 읽어 해당 새 실패 정책을 유지한다. 공개 task retry·MaxAttempts 복원은 완료 조건이 아니며 과거 예산 blocked를 푸는 사용자 동작은 남아 있는 restart를 쓴다. fresh-attempt의 코드 예산 보존은 그 Goal 완료 시점까지의 약속이고 이번 후속 폐지의 거부 근거로 다시 적용하지 않는다. 반대로 이 폐지를 앞당겨 선행의 최종 검토 기대를 바꾸지도 않는다.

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

max_attempts 폐지·새 관점 전환은 선행 fresh-attempt 소유이며 이번에 재구현하거나 되돌리지 않는다. 조율자 전체 제거는 이번 범위 밖이다. 명령 실행/승인·Telegram 제거·advisor·사람 답 대기는 해당 등록 Goal 소유다. 구조 하드 상한·import 방향·금지 어휘·Clock 주입·플랫폼 규칙·base gate·독립 검토·캐시 비용 예산은 유지한다.

운영 DB·홈 설정·자격·바이너리를 개발 명령으로 편집하지 않는다. 역사 events/run/commit은 지우지 않고 과거 blocked를 자동 시작하지 않는다. 외부 청구 대사·응답 없는 전송의 정확한 비용·비등록 자료 수집·원본 DB 복사 동일성·더 오래된 판본으로의 임의 수동 다운그레이드는 제외한다. 선행 G-456 카드 조회 차단·실제 키 미확인은 §1-10과 §5.2의 구현/검토 확인으로 구별하며 다른 도구로 우회 조회하지 않는다.

이번 선행 조정은 사용자 요청에 따라 소비 계약만 남기는 운영 카드 수정이다. 진행 중/완료 Task와 조건부 후보의 범위·권한·완료 검사·checks는 바꾸지 않는다. 변경된 Task는 아래 직접 선행·소비 계약을 따른다.

## 7. Task

width: tasks 11 chain 6 start 1 review-deps 4

위 width는 등록 카드와 core/graph/width.go의 정의에 따른 로컬 정적 대조이며 save_draft 실행 결과를 주장하지 않는다.

1. **`open-run` — run의 토큰·누적시간 종료를 없앤다** (~230줄) — 읽기: 설계 §0·2·3.1, DESIGN §3·4.9·7.2·7.5·7.6·12.6·12.7·20.3 및 fresh-attempt의 attempt-return·drop-attempt-limit 등록 사양. 부족한 것: 1-1·1-11. 공용 loop·checkpoint·preflight·lane/원인 판정의 활성 종료를 제거하고 비서 승인 대기·압축·정리자 지시도 같은 수명으로 맞춘다. 선행의 실패 판단·새 attempt/모델/대화 정책은 유지한다. 완료 조건 테스트: TestRunLimits·TestAgentLoop·TestCompaction·TestDesignConversation에서 종전 토큰/시간을 넘는 진행·부모 취소/합류·무진전·실제 context 초과·checkpoint 사용량을 검사한다. 검토자는 카드의 세 최종 검토 deps와 §3.1의 방향을 대조하며 새 스케줄러 정책은 만들지 않는다. 허용 경로: core/agent/loop.go, core/agent/compaction_run.go, core/agent/contract_, core/engine/stages.go, core/engine/chat_checkpoint.go, core/engine/contract_, roles/implementer/agent.md, roles/reviewer/agent.md, roles/cause/agent.md, roles/curator/agent.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md, docs/core/OPERATOR-BRIEF.md, docs/core/TESTS.md. touches: core/agent/loop.go, core/agent/compaction_run.go, core/engine/stages.go, core/engine/chat_checkpoint.go, roles/implementer/agent.md, roles/reviewer/agent.md, roles/cause/agent.md, roles/curator/agent.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md, docs/core/OPERATOR-BRIEF.md. deps: advisor/goal-review, decide-and-record/goal-review, fresh-attempt/goal-review.
brief — 이유: 예산 보존을約束한登録작업과 폐지를 병행하면 안 된다. 결과: 세 Goal의 최종 검토 뒤에만 한도를 없앤다. 방법: open-run의 실제 deps로 순서를 정하고 공용 부모 context를 쓴다.

규칙: unbounded-runs 설계 §0·2·3.1·6·7과 위 DESIGN 절 및 지정 선행 사양을 읽고 해당 동작 절을 같은 Task에서 고친다. 세 최종 검토가 done이 되기 전 제거를 시작하지 않는다. 다른 I/O·gate·사람 답 대기·선행의 새 attempt 정책은 바꾸지 않는다. 전체 검사는 gate가 한다. 임시 환경/주입 Clock을 쓰고 실행하지 않은 검사를 통과로 보고하지 않는다.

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

5. **`drop-grants` — 예산 승인과 전용 실패 전이를 지운다** (~300줄) — 읽기: 설계 §2·3, DESIGN §3·4.2·4.7·4.8·4.10·7.3·7.6·10.4·12.4·18.6·20.3 및 fresh-attempt의 공통 소모/실패 판단 계약. 부족한 것: 1-5·1-11. BudgetGrant·task grant·grant_budget·store 승인/UI를 없애고 실제 context 초과를 context_overflow로 구별한다. 역사 행/blocked는 읽고 기존 restart를 유지한다. 선행이 없앤 공개 task retry·MaxAttempts는 복원하지 않는다. 완료 조건 테스트: BudgetGrant 계약은 폐지하고 TaskActions·TaskCommands·Restart·RunLimits·RoleFiles·RoleInstructions·관련 콘솔 동작 계약에서 과거 blocked의 수동 restart·새 context 실패가 공통 소모/실패 판단으로 연결됨·선행의 새 attempt 정책 유지를 검사한다. 허용 경로: core/graph/model.go, core/graph/transition.go, core/graph/contracts_test.go, core/store/budget.go, core/store/line_budget.go, core/store/tasks.go, core/store/contract_task_actions_test.go, core/store/retro_metrics.go, core/store/contract_retro_metrics_test.go, core/agent/types.go, core/agent/maestro.go, core/agent/loop.go, core/agent/compaction_run.go, core/agent/contract_, core/engine/budget_maestro.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/attempt.go, core/engine/restart_stages.go, core/engine/cache_refresh.go, core/engine/contract_, core/engine/contracts_test.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/ui.go, cmd/theora/console_api.go, cmd/theora/console_log_summary.go, cmd/theora/budget_contract_test.go, cmd/theora/language_log_contract_test.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console_route_, roles/maestro/agent.md, core/lang/, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/graph/model.go, core/graph/transition.go, core/store/budget.go, core/store/line_budget.go, core/store/tasks.go, core/agent/types.go, core/agent/maestro.go, core/agent/loop.go, core/agent/compaction_run.go, core/engine/budget_maestro.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/attempt.go, core/engine/restart_stages.go, core/engine/cache_refresh.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/ui.go, cmd/theora/console_api.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/console.js.d/50-detail.js, roles/maestro/agent.md, core/lang/en/detail.json, core/lang/en/talk.json, core/lang/ja/detail.json, core/lang/ja/talk.json, core/lang/zh-Hans/detail.json, core/lang/zh-Hans/talk.json, core/lang/zh-Hant/detail.json, core/lang/zh-Hant/talk.json, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md. 언어 영역은 detail·talk다. deps: plain-merge.
brief — 이유: 사용하지 않는 승인 표면이 남는다. 결과: 예산 승인을 요구하지 않고 선행 실패 정책과 과거 기록은 유지한다. 방법: graph/store의 공통 분류·전이와 기존 restart를 쓴다.

규칙: unbounded-runs 설계 §2·3·6·7과 위 DESIGN 절/선행 계약을 읽고 같은 Task에서 고친다. UI 디자인 표준·UI/UX 원칙을 따른다. 예산 전용 경로만 폐지하고 fresh-attempt의 공통 소모 분류·실패 판단·같은-attempt continuation과 역사 로그 읽기를 유지한다. 공개 retry·MaxAttempts를 복원하지 않는다. 전체 검사는 gate가 한다. 과거 DB 검사는 임시 DB에서 한다.

switch_on_merge: true. 후속은 이 Task의 병합 commit을 포함한 실제 엔진에서만 시작한다. 원래 R/C 관측 원문 제출 의무도 유지한다.

6. **`drop-budget-file` — 미사용 예산 파일과 파서를 지운다** (~240줄) — 읽기: 설계 §3, DESIGN §3·6.1·12.2·12.8·15.4. 부족한 것: 1-4·1-6. 실제 실행 R의 선행 C 포함을 편집 전/재진입 때 확인한 뒤 theora.budget.json·ReadBudget/ParseBudget·repositoryBudget과 미사용 예산 DTO를 지운다. 측정은 SourceLines와 SourceMeasurement 계약으로 남긴다. 완료 조건 테스트: BudgetMeasurement의 parser 계약은 폐지/SourceMeasurement로 개명하고 RoleFiles·RoleInstructions·Retro 계약에서 파일 없는 후보/병합·구조 측정·TheoraRules를 확인한다. 허용 경로: theora.budget.json, core/policy/budget.go, core/policy/repository_budget.go, core/policy/contracts_test.go, core/engine/line_budget.go, core/engine/types.go, core/engine/retro_packet.go, core/engine/contract_, cmd/theora/line_budget.go, cmd/theora/engine_host_contract_test.go, core/agent/contract_role_files_test.go, core/agent/contract_role_instructions_test.go, roles/designer/theora.md, roles/implementer/theora.md, roles/reviewer/theora.md, docs/core/design/03-budgets.md, docs/core/design/12-roles.md, docs/core/OPERATOR-BRIEF.md, docs/core/TESTS.md. touches: theora.budget.json, core/policy/budget.go, core/policy/repository_budget.go, core/engine/line_budget.go, core/engine/types.go, core/engine/retro_packet.go, cmd/theora/line_budget.go, roles/designer/theora.md, roles/implementer/theora.md, roles/reviewer/theora.md, docs/core/design/03-budgets.md, docs/core/design/12-roles.md, docs/core/OPERATOR-BRIEF.md. deps: drop-grants.
brief — 이유: 강제와 게시 제거 뒤 파일/파서만 남는다. 결과: 예산 파일 없이 gate와 구조 관측이 돈다. 방법: 지원 실행 판본을 확인하고 마지막 미사용 계약을 걷는다.

규칙: unbounded-runs 설계 §3·6·7과 위 DESIGN 절을 읽고 같은 Task에서 고친다. 실행 R/C 미확인을 선행 done으로 대신하지 않고 기존 질문 경계로 보고한다. 예산 파일 삭제는 여기서만, 대체 상한/파일·gate 약화는 없다. 전체 검사는 gate가 한다. 운영 자료는 직접 변경하지 않는다.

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
