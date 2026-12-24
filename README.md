# Igor Theora

한국어 · [English](README.en.md) · [성능비교](#성능비교) · [Windows 다운로드](https://github.com/almightie0214/igor-theora/releases) · [소스에서 실행](#소스에서-실행)

Theora는 내 컴퓨터의 프로젝트를 열어 인공지능 모델과 함께 코드를 읽고, 수정하고, 테스트하는 도구다. Windows와 Linux에서 브라우저로 쓸 수 있고 Windows용 앱도 있다.

- **일반 대화**에서는 코드를 물어보거나 수정할 부분을 지정하고, 결과를 보며 다음 요청을 보낸다.
- **Task**에 목표와 완료 조건을 주면 기본적으로 구현자 한 명이 코드 수정과 회귀 테스트를 함께 맡는다. 조율자는 필요할 때만 일을 큰 단위로 나눈다. 한 Task의 구현자들은 같은 작업 사본을 쓴다.

Theora는 후보 스냅샷을 고정하고, 내보낼 파일을 골라 깨끗한 별도 사본에서 환경을 준비하고 검사한다. 리뷰어는 실행 근거와 **내보내기 대상으로 선별된 파일의 변경 내역**을 기준 시점부터 검토한다. 기본 설정에서는 검증을 통과하면 **대상 브랜치에 자동으로 반영한다.** 원격 저장소 `origin`이 있으면 **원격에 먼저 올린 뒤** 로컬 브랜치 갱신을 시도한다.

<details>
<summary>Task를 맡기기 전에 확인할 검사 범위와 실행 권한</summary>

- **검사 선택** · `theora.gate.json`의 `paths`는 변경 파일의 경로가 지정한 경로와 같거나 그 아래에 있는지 본다. 파일을 옮기면 이전 경로와 새 경로를 모두 본다. 모듈 간 의존 관계는 추적하지 않으므로 경로별 빠른 검사와 함께 `paths`를 생략한 핵심 빌드와 통합 검사를 두어 모든 후보에서 실행하는 것이 좋다.
- **제외 경로** · Task 등록과 기준 확인 때 Git이 추적하는 파일이나 그 상위 폴더가 `exclude`에 있으면 거부한다. 검토한 변경과 실제 커밋이 다르면 반영하지 않는다.
- **검사 충돌 예외** · 준비가 성공하고 명령 중단 없이 `checks` 단계만 실패했을 때, 프로그램은 `check_conflict`에 글이 있으면 최종 리뷰를 허용한다. 후보가 그대로이고 다른 거부 사유가 없으면 리뷰어가 빈 지적 목록을 제출할 때 통과한다.
- **모델이 판단하는 부분** · 조율자와 리뷰어는 모든 실패가 **명시적으로 변경이 금지된 기존 테스트와 새 요구의 직접 충돌**일 때만 예외를 인정하도록 지시받는다. 리뷰어는 실패를 하나씩 확인하고 근거가 부족하거나 결함이 섞이면 거부해야 한다. 프로그램은 변경 금지 여부나 근거의 충분성을 독립적으로 확인하지 않으므로 리뷰어가 놓치면 검사가 실패한 채 자동 반영될 수 있다.
- **실행 환경** · 후보를 검증할 때마다 새 폴더와 새 캐시를 쓴다. 운영체제와 도구 버전까지 고정하는 컨테이너와는 달라서 컴퓨터에 따라 결과가 달라질 수 있다.
- **접속과 반영** · 샌드박스 안의 명령은 이 컴퓨터의 로컬 서버(루프백 주소)에 접속할 수 있다. 검증 실패로 코드 반영을 막아도 이미 보낸 네트워크 요청이나 외부 서비스에서 일어난 변경은 자동으로 취소되지 않는다. 원격에 올릴 때는 샌드박스 밖에서 사용자의 Git 설정과 인증 정보를 쓴다. 대상 브랜치에 아직 올리지 않은 로컬 커밋도 함께 올라갈 수 있다.

</details>

## 모델 연결

**설정 → 계정 → 계정 추가**에서 연결 방식을 고른다. `openai`는 공식 OpenAI API 키를 쓰고, `codex-cli`는 설치된 공식 Codex CLI가 로그인과 갱신을 맡는다. **`codex`와 `claude`는 각각 ChatGPT와 Claude 구독에 OAuth로 직접 연결하는 비공식 경로다.** Theora가 로그인 토큰을 사용자 프로필의 `~/.theora/secrets/`에 저장하고 갱신한다. 각 경로는 해당 공식 CLI의 버전과 식별자를 요청에 사용하며 서비스 변경에 따라 동작하지 않을 수 있다.

| 연결 | 설정 이름 | 준비와 확인 |
|---|---|---|
| 직접 API | `openai`, `anthropic`, `xai`, `gemini`, `coral`, `hive`, `tokenharbor` | API 키. `gemini`는 AI Studio 키를 쓴다 |
| 직접 API | `vertex` / `typesafe`, `google` | Vertex 서비스 계정 JSON / 판정 전용 API 키 |
| ChatGPT 구독 직접 연결 | `codex` | 같은 컴퓨터의 브라우저로 `theora login codex` 또는 기기 코드로 `theora login codex --device-code`. 여러 계정을 등록하면 한도 소진이나 인증 거부 시 순서대로 전환한다 |
| Codex 0.179.0 | `codex-cli` | `codex login` → `codex login status`, `codex app-server --stdio`로 계정·모델·한도 조회와 대화 |
| Claude 구독 직접 연결 | `claude` | **계정 추가 → Anthropic → Claude → 브라우저 로그인** 또는 `theora login claude`. 같은 컴퓨터의 브라우저에서 로그인한다. Claude Code 설치나 API 키 없이 모델 목록과 구독 한도를 조회하고 대화·역할에 사용한다 |
| Claude Code | `claude-cli` | `claude auth login` → `claude auth status`, `claude -p`로 실행하고 응답에서 한도 갱신 |
| Antigravity / Grok | `agy` / `grok-cli` | `agy login` / `grok login` 후 `agy acp --disable-telemetry` / `grok agent --no-leader stdio`. 각각 단일 계정 |

Codex CLI와 Claude Code는 로그인할 때마다 별도 계정이 추가된다. 프로필의 `.theora/secrets/cli-accounts/<제공자>/<계정키>/`를 각각 `CODEX_HOME`, `CLAUDE_CONFIG_DIR`로 전달한다. 예를 들어 `codex-cli`와 `codex-cli-2`를 등록한 뒤 계정 화면에서 이름과 순서를 바꾸고 한도·잔액을 다시 조회할 수 있다. `theora logout codex-cli-2`는 해당 폴더 전체(외부 세션 포함)를 지우고 번호 예약용 `.used`는 남긴다. 사용 중인 계정은 실행이 끝나고 제거한다. agy는 운영체제 키링을 쓰며 Grok은 `GROK_HOME`을 지정하지만 다중 계정 격리를 가정하지 않는다.

호환 서버는 **설정 → 계정 → 사용자 지정 API → 주소 추가**에서 이름과 규격, 버전 경로까지의 기본 주소를 저장한다. **계정 추가**에서 해당 서버를 선택해 키를 등록한다. 인증이 필요 없는 로컬 서버는 빈 칸으로 저장한다. **설정 → 모델**에서 목록과 역할 순서를 확인한다. 목록이 컨텍스트 크기를 알려 주지 않으면 역할에 추가한 뒤 크기를 지정해야 대화에서도 선택할 수 있다. 주소를 삭제하려면 먼저 역할에서 빼고 해당 계정을 제거한다.

`GET`·`PUT /api/settings/providers`로 조회·교체하는 `<홈>/config/theora.json`의 설정 예는 아래와 같다. `format`은 `responses`, `chat_completions`, `messages`, `gemini` 중 하나다. 키를 설정에 넣지 않는다. 계정은 사용자 프로필의 `.theora/secrets`에 저장하고 모델 조회와 호출에 쓰며, 계정을 제거하면 인증 파일을 지운다. 계정 번호를 재사용하지 않도록 `.used` 표식은 남긴다. 같은 ID라도 주소나 규격이 다르면 계정을 공유하지 않는다. 대화는 선택 당시 주소·규격을 모델과 함께 기억하고, 제공자가 사라지거나 달라지면 모델을 다시 고르기 전에는 기록을 보내지 않는다.

```json
{"custom_providers":[{"id":"custom:local","base_url":"http://127.0.0.1:11434/v1","format":"chat_completions"},{"id":"acp:local","command":"opencode","args":["acp"]}]}
```

**ACP 추가**에서는 신뢰하는 에이전트 명령과 인자를 구분해 등록한다. 인증은 해당 에이전트에서 한다. **설정 → 모델**에서 대화 대체·조율자·구현자·리뷰어·읽기 역할마다 API와 CLI를 섞어 순서를 정한다. 판정은 직접 API만 쓴다. CLI는 컨텍스트 크기를 몰라도 선택할 수 있다. 대화 입력창과 역할 설정에서 모델이 지원하는 추론 수준과 `openai`·`codex`·`codex-cli`의 서비스 등급(`service_tier`, 예: `priority`)을 고른다. 계정 한도 소진이나 인증 거부 시 다음 계정, 이어 다음 대상으로 대화와 도구 기록을 넘긴다. 같은 계정·모델이 이어질 때만 외부 세션을 재사용한다.

**격리와 사용량** · 직접 API와 내장 도구를 끈 Claude Code는 Theora 도구를 쓴다(격리 모드에서는 `theora-srt`). Task 구현자와 리뷰어는 인증된 `theora` MCP의 `shell`, `shell_output`, `shell_stop`으로 격리된 명령을 실행한다. 리뷰어의 작업 영역은 읽기 전용이며 조율자와 읽기 역할에는 셸을 제공하지 않는다. 다른 CLI와 사용자 지정 ACP의 내장 도구는 **에이전트 자체 격리**에 의존한다. Theora는 전달받은 승인 요청을 역할별로 판정하고, 인증된 로컬 MCP로 역할 도구를 제공하며 Task 후보를 독립적으로 검사한다. 외부 에이전트가 자체적으로 실행한 모든 작업을 Theora가 차단할 수 있는 것은 아니다. 토큰 분석은 제공자가 보고한 값만 더하고 미보고는 ‘확인 불가’, 공식 CLI는 ‘구독 한도’로 구별한다. CLI 턴 내부 호출마다 토큰·비용 상한을 강제할 수는 없다. Task는 외부 턴 전후에 상한을 검사한다. 상한 계산에 필요한 사용량을 받지 못하고 복구할 수도 없으면 `usage_unknown`으로 종료한다.

## Task 운영 통제

기본은 상한 없이 자동 반영이다. 리뷰어가 인정한 검사 충돌 예외도 포함한다. 전역 기본값은 Theora 홈의 `config/theora.json`에서 정한다. 아래 예는 검사 충돌 예외로 통과했을 때만 사용자 검토를 요청한다.

```json
{
  "task_defaults": {
    "landing_mode": "auto", "on_check_conflict": "review",
    "max_tokens": 0, "max_cost_usd": "0", "max_seconds": 0
  }
}
```

개별 등록 파일에 `"controls": {"landing_mode":"review","max_tokens":500000}`를 넣으면 모든 통과 후보를 직접 검토하고 **캐시 제외 토큰**을 50만 개로 제한한다. `max_tokens`는 전체 입력에서 캐시로 재사용한 입력을 뺀 뒤 출력 토큰을 더해 센다. 생략한 항목은 등록할 때 전역값을 따르고 0은 상한을 해제한다. 대화의 등록 카드에서도 선택할 수 있다.

시간은 실제 실행한 기간만 누적한다. 이미 시작한 병렬 요청의 응답까지 합산하므로 상한을 넘길 수 있다. 멈춘 뒤 누적 상한을 높여 재개한다. 비용 상한에는 사용 모델과 대체 모델마다 단가가 필요하다. 콘솔의 설정에서 토큰 분석의 모델 줄이나 멈춘 Task의 ‘상한 변경’에서 100만 토큰당 미국 달러로 소수 여섯 자리까지 적는다. 적은 값은 `config/theora.json`의 `prices`에 `{"openai/planner":{"date":"2026-12-20","input":"1","cached_input":"0.5","cache_write":"1","output":"3"}}` 모양으로 남는다. 예시 단가는 실제 요금과 무관하며 환산액과 청구액은 다를 수 있다.

내부 후보의 변경 내역과 전송 주소, 함께 올라갈 로컬 커밋을 확인한 뒤 승인한다. `origin`이 있으면 검증한 주소 한 곳에 먼저 전송하고 로컬 브랜치를 갱신한다. 기준이 이동했으면 다시 실행해 검증하고 새 번호로 승인한다. 폐기한 Task는 재개할 수 없다. 반영 결과가 불확실하면 복구 전까지 보관과 삭제를 막는다.

```text
theora status T-1
theora task diff T-1
theora task apply T-1 <검토번호>
theora task discard T-1 <검토번호>
theora task limits T-1 --max-tokens 800000 --max-seconds 7200
theora run T-1
```

검토 조회는 저장된 후보와 전송 대상만 읽는다. 승인할 때 최신 기준과 주소를 다시 확인한다. UTF-8이 아닌 패치는 경고와 함께 `patch_base64`로 전달한다. 콘솔 요청의 입력 오류는 400, 없는 Task는 404, 상태 충돌은 409다.

전송 중 연결이 끊겼으면 먼저 `theora run T-1`로 원격 반영 여부를 확인한다. **서버 전송 기록에서 미반영을 확인한 경우에만** `theora task confirm-unpushed T-1 <결과 커밋> <확인한 원격 커밋>`으로 보호를 해제한다. 확인 명령은 다시 전송하지 않는다. 반영 후 사용량 확인이 남았다면 `run`은 정산만 마친다.

## 성능비교

Theora `v0.1.6` · FeatureBench · Windows · 추론 수준 `high` · 2026년 12월 20일(한국 시간)

Windows에서 FeatureBench의 **Sphinx와 SymPy 두 과제**를 실행한 사례다. 전체 평가 점수나 다른 저장소의 성능으로 일반화할 수 없다. 별도 검증을 거치는 Task는 일반 대화보다 전체 소요 시간이 길고 입력 토큰도 더 많이 썼다. 추가 검사에서 Astra는 실패가 줄었고 Opus는 차이가 없었다. Sphinx의 추가 검사 세 가지는 모두 `v0.1.6`의 최종 리뷰 지침에 나온 예시와 겹쳤다. 이후 지침을 일반화했으며 아래 수치는 변경 전 결과다. [재검증 계획](docs/성능-재검증-계획.md)에서 이 한계와 새 과제 선정 기준을 설명한다.

공식 테스트는 변경 전 실패하던 테스트가 이제 통과하는지(**새 기능**), 이미 통과하던 테스트가 계속 통과하는지(**기존 동작**) 확인한다.

**추가 검사**에서는 공식 테스트가 다루지 않은 사례로 세 방식이 완성한 코드를 각각 평가했다. 표의 통과·실패 수는 과제별로 같은 사례를 검사한 결과다.

- **Sphinx 3개** · C 선언 뒤에 남은 글을 구분하는지, 짝이 맞지 않는 괄호를 오류로 처리하는지, 문서 하나를 지워도 다른 문서에 정의된 항목이 남는지 확인했다.
- **SymPy 8개** · 예를 들어 대부분의 값이 0인 행렬에서 0을 생략하지 않고 직접 저장해도 계산 결과가 올바른지, 행렬에 숫자 대신 다항식을 넣어도 필요한 수학적 관계가 성립하는지 확인했다.

![세 방식 모두 공식 검사 전부 통과. Astra의 추가 검사 11개 중 Codex CLI와 일반 대화는 각각 1개, Task는 10개를 통과했다. Opus는 세 방식 모두 1개씩 통과했다.](docs/assets/benchmark-input-ko.svg)

<details>
<summary>검사별 통과 기준과 실행 결과</summary>

- **Sphinx** · `Handle; extra`에서 `extra`를 선언과 분리하고, `int[)]`는 거부해야 한다. 한 문서의 기호를 지울 때 다른 문서에서 정의한 하위 기호는 보존해야 한다.
- **SymPy** · 행렬 `A`의 영공간 기저를 행으로 모은 `N`은 `A * N.T == 0`을 만족해야 한다. 추가 검사 8개의 개별 판정은 기록에 없어 합계만 표시한다.

비교 도구는 Astra(`gpt-6.3-astra`)에서 Codex CLI, Opus(`claude-opus-5-5`)에서 Claude Code `2.1.353`(`--safe-mode`)다. 같은 과제의 비교 도구가 쓴 입력 토큰을 100%로 잡았다. 재사용한 입력을 포함하며 `—`는 호출 횟수 기록이 없다는 뜻이다.

| 모델 · 과제 | 검사 기준 · 지표 | 비교 도구 | Theora 일반 대화 | Theora Task |
|:---|:---|---:|---:|---:|
| **Astra · Sphinx** | 새 기능 구현 | 통과 35/35 | 통과 35/35 | 통과 35/35 |
|  | 기존 동작 유지 | 통과 81/81 | 통과 81/81 | 통과 81/81 |
|  | 선언과 뒤따르는 텍스트 분리 | 실패 | 실패 | **통과** |
|  | 짝이 맞지 않는 괄호 거부 | 실패 | 실패 | **통과** |
|  | 다른 문서의 하위 기호 보존 | 실패 | 실패 | **통과** |
|  | 추가 검사 합계 | 통과 0 · 실패 3 | 통과 0 · 실패 3 | 통과 3 · 실패 0 |
|  | 총 입력 토큰 | 2,864,362 (100%) | **2,082,417** (72.7%) | 6,443,290 (224.9%) |
|  | 소요 시간(분:초) | **07:14** | 07:39 | 23:27 |
|  | 모델 호출 | — | 26회 | 85회 |
|  | 호출당 입력 토큰 | — | 80,093 | 75,803 |
| **Astra · SymPy** | 새 기능 구현 | 통과 70/70 | 통과 70/70 | 통과 70/70 |
|  | 기존 동작 유지 | 통과 16/16 | 통과 16/16 | 통과 16/16 |
|  | 추가 검사 합계 | 통과 1 · 실패 7 | 통과 1 · 실패 7 | 통과 7 · 실패 1 |
|  | 총 입력 토큰 | 3,834,370 (100%) | **2,374,632** (61.9%) | 5,004,069 (130.5%) |
|  | 소요 시간(분:초) | 10:40 | **08:33** | 20:35 |
|  | 모델 호출 | — | 24회 | 67회 |
|  | 호출당 입력 토큰 | — | 98,943 | 74,688 |
| **Opus · Sphinx** | 새 기능 구현 | 통과 35/35 | 통과 35/35 | 통과 35/35 |
|  | 기존 동작 유지 | 통과 81/81 | 통과 81/81 | 통과 81/81 |
|  | 선언과 뒤따르는 텍스트 분리 | 실패 | 실패 | 실패 |
|  | 짝이 맞지 않는 괄호 거부 | 실패 | 실패 | 실패 |
|  | 다른 문서의 하위 기호 보존 | 실패 | 실패 | 실패 |
|  | 추가 검사 합계 | 통과 0 · 실패 3 | 통과 0 · 실패 3 | 통과 0 · 실패 3 |
|  | 총 입력 토큰 | 4,742,060 (100%) | **4,421,891** (93.2%) | 4,901,316 (103.4%) |
|  | 소요 시간(분:초) | 10:25 | **09:56** | 10:13 |
|  | 모델 호출 | 52회 | 52회 | 57회 |
|  | 호출당 입력 토큰 | 91,193 | 85,036 | 85,988 |
| **Opus · SymPy** | 새 기능 구현 | 통과 70/70 | 통과 70/70 | 통과 70/70 |
|  | 기존 동작 유지 | 통과 16/16 | 통과 16/16 | 통과 16/16 |
|  | 추가 검사 합계 | 통과 1 · 실패 7 | 통과 1 · 실패 7 | 통과 1 · 실패 7 |
|  | 총 입력 토큰 | 13,572,008 (100%) | **10,863,542** (80.0%) | 13,821,177 (101.8%) |
|  | 소요 시간(분:초) | 31:36 | **28:20** | 34:31 |
|  | 모델 호출 | 96회 | 89회 | 94회 |
|  | 호출당 입력 토큰 | 141,375 | 122,062 | 147,034 |

</details>

### Terminal-Bench 2.1 (10과제 · Astra 6.3)

[과제 버전 `12b75656`](https://github.com/harbor-framework/terminal-bench-2-1/tree/12b7565679ce5006230b820666353673a133db93/tasks)의 89개 중 **Windows에서 풀 수 있는 10개**를 골랐다. 세 방식 모두 `gpt-6.3-astra`와 추론 수준 `high`를 사용해 과제당 한 번씩 측정했다. Windows에서 푼 결과를 네트워크가 차단된 새 Linux 컨테이너에서 채점했다. 공식 검사를 모두 통과한 과제만 성공으로 셌다. 이 표본으로 전체 성적을 판단할 수 없다.

기존 5과제는 2026년 12월 20일의 Codex CLI 기록과 병합 직전의 Theora 재측정 기록을 사용했다. 병합으로 바뀐 파일 32개는 모두 재측정 당시 기록과 내용이 일치했다. 12월 21일(한국 시간)에는 병합한 `88a50a39`에서 새 5과제를 세 방식으로 실행했다. 실행 전에 과제를 정하고 15회 결과를 모두 포함했다.

| 방식 | 통과 과제 | 전체 토큰 | 재사용 입력 | 신규 입력 | 출력 | 캐시 제외 | 추정 비용(미국 달러) | 시간 중앙값(초) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Codex CLI | 10/10 | 2,508,229 | 2,279,247 | 192,722 | 36,260 | 228,982 | 3.9039 | 73.750 |
| Theora 일반 대화 | 10/10 | 1,094,233 | 895,908 | 150,284 | 48,041 | 198,325 | 3.4823 | 64.755 |
| Theora Task | 9/10 | 4,224,595 | 3,776,811 | 362,700 | 85,084 | 447,784 | 7.8157 | 137.640 |

신규 입력은 전체 입력에서 캐시로 재사용한 입력을 뺀 값이다. 여기에 추론을 포함한 출력을 더하면 캐시 제외 토큰이 된다. 100만 토큰당 신규 입력 8달러, 재사용 입력 0.40달러, 출력 40달러로 환산한 추정치로 실제 구독 청구액과 다를 수 있다. 시간은 채점을 제외했다.

일반 대화와 Codex CLI는 10과제를 모두 통과했다. 일반 대화는 Codex CLI보다 캐시 제외 토큰을 13.4% 적게 썼고 추정 비용도 10.8% 낮았다. 시간 중앙값은 일반 대화가 더 짧았지만 10회 합계는 일반 대화 1,838.00초, Codex CLI 1,251.52초로 일반 대화가 더 길었다.

Task는 별도 검토에 캐시 제외 138,230토큰을 썼고 9과제를 통과했다. 언어 해석기 과제에서는 검토와 수정을 반복하다 2,400초 제한에 도달해 제출 파일을 반영하지 못했다. 이 한 건이 Task 추정 비용의 52.7%를 차지했다.

<details>
<summary>과제별 결과와 측정 조건</summary>

각 칸은 **통과한 검사 수/전체 검사 수 · 캐시 제외 토큰 · 소요 시간(초)** 순이다. 아래 다섯 행이 새 과제다.

| 과제 | Codex CLI | Theora 일반 대화 | Theora Task |
|---|---:|---:|---:|
| `cancel-async-tasks` | 6/6 · 12,814 · 60.17 | 6/6 · 8,875 · 49.58 | 6/6 · 29,562 · 172.33 |
| `regex-log` | 1/1 · 11,537 · 65.70 | 1/1 · 10,217 · 58.73 | 1/1 · 16,870 · 81.38 |
| `log-summary-date-ranges` | 2/2 · 11,037 · 50.03 | 2/2 · 9,133 · 42.44 | 2/2 · 27,459 · 141.19 |
| `polyglot-c-py` | 1/1 · 20,951 · 85.50 | 1/1 · 9,928 · 70.78 | 1/1 · 15,988 · 96.33 |
| `regex-chess` | 4/4 · 39,060 · 256.94 | 4/4 · 36,678 · 301.12 | 4/4 · 54,617 · 344.09 |
| `constraints-scheduling` | 3/3 · 21,309 · 52.70 | 3/3 · 9,874 · 42.66 | 3/3 · 21,758 · 87.66 |
| `sqlite-db-truncate` | 1/1 · 10,858 · 44.91 | 1/1 · 8,107 · 36.64 | 1/1 · 16,007 · 68.81 |
| `llm-inference-batching-scheduler` | 6/6 · 21,469 · 81.80 | 6/6 · 23,103 · 105.67 | 6/6 · 34,113 · 134.09 |
| `circuit-fibsqrt` | 3/3 · 26,470 · 126.58 | 3/3 · 27,444 · 174.66 | 3/3 · 34,728 · 235.31 |
| `schemelike-metacircular-eval` | 1/1 · 53,477 · 427.19 | 1/1 · 54,966 · 955.72 | **0/1 · 196,682 · 2400.42** |

Windows 프로젝트 루트를 `/app`으로 간주하고 채점에 필요한 도구를 미리 설치해 공식 `tests/test_outputs.py`를 실행했다. Task는 캐시 제외 20만 토큰으로 제한하고 기본 브랜치에 반영한 파일을 채점했다. Codex CLI와 일반 대화에는 이 토큰 상한을 두지 않았다. 기존 5과제는 900초로 제한하되 Theora의 `regex-chess`에는 3,600초를 허용했다. 새 과제에는 공식 제한인 900~3,600초를 적용했다. 최대 두 건씩 동시 실행해 소요 시간에 영향을 줄 수 있다.

</details>

## 시작하기

Linux에서는 [소스에서 실행](#소스에서-실행)한 뒤 [첫 대화](#첫-대화)로 넘어간다.

### Windows 앱 설치

1. 64비트 Windows에서 [배포 페이지](https://github.com/almightie0214/igor-theora/releases)의 `Theora-<버전>-x64.exe`를 내려받아 일반 권한으로 실행한다. 서명되지 않은 설치 파일이라 경고가 뜰 수 있다. 출처와 파일 이름을 확인한다.
2. 설치 안내에 따라 명령을 격리해 실행하는 **샌드박스**를 등록한다. 이때 관리자 승인이 필요하다. **공유 PC에서는 기본으로 켜진 ‘프로필 읽기 허용’을 끈다.** 다른 사용자의 샌드박스에서 내 설정 파일에 든 인증 정보를 읽을 수 있다.
3. 시작 메뉴에서 **Theora**를 연다.

[설치 권한과 제거 방법](#windows-설치와-제거) · [브라우저와 휴대폰 접속](#콘솔-접속과-종료)

### 첫 대화

1. **설정 → 계정 → 계정 추가**에서 사용할 모델의 제공자를 선택하고 계정을 연결한다.
2. **설정 → 모델 → 사용 모델**에서 대화에 쓸 모델을 켠다. Task를 쓰려면 조율자, 구현자, 리뷰어에도 각각 모델을 지정한다.
3. **새 대화**의 입력창 아래에서 작업 폴더를 고르고, 입력창의 **모델 고르기**에서 모델을 선택한다.

> **첫 요청 예시**
>
> 파일은 수정하지 말고, 이 프로젝트를 실행하고 테스트하는 명령을 찾아줘. 어느 파일에서 찾았는지도 알려줘.

**Ctrl+K**로 대화와 오간 말, 파일, 동작을 찾고, **Ctrl+F**로 열린 대화에서 찾는다. **Ctrl+/**로 단축키를 모두 본다.

대화 줄을 가운데 단추로 누르면 새 탭에 열리고, **Ctrl+\\**를 누르거나 줄을 대화의 한쪽 절반에 끌어 놓으면 둘을 나란히 본다. **Alt+Z**는 대화 하나만 남기고, **Alt+J**는 오른쪽 패널을 넓힌다. 창을 다시 켜면 보던 탭으로 돌아온다. Windows 앱에서는 다른 프로그램을 쓰다가 **Ctrl+Alt+T**로 새 대화를 연다. 이 키는 **설정 → 일반**에서 바꾸거나 끈다.

입력창에서 **@**는 파일을, **/**는 스킬과 동작을 부른다. **Ctrl+S**는 쓰던 글을 치워 두고, **Ctrl+R**은 지난 말을 찾고, **Shift+Tab**은 권한 모드를 바꾼다. **!**로 시작하는 글은 이 대화의 터미널에서 실행하고, 끝나면 명령과 출력을 입력창에 붙인다. 답하는 동안 보낸 말은 입력창 위에서 기다리며, 누르면 고치고 손잡이를 끌면 순서가 바뀐다. 권한 모드 맨 앞의 **계획**은 모델이 읽기만 하면서 계획을 쓰게 한다. 계획을 승인하면 고치기 시작한다. 직접 연결한 모델과 Claude Code에서 쓸 수 있다. **Alt+Q**는 하던 일을 그대로 두고 패널에서 **곁질문**을 연다. 지금까지의 대화를 알고 읽기만 하면서 답한다. 모델 이름 옆의 빨간 원은 20% 이하로 남은 구독 한도가 있다는 뜻이고, 올리거나 누르면 무엇이 얼마나 남았는지 보인다. 오른쪽의 고리는 대화가 얼마나 길어졌는지 보인다. 가득 차면 저절로 압축하고, 누르면 **지금 압축**할 수 있다.

도우미가 한 일은 답 위에 한 줄로 접혀 있다. 누르면 펼쳐지고 **Ctrl+D**는 모두 여닫는다. 처음 모습과 생각 요약은 **설정 → 일반**의 **작업 과정**과 **생각**에서 고른다.

## Windows 설치와 제거

설치 프로그램은 앱과 샌드박스를 포함한다. 필요한 프로그램이 없으면 인터넷에서 내려받는다. 설치 위치는 `%LOCALAPPDATA%\Programs\Theora`다. 다시 설치할 때 대화와 설정은 유지되며, 멈춘 Task는 목록에서 직접 다시 실행한다. 설치 창은 Windows의 표시 언어에 따라 한국어나 영어로 나오고, 처음 설치하면 앱도 그 언어로 열린다. 앱의 언어는 **설정 → 일반**에서 바꾼다.

<details>
<summary>필요한 프로그램과 설치 오류</summary>

- **[Node.js](https://nodejs.org/dist/v24.24.0/) 22.12.0 이상**과 **[Git for Windows](https://github.com/git-for-windows/git/releases/tag/v2.56.1.windows.2) 2.31 이상**이 필요하다. 없으면 공식 설치 파일을 받고, 이미 설치된 버전이 낮으면 Theora 전용 폴더에 별도로 설치한다.
- **[WebView2](https://developer.microsoft.com/microsoft-edge/webview2/)**는 앱 창을 표시한다. 없으면 Microsoft 설치 도우미로 설치한다.
- **[Theora용 샌드박스](core/sandbox/srt-version.txt)**가 없거나 버전이 다르면 동봉된 파일로 설치한다.

[내려받기 코드](installer/windows/download_windows.go)는 Windows의 WinHTTP를 통해 시스템·사용자 프록시 설정을 따른다. 관리자 단계에서 Node.js와 Git을 받을 때는 받은 양을 표시한다. 두 프로그램은 SHA-256 확인값을 검사한다. [WebView2 검사](installer/windows/verify-webview.ps1)는 Windows 서명, 서명자, Microsoft 루트 인증서와 설치 대상 제품을 모두 확인한다. WebView2를 설치할 수 없으면 설치를 멈춘다. 나머지 도구를 받지 못해도 앱을 설치한다. 해당 기능의 오류와 받을 곳을 확인하고 인터넷 연결 등을 복구한 뒤 설치 파일을 다시 실행한다. 설치 파일에 포함한 코드의 사용 조건과 고지([한국어](installer/windows/NOTICE.txt), [영어](installer/windows/NOTICE.en.txt))는 설치 폴더의 `licenses`에도 있다.

</details>

<details>
<summary>관리자 승인, 프로필 읽기와 이전 버전 업그레이드</summary>

마법사가 이 PC에서 할 일과 관리자 승인이 필요한 이유를 먼저 보인다. Windows PowerShell이 설치기에 포함된 명령으로 검증한 보조 프로그램을 `%ProgramFiles%\Theora-<사용자 식별자>`에 둔다. 이 위치에는 관리자와 시스템만 쓸 수 있다. PC 전체용 Node.js와 Git이 필요하면 공식 설치 프로그램을 사용한다. 샌드박스 전용 계정과 그룹, 암호화한 비밀번호, 이 계정에만 적용되는 네트워크 필터도 필요할 때 준비한다. 샌드박스에서 인터넷은 Theora를 거치고 이 PC의 로컬 서버에는 직접 연결할 수 있다.

승인을 취소해도 앱은 설치된다. 관리자 사본이 없거나 앱의 샌드박스 실행 파일과 판이 다르면 설치 파일을 다시 실행해 승인한다. 그 뒤에는 **설정 → 상태**의 샌드박스 줄에서 다시 등록할 수 있다. 설치 때는 Windows PowerShell, 다시 등록하거나 폴더 권한을 바꿀 때는 보호된 `theora-admin.exe`, PC 전체 등록을 제거할 때는 같은 위치의 `srt-win.exe`가 승인을 요청한다. 마법사나 앱이 안내한 이름과 경로가 다르면 취소한다.

**프로필 읽기 허용**은 처음에 선택돼 있다. 관리자 단계가 끝난 뒤 현재 사용자의 개발 도구와 일부 설정을 읽고 실행하도록 허용한다. 쓰기와 자격 증명 저장소는 제외한다. 다른 사용자의 샌드박스에서도 패키지 저장소 토큰이 든 설정 파일 등을 읽을 수 있으므로 **공유 PC에서는 끈다**. 처음 허용하거나 거둘 때 몇 분 걸릴 수 있다. 끄면 일부 명령이 실패할 수 있으며 나중에 **설정 → 상태**에서 허용할 수 있다. [포크의 허용 범위와 예외](https://github.com/almightie0214/sandbox-runtime/blob/v0.0.83-theora.11/README.md#reading-your-user-profile)를 참고한다.

srt 0.0.83-theora.10부터 사용자별 권한 기록(장부)이 `%LOCALAPPDATA%\theora-sandbox`에서 `%USERPROFILE%\.theora-sandbox`로 옮겨졌다. 그 전 판을 쓰던 PC에서 다시 설치할 때는 먼저 [포크의 업그레이드 절차](https://github.com/almightie0214/sandbox-runtime/blob/v0.0.83-theora.11/README.md#upgrading-to-0083-theora10-on-windows)대로 옛 판으로 남은 권한을 정리하고, 설치한 뒤 옛 폴더를 지우고 프로필 읽기를 다시 허용한다.

</details>

### 제거

Windows **설정 → 앱 → 설치된 앱 → Theora → 제거**에서 진행한다. 기본값은 자료 보존이다.

> **자료 삭제를 선택하면 설치 폴더 전체와 다른 Theora 설치본도 공유하는 `%USERPROFILE%\.theora\secrets`가 지워진다.** 계정 인증과 앱의 로그인 자료도 포함한다. 설치 폴더에 직접 넣은 파일은 먼저 옮긴다.

<details>
<summary>제거할 때 회수하는 권한과 PC 전체 등록</summary>

**어느 쪽이든 현재 Windows 계정에 허용한 프로필 읽기와 유지 중인 쓰기 권한은 모두 거둔다.** 같은 계정의 개발용 콘솔에도 적용되므로 먼저 그 계정의 다른 Theora 세션을 닫는다. 다음 사용 때 프로젝트 쓰기는 다시 요청하며 프로필 읽기가 필요하면 다시 허용한다. 다른 Windows 계정의 개별 권한, PC 전체용 Node.js·Git과 공유 WebView2는 유지한다. 사용자 권한 회수나 파일 정리가 실패하면 원인을 해결한 뒤 제거를 다시 실행한다.

**PC 전체 샌드박스 등록과 앱은 따로 제거한다.** 다른 Windows 사용자의 Theora 관리자 폴더가 있거나 더 새 판이 등록돼 있으면 등록을 남긴다. 데스크톱 앱이 만든 등록임을 확인할 수 없을 때도 남긴다. 화면 없이 제거할 때는 관리자 승인 창을 띄우지 않고 등록을 남긴다. 그 외에 등록을 지울 수 있으면 제거 화면에서 선택한다. 아니요를 선택하거나 관리자 승인을 취소해도 앱은 제거한다. 나중에 다른 사용자가 쓰지 않는지 확인한 뒤 해당 판의 [Theora용 샌드박스 도구](#샌드박스-설치)에서 `theora-srt windows-uninstall`을 실행하면 관리자 승인을 받아 등록을 지울 수 있다.

</details>

## 콘솔 접속과 종료

콘솔은 브라우저에서 Theora를 쓰는 화면이다. `theora console`을 실행하면 이 컴퓨터에서 열 수 있는 **일회용 로그인 주소**가 나온다. 이 주소로 컴퓨터에서 명령을 실행할 수 있으므로 다른 사람과 공유하지 않는다. 주소를 다시 받으려면 콘솔을 켜 둔 채 같은 홈을 쓰는 다른 터미널에서 `theora console link`를 실행한다.

창을 닫으면 화면만 사라진다. 알림 영역에서 다시 열거나 기본 브라우저로 접속할 수 있다. **끝내기**를 고르면 같은 홈의 터미널에서 시작한 Task도 멈추고 서버가 종료된다. 설정의 일반 탭에서 창을 닫을 때도 끝내도록 정할 수 있다. 멈춘 Task는 다시 켠 뒤 Task 목록에서 직접 실행한다.

<details>
<summary>휴대폰 접속과 포트 설정</summary>

휴대폰으로 접속하려면 PC에서 Tailscale Serve의 기본 HTTPS 주소를 `http://127.0.0.1:<콘솔 포트>`에 연결한다. Windows 앱에서는 **설정 → 일반 → 폰에서 접속 → QR 코드 보기**를 누른다. 터미널에서는 `theora console link`가 출력한 폰용 경로를 Serve 주소 뒤에 붙인다.

**로그인 주소나 QR 코드를 가진 사람은 이 PC에서 명령을 실행할 수 있다.** 공유하지 말고 스캔한 뒤 닫는다.

콘솔은 이 PC의 `127.0.0.1`에서만 접속을 받는다. 앱과 `theora console`은 처음에 7317부터 번호를 하나씩 올려 빈 포트를 잡고, 홈의 `config/theora.json`에 `console_port`로 기억한다. 다음부터는 기억한 포트를 먼저 쓴다. 그 포트를 쓸 수 없으면 7317부터 다시 찾아 새 번호를 저장한다. 설정을 읽지 못하면 원본을 그대로 두고 7317부터 찾는다. 읽거나 저장하지 못해도 콘솔은 열리며 화면과 터미널에 오류가 나온다.

폰 접속에는 이 PC의 Tailscale Serve가 필요하다. 포트가 바뀌면 앱과 터미널에 이유와 새 번호를 넣은 명령이 나온다. 예를 들어 새 포트가 7318이면 이 PC에서 `tailscale serve --bg http://127.0.0.1:7318`을 실행한다. Theora는 Serve 설정을 직접 바꾸지 않는다.

</details>

<details>
<summary>계정, 사용량과 오류 확인</summary>

옆 막대 아래 **설정**을 누르면 설정 목록과 **사용량** 패널이 열린다. 남은 한도가 20% 이하이거나 로그인이 없거나 인증 파일에 오류가 있으면 버튼 옆에 점이 생긴다. 마우스를 올리면 이유가 보인다. 프로젝트와 기간별 토큰 집계는 **토큰 분석**에서 확인한다.

**계정**에서 이름을 누르고 고친 뒤 Enter를 누르거나 다른 곳을 누르면 저장된다. Esc로 취소하고 이름을 비워 저장하면 원래 이름으로 돌아간다. 같은 제공자에서는 이름을 다르게 쓴다. 제공자 ID와 계정 키 형식의 이름은 쓸 수 없다. 이름을 바꿔도 인증 파일과 명령에 쓰는 계정 키는 그대로다. 이메일 옆의 눈 단추로 해당 주소만 확인할 수 있고, 창을 다시 열면 가려진다.

첫 대화에서는 입력창의 **모델 고르기**에서 모델을 선택해야 보낼 수 있다. 새 대화는 최근에 만든 미보관 대화의 권한 모드와 모델, 추론 수준, 서비스 등급을 이어받는다. 지난 모델이 사용 목록에 없거나 로그인된 계정이 없으면 권한 모드만 이어받고 모델을 다시 고른다. **설정 → 모델**에서 제공자별로 사용 모델을 한꺼번에 고르거나 뺄 수 있다. 역할에 지정한 모델은 그 역할에서 먼저 빼야 한다. 역할은 하나씩 저장할 수 있고 Task를 시작하려면 조율자, 구현자, 리뷰어가 모두 필요하다.

Task 진행 화면에서 조각이 막히거나 오류가 나면 구현자의 보고를 읽을 수 있다. 조각을 눌러 명령 기록을 열고 실패한 명령을 펼치면 출력과 저장된 원문 경로를 볼 수 있다.

Windows 앱과 콘솔의 오류는 **현황**에서 확인한다. 펼쳐 본 오류는 지워지고, 앱을 종료하면 남은 기록도 사라진다. **설정 → 상태**는 설정 파일, 샌드박스, Git, 계정, MCP에 문제가 없는지와 저장 공간을 보이고, 거기서 샌드박스를 다시 등록하거나 프로필 읽기를 허용할 수 있다. 같은 구역의 **진단 복사**는 문제를 알릴 때 붙일 글을 만들고, **설정 옮기기**는 키를 뺀 설정을 파일로 내보내고 다른 PC에서 가져온다.

</details>

<details>
<summary>콘솔 시작과 종료 시 샌드박스 정리</summary>

`theora console`이 출력한 주소는 지난 세션을 정리하는 동안에도 열 수 있다. 머리줄에 ‘샌드박스 정리 중’이 보이는 동안 새 샌드박스가 필요한 명령은 기다린다. 정리가 실패하면 콘솔 창에 ‘지난 세션 정리 실패’와 원인을 출력한다.

콘솔은 Ctrl-C로 끝내거나 창을 닫는다. Windows에서 이때 이미 진행 중인 샌드박스 쓰기 권한 조회와 회수는 계속된다. 콘솔이 강제로 끝나면 별도로 실행 중인 정리 프로세스가 남은 샌드박스의 쓰기 권한을 거두고 폴더를 지운다. 정리 프로세스가 시작되지 않거나 도중에 끝나도 콘솔은 계속 쓸 수 있다. 이 경우 콘솔이 표준 오류에 원인을 출력하고 강제 종료 뒤 정리는 다음 콘솔이 맡는다. 운영체제 종료나 전원 차단으로 정리가 끊겨도 다음 시작 때 이어서 처리한다. Windows에서 실행 파일을 교체할 때는 같은 파일을 쓰는 정리 프로세스(`theora.exe watch-console`)와 실행 중인 Task도 끝날 때까지 기다린다.

</details>

## 소스에서 실행

[Go 1.26.0 이상](go.mod), [Node.js 24 이상](web/package.json), Git이 필요하다. 저장소를 내려받은 뒤 최상위 폴더에서 실행한다. Windows 설치 파일을 사용했다면 이 과정은 건너뛴다.

### 샌드박스 설치

Theora용 srt 포크를 쓴다. 저장소 맨 위에서 운영체제에 맞는 명령을 실행한다. [지원 판 번호](core/sandbox/srt-version.txt)를 읽어 [배포 파일](https://github.com/almightie0214/sandbox-runtime/releases)을 먼저 내려받고 그 파일로 설치한다.

<details>
<summary>Windows PowerShell</summary>

```powershell
$version = (Get-Content -Raw core/sandbox/srt-version.txt).Trim()
$file = "almightie0214-sandbox-runtime-$version.tgz"
$archive = Join-Path $env:TEMP $file
Invoke-WebRequest -Uri "https://github.com/almightie0214/sandbox-runtime/releases/download/v$version/$file" -OutFile $archive -ErrorAction Stop
npm.cmd install -g $archive
```

Windows에서는 설치 뒤 `theora-srt windows-install --allow-loopback`을 한 번 실행한다(관리자 승인 필요).
PC의 등록 판이 더 높으면 낮추지 않는다. 사용 중인 등록을 지원하는 새 설치 파일을 사용한다.

폴더 권한 변경과 샌드박스 재등록에는 설치본을 한 번 설치해 승인한 관리자 사본이 필요하다. 상태 조회와 프로필 읽기 허용은 현재 선택한 샌드박스 프로그램으로 처리한다.

Windows에서는 엔진을 교체하기 전에 포크를 먼저 설치한다. 권한 변경 버튼을 누르면 설치 프로그램이 Program Files에 둔 `theora-admin.exe`가 관리자 승인을 요청한다. 서명 없는 빌드는 게시자를 알 수 없다고 표시될 수 있다. 승인 전에 실행 파일 위치와 대상 경로를 확인한다. 실행 인자와 권리 범위는 [권한 변경 설명](docs/재설계-코어-인터페이스.md#대화-권한과-턴-되돌리기)에 있다. 다른 프로그램이 바꿀 수 없는 위치의 신뢰할 수 있는 실행 파일을 사용한다. 드라이브 맨 위에는 권한 변경 버튼이 없다. 새 폴더가 필요하면 그 폴더 자체를 작업 폴더(`dir`)로 지정해 다시 실행한다. 쓰기 요청을 허락하면 Theora가 그 폴더를 만든다.

</details>

<details>
<summary>Linux</summary>

먼저 bubblewrap 0.5.0 이상, socat, ripgrep을 설치한다.

```sh
version=$(cat core/sandbox/srt-version.txt)
file="almightie0214-sandbox-runtime-$version.tgz"
archive=$(mktemp -d)/"$file"
curl -fLsS "https://github.com/almightie0214/sandbox-runtime/releases/download/v$version/$file" -o "$archive" &&
  npm install -g "$archive"
```

Ubuntu 24.04 이상에서 AppArmor가 bubblewrap의 실행을 막는 경우 [자동 검사 환경의 설정](.github/workflows/ci.yml)을 참고한다. 이 설정은 시스템 전체의 보호 수준에 영향을 주므로 개인 PC에 그대로 적용하기 전에 범위를 확인한다.

</details>

### 브라우저에서 실행

웹 화면을 먼저 만들고, 콘솔과 명령 실행을 담당하는 프로그램을 같은 `bin` 폴더에 빌드한다. Windows PowerShell과 Linux에서 아래 명령을 쓸 수 있다.

```sh
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/ ./cmd/theora ./cmd/theora-worker
./.theora/bin/theora console
```

터미널에 나온 주소를 열고 [첫 대화](#첫-대화)로 이어간다. 종료할 때는 터미널에서 Ctrl+C를 누른다.

## 명령

아래 예시의 `theora`는 위에서 빌드한 `./.theora/bin/theora`다. Windows 앱 설치본에는 터미널용 실행 파일이 없다. 터미널은 `THEORA_HOME`에 지정한 절대 경로나 실행 파일이 든 `bin`의 상위 폴더를 홈으로 쓴다. 인증 정보는 `~/.theora/secrets`에 보관한다.

```text
theora console [--port N]
theora console link
theora login <제공자>
theora logout <계정>
theora models [제공자]

theora task add <파일> [T-번호]
theora run <Task 번호>
theora status [Task 번호]
theora tell <Task 번호> <내용…>
theora measure <transcript.jsonl>
```

<details>
<summary>대화와 Task의 시간 및 토큰 사용량 측정</summary>

일반 대화나 Task 세션의 실행 시간을 확인하려면 `theora measure <원문 기록 경로>`를 실행한다. 대화는 홈 아래 `projects/<프로젝트>/conversations/<대화>/transcript.jsonl`, Task는 실행 폴더의 `transcript-*.jsonl` 중 한 파일을 지정한다. 명령은 원문을 변경하지 않으며, 입력 문구·코드·도구 인자와 결과 본문을 제외한 JSON 배열을 출력한다.

- 모델 요청마다 시작과 종료, 첫 출력과 첫 도구 호출이 완성된 시각을 확인한다. 시각은 UTC이며 `duration_us`는 마이크로초다. 응답 대기에는 통신과 재시도도 포함된다.
- 입력·재사용 입력·출력과 제공자가 보고한 추론 토큰을 구분한다. 추론 토큰은 출력에 포함되므로 다시 더하지 않는다. 제공되지 않은 측정값은 `null`이거나 생략된다.
- 한 세션 안에서 같은 경로를 읽거나 편집한 기록은 같은 `file_id`로 표시한다. 파일 경로 자체는 내보내지 않는다. 줄 범위 읽기는 실제 반환한 첫 줄과 끝 줄을 `first_line`과 `last_line`으로 표시한다. 한 응답에 여러 호출이 들어갈 수 있으므로 응답 수와 도구 호출 수를 구분한다.
- 메시지와 도구 인자·결과의 텍스트 길이는 UTF-8 바이트다. 편집은 보낸 원문과 새 내용의 크기, 줄 교체 구간 수도 표시한다. 병렬 조회나 백그라운드 작업은 시간이 겹칠 수 있다. 도구별 시간은 승인 뒤의 호출 구간이며 백그라운드 명령은 시작 요청과 출력 조회를 따로 센다.

</details>

## 개발과 검사

[설계와 모듈 간 약속](docs/재설계-코어-인터페이스.md) · [기능별 재설계 현황](docs/재설계-기능-목록.md) · [저장소 작업 규칙](AGENTS.md) · [MIT 라이선스](LICENSE)

[Task 운영 통제 설계](docs/운영-통제-설계.md)에 확정한 정책과 복구 절차가 있다.

<details>
<summary>빌드와 검사</summary>

[샌드박스 설치](#샌드박스-설치)를 마친 뒤 실행한다. 사용하지 않는 코드를 찾는 `deadcode` 설치 방법과 운영체제별 검사 범위는 [저장소 작업 규칙](AGENTS.md#검사)에 있다. Linux에서는 `deadcode` 명령에서 `./cmd/theora-app`과 `./installer/windows`를 뺀다.

```powershell
npm --prefix web ci
npm --prefix web run build
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
deadcode ./cmd/theora ./cmd/theora-app ./cmd/theora-worker ./cmd/structurecheck ./installer/windows
go test -count=1 -timeout=0 ./...
```

웹 개발 서버(`npm --prefix web run dev`)를 켜기 전에 같은 홈의 콘솔을 먼저 켠다. 개발 서버는 시작할 때 `THEORA_HOME`을 지정하면 그 홈에서, 생략하면 저장소의 `.theora`에서 잠긴 `data/console.lock`의 포트를 한 번 읽는다. Linux에서는 잠금을 확인할 때 util-linux의 `flock` 명령을 쓴다. 콘솔을 다시 켜서 포트가 바뀌면 웹 개발 서버도 다시 켠다.

</details>

<details>
<summary>Windows 데스크톱 앱 빌드와 아이콘 교체</summary>

64비트 Windows에서 WebView2 런타임과 위의 샌드박스를 준비한다. WebView2가 없다면 [Microsoft 설치 페이지](https://developer.microsoft.com/microsoft-edge/webview2/)에서 Evergreen Runtime을 설치한다. PowerShell에서 저장소 맨 위를 기준으로 실행한다. 앱은 항상 실행 파일을 넣은 `bin`의 상위 폴더를 홈으로 쓴다. Windows 로그인과 알림 클릭으로 열 때도 같은 홈을 사용하도록 `THEORA_HOME`을 무시한다.

```powershell
npm --prefix web ci
npm --prefix web run build
$env:CGO_ENABLED = '0'
$appHome = Join-Path $PWD '.theora\desktop'
go build -o "$appHome\bin\theora-worker.exe" ./cmd/theora-worker
go build -ldflags '-H=windowsgui' -o "$appHome\bin\theora-app.exe" ./cmd/theora-app
& "$appHome\bin\theora-app.exe"
```

설치한 앱은 직접 실행하거나 Windows 로그인·알림으로 켜도 터미널과 같은 규칙으로 홈의 콘솔 포트를 고른다. 같은 홈의 터미널 서버가 먼저 떠 있다면 그 서버가 사용 중인 포트로 연결한다. 앱 설치본에는 터미널용 `theora.exe`가 필요 없다. Windows 로그인 때 자동 실행은 기본으로 꺼져 있다. 자동 실행은 `bin` 아래의 실행 파일 경로를 사용한다.

실행 파일 아이콘은 `web/public/icon-*.png`를 묶은 리소스다. 그림을 바꿀 때만 GNU Binutils의 `windres`를 준비하고 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File cmd/theora-app/icon.ps1`을 실행한다. 스크립트가 `.theora/icon`에서 `windres -F pe-x86-64 -O coff -i theora.rc -o …\icon_windows_amd64.syso`를 실행한다. 다시 만든 리소스도 함께 커밋한다.

</details>

<details>
<summary>Windows 설치 파일 빌드와 배포</summary>

Windows에서 웹 화면을 빌드한 뒤 저장소 맨 위에서 `./installer/windows/build.ps1 -Version 0.1.0`을 실행한다. [빌드 스크립트](installer/windows/build.ps1)가 필요한 파일을 내려받아 SHA-256으로 검증하고 [설치 스크립트](installer/windows/theora.iss)를 컴파일한다. 출력은 `.theora\setup\Theora-0.1.0-x64.exe`다. srt 판을 바꿀 때는 배포 파일 확인값과 [실행 모듈 목록](installer/windows/srt-lock.json)을 함께 갱신한다.

[설치·배포 자동 검사](.github/workflows/installer.yml)는 `vX.Y.Z` 태그에서 실행한다. 각 자리는 앞에 0을 붙이지 않은 0~65535의 정수다. 예를 들어 `v0.1.0`은 앱 판 0.1.0과 Windows 파일 판 0.1.0.0을 만든다. 새 Windows 실행기에서 [설치 동작 시험](installer/windows/test.ps1)을 통과한 설치 파일만 같은 태그의 GitHub Release에 올린다.

공개 배포 없이 설치 파일을 받으려면 GitHub Actions에서 **Windows 설치와 배포**를 수동으로 실행한다. 시험에 통과하면 실행 결과의 `windows`에서 하루 동안 내려받을 수 있다. 브랜치에서 만들면 판 번호는 `0.0.0`이다.

변경 요청에서는 [설치 프로그램 폴더](installer/windows/) 안의 파일이나 설치 작업 정의([installer.yml](.github/workflows/installer.yml), [build-installer.yml](.github/workflows/build-installer.yml))가 바뀔 때만 설치 파일을 만들고 설치·재설치·제거를 확인한다. [경로 판정 기준](.github/ci.py)에 따라 제품 Go 코드, 웹, Windows 앱이나 최상위 `LICENSE`만 바뀌면 설치 시험을 건너뛴다. 같은 변경 요청의 이전 실행은 취소한다. 이 시험은 실제로 PC 설정과 계정 자료를 변경하므로 개인 PC에서는 실행하지 않는다.

</details>

### Windows 앱 측정

<details>
<summary>시험용 프로필에서 앱을 열고 닫으며 자원 사용량 확인</summary>

사용자 프로필 경로를 바꾸므로 측정 전용 PowerShell 창에서 실행한다. 위에서 Windows 앱을 빌드한 위치를 `$appHome`에 지정한다.

앱의 `--port N`은 측정·시험 전용이다. `--port 0`을 주면 운영체제가 빈 포트를 배정한다. 이 인자는 Windows의 자동 시작이나 알림 클릭으로 실행할 때 저장하거나 전달하지 않는다. 동작 확인은 아래 예처럼 3회만 실행한다. 1,000회 반복 측정은 사용 중 누수가 의심될 때만 한다. 반복 측정은 끝날 때 앱도 정상 종료한다. **실제 홈과 사용자 프로필을 쓰지 않는다.** 시험용 폴더와 포트를 따로 정한다. 어디서나 새 대화를 여는 키는 PC 전체에서 한 프로그램만 쓸 수 있으므로, 쓰고 있는 앱의 키를 빼앗지 않게 시험용 홈의 설정에서 끈다. 창을 계속 열어 두는 측정은 아래 인자에서 `--measure 3`을 `--observe 1m`으로 바꾸고, 측정을 마칠 때 알림 영역에서 끝낸다. 측정 기록에 로그인 주소를 적지 않는다. 측정은 창을 열고 닫으며 자원 사용 내역만 기록한다. 링크 확인은 따로 한다. 앱에서 첨부 파일을 눌러 로그인된 보조 창이 뜨는지, 바깥 링크와 MCP 로그인 최종 주소가 기본 브라우저로 가는지 확인한다.

```powershell
$appHome = Join-Path $PWD '.theora\desktop'
$root = Join-Path $PWD '.theora\window-check'
$bin = Join-Path $root 'home\bin'
$program = Join-Path $bin 'theora-app.exe'
New-Item -ItemType Directory -Force $bin | Out-Null
Copy-Item "$appHome\bin\theora-app.exe","$appHome\bin\theora-worker.exe" $bin
$env:USERPROFILE = $env:HOME = Join-Path $root 'profile'
New-Item -ItemType Directory -Force $env:USERPROFILE | Out-Null
New-Item -ItemType Directory -Force "$root\home\config" | Out-Null
Set-Content "$root\home\config\desktop.json" '{"Hotkey":"off"}'
Start-Process -FilePath $program -ArgumentList '--port 0 --measure 3' -Wait -RedirectStandardError "$root\measure.log"
```

`load`는 회차, 준비까지 걸린 밀리초, WebView2 프로세스 수와 전용 메모리 합계(바이트)다. `zero`는 회차와 창 및 WebView2 프로세스가 모두 사라질 때까지 걸린 밀리초다. `sample`은 회차, 앱 전용 메모리(바이트), 핸들 수, 고루틴 수, 가비지 수집 뒤 Go 힙(바이트)이다. `observe`는 앱 전용 메모리와 자바스크립트 메모리 크기(바이트), 문서·노드·이벤트 처리기 수다. 여러 구간을 비교해 증가 폭이 줄고 일정 범위에 머무는지 확인한다. 끝나면 [저장 자료와 수명](docs/재설계-코어-인터페이스.md#저장-자료와-수명)에 따라 시험용 홈에 해당하는 등록만 지우고 측정 자료와 임시 폴더를 정리한다.

</details>

[![자동 검사](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)
