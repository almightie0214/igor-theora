# 리뷰 지적은 원인을 적고 원인에서 고친 것만 해결로 본다 (fix-at-cause)

리뷰 지적(finding)은 그 지적이 비롯된 규칙을 함께 적고, 구현자의 `fixed`는 깨진 가정·규칙이 어디에 있었는지(cause)를 적어야 받아들여진다. 다음 리뷰어는 "지적된 증상이 사라졌는가"가 아니라 "그 원인이 닫혔는가"로 해결을 판정한다. 증상만 막은 수정은 해결이 아니며 같은 번호로 다시 올라간다.

## 0. 결과

사용자 요청(2026-10-20): "독립리뷰를 받다보면 땜빵성 리뷰가 자주 보인단 말야. 리뷰로부터의 지적이 타당한지 검토한 후에, 해당 지적사항이 어떤 원리에서 비롯됐는지 파악하고, 근본적인 해결방법을 가져갈 수 있도록 강제할 수 없을까? 리뷰어가 리뷰하면서 해결방법을 같이 제시해줘도 상관은 없어."

지금 구조에서 땜빵이 생기는 자리:

1. finding은 "어떤 입력에서 틀리는가"(증상)로 쓰인다 (REVIEW-PROTOCOL §4 "재현 조건을 적을 수 있을 때만 finding"). 지적이 비롯된 규칙은 reason에 섞여 있거나 없다.
2. `submit.dispositions`의 `fixed`는 "무엇을 바꿨고 어떻게 확인했나"만 요구한다 (`core/agent/finish.go` `validateDispositions`는 reason이 비었는지만 본다). 지적된 줄에 guard 하나를 넣고 fixed라고 쓰면 계약상 성립한다.
3. 다음 리뷰어는 "증상이 사라졌는가"로 `prior.resolved`를 판정하고, reviewer 계약에 "이미 해결된 문제에 다른 수정을 요구하지 말라"가 있다. 같은 원인의 다른 자리는 재현 조건을 다시 적어 다음 round에 올려야 하고, 그러면 또 guard 하나가 늘어난다.

기준선(`.theora/data/core.sqlite3` 2026-10-20 읽기 전용 조회, 전 기간 Task review run 945건): attempt 575개 중 changes_requested가 1회 133, 2회 22, 3회 5, 4회 이상 3. 이전 finding이 있는 재리뷰 137건의 prior 215건 중 resolved 211(98%), reraises 4. 사람 쪽 설계 리뷰는 provider-table이 r13까지 갔다. 두 번째 리뷰어가 거의 모두 닫는다는 뜻이며, 닫는 기준이 증상 소멸이기 때문이다.

규칙(엔진 tool 계약과 역할 계약, 사람 쪽 프로토콜에 같은 뜻으로 들어간다):

1. **finding은 규칙을 적는다.** `submit_review`의 finding에 `rule`(이 지적이 비롯된 규칙: DESIGN 절, 프로토콜 항목, 또는 "공유 상태는 한 곳에서 지킨다" 같은 일반 원리)을 더한다. blocking finding에 `rule`이 비면 tool 오류다. 해결 제안은 reason에 붙여도 되지만 "제안"이라고 표시하며 요구가 아니다.
2. **fixed는 원인을 적는다.** `submit.dispositions`의 `fixed`에 `cause`를 더한다: 어떤 가정·규칙이 어디서 깨졌는가, 수정이 그 자리인가, 같은 원인이 다른 자리에도 있는가(있으면 어떻게 했는가). `cause`가 비면 submit 거절이다. `rejected`는 reason만으로 지금과 같다. 원인이 허용 경로 밖에 있으면 같은 디렉터리 production은 DESIGN §3.5 2a, 그 밖은 ask_user다.
3. **해결은 원인이 닫힌 것이다.** 다음 리뷰어의 `prior.resolved` 기준은 처리 종류마다 다르다. `fixed`는 disposition의 `cause`가 가리키는 원인과 finding의 `rule`이 코드에서 닫혔을 때만 resolved다. 지적된 입력만 지적된 자리에서 막고 원인이 남은 수정은 `resolved:false`로 reraises하며 reason을 `증상만 막음`으로 시작한다. `rejected`는 지금처럼 거절 근거가 타당하면 resolved다(변경 없는 goal-review 수정이 모든 지적을 rejected로 내는 경로도 그대로). 설계 리뷰는 disposition이 없으므로 새 초안 판본이 finding의 `rule`을 더 위반하지 않으면 resolved이며 `# Designer reply`의 원인 설명은 주장이다. "해결된 문제에 다른 수정을 요구하지 말라"는 이 기준으로 닫힌 뒤에만 적용된다.
4. **교훈은 원리 단위로 남는다.** `.theora/lessons/<goal>.pairs.md`의 쌍에 `- rule:` 줄을 더하고 `- why:`는 finding reason 대신 disposition `cause`를 쓴다.

