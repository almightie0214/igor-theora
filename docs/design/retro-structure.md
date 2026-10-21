# 구조 검토를 줄 수 단계 카드에서 retro로 옮긴다 (retro-structure)

## 0. 결과

사용자 요청(2026-10-22, `📐 구조 검토 core_lines 40055줄 — 40000 단계를 넘음 (T-806)` 알림을 보며):

- "개발을 계속 하니까 당연히 라인이 늘어나는건데, 이걸 계속 단계 측정을 하고있었나?"
- "차라리 구조 검토를 retro가 하게끔 하고 카드를 제거하는게 나을것 같아."

계기(2026-10-22 운영 DB 읽기 전용 집계): 2026-10-14부터 10-21까지 8일 동안 상승 `line_step` 카드가 10장 나왔다(`core_lines` 30000·35000·35000(재진입)·40000, `cmd_theora_lines` 10000·12000·14000·16000, `core_package_lines`(core/engine) 12000·14000). 카드는 고정 단계(5,000/2,000/2,000줄)를 넘었다는 사실만 알리고 무엇이 문제인지는 말하지 않는다. 경계 근처에서 줄 수가 오르내리면 같은 단계 카드가 다시 뜬다.

결과로 바꿀 것:

- **줄 수 단계 카드가 없어진다.** 엔진은 착륙 때 `line_step` note를 쓰지 않고 `merge_validated`에 `measure`를 싣지 않는다. 받은편지함 `structure` 행, Telegram `📐 구조 검토` 알림, 브리핑 Inbox의 `structure` 줄, 콘솔 코드 예산 카드의 `다음 단계` 표시가 없어진다. 이 계산만을 위해 있던 빠른 병합 경로의 착륙 측정(`fastLineMeasure`)과 `Git.FirstParents`도 지운다. 줄 수 자동 승인(`line_grant`)과 gate 전 후보·병합 tree 측정은 그대로다.
- **retro가 구조를 본다.** retro packet에 `# Structure` 절이 `# Duplicates` 바로 뒤(`# Reviews` 앞)에 들어간다. packet을 만드는 그 tree(main head detached worktree)를 `Deps.MeasureLines`로 재어 production Go 줄 수(§3.1 셈법)를 싣는다.
  - Metrics에 기간과 무관한 현재 tree 지표로 `core_lines`, `cmd_theora_lines`, core 패키지마다 `package_lines@<패키지 경로>`(예: `package_lines@core/engine`)를 더한다. Runs는 빈 배열이다. 중복 지표(`dup_groups`·`dup_lines`)와 같은 방식이라 카드 evidence에 그대로 쓸 수 있다.
  - 절 본문은 첫 줄 `Production Go lines per package (tests excluded); evidence metrics core_lines, cmd_theora_lines, package_lines@<package>.` 뒤에 `cmd/theora <줄 수>`와 core 패키지마다 `<경로> <줄 수>`를 줄 수 내림차순(같으면 경로순)으로 한 줄씩 둔다.
  - `Deps.MeasureLines`가 nil이면(Theora 저장소가 아닌 프로젝트) 절과 지표를 싣지 않는다. 측정 오류는 중복 측정처럼 run 실패다.
- **retro 계약이 구조 검토의 기준을 말한다.** `roles/retro/agent.md`에 짧은 단락을 더한다: 개발이 이어지면 줄 수는 자연히 늘고 성장 자체는 문제가 아니다. 구조 카드는 Structure·Duplicates·Reviews에서 같은 패키지·파일에 문제가 겹칠 때 낸다. 예를 들어 한 패키지가 서로 다른 책임을 섞고 있다는 것을 코드에서 읽어 확인했을 때, 중복이 그 패키지에 몰릴 때, 같은 파일에 리뷰 지적이 되풀이될 때다. 카드는 문제·근거 지표·대상 패키지를 적고, 읽어 확인한 것과 가설을 나눠 쓴다.
- 지난 `line_step` note와 `merge_validated.measure`는 events에 그대로 남고 아무도 읽지 않는다. 옮기는 코드나 지우는 코드는 없다.

확인:

