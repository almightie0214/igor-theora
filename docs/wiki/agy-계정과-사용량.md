---
description: Windows agy 로그인 칸의 계정 교대와 신원 검증, 사용량 조회 및 콘솔 연결
---

# agy 계정과 사용량

`agy`는 공식 CLI가 로그인과 모델 요청을 수행하지만, Windows에서는 Theora가 자격 증명 관리자의 단일 로그인 칸을 계정별로 복사해 교대할 수 있다. 동시에 여러 계정을 실행하는 방식이 아니다. 다른 OS와 `claudecode`는 이 칸 교대를 지원하지 않는다. CLI turn 자체는 [[구독-CLI-provider]], 일반 계정 선택은 [[Provider와-계정]]을 보자.

## 자격과 칸의 정산

`core/codex/cli_slot_windows.go`는 일반 자격 `gemini:antigravity`를 읽고 쓰고 지우며 `agy.exe` 프로세스를 찾는다. `core/codex/cli_slot_other.go`는 지원하지 않는다. `cmd/theora/agy_slot.go`의 `agySlot`은 토큰을 해석하지 않고 자격 전체를 홈 비밀 디렉터리의 `agy-auth.json`, `agy-auth-<n>.json`에 이메일과 함께 보관한다. 번호와 `.used` 표식은 재사용하지 않는다. 칸의 상태와 잠금도 비밀 디렉터리에 둔다 → [[홈-비밀-디렉터리]].

`agy-slot.json`에는 active key, 마지막으로 확인한 blob의 SHA-256, 추가 중 상태, PID·ID·key로 된 holder가 있다. 프로세스 간 잠금 아래 `settle`은 칸을 읽고 기록된 digest와 다르면 `agyStatus`로 이메일과 사용량을 식별한다. 식별 전후 자격 전체가 같은 경우에만 계정과 quota를 저장하고 active를 갱신한다. 달라지면 최대 세 번 시도하며, 식별 실패는 모르는 로그인을 지우는 근거가 아니다. 죽은 PID의 holder는 snapshot에서 제외한다.

`acquire`는 정산 뒤 선택한 계정의 유효성과 holder 충돌을 확인하고 필요할 때 칸을 교대한다. 실행 중 holder의 key는 외부 로그인으로 active가 바뀌더라도 변하지 않는다. `start`는 프로세스 시작 전에 획득하고 종료 또는 시작 실패 때 해제한다. `release`는 요청 취소와 무관하게 정산 잠금을 기다리고, 저장 성공한 해제만 완료로 확정하며 마지막 holder가 없어지면 엔진을 깨운다. 모델 목록과 quota 조회는 계정을 지정하지 않고 칸을 획득한다.

덮기·지우기 직전 `writable`은 holder가 없고 PC에 `agy.exe`가 없으며 칸 digest가 정산 결과와 같은지 확인한다. 외부 터미널 agy는 Theora 잠금을 따르지 않고 Windows 자격 증명 관리자에는 비교 후 쓰기 원자 연산이 없다. 따라서 검사와 쓰기 사이 외부 로그인이 덮이거나 지워질 위험은 남고, 유실이 감지된다는 보장도 없다. 터미널에서 쓰는 agy는 다음 실행부터 교대한 칸을 따른다. 자격 증명 관리자 밖에 저장된 로그인은 이 교대의 대상이 아니다.

## 선택과 사용량

`cmd/theora/account_files.go`의 `agyAccountOrder`는 계정 파일과 `accounts.json` 순서를 사용한다. 파일과 사용 표식이 모두 없으면 최초 식별 전 key `agy`로 실행하고, 모두 삭제한 뒤 표식만 남으면 계정 없음으로 기다린다. `agyClient`는 계정 key마다 `CLIClient`를 만들고 칸 획득으로 실행을 감싼다. `cmd/theora/account_switch.go`의 선택은 holder 충돌을 건너뛰고, 획득 경합이나 계정 삭제 시 다른 대상을 시도한다. 칸이 막힌 경우는 인증 거절이 아닌 일시 장애다. `prepareAgy`는 추가 중인 칸을 정산하고 상태 파일이 바뀌면 저장된 quota를 엔진에 다시 읽는다.