결과:

- `submit` tool이 `cause` 없는 `fixed`를 거절하고, `submit_review`가 `rule` 없는 blocking finding을 거절한다.
- fix round 메시지와 다음 review packet이 `rule`·`cause`를 보여 주고, review packet의 안내가 처리 종류별 해결 기준을 말한다. 설계 리뷰의 `# Prior findings`와 설계자에게 가는 수정 요청도 finding의 `rule`을 보여 준다.
- implementer·reviewer 역할 계약과 REVIEW-PROTOCOL §4·§5, DESIGN §7.3·§12.2·§12.3·§12.7이 위 규칙을 현행 동작으로 적는다.
- 사람 쪽 설계 리뷰(운영 세션이 Codex에 맡기는 리뷰)도 같은 §4·§5를 따른다: 리뷰어는 finding마다 규칙을, 설계 담당자는 지적마다 원인을 적고, 재리뷰는 원인 닫힘으로 판정한다.

확인:

- 리뷰 전 필수(implementer): Task 1 `go test ./core/agent -run 'TestSubmitContract|TestPacket' -count=1`과 `go test ./core/engine -run TestDesignRegistration -count=1`, Task 2 `go test ./core/agent -run TestRoleFiles -count=1`. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영 세션): fix round가 있는 attempt 30개가 쌓인 뒤 같은 조회를 다시 해서 reraises 수와 `증상만 막음` reason 수, attempt당 changes_requested 분포를 기준선과 나란히 적는다. `증상만 막음`이 0이면 규칙이 작동하지 않는 것이고, attempt당 round 중앙값이 1 이상 늘면 비용을 다시 본다. 목표 수치는 두지 않는다.

이 설계가 바꾸지 않는 것: `prior`·`reraises`의 구조와 번호 규칙(§7.3), finding의 재현 조건 요구(§4), minor finding, Goal review·설계 review의 입력. 설계 채팅의 designer 답(`# Review findings`에 대한 reply)에 원인을 적게 하는 한 문장은 `roles/designer/agent.md`를 고치는 chat-unify의 Task들이 끝난 뒤 따로 더한다. 리뷰어가 땜빵인지 판단하는 것은 모델의 판단이며 기계가 강제하는 것은 "원인과 규칙을 적었는가"까지다. 그래서 위 운영 관찰이 검증이다.

## 1. 부족한 것

