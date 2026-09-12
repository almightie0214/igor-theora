# 업무 배정과 Studio 세션 승계

Flow.AssignWorkAgent는 active claim을 인증하고 Graph/Node별 Agent·Role을 한 번 기록한다.
기존 업무에는 Crew의 새 선택 결과를 덮어쓰지 않는다. 반환한 Agent는 Crew에서 다시
resolve하며 Reviewer/구현자의 동일 Task 중복 배정은 거부한다.

Studio.WorkSession은 Flow가 제공한 원 업무·이전 Run/수정 lineage로 exact manifest와
정산 근거를 읽는다. admission되지 않은 replacement는 건너뛰되 실행 중·unknown effect는
건너뛰지 않는다. Studio.WorkSessionWorkspace는 이전 실제 allocation과 Git 등록을 검증한다.
이 읽기 port는 #247의 claim 이전 계획에서도 쓸 수 있다. 계획 단계에는 아직 새 RunID가
없을 수 있으며 호출자는 Flow의 업무/lineage projection을 인증한다. 계획은 실행권이 아니다.

Studio.PlanScratch는 root/identity에서 정확한 경로를 계획하고 AllocateScratch는 Flow의
예약 검증 callback 뒤에만 생성한다. 실제 생성은 Studio 책임이며 Bridge가 디렉터리를
생성하지 않는다. 초기 Task worktree 병렬 경로·예약 폭과 공유 Git 효과의 구체적 연결은
#247에서 수행한다. 여기서는 넓은 기존 자원 예약을 임의 제거하지 않는다.

일반 리뷰 지적 수정은 원 작성자의 Crew·Lane·workspace·누적 budget을 유지한다.
Maestro conflict의 독립 Fixer와 그 private context 격리는 별도 현행 경로다.
같은 Review의 retry는 동일 Reviewer·exact candidate packet을 유지한다.
Studio 감독이 실제 문맥 복구를 요구하고 Flow가 ledger를 검증한 continuation에서만
새 Lane을 만들며 직원·Role·Skill·코드·소비·실패/교정 근거를 유지한다.

검증은 WorkAgent의 reopen·claim transfer·독립 Reviewer fence, Studio WorkSession의
동일 Lane/감독 복구 Lane·checkpoint·누적 소비·unknown effect 거부, Reviewer exact packet
continuation, 일반 등록 및 여러 review/fix round를 포함한다. #248의 정식 Maestro 개발
세션 연결과 #249의 일반 Task 감독 binding은 별도 제품 연결 범위다.

Review triage는 Flow가 근거를 인증해 원 작성자의 검증·수정 업무로 자동 배정한다. 사람의 분류 확인을 기다리지 않는다. 지적별 처리 근거와 제출 coverage는 [Fix assignment](fix-assignment.md)의 현행 계약을 따른다.