`cmd/theora/agy_status.go`의 `agyStatus`는 셸 없이 `agy -p /usage --log-file`을 소유 프로세스로 시작하고 30초 안에 출력과 종료를 기다린다. 로그에서 이메일을, 탭 구분 표에서 남은 비율과 재설정 시각을 읽는다. `agyUsage`는 사용률을 100에서 남은 비율을 뺀 값으로 저장하며 주간·5시간 창과 Gemini·Claude/GPT 묶음을 표시한다. 한 줄의 검증·변환은 `agyUsageRow`·`agyUsageWindow`가 맡는다. `cmd/theora/quota_skip.go`의 `windowApplies`는 ` · ` 뒤 이름을 `/`로 나눈 조각 중 하나가 모델 ID에 들어 있으면 창을 적용한다. 해당 창이 100% 이상이고 재설정 전이면 그 계정을 건너뛴다.

### 비활성 창

한 모델군의 주간 잔여량이 `0%`가 되면 같은 군의 5시간 창이 `Claude and GPT models<탭>Five Hour Limit Remaining<탭>disabled<탭>`처럼 값 칸에 `disabled`로 나온다(운영에서 관측한 출력 형태). 예전에는 이런 줄 하나가 `codex.ErrQuotaFormat`이 되어 남은 모델군의 실행과 칸 정산까지 막혔다. 지금 `agyUsageRow`는 그룹·창 이름이 비어 있지 않고 값이 `disabled`(대소문자 무시)인 줄을 3열이거나, 4열이면서 마지막 칸이 비었거나 RFC3339인 경우에 유효한 비활성 행으로 읽는다. 비활성 창은 제한이 없다는 뜻이므로 `Quota.Windows`에 가짜 수치나 시각을 넣지 않고 생략한다. 5열 이상이거나 마지막 칸이 시각이 아니면 여전히 형식 오류다. 그 밖의 행은 정확히 4열, 0~100의 유한한 `%`, RFC3339 시각을 요구한다. 유효한 행이 하나도 없으면(빈 출력 포함) 형식 오류이고, 유효한 행이 모두 `disabled`이면 빈 `Windows`와 `nil` 오류다. 그래서 `Claude/GPT` 주간 창이 100%여도 `Gemini` 창이 남아 있으면 `agy/gemini-*`는 강등 없이 실행되고 `agy/claude-*`만 `quotaSkip`으로 건너뛴다. 근거: `cmd/theora/agy_status.go`, `cmd/theora/agy_status_contract_test.go`의 `TestAgyStatus`. 착륙 뒤 실제 운영에서 직접 정산·전환이 일어났는지는 이 위키 갱신에서 확인하지 못했다.

### 정산과 새로고침의 저장

`cmd/theora/agy_slot.go`의 `newAgySlot`이 쓰는 기본 `saveQuota`는 `/usage` 전체 표 관측이므로 응답 헤더 부분 병합(`MergeQuota`)이 아니라 전체 교체인 `SaveQuota`를 부른다. 병합은 빈 `Windows`에서 무동작이고 `disabled`로 바뀌어 빠진 이전 5시간 창이나 기존 `quotas.error`를 지우지 못하기 때문이다. 홈 `accounts.state`의 `AgyRefreshError`를 쓰는 곳은 엔진 `fileProvider`뿐이며(`publishAgyRefreshError`, `cmd/theora/child_signals.go`) UI 프로세스의 `agySlot` 단독 경로는 이 값을 건드리지 않는다. 엔진이 검증된 정상 관측을 받는 세 경로는 모두 `p.publishAgyRefreshError("")`로 이전 오류를 즉시 비운다: `prepareAgy`의 `Adding` 정산과 실행 시작 정산(`keepAgyObservation`, `cmd/theora/account_files.go`)과 `recordAgyQuery`의 성공 관측. 정상 정산 뒤에는 `digest == state.Digest`라 추가 `agy -p /usage` 호출이 없다.

`queryAgyQuota`는 `(quota, queried, err)`를 돌려준다. `queried`는 실제 상태 조회로 검증된 관측을 얻었다는 뜻이다. `refreshAgyQuota`는 `err == nil && !queried`(holder 점유, `errSlotBusy`, 관측 없는 `errAccountGone`)일 때만 건너뛴 새로고침으로 보고 기존 오류를 유지한다. `err != nil`이면 `queried`와 무관하게 가림 처리한 오류를 게시하고, `err == nil && queried`이면 모든 창이 `disabled`라 `Windows`가 비어도 오류를 비운다. 빈 창 목록이 곧 건너뜀이 아니기 때문에 반환값으로 둘을 구분한다.

### 인증 실패와 장애 분류