1. `go test ./core/engine -run '^TestRetroCards$' -count=1` exit 0. 새 사례 `RetroLineMetrics`를 둔다. `MeasureLines`를 주입한 fixture(`retroDuplicateFixture`와 같은 꼴)에서 packet에 `# Structure`가 `# Duplicates` 뒤·`# Reviews` 앞에 있고, 첫 줄과 내림차순 줄들이 위 형식이며, 카드 evidence `package_lines@core/engine`·`core_lines`가 측정값과 같으면 카드가 받아진다. `MeasureLines`가 nil이면 `# Structure`와 `package_lines@` 키가 없다. 측정 오류면 retro run이 실패한다.
2. `go test ./core/store -run '^TestRunEvents$' -count=1`, `go test ./core/engine -run '^TestFakeGitContract$' -count=1` exit 0. `UnpublishedLineMeasures` 사례와 `LineSteps` 조회 검사, 가짜 git의 `FirstParents` 계약 행을 지운다.
3. `go test ./cmd/theora -run '^(TestConsoleInbox|TestConsoleSettings|TestRetroControls|TestConsoleEngine|TestConsoleNavigation)$' -count=1` exit 0. 받은편지함 fixture(`console_project_route_test.mjs`는 TestConsoleNavigation, `console_toast_test.mjs`·`console_engine_menu_test.mjs`는 TestConsoleEngine)의 `structure` 행과 설계 상담 문구는 남은 종류(`retro` 등)로 바꾸고, `console_engine_menu_test.mjs`의 `next_step`을 지운다.
4. `git grep -n -e line_step -e LineStep -e lineSteps -e next_step -e FirstParents -e fastLineMeasure -e landingMeasure -e 📐 -e "'structure'" -e '"structure"' -e "kind==='structure'" -- core cmd roles docs/core` 결과가 없다(`docs/design/`의 지난 Goal 설계 파일은 검색 밖이다).
5. 착륙 뒤 운영자: 다음 착륙에서 `📐` 알림·카드가 오지 않는지, 설정의 코드 예산 카드가 다음 단계 없이 그려지는지, 다음 retro run packet에 `# Structure`가 있는지 본다. gate가 아니다.
6. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. 착륙마다 `publishLineSteps`(`core/engine/line_steps.go:46`, `main_merge.go:33·66·86`)가 고정 단계(`lineSteps`, `line_steps.go:10`) 전이를 `line_step` note로 쓴다. `merge_validated.measure`(`main_merge.go:18·69`, `landingMeasure`), 빠른 경로 측정(`fastLineMeasure`, `merge.go:119`)과 `attemptState.lineMeasure`(`attempt.go:66`)의 보관, `Git.FirstParents`(`types.go:53`, `core/gitops/first_parents.go`, 유일한 호출 `line_steps.go:51`)는 이 계산만을 위해 있다. gate의 줄 검사(`line_budget.go:116`)는 바로 앞(`:112`)에서 잰 값을 읽는다.
- 1-2. 그 note를 `core/store/line_steps.go`(`UnpublishedLineMeasures`·`LineSteps`·`ActiveLineSteps`·`Text`)가 읽어 받은편지함(`cmd/theora/console_structure.go`, `console_inbox.go:210`), Telegram(`telegram_notices.go:159`), 브리핑(`core/briefer/packet.go:81`), 콘솔 예산 카드(`console_settings.go:143` `next_step`, `console/views.js:803`), 설계 상담 문구(`console/console.js:796·2662`)로 보낸다.
- 1-3. retro packet(`core/engine/retro_packet.go:20`)에는 현재 tree의 중복만 있고 패키지별 줄 수가 없다. retro 계약은 구조 검토를 말하지 않는다.
- 1-4. DESIGN §3.1의 단계 단락, §5의 `line_step`·`measure` 형식(`05-storage.md:242·244`), §12의 packet 설명(`12-roles.md:162·172`), §18의 `줄 예산 다음 단계`(`18-console.md:233`), §19의 구조 검토 행·카드·알림(`19-notify.md:16·18·27·33·35·38·84`), TESTS.md RunEvents·ConsoleInbox·RetroCards 행이 지금 동작을 적는다.

## 2. Task

### `retro-structure` — 줄 수 단계 카드를 지우고 retro packet에 패키지별 줄 수를 싣는다

1-1~1-4를 한 Task에서 푼다. 엔진 동작이 바뀌는 곳(착륙 note, packet)은 한 Task 안에서 끝나므로 중간 상태가 없다.

