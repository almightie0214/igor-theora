# Igor Theora

한국어 · [English](README.en.md) · [日本語](README.ja.md) · [简体中文](README.zh.md) · [제품 소개](https://igor-theora.pages.dev/?lang=ko) · [Windows 다운로드](https://github.com/almightie0214/igor-theora/releases) · [소스에서 실행](#소스에서-실행) · [개발과 검사](#개발과-검사)

Theora는 내 컴퓨터의 프로젝트를 열어 인공지능 모델과 코드를 읽고, 고치고, 테스트하는 도구다. Windows 앱이나 Windows·Linux의 브라우저에서 쓴다. 파일과 명령은 내 컴퓨터에서 다루고, 대화와 작업에 필요한 코드·명령 출력은 선택한 모델에 보낸다.

| 하고 싶은 일 | 시작할 곳 |
|---|---|
| 코드를 이해하고 한 단계씩 수정하기 | [새 대화](#첫-대화)에서 폴더와 모델을 고른다. 수정 전에 접근 방법부터 보려면 **계획**을 고른다. |
| 같은 문제를 여러 모델에 맡기기 | [여러 모델로 비교](#작업-사본과-모델-비교)로 각자 다른 폴더에서 작업하게 하고 원하는 결과를 가져온다. |
| 구현부터 검사와 반영까지 맡기기 | [Task](#task-운영-통제)에 목표와 완료 조건을 준다. **기본 설정에서는 검사와 리뷰를 통과하면 `origin`에도 올린다.** |
| 말로 지시하고 답을 듣기 | [음성 모드](#음성으로-대화하기)를 켠다. 음성 인식은 내 컴퓨터에서 하고, 인식된 글은 지금 보는 대화로 보낸다. |
| 여러 프로젝트의 대화를 한곳에서 챙기기 | 아무 대화에서나 [다른 대화와 Task](#다른-대화와-task-살피기)의 상태를 묻고 할 말을 전하게 한다. |
| 정해진 때에 점검하거나 수정하기 | [예약](#예약)으로 읽기 전용 대화나 Task를 실행한다. |

## 시작하기

<!-- guide -->

### Windows 앱 설치

1. 64비트 Windows에서 [배포 페이지](https://github.com/almightie0214/igor-theora/releases)의 태그와 파일 이름을 확인한다. `v0.5.0`의 설치 파일 이름은 `Theora-0.5.0-x64.exe`다. 서명되지 않은 파일이라 Windows가 경고할 수 있다.
2. 일반 사용자로 설치 파일을 실행한다. 모델의 명령을 격리하는 샌드박스를 등록할 때 관리자 승인이 필요하다. **공유 PC에서는 ‘내 프로필의 개발 도구와 설정 읽기 허용’을 끈다.** 다른 사용자의 샌드박스에서도 내 설정 파일에 든 인증 정보를 읽을 수 있다.
3. 시작 메뉴에서 **Theora**를 연다. 설치나 권한 설정에 문제가 있으면 [Windows 설치와 제거](#windows-설치와-제거)를 참고한다.

Linux에서는 [소스에서 실행](#소스에서-실행)한 뒤 터미널에 나온 일회용 주소를 연다. 다른 기기에서 같은 콘솔을 쓰려면 [휴대폰 접속](#휴대폰-접속)을 참고한다.

### 첫 대화

1. **설정 → 계정 → 계정 추가**에서 회사를 고르고 [모델에 연결](#모델-연결)한다. API 키, 구독 로그인, 설치된 명령줄 도구 중 사용할 방식을 고른다.
2. **설정 → 모델 → 사용 모델**에서 대화에 쓸 모델을 켠다.
3. **새 대화**에서 프로젝트 폴더를 고른다. 폴더 없이 시작하면 이 대화만의 빈 Git 저장소가 생긴다.
4. 입력창의 **모델 고르기**에서 모델을 선택하고 권한을 확인한다. 새 대화는 최근 대화의 모델과, 같은 프로젝트에서 최근에 시작한 대화의 권한 모드로 시작한다. 처음 여는 프로젝트는 **묻기**로 시작한다. 읽기만 하려면 **계획**을 선택한다.

> 파일은 수정하지 말고 이 프로젝트를 실행하고 테스트하는 명령을 찾아줘. 근거가 된 파일과 줄도 알려줘.

답에 나온 파일과 줄을 누르면 옆 패널에서 원문이 열린다. 이어서 수정을 요청했다면 `Alt+2`로 **변경**을 열고 바뀐 줄에 댓글을 달아 다음 요청과 함께 보낼 수 있다.

### 권한 모드

입력창에서 `Shift+Tab`으로 바꾼다. 다음은 별도 규칙이 없을 때 Theora가 직접 실행하는 도구의 동작이다.

| 모드 | 파일과 명령을 다루는 방식 |
|---|---|
| **계획** | 읽기만 하며 계획을 제안한다. 계획에 의견을 남기거나 승인하고 구현을 시작한다. 직접 연결한 모델과 Claude Code에서 쓸 수 있다. |
| **묻기** | 파일을 쓰거나 읽기 전용이 아닌 명령을 실행하기 전에 묻는다. 명령은 샌드박스에서 실행한다. 판정 모델이 없을 때는 모델이 쓰기를 요청하거나 작업 폴더가 없으면 바로 묻고, 나머지 명령은 아무 파일도 쓸 수 없는 샌드박스에서 먼저 실행한다. |
| **자동** | 작업 폴더 안의 파일을 바로 고치고 허용된 범위에서 명령을 격리해 실행한다. 범위 밖 쓰기 등은 판정 모델이 확인한다. |
| **전체 권한** | 판정 모델이 확인한 셸 명령을 **파일·네트워크 격리 없이 내 계정 권한으로** 실행한다. |

**설정 → 권한 → 규칙 시험**에서 파일 경로, 웹 주소, MCP 도구에 어떤 규칙이 적용되는지 확인한다. 격리된 셸도 이 PC의 로컬 서버에 접속할 수 있다. 파일을 되돌려도 이미 보낸 요청이나 외부 서비스의 변경은 취소되지 않는다.

### 작업 사본과 모델 비교

커밋이 있는 Git 저장소에서 **새 대화 → 작업할 곳**을 연다. **프로젝트 폴더**를 고르면 원본을 바로 고친다. **새 작업 사본**을 고르면 따로 꺼낸 폴더에서 고친다. 현재 브랜치에서 시작할 때는 커밋하지 않은 변경도 함께 넣을 수 있다.

**모델 고르기 → 여러 모델로 비교…** 메뉴에서 모델 2~4개를 선택하고 요청을 한 번 보낸다. 같은 상태에서 시작하되 모델마다 대화와 작업 사본이 따로 생긴다. 답과 변경을 살펴보고 원하는 결과 옆의 **고르기**를 누른 뒤 **프로젝트 폴더로 가져오기** 창에서 확인한다.

### 대화와 패널

| 동작 | 기본 단축키 또는 입력 |
|---|---|
| 대화·메시지·파일·동작 찾기 / 현재 대화에서 찾기 | `Ctrl+K` / `Ctrl+F` |
| 파일·대화·터미널 참조 / 스킬과 동작 선택 | `@` / `/` |
| 대화 두 개 나란히 보기 / 새 패널 탭 열기 | `Ctrl+\` / `Alt+P` |
| 지금 하는 일은 그대로 두고 읽기 전용 **곁질문** 열기 | `Alt+Q` |
| 관계도 / 변경 / 캔버스 / 터미널 / 할 일 / 파일 / 브라우저 | `Alt+1`부터 `Alt+7`까지 |
| 음성 모드 켜고 끄기(Windows 앱, 다른 창을 쓰는 중에도 됨) | `Ctrl+Alt+V` |
| 작업 과정 펼치기 / 앞의 말로 되감기 | `Ctrl+D` / `Alt+U` |
| 현황 / 단축키와 사용 안내 | `Alt+0` / `Ctrl+/` |

- **터미널**은 모델의 샌드박스가 아니라 내 셸이다. 열린 대화의 입력창에 `!git status`처럼 쓰면 직접 실행한다. 실행 결과가 입력창에 붙으면 내용을 확인하고 보낸다.
- **브라우저**는 이 PC에 설치된 Edge, Chrome 또는 Chromium으로 페이지를 연다. 개발 서버를 열어 폰·태블릿·PC 폭으로 확인하고 **골라 넣기**로 문제 부분을 대화에 붙인다. 모델과 함께 쓰는 페이지에서 직접 조작하려면 **내가 하기**를 누른다.
- **GitHub** 저장소에서는 변경 요청(PR) 탭의 **연결하기**로 GitHub 도구를 제공하는 MCP 서버를 설정한다. 현재 브랜치의 변경 요청을 만들거나 검사 결과와 리뷰 댓글을 확인하고, 권한이 있으면 병합할 수 있다. 모델의 MCP 호출 규칙과 사람이 화면에서 직접 하는 일은 별개다. 대화에서 PR을 만들지 못하면 **설정 → MCP**에서 GitHub 서버의 연결 상태를 누른다. 서버가 제공하는데 선택에서 빠진 경우 **대화 도구 고르기 → PR 변경 도구 선택 → 저장**을 누른다. 서버 목록에 없다면 읽기 전용 설정과 저장소 권한을 확인하고 **다시 연결**한다. 대화를 전체 권한으로 바꿔도 GitHub 계정 권한은 늘어나지 않는다.
- **설정 → 기억과 지침**에서 모든 프로젝트에 알릴 내용과 이 프로젝트에만 알릴 내용을 나눠 적는다. 새 대화부터 적용된다. **스킬/플러그인**과 **MCP**에서는 반복해서 쓸 지침과 외부 도구를 관리한다.

### 음성으로 대화하기

1. **설정 → 일반 → 음성 서버**에서 **자동 설치**를 누른다. 이 PC와 음성 언어에 맞는 [whisper.cpp](https://github.com/ggml-org/whisper.cpp) 음성 인식 프로그램과 모델을 받는다. 모델에 따라 약 150MB~1.6GB다. NVIDIA 그래픽 카드가 있는 Windows PC에서는 그래픽 카드로, 그 밖에는 CPU로 인식한다.
2. 화면 위쪽의 마이크 단추로 음성 바를 열고 **음성 모드 시작**을 누른다. Windows 앱에서는 `Ctrl+Alt+V`로 바로 켜고 끈다.
3. 말을 멈추면 인식된 글이 지금 열린 대화로 전송된다. 새로 끝난 답은 코드와 표를 빼고 읽어 준다. 읽는 중에 음성 바의 **말하는 중**을 누르면 멈춘다.

- **확인 카드에 답하기:** 권한이나 계획을 묻는 카드가 열려 있으면 “확인”이나 “취소”처럼 짧고 분명하게 말한다. 선택지는 번호나 이름으로 고른다. 뜻이 분명하지 않은 말로는 승인되지 않으며, 화면에서 고르라는 안내가 나온다.
- **호출어로 부르기:** **호출어 대기**를 켜면 “테오라”로 시작하는 말만 전송한다. 이름을 잘못 알아들으면 음성 바에 나온 말을 **호출어에 추가**한다. “대기 모드”나 “음성 꺼 줘”라고 말해도 된다.
- **받아쓰기:** 입력창의 마이크 단추는 말을 글로 옮겨 입력창에 넣기만 한다. 고친 뒤 직접 보낸다.

녹음은 디스크에 저장하지 않는다. 자동 설치한 음성 인식 프로그램은 이 PC 안에서만 접속을 받고, 15분 동안 쓰지 않거나 콘솔을 끄면 멈춘다. 쓰던 OpenAI 호환 음성 서버가 있으면 **고급 설정**에 주소를 적는다. 다른 컴퓨터의 서버는 HTTPS 주소만 쓸 수 있고, 그때는 녹음이 그 서버로 전송된다. 화면이나 탭이 가려지면 듣기를 멈춘다.

### 다른 대화와 Task 살피기

어느 대화에서든 모든 프로젝트의 대화와 Task를 묻고 다룰 수 있다. 다른 대화의 기록을 읽고, 새 대화를 시작하고, 진행 중인 대화에 말을 전하거나 멈추게 한다.

> 모든 프로젝트에서 내 답을 기다리는 대화를 찾아서 무엇을 묻는지 알려줘.

| 하는 일 | 계획 | 묻기 | 자동·전체 권한 |
|---|---|---|---|
| 현황과 다른 대화의 기록 읽기 | 됨 | 됨 | 됨 |
| 대화 시작, 말 전하기, 멈추기 | 안 됨 | 확인받음 | 됨. **자동**에서 전체 권한인 새 대화를 시작할 때는 확인받음 |
| 다른 대화의 확인 카드에 답하기, 권한 모드 바꾸기, Task 반영·폐기, 보관·삭제 | 안 됨 | 매번 확인받음 | 매번 확인받음 |

확인 카드에는 대상 프로젝트와 대화, 할 일이 나온다. 승인하기 전에 대상의 상태가 바뀌면 실행하지 않는다.

## 모델 연결

<!-- guide -->

**설정 → 계정 → 계정 추가**에서 연결한다. 명령줄 도구(CLI)를 쓰려면 해당 프로그램이 이 PC에 설치돼 있어야 한다.

| 연결 방식 | 선택할 항목과 준비물 |
|---|---|
| API 키 | `openai`, `anthropic`, `xai`, `gemini`(AI Studio), `coral`, `hive`, `tokenharbor` |
| 서비스 계정 | `vertex`에 서비스 계정 JSON 등록 |
| 구독 직접 연결 | ChatGPT(`codex`)는 브라우저 또는 기기 코드, Claude(`claude`)는 같은 PC의 브라우저로 로그인 |
| 공식 CLI | Codex CLI(`codex-cli`), Claude Code(`claude-cli`), Antigravity(`agy`), Grok(`grok-cli`) |
| **사용자 지정 → 사용자 지정 API** | 버전 경로까지 포함한 주소와 `responses`, `chat_completions`, `messages`, `gemini` 중 한 규격. 주소를 저장하고 계정 추가에서 키를 등록한다. 인증 없는 로컬 서버는 키를 비워 둔다. |
| **사용자 지정 → 사용자 지정 ACP** | 신뢰하는 로컬 에이전트의 실행 명령과 인자를 나눠 등록한다. 로그인은 그 에이전트에서 한다. |
| **판정 전용** | `typesafe` 또는 `google`의 API 키. 회사 목록에서 Google을 고르면 **판정 전용 · API 키**를 선택한다. |

**`codex`와 `claude`는 공식 CLI를 거치지 않는 비공식 구독 연결이다.** Theora가 OAuth 토큰을 저장하고 갱신하며 공식 CLI의 버전과 식별자를 요청에 쓴다. 서비스 변경에 따라 작동하지 않을 수 있다. 공식 CLI가 로그인을 관리하게 하려면 `codex-cli`나 `claude-cli`를 선택한다.

### 계정과 한도

- **계정**에서 회사별 호출 순서와 남은 한도를 확인한다. 한도 소진이나 인증 거부 시 다음 계정, 이어서 역할에 지정한 대체 모델을 시도한다. 이때 대화와 도구 기록이 다른 제공자에게도 전달될 수 있다.
- **설정 → 모델**에서 역할마다 쓸 모델의 순서를 정한다. 직접 API 모델이 대화 목록에 없다면 로그인과 **사용 모델**을 확인하고, 컨텍스트 크기(한 번에 읽을 수 있는 토큰 수)가 알려지지 않았다면 역할에 추가해 크기를 지정한다. 웹 자료를 읽으려면 **읽기** 모델이 필요하다. **판정**은 사용 모델 가운데 직접 API와 Jev 같은 판정 전용 모델에서 고른다. 정하지 않으면 판정 전용 계정이, 그것도 없으면 지금 대화하는 모델이 판정한다. 명령줄 도구로만 연결했다면 판정할 모델이 없다. 이때 **자동**은 MCP 호출과 허용 목록 밖 접속을 거부하고 **전체 권한**은 셸 명령마다 묻는다. 직접 API 계정을 추가해 그 모델을 **판정**에 지정하거나 판정 전용 계정을 추가한다.
- **토큰 분석**에서 프로젝트와 기간별 사용량을 확인하고 CSV로 받는다. 모델이 보고하지 않은 사용량은 0이 아니다. 구독 한도와 토큰 사용량은 별개다.

계정 인증 정보는 사용자 프로필의 `~/.theora/secrets/`에 둔다. Codex CLI와 Claude Code는 계정별로 별도 폴더를 쓴다. 계정을 지우면 해당 폴더의 외부 세션 기록도 삭제된다. Antigravity와 Grok CLI는 각각 한 계정만 쓴다.

직접 API와 내장 도구를 끈 Claude Code는 Theora의 도구를 쓴다. 다른 CLI와 사용자 지정 ACP가 자체 도구로 하는 일은 해당 에이전트의 격리에 의존한다. Theora가 모든 동작을 차단할 수는 없다.

## Task 운영 통제

<!-- guide -->

### Task 맡기기

1. **설정 → 모델**에서 **조율자**, **구현자**, **리뷰어**에 각각 모델을 지정한다.
2. 프로젝트 대화에서 목표와 완료 조건을 알려 준다. 예: “검색어 앞뒤의 공백을 무시하도록 Task로 고쳐줘. 공백만 입력하면 전체 목록을 보이고 기존 정렬은 유지해. 두 동작 모두 테스트로 확인해 줘.”
3. 프로젝트와 대상 브랜치, 등록 카드의 반영 방식과 상한을 확인한다. **패널에서 보기**를 누르고 **검사 정의 · theora.gate.json**을 펼쳐 검사 명령을 확인한다. 등록하면 바로 시작한다. 일반 폴더라면 Git 저장소 생성과 첫 커밋도 함께 확인한다.
4. Task 화면에서 진행 상황과 실행한 명령, 실패한 검사의 출력, 최종 보고를 확인한다. 실행 중에도 대화에서 추가 지시를 보낼 수 있다.

**기본값은 상한 없이 자동 반영이다.** `origin`에 대상 브랜치가 없으면 검토 후 반영을 골라도 Task를 등록할 때 먼저 그 브랜치를 push한다. 이때 아직 올리지 않은 로컬 커밋도 전송될 수 있다. **통과 후 → 검토 후 반영**을 선택하면 Task가 만든 변경 내용과 전송 대상을 반영 전에 볼 수 있다. 반영할 때는 `origin`이 있으면 사용자 Git 설정과 인증으로 원격에 먼저 올린 뒤 로컬 브랜치 갱신을 시도한다.

### 무엇을 검사하나

조율자가 일을 정리하고 구현자가 별도 작업 사본에서 코드와 회귀 테스트를 작성한다. Theora는 반영할 파일을 골라 깨끗한 사본에서 준비와 검사를 실행한다. 리뷰어는 기준 시점부터의 변경 내역과 실행 근거를 완료 조건에 맞춰 검토한다.

- 대상 브랜치에 프로젝트 지침(`AGENTS.md` 또는 `CLAUDE.md`)과 검사 정의(`theora.gate.json`)를 준비한다. Task는 구현 도중 바꾼 검사 정의가 아니라 기준 브랜치의 정의를 쓴다. 대화의 작업 사본에서만 바꾼 파일은 Task에 들어가지 않는다.
- 검사에 `paths`를 쓰면 옮기기 전후의 경로를 모두 보지만 모듈 간 의존 관계는 추적하지 않는다. 항상 돌릴 빌드와 통합 검사에서는 `paths`를 생략한다. 새 폴더와 캐시를 쓰지만 운영체제와 도구 버전은 이 PC의 것을 쓴다.
- **검사 충돌 예외**는 새 요구와 명시적으로 변경이 금지된 기존 테스트가 직접 충돌할 때를 위한 것이다. 준비에 성공하고 명령 중단 없이 검사만 실패했다면 조율자가 근거를 제시하고 리뷰어가 예외를 인정할 수 있다. 근거의 타당성은 모델이 판단한다. 기본 설정에서는 이 경우에도 **실패한 검사가 있는 채로 반영될 수 있다.** 이때만 직접 확인하려면 **검사 충돌 예외 → 검토 후 반영**을 고른다.

### 상한과 복구

등록 카드에서 캐시 제외 토큰 수, 비용(미국 달러), 실행 시간(초)을 제한한다. `0`은 제한 없음이다. 캐시 제외 토큰은 입력에서 재사용한 입력을 빼고 출력을 더한 값이다. 비용 상한을 쓰려면 **설정 → 토큰 분석 → 모델**에서 대체 모델을 포함해 모델별로 **단가 적기**나 표시된 금액을 눌러 100만 토큰당 단가를 입력한다. 환산액은 실제 청구액과 다를 수 있다.

이미 시작한 요청이나 외부 CLI의 한 차례가 끝날 때까지 상한을 넘길 수 있다. 상한에 도달해 멈췄다면 **상한 변경**에서 누적 한도를 높이고 **상한 저장**을 누른 뒤 **시작**을 누른다. 제한에 필요한 사용량을 복구할 수 없으면 Task가 종료된다.

원격 전송 중 연결이 끊기면 **반영 결과 확인 및 로컬 복구**로 실제 결과부터 확인한다. 결과가 불확실한 동안은 보관·삭제할 수 없다. 검토 중 기준 브랜치가 바뀌면 다시 검증한다. 폐기한 Task는 재개할 수 없다.

### 예약

**현황 → 예약 → 새 예약**에서 프로젝트와 모델, 보낼 말, 시각을 정한다. 한 번, 매일, 평일, 매주 또는 15분부터 12시간까지의 지정 간격으로 실행한다.

- **묻기 예약**은 매번 새 대화를 열어 읽기만 한다. 예: “평일 오전 9시에 어제 바뀐 코드 중 테스트가 필요한 부분을 정리해 줘.”
- **Task 예약**은 대화에서 만들어 달라고 요청한다. 예약을 만들 때는 전송하지 않는다. 차례마다 같은 명세로 새 Task를 등록할 때 `origin`에 대상 브랜치가 없으면 먼저 push한다. 자동 반영이면 실행 결과도 매번 올릴 수 있으므로 등록 카드에서 전송 대상을 확인하고 패널의 **검사 정의 · theora.gate.json**을 펼쳐 검사 범위를 확인한다.

시간은 콘솔이 실행되는 PC 기준이다. **예약이 실행되려면 콘솔이 켜져 있어야 한다.** 앞 차례가 끝나지 않았거나 정한 때가 10분 넘게 지났으면 건너뛴다. 예약 목록에서 차례별 결과와 건너뛴 이유를 확인한다.

## Windows 설치와 제거

설치 프로그램은 앱과 샌드박스를 포함한다. 필요한 프로그램이 없으면 인터넷에서 내려받는다. 설치 위치는 `%LOCALAPPDATA%\Programs\Theora`다. 다시 설치하면 설치 프로그램은 기존 자료를 남긴다. 재설치로 멈춘 Task는 목록에서 직접 다시 실행한다. 처음 설치할 때 설치 창과 앱은 Windows 표시 언어에 따라 한국어, 영어, 일본어, 중국어 간체로 열린다. 그 밖의 언어는 영어로 열린다. 앱의 언어는 **설정 → 일반**에서 바꾼다. 화면의 글과 Theora가 만드는 알림·오류, 모델에게 주는 지시문이 그 언어를 따른다. 바꾸기 전에 오간 대화와 기록은 저장된 그대로 보이고, 돌고 있던 Task는 시작할 때의 언어로 끝난다.

<details>
<summary>필요한 프로그램과 설치 오류</summary>

- **[Node.js](https://nodejs.org/dist/v24.24.0/) 22.12.0 이상**과 **[Git for Windows](https://github.com/git-for-windows/git/releases/tag/v2.56.1.windows.2) 2.31 이상**이 필요하다. 없으면 공식 설치 파일을 받고, 이미 설치된 버전이 낮으면 Theora 전용 폴더에 별도로 설치한다.
- **[WebView2](https://developer.microsoft.com/microsoft-edge/webview2/)**는 앱 창을 표시한다. 없으면 Microsoft 설치 도우미로 설치한다.
- **[Theora용 샌드박스](core/sandbox/srt-version.txt)**가 없거나 버전이 다르면 동봉된 파일로 설치한다.

[내려받기 코드](installer/windows/download_windows.go)는 Windows의 WinHTTP를 통해 시스템·사용자 프록시 설정을 따른다. 관리자 단계에서 Node.js와 Git을 받을 때는 받은 양을 표시한다. 두 프로그램은 SHA-256 확인값을 검사한다. [WebView2 검사](installer/windows/verify-webview.ps1)는 Windows 서명, 서명자, Microsoft 루트 인증서와 설치 대상 제품을 모두 확인한다. WebView2를 설치할 수 없으면 설치를 멈춘다. 나머지 도구를 받지 못해도 앱을 설치한다. 해당 기능의 오류와 받을 곳을 확인하고 인터넷 연결 등을 복구한 뒤 설치 파일을 다시 실행한다. 설치 파일에 포함한 코드의 사용 조건과 고지([한국어](installer/windows/NOTICE.txt), [영어](installer/windows/NOTICE.en.txt), [일본어](installer/windows/NOTICE.ja.txt), [중국어 간체](installer/windows/NOTICE.zh.txt))는 설치 폴더의 `licenses`에도 있다.

</details>

<details>
<summary>관리자 승인과 프로필 읽기</summary>

마법사가 이 PC에서 할 일과 관리자 승인이 필요한 이유를 먼저 보인다. Windows PowerShell이 설치기에 포함된 명령으로 검증한 보조 프로그램을 `%ProgramFiles%\Theora-<사용자 식별자>`에 둔다. 이 위치에는 관리자와 시스템만 쓸 수 있다. PC 전체용 Node.js와 Git이 필요하면 공식 설치 프로그램을 사용한다. 샌드박스 전용 계정과 그룹, 암호화한 비밀번호, 이 계정에만 적용되는 네트워크 필터도 필요할 때 준비한다. 샌드박스에서 인터넷은 Theora를 거치고 이 PC의 로컬 서버에는 직접 연결할 수 있다.

승인을 취소해도 앱은 설치된다. 관리자 사본이 없거나 앱의 샌드박스 실행 파일과 판이 다르면 설치 파일을 다시 실행해 승인한다. 그 뒤에는 **설정 → 상태**의 샌드박스 줄에서 다시 등록할 수 있다. 설치 때는 Windows PowerShell, 다시 등록하거나 폴더 권한을 바꿀 때는 보호된 `theora-admin.exe`, PC 전체 등록을 제거할 때는 같은 위치의 `srt-win.exe`가 승인을 요청한다. 마법사나 앱이 안내한 이름과 경로가 다르면 취소한다.

**프로필 읽기 허용**은 처음에 선택돼 있다. 관리자 단계가 끝난 뒤 현재 사용자의 개발 도구와 일부 설정을 읽고 실행하도록 허용한다. 쓰기와 자격 증명 저장소는 제외한다. 다른 사용자의 샌드박스에서도 패키지 저장소 토큰이 든 설정 파일 등을 읽을 수 있으므로 **공유 PC에서는 끈다**. 처음 허용하거나 거둘 때 몇 분 걸릴 수 있다. 끄면 일부 명령이 실패할 수 있으며 나중에 **설정 → 상태**에서 허용할 수 있다. [포크의 허용 범위와 예외](https://github.com/almightie0214/sandbox-runtime/blob/v0.0.83-theora.11/README.md#reading-your-user-profile)를 참고한다.

</details>

### 업데이트

앱은 켜질 때와 그 뒤 하루에 한 번 GitHub에서 새 판이 나왔는지 확인하고, 있으면 화면 위쪽에 알린다. **설정 → 일반 → 업데이트**에서 지금 판을 보고 바로 확인할 수도 있다.

1. **업데이트**를 누르면 설치 파일을 받아 손상되지 않았는지 확인한다. 누르기 전에는 받지 않는다.
2. 실행 중인 Task, 답하는 중이거나 내 답을 기다리는 대화, 백그라운드 명령, 터미널에서 도는 프로그램이 있으면 목록을 보이고 멈추고 업데이트할지 묻는다.
3. 앱이 꺼졌다가 새 판으로 다시 켜진다. 설치 창은 뜨지 않고, 오래 걸리면 진행 창이 보인다. 관리자 권한으로 할 일이 달라진 판에서는 Windows가 관리자 승인을 묻는다. 설치하지 못하면 쓰던 앱을 다시 켜고 이유를 알린다.

**멈춘 일은 저절로 다시 시작하지 않는다.** 대화는 **다시 시도**로, Task는 목록에서 직접 이어 간다. 새 판이 지금 자료를 그대로 읽지 못하면 단추 대신 안내 링크가 나온다. v0.3.1까지는 이 기능이 없으므로 새 설치 파일을 내려받아 실행한다.

### 제거

Windows **설정 → 앱 → 설치된 앱**에서 **Theora** 오른쪽의 `…`을 누른 뒤 **제거**를 선택한다. 기본값은 자료 보존이다.

> **자료 삭제를 선택하면 설치 폴더 전체와 다른 Theora 설치본도 공유하는 `%USERPROFILE%\.theora\secrets`가 지워진다.** 계정 인증과 앱의 로그인 자료도 포함한다. 설치 폴더에 직접 넣은 파일은 먼저 옮긴다.

<details>
<summary>제거할 때 회수하는 권한과 PC 전체 등록</summary>

**어느 쪽이든 현재 Windows 계정에 허용한 프로필 읽기와 유지 중인 쓰기 권한은 모두 거둔다.** 같은 계정의 개발용 콘솔에도 적용되므로 먼저 그 계정의 다른 Theora 세션을 닫는다. 다음 사용 때 프로젝트 쓰기는 다시 요청하며 프로필 읽기가 필요하면 다시 허용한다. 다른 Windows 계정의 개별 권한, PC 전체용 Node.js·Git과 공유 WebView2는 유지한다. 사용자 권한 회수나 파일 정리가 실패하면 원인을 해결한 뒤 제거를 다시 실행한다.

**PC 전체 샌드박스 등록과 앱은 따로 제거한다.** 다른 Windows 사용자의 Theora 관리자 폴더가 있거나 더 새 판이 등록돼 있으면 등록을 남긴다. 데스크톱 앱이 만든 등록임을 확인할 수 없을 때도 남긴다. 화면 없이 제거할 때는 관리자 승인 창을 띄우지 않고 등록을 남긴다. 그 외에 등록을 지울 수 있으면 제거 화면에서 선택한다. 아니요를 선택하거나 관리자 승인을 취소해도 앱은 제거한다. 나중에 다른 사용자가 쓰지 않는지 확인한 뒤 해당 판의 [Theora용 샌드박스 도구](#샌드박스-설치)에서 `theora-srt windows-uninstall`을 실행하면 관리자 승인을 받아 등록을 지울 수 있다.

</details>

## 콘솔 접속과 종료

<!-- guide -->

`theora console`은 이 PC의 `127.0.0.1`에서만 접속을 받고 일회용 로그인 주소를 출력한다. 새 주소가 필요하면 서버를 켜 둔 채 같은 홈을 쓰는 다른 터미널에서 `theora console link`를 실행한다.

> **로그인 주소나 QR 코드를 가진 사람은 이 PC에서 내 권한으로 명령을 실행할 수 있다.** 다른 사람에게 보내거나 화면을 공유할 때 노출하지 않는다.

### 휴대폰 접속

1. PC와 폰에서 Tailscale에 연결한다. PC에서 Tailscale Serve의 기본 HTTPS 주소를 콘솔에 연결한다. 예를 들어 콘솔 포트가 7317이면 `tailscale serve --bg http://127.0.0.1:7317`을 실행한다.
2. Windows 앱에서는 **설정 → 일반 → 폰에서 접속 → QR 코드 보기**를 눌러 폰으로 스캔한 뒤 닫는다. 명령줄에서는 `theora console link`가 출력한 폰용 경로를 Serve 주소 뒤에 붙여 연다.
3. 앱과 콘솔은 처음에 7317부터 빈 포트를 찾아 기억한다. 포트가 바뀌면 안내된 새 번호로 Serve 설정을 갱신한다. Theora가 직접 바꾸지 않는다.

### 종료와 문제 해결

- **Windows 앱**은 기본적으로 창을 닫아도 알림 영역에서 계속 돈다. **끝내기**는 같은 홈의 Task도 멈추고 서버를 종료한다. **설정 → 일반**에서 창을 닫을 때 끝내도록 바꿀 수 있다. 명령줄 서버는 `Ctrl+C`로 종료한다.
- **현황**에서 확인이 필요한 대화와 Task, 오류를 본다. **설정 → 상태**에서는 Theora의 판 번호를 보고 Git·샌드박스·계정·MCP를 점검하고 **진단 복사**로 문제를 보고할 수 있다. **설정 옮기기**로 내보낸 파일에는 인증 키가 들어가지 않는다.
- **샌드박스 정리 중**에도 콘솔을 열 수 있다. 새 샌드박스가 필요한 명령은 정리가 끝난 뒤 실행된다. 강제 종료로 남은 쓰기 권한과 폴더는 정리 프로세스가 회수하고, 중단되면 다음 시작 때 이어서 처리한다. Windows에서 실행 파일을 교체할 때는 Task와 정리 프로세스까지 끝난 뒤 교체한다.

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
theora login codex --device-code
theora logout <계정>
theora models [제공자]

theora task add <파일> [T-번호]
theora run <Task 번호>
theora status [Task 번호]
theora tell <Task 번호> <내용…>
theora measure <transcript.jsonl>
```

<details>
<summary>Task 반영과 복구 명령</summary>

```text
theora task diff T-1
theora task apply T-1 <검토번호>
theora task discard T-1 <검토번호>
theora task limits T-1 --max-tokens 800000 --max-seconds 7200
```

`diff`로 후보와 전송 대상을 확인한다. `apply`는 승인, `discard`는 되돌릴 수 없는 폐기다. 전송이 끊기면 `theora run T-1`로 원격 반영 여부부터 확인한다. **서버 전송 기록에서 미반영을 확인했을 때만** `theora task confirm-unpushed T-1 <결과 커밋> <확인한 원격 커밋>`으로 보호를 해제한다. 이 명령은 다시 전송하지 않는다.

전역 기본값은 홈의 `config/theora.json`에 `task_defaults`로, 개별 값은 등록 파일에 `controls`로 지정한다. 예를 들어 `"controls": {"landing_mode":"auto","on_check_conflict":"review","max_tokens":500000}`은 검사 충돌 예외만 직접 검토하고 캐시 제외 토큰을 50만 개로 제한한다. 생략한 값은 등록 시점의 기본값을 따른다.

</details>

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
npm --prefix web run typecheck
npm --prefix web test
npm --prefix web run build
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
deadcode ./cmd/theora ./cmd/theora-app ./cmd/theora-worker ./cmd/structurecheck ./installer/windows
go test -count=1 -timeout=0 ./...
```

콘솔의 **사용 안내**는 도우미에게 묻는 말에 [화면 언어로 된 README의 일부](web/Help.tsx)를 붙인다. 언어마다 README에서 제목 아래에 `<!-- guide -->`를 적은 절만 쓰고, 보낼 때 그 표식은 뺀다. 이 절들을 고친 뒤에는 웹 화면을 다시 빌드한다.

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

Windows에서 웹 화면을 빌드한 뒤 저장소 맨 위에서 `./installer/windows/build.ps1 -Version 0.5.0`을 실행한다. [빌드 스크립트](installer/windows/build.ps1)가 필요한 파일을 내려받아 SHA-256으로 검증하고 [설치 스크립트](installer/windows/theora.iss)를 컴파일한다. 출력은 `.theora\setup\Theora-0.5.0-x64.exe`다. srt 판을 바꿀 때는 배포 파일 확인값과 [실행 모듈 목록](installer/windows/srt-lock.json)을 함께 갱신한다.

[설치·배포 자동 검사](.github/workflows/installer.yml)는 `vX.Y.Z` 태그에서 실행한다. 각 자리는 앞에 0을 붙이지 않은 0~65535의 정수다. `v0.5.0`은 제품 버전 `0.5.0`과 Windows 파일 버전 `0.5.0.0`을 만든다. 새 Windows 실행기에서 [설치 동작 시험](installer/windows/test.ps1)을 통과한 설치 파일만 같은 태그의 GitHub Release에 올린다. 릴리스 본문은 태그와 같은 이름의 파일(예: [v0.5.0 릴리스 노트](docs/releases/v0.5.0.md))에서 읽는다. 파일이 없거나 비어 있으면 GitHub가 변경 목록을 자동으로 작성한다.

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
Set-Content "$root\home\config\desktop.json" '{"Hotkey":"off","VoiceHotkey":"off"}'
Start-Process -FilePath $program -ArgumentList '--port 0 --measure 3' -Wait -RedirectStandardError "$root\measure.log"
```

`load`는 회차, 준비까지 걸린 밀리초, WebView2 프로세스 수와 전용 메모리 합계(바이트)다. `zero`는 회차와 창 및 WebView2 프로세스가 모두 사라질 때까지 걸린 밀리초다. `sample`은 회차, 앱 전용 메모리(바이트), 핸들 수, 고루틴 수, 가비지 수집 뒤 Go 힙(바이트)이다. `observe`는 앱 전용 메모리와 자바스크립트 메모리 크기(바이트), 문서·노드·이벤트 처리기 수다. 여러 구간을 비교해 증가 폭이 줄고 일정 범위에 머무는지 확인한다. 끝나면 [저장 자료와 수명](docs/재설계-코어-인터페이스.md#저장-자료와-수명)에 따라 시험용 홈에 해당하는 등록만 지우고 측정 자료와 임시 폴더를 정리한다.

</details>

[![자동 검사](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)
