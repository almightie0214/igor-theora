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

`cmd/theora/agy_status.go`의 `agyStatus`는 셸 없이 `agy -p /usage --log-file`을 소유 프로세스로 시작하고 30초 안에 출력과 종료를 기다린다. 로그에서 이메일을, 탭 구분 표에서 남은 비율과 재설정 시각을 읽는다. `agyUsage`는 사용률을 100에서 남은 비율을 뺀 값으로 저장하며 주간·5시간 창과 Gemini·Claude/GPT 묶음을 표시한다. `cmd/theora/quota_skip.go`의 `windowApplies`는 ` · ` 뒤 이름을 `/`로 나눈 조각 중 하나가 모델 ID에 들어 있으면 창을 적용한다. 해당 창이 100% 이상이고 재설정 전이면 그 계정을 건너뛴다.

명시적 인증 실패는 로그에 `Print mode: silent auth failed`와 `invalid_grant` 또는 `no stored credentials found`가 함께 있을 때만 `errAgyRejected`다. 그 밖의 실행 실패·타임아웃·신원 누락은 조회 장애이고 잘못된 표는 형식 오류다. 일반 실행 장애는 `agyFailureResult`가 재조회에서 실제 quota 또는 명시적 자격 거절을 확인할 때만 전환한다. 모델·강도 미지원은 기존 대상별 cooldown을 적용한다. 저장 자격의 명시적 거절은 해당 자격 digest에 묶인 `rejected`로 기록하고 새 자격 판에서 풀린다.

### 한도 안내와 요청 안 전환

[[구독-CLI-provider#실패 분류]]에서 정상 prompt의 한도 안내를 `ErrQuotaReached`로 분류하면 `cmd/theora/account_switch.go`의 `fileProvider.Complete` → `accountResult` → `applyAccountOutcome`이 기존 `nextModel` 순서로 다음 후보를 고른다. 실패한 응답은 `Tried`에 한 번 기록하고 성공 응답의 사용량과 분리한다. 후보가 모두 막히면 `noTarget`은 quota 오류를 돌려준다.

`quotaRecheck`는 해당 계정·모델에 이미 적용되는 창을 먼저 확인하고 필요하면 상태 조회를 시도한다. 검증된 관측 시각이 있는 순차 요청은 마지막 관측 후 1분 이내에 재조회하지 않지만, 신원 미확정이나 동시 요청까지 포함한 전역 횟수 상한은 아니다. 정산에서 얻은 관측은 재사용하고 신원 검증과 holder 규칙은 그대로다. 확인된 100% 창은 저장된 모델군과 reset 시각에 따라 선택에서 제외된다.

조회 실패·간격 제한·holder 충돌이나 미지원 OS로 창을 확인하지 못해도 이 요청에서 받은 한도 사실은 유지한다. `applyAccountOutcome`은 이번 요청에 한해 실패한 계정·모델을 제외하므로 같은 모델의 다른 effort는 건너뛰지만 다른 모델은 시도할 수 있다. 다음 요청으로 이 임시 제외를 옮기지 않는다. 안내의 기간이나 `Individual`만으로 창의 종류·모델군·reset 시각을 추정해 저장하지 않으며, 검증된 차단 창이 없으면 최종 오류에도 reset 시각을 만들어 넣지 않는다. 일반 장애를 모두 fallback시키는 정책은 아니다. 근거: `cmd/theora/account_switch.go`, `cmd/theora/quota_skip.go`, 가짜 칸과 ACP 상대를 사용하는 `cmd/theora/agy_quota_fallback_contract_test.go`. 실제 착륙 후 운영 응답에서 전환이 일어났는지는 이 위키 갱신에서 확인하지 못했다.

`cmd/theora/child_signals.go`의 새로고침은 현재 칸만 읽는다. 정산이 이미 식별했다면 그 관측을 재사용하고, 아니면 `queryStatus`가 조회 전후 자격과 성공 이메일을 검증한다. 신원이 검증되지 않은 결과는 이전 계정의 quota·오류·조회 시각이나 거절로 귀속하지 않는다. 대신 새로고침 작업 자체의 오류는 `AgyRefreshError`로 별도 게시해 기존 관측과 구별한다. 저장 실패 시 게시된 값으로 확정하지 않아 다음 새로고침에서 같은 결과도 다시 게시할 수 있다. 칸 밖 계정은 마지막 관측과 시각을 보여 줄 뿐 추정하지 않는다.

## 콘솔 경로

`cmd/theora/console_snapshot.go`의 provider 행은 Windows 지원 여부 `accounts`와 지속되는 `adding`을 제공하며 칸 상태 읽기 오류를 정상 값으로 바꾸지 않는다. `cmd/theora/console_accounts.go`와 `cmd/theora/console_settings.go`는 공개 메타데이터·active·저장된 quota와 새로고침 오류를 노출한다. `cmd/theora/console_provider.go`의 `/provider/cli/add`, `/provider/cli/adopt`, `/provider/cli/cancel`은 각각 칸을 비우고 추가 중으로 점유, 로그인 식별 후 수락, 점유 취소를 수행한다. 순서와 연결 해제는 `cmd/theora/console_order.go`를 쓴다. 읽기와 쓰기 오류의 플랫폼 안내는 `localizeAgyText` 경계에서 선택 언어로 표시한다.

새 계정 화면 `web/src/screens/accounts/settings.tsx`와 `web/src/screens/accounts/CliAccounts.tsx`는 추가 후 터미널에서 `agy` 로그인 안내와 완료·취소를 표시한다. 다시 화면을 열어도 서버의 `adding`을 따른다. `web/src/screens/accounts/AccountCells.tsx`는 이메일·사용 중 표시·quota 막대·관측 시각·순서·연결 해제를 표시하고, 거절된 agy 계정에는 추가로 다시 로그인하라고 안내한다. 자격 blob은 화면 데이터가 아니다.

`cmd/theora/agy_slot_contract_test.go`, `cmd/theora/agy_usage_contract_test.go`, `cmd/theora/agy_account_api_contract_test.go`는 가짜 칸과 실행 결과를 이용하는 계약 검사 자료다. 이 위키 갱신에서는 실제 Windows 자격 증명 관리자와 두 Google 계정을 이용한 운영 관찰의 성공 여부를 확인하지 않았다.