- `core/engine/line_steps.go`를 지운다(`fastLineMeasure` 포함). `merge.go`의 그 호출, `main_merge.go`의 `publishLineSteps` 호출 세 곳과 `mergeValidated.Measure`를 지운다. `attemptState.lineMeasure`를 지우고 `measureAndGrantLines`가 잰 값을 돌려주어 `checkLineBudget`이 그 값을 쓴다. 다른 호출(`line_merge.go:14`)은 새 반환값을 버린다.
- `Git.FirstParents`를 interface(`types.go`)·구현(`core/gitops/first_parents.go`)·가짜(`fake_first_parents_test.go`)·가짜 계약 행(`fake_git_contract_test.go`)에서 지운다.
- `core/store/line_steps.go`, `cmd/theora/console_structure.go`를 지우고 `console_inbox.go`·`telegram_notices.go`·`core/briefer/packet.go`의 호출을 지운다. `console_settings.go`의 `next_step`과 `views.js`의 표시를 지운다. `console.js`의 `structure` 종류 이름과 설계 상담 분기를 지운다.
- `retro_packet.go`에 `duplicatePacket`과 같은 꼴의 줄 수 절을 더한다(§0). 지표 이름을 만드는 곳은 하나다.
- `roles/retro/agent.md`에 §0의 단락을 더한다.
- DESIGN: §3.1의 단계 단락을 "구조 검토는 retro가 packet의 현재 tree 줄 수·중복·리뷰로 판단한다 (§12)"로 바꾼다. §5에서 `line_step`과 `measure`를 지운다. §12 지표 표에 `줄 수` 행(현재 tree, Runs 없음, `MeasureLines` nil이면 없음)을 더하고 packet 설명에 Structure를 넣는다. §18 예산 카드 문장에서 다음 단계를 지운다. §19에서 구조 검토 행·카드·알림을 지운다. TESTS.md의 RunEvents(줄 수 조회 문장 삭제)·ConsoleInbox(구조 검토 삭제)·RetroCards(현재 tree 줄 수 근거 추가)·RetroControls(현재 tree 줄 수 지표는 packet에만 싣고 CLI·콘솔 지표에는 보이지 않는다는 예외) 행을 맞춘다. §10의 `retro metrics` 문단은 바꾸지 않는다.

리뷰 전 필수 검사: `go test ./core/engine -run '^(TestRetroCards|TestFakeGitContract)$' -count=1`, `go test ./core/store -run '^TestRunEvents$' -count=1`, `go test ./cmd/theora -run '^(TestConsoleInbox|TestConsoleSettings|TestRetroControls|TestConsoleEngine|TestConsoleNavigation)$' -count=1`, `go vet ./core/engine ./core/gitops ./core/store ./core/briefer ./cmd/theora`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §3.1, §5(note 형식), §12 retro(지표 표·스케줄·packet·카드), §18 설정 예산, §19 받은편지함·Telegram.

변경 허용 경로:

- `core/engine/line_steps.go`, `core/engine/line_budget.go`, `core/engine/line_merge.go`, `core/engine/main_merge.go`, `core/engine/merge.go`, `core/engine/attempt.go`, `core/engine/types.go`, `core/engine/retro_packet.go`, `core/engine/contracts_test.go`, `core/engine/fake_first_parents_test.go`, `core/engine/fake_git_contract_test.go`
- `core/gitops/first_parents.go`
- `core/store/line_steps.go`, `core/store/contract_run_events_test.go`
- `core/briefer/packet.go`
- `cmd/theora/console_structure.go`, `cmd/theora/console_inbox.go`, `cmd/theora/console_settings.go`, `cmd/theora/telegram_notices.go`
- `cmd/theora/console/console.js`, `cmd/theora/console/views.js`
- `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_toast_test.mjs`, `cmd/theora/console_engine_menu_test.mjs`
- `roles/retro/agent.md`
- `docs/core/design/03-budgets.md`, `docs/core/design/05-storage.md`, `docs/core/design/12-roles.md`, `docs/core/design/18-console.md`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`

## 3. 하지 않는 것

- 기간 동안의 줄 수 증가량은 싣지 않는다. 판단에 필요한 것은 지금 구조이고 성장 자체는 신호가 아니다. 필요하면 retro 카드가 그때 제안한다.
- `theora retro metrics` CLI와 콘솔 회고 지표 화면에는 줄 수 지표를 더하지 않는다. 카드의 근거 값은 카드 파일에 남는다.
- 지난 events의 `line_step`·`measure`와 `inbox-dismissed.json`의 `structure` 키는 건드리지 않는다.