- 1-1 `core/agent/types.go:201-205` `Disposition`에 `cause`가 없고, `:213-220` `Finding`에 `rule`이 없다.
- 1-2 `core/agent/finish.go:99-125` `validateDispositions`는 `fixed`의 cause를 보지 않고, `:228` `validateReview`는 blocking finding의 rule을 보지 않는다.
- 1-3 `core/agent/schema.go:58` submit의 disposition 객체와 `:65` submit_review의 finding 객체에 두 필드가 없다.
- 1-4 `core/agent/packet.go:225-229` review packet의 Dispositions 출력에 cause가 없고, `:230` 안내와 `:242` round 메시지의 `# Dispositions` 안내가 원인·해결 기준을 말하지 않는다. findings는 JSON 그대로 찍으므로(`writeFindings`) rule은 필드만 더하면 보인다.
- 1-5 `core/engine/lessons_pairs.go:149-154` `lessonText`가 `why`에 finding reason을 쓰고 rule 줄이 없다.
- 1-6 `roles/implementer/agent.md` "Continue a fix round" 단락이 fixed에 변경·검증 설명만 요구한다.
- 1-7 `roles/reviewer/agent.md` "What deserves a finding"에 규칙 요구가 없고, "Prior findings and dispositions"가 "Check fixed dispositions against the diff and code."로 끝나며 "do not … demand a different fix for a problem that is already resolved"가 조건 없이 있다.
- 1-8 `docs/core/REVIEW-PROTOCOL.md` §4 첫 단락·§5 형식(Blocking 줄, prior 표의 reason 설명, "다음 리뷰는 …" 항목)에 규칙·원인·해결 기준이 없다.
- 1-9 `docs/core/design/07-agent.md:59` submit 행·`:61` submit_review 행·`:74` dispositions 단락·`:76` prior 단락, `docs/core/design/12-roles.md:43` (§12.2 fix round 문장)·`:65` (§12.3 prior 문장)·`:117` (§12.7 쌍 형식)이 현행 계약만 적는다.
- 1-11 `core/engine/design_review.go:228-236` `designReviewFindings`가 severity·file·summary·reason만 문자열로 찍는다. 이 출력이 다음 설계 리뷰의 `# Prior findings`(`:173`)와 설계자에게 보내는 수정 요청(`:270`)에 쓰이므로 제출된 `rule`이 거기서 사라진다.
- 1-10 `core/agent/contract_submit_contract_test.go`·`contract_packet_test.go`에 cause·rule 사례가 없고, `contract_role_files_test.go:61-105` implementer·reviewer 문장 목록에 새 문장이 없다.

## 2. Task