명시적 인증 실패는 로그에 `Print mode: silent auth failed`와 `invalid_grant` 또는 `no stored credentials found`가 함께 있을 때만 `errAgyRejected`다. 그 밖의 실행 실패·타임아웃·신원 누락은 조회 장애이고 잘못된 표는 형식 오류다. 일반 실행 장애는 `agyFailureResult`가 재조회에서 실제 quota 또는 명시적 자격 거절을 확인할 때만 전환한다. 모델·강도 미지원은 기존 대상별 cooldown을 적용한다. 저장 자격의 명시적 거절은 해당 자격 digest에 묶인 `rejected`로 기록하고 새 자격 판에서 풀린다.

### 한도 안내와 요청 안 전환

[[구독-CLI-provider#실패 분류]]에서 정상 prompt의 한도 안내를 `ErrQuotaReached`로 분류하면 `cmd/theora/account_switch.go`의 `fileProvider.Complete` → `accountResult` → `applyAccountOutcome`이 기존 `nextModel` 순서로 다음 후보를 고른다. 실패한 응답은 `Tried`에 한 번 기록하고 성공 응답의 사용량과 분리한다. 후보가 모두 막히면 `noTarget`은 quota 오류를 돌려준다.

`quotaRecheck`는 해당 계정·모델에 이미 적용되는 창을 먼저 확인하고 필요하면 상태 조회를 시도한다. 검증된 관측 시각이 있는 순차 요청은 마지막 관측 후 1분 이내에 재조회하지 않지만, 신원 미확정이나 동시 요청까지 포함한 전역 횟수 상한은 아니다. 정산에서 얻은 관측은 재사용하고 신원 검증과 holder 규칙은 그대로다. 확인된 100% 창은 저장된 모델군과 reset 시각에 따라 선택에서 제외된다.

조회 실패·간격 제한·holder 충돌이나 미지원 OS로 창을 확인하지 못해도 이 요청에서 받은 한도 사실은 유지한다. `applyAccountOutcome`은 이번 요청에 한해 실패한 계정·모델을 제외하므로 같은 모델의 다른 effort는 건너뛰지만 다른 모델은 시도할 수 있다. 다음 요청으로 이 임시 제외를 옮기지 않는다. 안내의 기간이나 `Individual`만으로 창의 종류·모델군·reset 시각을 추정해 저장하지 않으며, 검증된 차단 창이 없으면 최종 오류에도 reset 시각을 만들어 넣지 않는다. 일반 장애를 모두 fallback시키는 정책은 아니다. 근거: `cmd/theora/account_switch.go`, `cmd/theora/quota_skip.go`, 가짜 칸과 ACP 상대를 사용하는 `cmd/theora/agy_quota_fallback_contract_test.go`. 실제 착륙 후 운영 응답에서 전환이 일어났는지는 이 위키 갱신에서 확인하지 못했다.

`cmd/theora/child_signals.go`의 새로고침은 현재 칸만 읽는다. 정산이 이미 식별했다면 그 관측을 재사용하고, 아니면 `queryStatus`가 조회 전후 자격과 성공 이메일을 검증한다. 신원이 검증되지 않은 결과는 이전 계정의 quota·오류·조회 시각이나 거절로 귀속하지 않는다. 대신 새로고침 작업 자체의 오류는 `AgyRefreshError`로 별도 게시해 기존 관측과 구별한다. 저장 실패 시 게시된 값으로 확정하지 않아 다음 새로고침에서 같은 결과도 다시 게시할 수 있다. 칸 밖 계정은 마지막 관측과 시각을 보여 줄 뿐 추정하지 않는다.

### 시작 정산 뒤 재확인과 칸 우회 전환 기록

- **시작 정산 뒤 재확인.** 선택 시점에 실행 가능했던 모델도 칸 획득의 정산이 quota를 교체하면 실행 전에 다시 확인해야 한다. `startAgy`(`cmd/theora/account_files.go`)는 칸을 획득한 뒤 `keepAgyObservation`으로 관측을 반영하고 `agyLaunchQuota`가 요청 모델(`agyModelKey`)에 적용되는 창이 소진이면 칸을 해제하고 `errAgyQuotaSkip`을 돌려준다. `agyStart`(`cmd/theora/agy_slot.go`)는 이 오류를 칸 획득 실패(`errAgyAcquire`)로 분류하지 않는다. `fileProvider.Complete`는 프로세스가 뜨지 않았으므로 응답·오류를 비우고 `Tried`에 남기지 않으며 상태 `quota`로 다시 고른다. 재검증에는 이미 반영한 관측만 쓰고 새 외부 호출은 없다. UI용 `agySlot.start`는 그대로 재확인 없이 칸만 잡는다. 이유는 선택 뒤 정산이 사실을 바꾸면 Claude 소진 상태에서도 이미 고른 Claude 모델이 그대로 돌던 결함이 있었기 때문이다. 근거: `cmd/theora/agy_quota_fallback_contract_test.go`(사슬별 독립 첫 호출과 실제 시작 횟수 검사).
- **칸 때문에 다른 대상으로 빠지는 전환의 reason.** `Complete`는 `errAgyAcquire`를 받으면 대상을 `from`으로, 사유를 가림 처리한 `accountState{State: "slot"}`으로 남기고(`agyAcquireFailure`) 다음 후보를 고른다. 다음 전환 로그(`provider account switch` 또는 `provider model switch`)가 `from="agy/..."`, `reason="slot"`, `detail=accountDetail(사유)`로 남고 `CacheKeys`는 최종 선택 대상이 된다. 후보 순회 안에서 미리 건너뛴 경우는 `selectTargetAccount`가 호출당 한 번 읽은 `agyBlocks`에서 충돌(`errSlotBusy`)이나 `prepareAgyAttempts`가 남긴 사전 정산 실패로 계정을 건너뛸 때 `blockedTargets.addSlot`에 계정별 사유(`slotSkipped`)를 기록한다. `blockedTargets.switchState`는 직전 대상이 `agy`이고 상태가 `order`이며 이번 선택이 그 계정을 실제로 칸 사유로 건너뛴 기록이 있을 때만 `slot`으로 바꾼다. 앞 순서 모델이나 계정이 직전 `agy`를 방문하기 전에 선택되어 복귀하는 경우는 다른 칸 점유가 있어도 `order`가 맞다. 직전 대상이 이미 우회 대상이고 `agy`가 선택 전에 제외되면 `from == to`라 추가 전환 로그와 wake가 없다. 모든 후보가 막히면 `noTarget`의 `blocked.slot` 경로로 `ErrProviderUnavailable`이다. 이전에는 칸 실패 뒤에도 `from`을 갱신하지 않아 로그에 `codex -> agy reason="order"`만 반복되었다. 근거: `cmd/theora/account_switch.go`, `cmd/theora/quota_skip.go`, `cmd/theora/agy_slot_contract_test.go`의 `TestAgySlot`.

## 콘솔 경로

`cmd/theora/console_snapshot.go`의 provider 행은 Windows 지원 여부 `accounts`와 지속되는 `adding`을 제공하며 칸 상태 읽기 오류를 정상 값으로 바꾸지 않는다. `cmd/theora/console_accounts.go`와 `cmd/theora/console_settings.go`는 공개 메타데이터·active·저장된 quota와 새로고침 오류를 노출한다. `cmd/theora/console_provider.go`의 `/provider/cli/add`, `/provider/cli/adopt`, `/provider/cli/cancel`은 각각 칸을 비우고 추가 중으로 점유, 로그인 식별 후 수락, 점유 취소를 수행한다. 순서와 연결 해제는 `cmd/theora/console_order.go`를 쓴다. 읽기와 쓰기 오류의 플랫폼 안내는 `localizeAgyText` 경계에서 선택 언어로 표시한다.

새 계정 화면 `web/src/screens/accounts/settings.tsx`와 `web/src/screens/accounts/CliAccounts.tsx`는 추가 후 터미널에서 `agy` 로그인 안내와 완료·취소를 표시한다. 다시 화면을 열어도 서버의 `adding`을 따른다. `web/src/screens/accounts/AccountCells.tsx`는 이메일·사용 중 표시·quota 막대·관측 시각·순서·연결 해제를 표시하고, 거절된 agy 계정에는 추가로 다시 로그인하라고 안내한다. 자격 blob은 화면 데이터가 아니다.

`cmd/theora/agy_slot_contract_test.go`, `cmd/theora/agy_usage_contract_test.go`, `cmd/theora/agy_account_api_contract_test.go`는 가짜 칸과 실행 결과를 이용하는 계약 검사 자료다. 이 위키 갱신에서는 실제 Windows 자격 증명 관리자와 두 Google 계정을 이용한 운영 관찰의 성공 여부를 확인하지 않았다.
