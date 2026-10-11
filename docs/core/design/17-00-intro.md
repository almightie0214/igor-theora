## 17. Phase 2 2차

> 절 순서가 설계·구현 순서다 (2026-10-06 사용자 결정). 앞 절이 병합되기 전에 뒤 절을 구현하지 않는다. 각 절은 완료 조건 테스트 이름과 변경 허용 경로를 갖는다. 코드가 파싱하는 블록(§5 schema, §11 config JSON)과 §1~§16의 문장은 그 절을 구현하는 Task의 PR에서 함께 고친다.

범위 밖 (§1.3에 남는다): conflict 자동 복구, Design Room, 자가개선 Analyst, Plugin, 역할 추가(§17.5의 `maestro`, §17.13의 `briefer`, §17.28의 `babysitter`, §17.35의 `curator` 제외), 다중 프로젝트 동시 운영. 다중 계정은 §17.14에서 설계했다. 절 순서의 예외: §17.14(`p2-accounts`)는 §17.12(`p2-login`) 뒤, §17.13(`p2-briefer`) 앞에 구현한다 (2026-10-07 사용자 요청, 계정 만료 대응). §17.15(`p2-model-chain`)는 §17.14와 §17.13이 끝난 뒤 구현한다. §17.16(`p2-provider-continue`)은 §17.15가 끝난 뒤 구현한다. §17.17(`p2-compaction-format`)·§17.18(`p2-telegram-handover`)·§17.19(`p2-followup-fixes`)·§17.20(`p2-console-fixes`)·§17.21(`p2-release-progress`)·§17.22(`p2-attempt-continue`)·§17.27(`p2-release-branch`)는 순서와 무관하게 지금 구현한다 (2026-10-08 사용자 결정). §17.28(`p2-babysitter`)·§17.29(`p2-log-view`)·§17.30(`p2-stream-retry`)·§17.31(`p2-settings-select`)·§17.32(`p2-conflict-round`)·§17.33(`p2-log-model`)도 같다 (2026-10-09 사용자 결정. §17.31 뒤에 §17.32). §17.34(`p2-role-picker`)도 같다 (2026-10-10).