1. **`cause-fields` — submit은 원인 없는 fixed를, submit_review는 규칙 없는 blocking을 거절한다** (production 약 40줄) — 부족한 것: 1-1~1-5, 1-11, 1-9의 §7.3·§12.7, 1-10의 SubmitContract·Packet. 읽을 것: DESIGN §7.3(역할별 제출 tool 표와 dispositions·prior 단락), §7.8(round 메시지), §12.7(교훈 쌍 형식).
   - `core/agent/types.go`: `Disposition`에 `Cause string \`json:"cause,omitempty"\``, `Finding`에 `Rule string \`json:"rule,omitempty"\``.
   - `core/agent/schema.go`: submit의 disposition 객체에 `cause`(string, 필수 목록에는 넣지 않고 검증에서 본다), submit_review의 finding 객체에 `rule`(string). 설명 문자열에 "fixed needs cause", "blocking needs rule"을 한 구절씩.
   - `core/agent/finish.go`: `validateDispositions`에서 `action == "fixed"`이고 `strings.TrimSpace(d.Cause) == ""`이면 `errors.New("fixed disposition requires cause: the broken rule or assumption, where it lives, and whether the same cause exists elsewhere")`. `validateReview`에서 `severity == "blocking"`이고 `Rule`이 비면 `errors.New("blocking finding requires rule: the rule or principle the finding comes from")`.
   - `core/agent/packet.go`: `writeReviewContext`의 disposition 줄을 `%d. %s: %s` 뒤에 cause가 비어 있지 않으면 `\n   cause: %s`를 붙여 쓴다. 그 아래 안내를 "각 이전 finding의 해결 여부를 `prior`에 적는다. fixed는 disposition의 cause와 원래 finding의 rule이 코드에서 닫혔을 때만 resolved다. 지적된 입력만 지적된 자리에서 막고 원인이 남았으면 resolved:false로 두고 reason을 `증상만 막음`으로 시작한 뒤 reraises로 다시 올린다. rejected는 거절 근거가 타당하면 resolved다. 새 finding은 blocking만 올린다."로 바꾼다. `BuildRoundMessage`의 `# Dispositions` 안내를 "각 finding을 고치거나 근거를 적어 거절하고 `submit.dispositions`에 전부 보고하라. fixed에는 cause(깨진 가정·규칙과 그 자리, 수정이 그 자리인지, 같은 원인의 다른 자리 처리)를 적는다. 지적된 줄에서 입력만 막는 수정은 해결이 아니다."로 바꾼다.
   - `core/engine/design_review.go` `designReviewFindings`: 각 finding의 reason 줄 앞에 `Rule`이 비어 있지 않으면 `규칙: %s` 줄을 찍는다. 다른 변경 없음.
   - `core/engine/lessons_pairs.go` `lessonText`: `- finding:` 다음에 `- rule: <finding.Rule 300자>` 줄, `- why:`에 `disposition.Cause`(1,200자). 형식 상수 외 다른 변경 없음.
   - `docs/core/design/07-agent.md`: submit 행의 `dispositions?` 설명에 "fixed는 cause 필수", submit_review 행의 finding 필드 목록에 `rule?`과 "blocking은 rule 필수"; dispositions 단락에 "`fixed`는 비어 있지 않은 `cause`(깨진 가정·규칙과 그 자리, 같은 원인의 다른 자리 처리)를 더하며 없으면 거절이다."; prior 단락에 "resolved의 기준은 처리마다 다르다: fixed는 cause가 가리키는 원인과 finding의 rule이 코드에서 닫힌 것이고 지적된 자리에서 입력만 막은 수정은 unresolved다. rejected는 타당한 거절, 설계 review는 새 판본이 rule을 더 위반하지 않는 것이다." 날짜·이력 없음.
   - `docs/core/design/12-roles.md` §12.7 쌍 형식 문장에 `rule(300자)`를 더하고 `why`를 "disposition의 cause(1,200자)"로 바꾼다.
   - 테스트: `TestSubmitContract`에 표 행 — fixed에 cause 없음 → 거절, cause 있음 → 수용, rejected에 cause 없음 → 수용, blocking finding에 rule 없음 → 거절, minor에 rule 없음 → 수용. `TestPacket`에 표 행 — fixed disposition의 cause가 review packet에 `cause:` 줄로 보이고 안내에 `증상만 막음`이 있다, round 메시지 안내에 `cause`가 있다. `TestDesignRegistration`의 `DesignReviewChanges` 사례에서 fixture finding에 rule을 주고 설계자에게 간 수정 요청 본문에 `규칙:` 줄이 있는지 확인한다. 새 top-level 테스트·TESTS.md 계약 줄은 없다(SubmitContract·Packet·DesignRegistration 계약의 입력 변형).
   - 기존 fixture가 rule 없는 blocking finding·cause 없는 fixed disposition을 보내는 테스트는 계약 변경으로 깨지므로 준비 부분만 고친다(DESIGN §3.5 rule 1, submit `adjacent`에 기록): `core/engine/fixture_test.go:180`, `core/engine/contract_submit_scope_boundary_test.go:47,121`, `core/engine/contract_design_review_test.go:231`, `core/engine/contract_goal_review_test.go`, `cmd/theora/console_contract_test.go`, 허용 경로 안의 `contract_submit_contract_test.go`·`contract_packet_test.go`. 단언·기대값은 바꾸지 않는다.
   - 완료 조건 테스트: `TestSubmitContract`, `TestPacket`, `TestDesignRegistration`. 변경 허용 경로: `core/agent/types.go`, `core/agent/schema.go`, `core/agent/finish.go`, `core/agent/packet.go`, `core/agent/contract_submit_contract_test.go`, `core/agent/contract_packet_test.go`, `core/engine/lessons_pairs.go`, `core/engine/design_review.go`, `core/engine/contract_design_review_test.go`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`. touches: 같은 목록. deps: 없음.
   - brief — 왜: 지적된 줄에 guard 하나를 넣는 수정이 계약상 fixed로 통과하고 다음 리뷰어가 증상 소멸로 닫아 패치워크가 쌓인다. 무엇을: fixed의 cause와 blocking의 rule을 tool이 요구하고 packet이 보여 주며 교훈 쌍이 원리를 남긴다. 어떻게: 구조체 필드 둘, 검증 둘, packet 문장 셋, 설계 리뷰 출력 줄 하나, 교훈 형식 줄 하나.

2. **`cause-contracts` — 구현자는 원인을, 리뷰어는 규칙을 적고 재리뷰는 원인 닫힘으로 판정한다** (문서·계약, 코드 변경 없음) — 부족한 것: 1-6~1-8, 1-9의 §12.2·§12.3, 1-10의 RoleFiles. 읽을 것: DESIGN §12.2·§12.3, §7.3, REVIEW-PROTOCOL §4·§5. deps: `cause-fields`(계약이 가리키는 필드가 먼저 있어야 한다).
   - `roles/implementer/agent.md` "Continue a fix round in the same conversation" 단락, "For fixed, explain the relevant change and verification." 뒤에: A fixed entry also needs `cause`: the assumption or rule that was broken and where it lives, whether your change is at that place, and whether the same cause exists elsewhere and what you did about it. Fix at the cause, not at the reported line: a guard that blocks only the reported input while the cause remains is not a fix, and the next reviewer keeps the finding open. When the cause lives outside the allowed paths, DESIGN §3.5 covers a same-directory production cause with a regression test; otherwise call ask_user.
   - `roles/reviewer/agent.md` "What deserves a finding" 첫 단락, "Anchor it to the candidate…" 문장 뒤에: Name in `rule` the rule or principle the finding comes from (a DESIGN section, a protocol item, or a general rule such as "shared state is guarded in one place"); submit_review rejects a blocking finding without one. You may propose a fix in reason, marked as a proposal; the implementer still states the cause in its own words. "Prior findings and dispositions" 첫 단락의 "Check fixed dispositions against the diff and code."를 다음으로 바꾼다: Check fixed dispositions against the diff and code: a fixed finding is resolved only when the cause named in the disposition's `cause`, and the rule in the original finding, is closed in the code. A change that only blocks the reported input at the reported site while that cause remains is a symptom fix: mark it resolved:false, reraise it, and start the reason with `증상만 막음`. A valid rejection closes its finding as before, and in a design review a finding is resolved when the new revision no longer violates its rule. Do not demand a different fix once a finding is closed by these criteria. 둘째 단락의 "Do not silently lose that link or demand a different fix for a problem that is already resolved."를 "Do not silently lose that link."로 바꾼다. agent.md+theora.md 합계 20,000자 상한(`TestRoleFiles`)을 지킨다(현재 reviewer 18,197자).
   - `docs/core/REVIEW-PROTOCOL.md` §4 첫 단락 끝에: "finding마다 그 지적이 비롯된 규칙(DESIGN 절, 이 문서의 항목, 또는 일반 원리)을 적는다. 해결 제안을 붙여도 되지만 제안이라고 표시하고 요구로 쓰지 않는다. 구현자·설계 담당자는 원인을 자기 말로 적는다." §5 형식의 Blocking 줄을 `<file:line> — <무엇이 틀렸고 어떤 입력에서 드러나는가> — 규칙: <비롯된 규칙> — 설계 근거: DESIGN §x.y — reraises: …`로, prior 표의 reason 열 설명을 "diff·gate 근거 또는 확인 불가 사유. fixed는 원인이 닫혔는가(지적된 입력만 지적된 자리에서 막고 원인이 남았으면 false, reason은 `증상만 막음`으로 시작), rejected는 거절 근거가 타당한가, 설계 리뷰는 새 판본이 규칙을 더 위반하지 않는가"로, "다음 리뷰는 **이전 finding의 해결 여부**를 …" 항목에 "해결의 기준은 fixed는 구현자가 disposition `cause`에 적은 원인과 finding의 규칙이 코드에서 닫힌 것, rejected는 타당한 거절, 설계 리뷰는 새 판본이 finding의 규칙을 더 위반하지 않는 것이다. 설계 담당자의 답에 적힌 원인은 주장이지 근거가 아니다."를 더한다. 사람 쪽 reviewer run이 아닌 리뷰어(Codex 세션)도 같은 형식이다.
   - `docs/core/design/12-roles.md` §12.2 마지막 단락의 "findings가 있는 fix round는 각 번호를 정확히 한 번 fixed/rejected와 근거로 보고한다(§7.3)." 뒤에 "fixed는 깨진 가정·규칙과 그 자리, 같은 원인의 다른 자리 처리를 cause로 적고 원인 자리에서 고친다. 지적된 줄에서 입력만 막는 수정은 해결이 아니다." §12.3 prior 단락의 "이전 finding부터 prior로 해결 여부와 reason을 판정하고 확인할 수 없으면 unresolved로 둔다." 뒤에 "해결 기준은 처리마다 다르다: fixed는 disposition의 cause와 finding의 rule이 코드에서 닫힌 것이며 증상만 막은 수정은 `증상만 막음`으로 unresolved다. rejected는 타당한 거절이면 닫고, 설계 review는 새 판본이 rule을 더 위반하지 않으면 닫는다. blocking finding은 비롯된 rule을 적는다." 날짜·이력 없음.
   - `core/agent/contract_role_files_test.go` `roleFileTexts`: implementer에 "A fixed entry also needs `cause`", "a guard that blocks only the reported input while the cause remains is not a fix"; reviewer에 "Name in `rule` the rule or principle the finding comes from", "resolved only when the cause named in the disposition's `cause`", "start the reason with `증상만 막음`", "!demand a different fix for a problem that is already resolved". `docs/core/REVIEW-PROTOCOL.md` 목록에 "규칙: <비롯된 규칙>". 새 테스트 함수 없음.
   - 완료 조건 테스트: `TestRoleFiles`. 변경 허용 경로: `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/design/12-roles.md`, `core/agent/contract_role_files_test.go`. touches: 같은 목록. deps: `cause-fields`.
   - brief — 왜: tool이 필드를 요구해도 계약이 뜻을 말하지 않으면 구현자는 한 줄로 때우고 리뷰어는 증상 소멸로 닫는다. 무엇을: 구현자 계약에 원인 서술과 원인 자리 수정, 리뷰어 계약에 규칙 서술과 원인 닫힘 판정, 프로토콜·DESIGN에 같은 규칙. 어떻게: 기존 단락에 문장을 더하고 조건 없는 "다른 수정을 요구하지 말라"를 조건부로 바꾸며 역할 파일 문장 검사에 항목을 더한다.

전환: 재빌드 시점에 진행 중인 attempt의 fix round는 같은 대화에서 새 tool schema를 받으므로 cause 없는 fixed는 tool 오류로 거절되고 모델이 고쳐 다시 낸다. 재빌드 전 review의 finding에는 rule이 없고, 그 attempt의 교훈 쌍은 `rule:`이 비며 재빌드 전에 제출된 disposition의 `why:`도 빈다. 한 번 지나가는 일이므로 보정 코드를 두지 않는다. 리뷰 전 필수 검사는 Task의 완료 조건 테스트뿐이다. 전체 검사는 엔진 gate가 한다.
