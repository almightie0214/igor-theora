### 17.18 Telegram은 Maestro가 넘긴 것만 묻는다

**관측 (2026-10-08 11:03, `p2-model-chain/model-chain-console` a2).** implementer가 needs_input("submit이 dispositions를 거절한다. 엔진이 기대하는 형식이 다른가")을 냈다. §17.11-4대로 Telegram이 질문을 바로 보냈고 같은 때 자동 Maestro run(976)이 시작했다. 사용자가 37초 뒤 답장("그건 나도 모르지")해 Task가 `ready`가 되었고, Maestro의 정답(`dispositions: []`, `core/agent/finish.go`의 `roundFindings`는 현재 round의 `# Findings`만 센다)은 `running -> ready` 전이 거부로 기록되지 않았다. 엔진 내부 형식처럼 Maestro(§17.5 Maestro 재량)가 답할 질문이 사람에게 먼저 갔다.

**사용자 결정 (2026-10-08).** 문제는 Maestro가 먼저 처리한다. Maestro가 풀지 못해 사람에게 넘긴 것만 사람에게 묻는다. 운영 세션이 있으면 그것도 먼저 보수적으로 정하고 결과를 보고한다 (운영 절차, 코드 밖).

**규칙.**
1. **넘김.** Task가 사람에게 넘어간 것은 그 Task의 blocked를 일으킨 run 뒤에 `escalate`로 끝난 Maestro run이 있거나, 그 run에 Maestro 한도 note(`{"maestro":"limit reached"}`, §17.5)가 있을 때다. blocked를 일으킨 run은 엔진이 한도 note를 붙이는 run과 같은 정의다(`core/engine/maestro.go`의 `maestroBlockingRun`: maestro가 아니고 failure가 있는 가장 최근 run, 단 `merged_gate_failed`인 내부 gate run이면 같은 attempt·round의 바깥 merge run). 엔진의 함수를 내보내 그대로 쓴다. `MaestroNotice.RunID`는 escalate한 Maestro run의 id이고 한도 note가 붙은 run의 id가 아니다. 뒤에 같은 Task가 새 run으로 다시 blocked되면 넘김은 그 run을 기준으로 다시 판정한다.
2. **Telegram 알림 표(§17.11-4)의 needs_input Task·그 밖의 blocked Task 두 행은 1이 참일 때만 보낸다.** 키와 본문 형식, ❓ 답장이 answer가 되는 것은 그대로다. Maestro escalate·한도·결정, Goal 완료, release 행은 바뀌지 않는다. Maestro가 `answer`로 푼 needs_input은 사람에게 묻지 않고 지금처럼 "🧭 Maestro 결정"만 보낸다. `retry`로 푼 Task는 Task 알림 없이 진행한다 (결정 알림은 `answer` 전용이다, §17.11-4).
3. **바뀌지 않는 것.** UI 받은편지함(§17.11)은 지금처럼 needs_input·blocked를 바로 보인다 (사람이 볼 때만 보는 화면이다). 연결 직후의 "기록만"(seed), 키 중복 방지, closed Goal 제외, `/status`, 브리핑(§17.13).

**Task (Goal `p2-telegram-handover`, 하나 `telegram-handover`).** §17 머리의 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). 완료 조건: `TestTelegramWaitsForMaestroHandover`(needs_input Task: Maestro run 없음 → 보내지 않음, Maestro가 `answer`로 끝남 → ❓ 없이 결정 알림만, `escalate`로 끝남 → ❓ 질문을 보내고 그 답장이 answer가 됨. 그 밖의 blocked Task: Maestro run 없음 → 보내지 않음, `retry` → 보내지 않음, `escalate` → ⛔), `TestTelegramSendsOnMaestroLimit`(한도 note가 있으면 넘긴 것으로 본다. `merged_gate_failed`면 note가 바깥 merge run에 있는 경우를 포함한다). 기존 Telegram 테스트 중 needs_input·blocked를 바로 보낸다고 단언하는 것은 Maestro escalate run을 만들고 단언하도록 고친다. 테스트는 실제 Telegram·provider 네트워크와 운영 `.theora/`를 쓰지 않는다. 변경 허용 경로: `cmd/theora/telegram_notices.go`와 `cmd/theora`의 Telegram 테스트, `core/engine/maestro.go`(`maestroBlockingRun`을 내보내는 것만)와 그 호출부, `core/store/maestro_status.go`와 그 테스트(넘김 판정에 필요한 조회만).

