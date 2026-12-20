# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

[English](README.en.md) · 한국어

Windows와 Linux에서 도는 LLM 코딩 에이전트 하네스다. 지금 코어를 다시 짓는 중이며, 이 문서는 그동안 짧게 둔다.

## 정본

- 모듈 사이의 약속: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- 옛 기능이 어디로 가는지: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- 저장소 규칙: [AGENTS.md](AGENTS.md)

## 성능 비교 (`v0.1.6`)

2026-12-20(KST) 기준 Windows 로컬 샌드박스 실행과 로컬 공식 테스트 채점 조건으로, 같은 모델·같은 추론 수준(`high`)에서 **Codex CLI** 및 **Claude Code(`2.1.353`, `--safe-mode`)**와 비교했다. 입력 토큰은 캐시를 포함한 합계다.

### A. `gpt-6.3-astra` 대 Codex CLI (`v0.1.6`)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/benchmark-astra-ko-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/benchmark-astra-ko-light.svg">
  <img alt="gpt-6.3-astra (high) — Theora 대 Codex CLI 성능 비교" src="docs/assets/benchmark-astra-ko-light.svg" width="880">
</picture>

#### 1. Sphinx C 도메인 (FeatureBench · 8개 파일 · 457줄)

Sphinx C 도메인의 추상 구문 트리(AST), 파서, 심볼 트리를 구현하는 과제다. 공식 테스트는 신규 기능 검증(F2P) 35개와 기존 회귀 검증(P2P) 81개다.

| 하네스 | 공식 테스트 | 추가 검증 | 모델 호출 | 총 입력 토큰 | 소요 시간 |
|---|---:|---:|---:|---:|---:|
| **Theora Task** | **35/35 · 81/81** | **3 / 3** | 85회 | 6,443,290 | 23분 27초 |
| **Theora 일반 대화** | **35/35 · 81/81** | 0 / 3 | **26회** | **2,082,417** | 7분 39초 |
| Codex CLI | 35/35 · 81/81 | 0 / 3 | — | 2,864,362 | **7분 14초** |

- **공식 테스트 외 차이**: 세 방식 모두 공식 테스트(35/35 · 81/81)를 통과했다. **Theora 일반 대화**는 Codex CLI보다 총 입력 토큰을 **27.3%** 적게 썼고, **Theora Task**는 공식 스위트가 다루지 않는 3가지 경계 검증을 모두 통과했다.
  1. 선언 뒤 세미콜론과 잔여 텍스트 분리(`Handle; extra`) — Codex CLI·Theora 일반 대화 미통과, **Theora Task 통과**
  2. 괄호 불일치 구문 거부(`Red = ( ;`, `int x = ) ;`, `int[)]`) — Codex CLI·Theora 일반 대화 미통과, **Theora Task 통과**
  3. 다중 문서 심볼 정리 시 타 문서 하위 심볼 보존(`Symbol.clear_doc`) — Codex CLI·Theora 일반 대화 미통과, **Theora Task 통과**
  - 여기에 더해 Theora Task의 독립 리뷰어는 콜백 매개변수 서명 충돌, 다중 문서 병합·조회 누수, 중복 매개변수 실패 후 잔여 심볼, 연산자 누락 표현식 등 파서·심볼 결함 총 **9건**을 적발해 수정했다.
- **타당성**: 세 검증 모두 임의의 요구가 아니라 C 문법 파싱 정확성과 Sphinx 증분 빌드의 핵심 불변식이다.

#### 2. SymPy `DomainMatrix.nullspace` (FeatureBench · 18개 파일 · 2,684줄)

18개 파일에 걸친 SymPy 도메인 행렬의 영공간(nullspace) 계산 기능을 구현하는 과제다. 공식 테스트는 신규 기능 검증(F2P) 70개와 기존 회귀 검증(P2P) 16개다.

| 하네스 | 공식 테스트 | 추가 검증 | 모델 호출 | 총 입력 토큰 | 소요 시간 |
|---|---:|---:|---:|---:|---:|
| **Theora Task** | **70/70 · 16/16** | **7 / 8** | 67회 | 5,004,069 | 20분 35초 |
| **Theora 일반 대화** | **70/70 · 16/16** | 1 / 8 | **24회** | **2,374,632** | **8분 33초** |
| Codex CLI | 70/70 · 16/16 | 1 / 8 | — | 3,834,370 | 10분 40초 |

- **공식 테스트 외 차이**: 세 방식 모두 공식 테스트(70/70 · 16/16)를 통과했다. 같은 품질(`1/8`)에서 **Theora 일반 대화**는 Codex CLI보다 총 입력 토큰을 **38.1%** 덜 쓰고 **2분 07초** 빠르게 마쳤다. **Theora Task**는 Codex CLI의 **1.3배** 입력 토큰만으로 독립 리뷰어가 비순서 몫환 `nullspace`, 희소 행렬 명시적 0 처리, `EX` 도메인 `c * P == A`, 비-GCD 영행렬 오류, `QQ[x]` 원소 순서 무관 `content` 등 수학 경계 결함 **8건**을 적발·수정해 추가 경계 검증을 **`1/8 → 7/8`**로 끌어올렸다.
- **타당성**: 공식 테스트는 주로 `ZZ`/`QQ`의 정상 행렬만 다루지만, 실제 SymPy 도메인 체계는 몫환·`EX`·희소 0·다항식 환에서도 `A * N.T == 0`과 `c * P == A` 불변식이 깨지지 않아야 한다.

---

### B. `claude-opus-5-5` 대 Claude Code (`v0.1.6`)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/benchmark-opus-ko-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/benchmark-opus-ko-light.svg">
  <img alt="claude-opus-5-5 (high) — Theora 대 Claude Code 성능 비교" src="docs/assets/benchmark-opus-ko-light.svg" width="880">
</picture>

#### 1. Sphinx C 도메인 (FeatureBench · 8개 파일 · 457줄)

| 하네스 | 공식 테스트 | 추가 검증 | 모델 호출 | 총 입력 토큰 | 소요 시간 |
|---|---:|---:|---:|---:|---:|
| **Theora 일반 대화** | **35/35 · 81/81** | 0 / 3 | **52회** | **4,421,891** | **9분 56초** |
| **Theora Task** | **35/35 · 81/81** | 0 / 3 | 57회 | 4,901,316 | 10분 13초 |
| Claude Code | 35/35 · 81/81 | 0 / 3 | 52회 | 4,742,060 | 10분 25초 |

- **공식 테스트 외 차이**: 세 방식 모두 공식 테스트(35/35 · 81/81)와 추가 검증(0/3) 점수가 같았다. **Theora 일반 대화**는 Claude Code보다 총 입력 토큰을 **6.8%** 적게 쓰고 **29초** 빠르게 완료했고, **Theora Task**도 독립 리뷰 단계를 거치고도 Claude Code보다 **12초** 빠르게 끝냈다.
- **타당성**: 같은 모델·같은 저장소·같은 채점 기준에서 측정한 단일 세션 및 팀 실행 효율 비교다.

#### 2. SymPy `DomainMatrix.nullspace` (FeatureBench · 18개 파일 · 2,684줄)

| 하네스 | 공식 테스트 | 추가 검증 | 모델 호출 | 총 입력 토큰 | 소요 시간 |
|---|---:|---:|---:|---:|---:|
| **Theora 일반 대화** | **70/70 · 16/16** | 1 / 8 | **89회** | **10,863,542** | **28분 20초** |
| **Theora Task** | **70/70 · 16/16** | 1 / 8 | 94회 | 13,821,177 | 34분 31초 |
| Claude Code | 70/70 · 16/16 | 1 / 8 | 96회 | 13,572,008 | 31분 36초 |

- **공식 테스트 외 차이**: 세 방식 모두 공식 테스트(70/70 · 16/16)와 추가 경계 검증(1/8) 점수가 같았다. **Theora 일반 대화**는 Claude Code보다 총 입력 토큰을 **20.0%**(271만 토큰) 적게 쓰고 **3분 16초** 빠르게 마쳤다. **Theora Task**는 조율자와 독립 리뷰어 검증을 포함하고도 총 호출 수가 Claude Code보다 적었고(`94회` 대 `96회`), 총 입력 토큰도 비슷한 수준으로 마쳤다.
- **타당성**: 같은 모델·같은 18개 파일 과제에서 얻은 동일 품질 대비 실행 효율 비교다.

### 실행 모드 요약

- **일반 대화 모드**: 빠른 단일 세션 작업용이다. 같은 모델에서 Codex CLI·Claude Code보다 적은 토큰으로 빠르게 작업을 마무리하는 데 초점을 맞춘다.
- **Task 모드**: 깨끗한 후보 사본에서의 자동 검증, 독립 읽기 전용 최종 리뷰어의 반례 시험, 안전한 자동 반영을 거친다. 공식 테스트만으로 놓치기 쉬운 규약 위반·경계 결함까지 막아야 하는 작업에 맞춘 모드다.
- 위 수치는 소수 과제 표본의 실측값이며 과제 성격·모델·저장소 규모에 따라 달라질 수 있다. 개별 세션의 모델 응답 시간과 토큰 사용량은 `theora measure <원문 기록 경로>`로 확인할 수 있다.

## Windows 설치와 제거

1. 64비트 Windows에서 [GitHub 배포 페이지](https://github.com/almightie0214/igor-theora/releases)의 `Theora-판번호-x64.exe`를 받는다. 앱, 워커, 설치 보조 프로그램과 Theora용 샌드박스(srt) 및 실행 모듈이 들어 있다. 아래 표에서 새로 받아야 하는 도구가 있으면 인터넷 연결이 필요하다.
2. 코드 서명이 없어 Windows SmartScreen이 실행을 경고하거나 ‘알 수 없는 게시자’로 나올 수 있다. 내려받은 곳과 파일 이름을 확인한다. 설치 파일은 일반 권한으로 시작한다.
3. 현재 사용자의 `%LOCALAPPDATA%\Programs\Theora`에 설치한다. 시작 메뉴에서 **Theora**를 연다. 다시 설치하면 진행 중인 Task와 샌드박스 정리 상태를 보여 주며 앱과 서버가 끝날 때까지 기다린다. 대화와 설정은 남는다. 멈춘 Task는 목록에서 직접 다시 실행한다.

### 필요한 프로그램

| 도구 | 설치 방법 |
|---|---|
| [Node.js](https://nodejs.org/dist/v24.24.0/) | 22.12.0 이상을 사용한다. 없으면 24.24.0 공식 Windows 설치 파일을 받는다. 더 낮은 판이 있으면 같은 판의 압축본을 받아 Theora 안에만 둔다. |
| [Git for Windows](https://github.com/git-for-windows/git/releases/tag/v2.56.1.windows.2) | [절대 경로 출력이 지원되는 2.31](https://github.com/git/git/blob/master/Documentation/RelNotes/2.31.0.adoc) 이상을 사용한다. 없으면 2.56.1.windows.2 공식 설치 파일을 받는다. 더 낮은 판이 있으면 명령용 MinGit 압축본을 받아 Theora 안에만 둔다. |
| [Microsoft Edge WebView2](https://developer.microsoft.com/microsoft-edge/webview2/) | 앱 창을 표시하는 런타임이다. 없으면 Microsoft 설치 도우미로 최신 판을 설치한다. |
| [Theora용 샌드박스](core/sandbox/srt-version.txt) | 지원 판이 이미 있으면 사용한다. 없거나 판이 다르면 선택한 Node.js의 npm으로 동봉한 파일을 전용 폴더에 설치한다. |

[내려받기 코드](installer/windows/download_windows.go)는 Windows의 WinHTTP를 통해 시스템·사용자 프록시 설정을 따른다. 관리자 단계에서 Node.js와 Git을 받을 때는 받은 양을 표시한다. 두 프로그램은 SHA-256 확인값을 검사한다. [WebView2 검사](installer/windows/verify-webview.ps1)는 Windows 서명, 서명자, Microsoft 루트 인증서와 설치 대상 제품을 모두 확인한다. WebView2를 설치할 수 없으면 설치를 멈춘다. 나머지 도구를 받지 못해도 앱을 설치한다. 해당 기능의 오류와 받을 곳을 확인하고 인터넷 연결 등을 복구한 뒤 설치 파일을 다시 실행한다. 설치 파일에 포함한 코드의 [사용 조건과 고지](installer/windows/NOTICE.txt)는 설치 폴더의 `licenses`에도 있다.

### 설치 때 고르는 권한

마법사가 이 PC에서 할 일과 관리자 승인이 필요한 이유를 먼저 보인다. Windows PowerShell이 설치기에 포함된 명령으로 검증한 보조 프로그램을 `%ProgramFiles%\Theora-<사용자 식별자>`에 둔다. 이 위치에는 관리자와 시스템만 쓸 수 있다. PC 전체용 Node.js와 Git이 필요하면 공식 설치 프로그램을 사용한다. 샌드박스 전용 계정과 그룹, 암호화한 비밀번호, 이 계정에만 적용되는 네트워크 필터도 필요할 때 준비한다. 샌드박스에서 인터넷은 Theora를 거치고 이 PC의 로컬 서버에는 직접 연결할 수 있다.

승인을 취소해도 앱은 설치된다. 관리자 사본이 없거나 앱의 샌드박스 실행 파일과 판이 다르면 설치 파일을 다시 실행해 승인한다. 그 뒤에는 **설정 → 일반 → Windows 샌드박스**에서 다시 등록할 수 있다. 설치 때는 Windows PowerShell, 다시 등록하거나 폴더 권한을 바꿀 때는 보호된 `theora-admin.exe`, PC 전체 등록을 제거할 때는 같은 위치의 `srt-win.exe`가 승인을 요청한다. 마법사나 앱이 안내한 이름과 경로가 다르면 취소한다.

**프로필 읽기 허용**은 처음에 선택돼 있다. 관리자 단계가 끝난 뒤 현재 사용자의 개발 도구와 일부 설정을 읽고 실행하도록 허용한다. 쓰기와 자격 증명 저장소는 제외한다. 다른 사용자의 샌드박스에서도 패키지 저장소 토큰이 든 설정 파일 등을 읽을 수 있으므로 **공유 PC에서는 끈다**. 처음 허용하거나 거둘 때 몇 분 걸릴 수 있다. 끄면 일부 명령이 실패할 수 있으며 나중에 일반 설정에서 허용할 수 있다. [포크의 허용 범위와 예외](https://github.com/almightie0214/sandbox-runtime/blob/v0.0.83-theora.11/README.md#reading-your-user-profile)를 참고한다.

srt 0.0.83-theora.10부터 사용자별 권한 기록(장부)이 `%LOCALAPPDATA%\theora-sandbox`에서 `%USERPROFILE%\.theora-sandbox`로 옮겨졌다. 그 전 판을 쓰던 PC에서 다시 설치할 때는 먼저 [포크의 업그레이드 절차](https://github.com/almightie0214/sandbox-runtime/blob/v0.0.83-theora.11/README.md#upgrading-to-0083-theora10-on-windows)대로 옛 판으로 남은 권한을 정리하고, 설치한 뒤 옛 폴더를 지우고 프로필 읽기를 다시 허용한다.

### 제거

Windows 설정의 **앱 → 설치된 앱 → Theora → 제거**를 쓴다. 기본은 자료 보존이다. 자료 삭제를 고르면 **설치 폴더 전체**와 다른 Theora 홈도 공유하는 `%USERPROFILE%\.theora\secrets` 전체가 지워진다. 계정 인증과 WebView2의 로그인 자료도 포함한다. 설치 폴더에 직접 넣은 파일은 먼저 옮긴다.

**PC 전체 샌드박스 등록과 앱은 따로 제거한다.** 다른 Windows 사용자의 Theora 관리자 폴더가 있거나 더 새 판이 등록돼 있으면 등록을 남긴다. 데스크톱 앱이 만든 등록임을 확인할 수 없을 때도 남긴다. 화면 없이 제거할 때는 관리자 승인 창을 띄우지 않고 등록을 남긴다. 그 외에 등록을 지울 수 있으면 제거 화면에서 선택한다. 아니요를 선택하거나 관리자 승인을 취소해도 앱은 제거한다. 나중에 다른 사용자가 쓰지 않는지 확인한 뒤 해당 판의 [Theora용 샌드박스 도구](#샌드박스-설치)에서 `theora-srt windows-uninstall`을 실행하면 관리자 승인을 받아 등록을 지울 수 있다.

**어느 쪽이든 현재 Windows 계정에 허용한 프로필 읽기와 유지 중인 쓰기 권한은 모두 거둔다.** 같은 계정의 개발용 콘솔에도 적용되므로 먼저 그 계정의 다른 Theora 세션을 닫는다. 다음 사용 때 프로젝트 쓰기는 다시 요청하며 프로필 읽기가 필요하면 다시 허용한다. 다른 Windows 계정의 개별 권한, PC 전체용 Node.js·Git과 공유 WebView2는 유지한다. 사용자 권한 회수나 파일 정리가 실패하면 원인을 해결한 뒤 제거를 다시 실행한다.

### 설치 파일 빌드와 배포

Windows에서 아래 웹 빌드까지 마친 뒤 저장소 맨 위에서 `./installer/windows/build.ps1 -Version 0.1.0`을 실행한다. [빌드 스크립트](installer/windows/build.ps1)가 필요한 파일을 내려받아 SHA-256으로 검증하고 [설치 스크립트](installer/windows/theora.iss)를 컴파일한다. 출력은 `.theora\setup\Theora-0.1.0-x64.exe`다. srt 판을 바꿀 때는 배포 파일 확인값과 [실행 모듈 목록](installer/windows/srt-lock.json)을 함께 갱신한다.

[설치·배포 자동 검사](.github/workflows/installer.yml)는 `vX.Y.Z` 태그에서 실행한다. 각 자리는 앞에 0을 붙이지 않은 0~65535의 정수다. 예를 들어 `v0.1.0`은 앱 판 0.1.0과 Windows 파일 판 0.1.0.0을 만든다. 새 Windows 실행기에서 [설치 동작 시험](installer/windows/test.ps1)을 통과한 설치 파일만 같은 태그의 GitHub Release에 올린다.

공개 배포 없이 설치 파일을 받으려면 GitHub Actions에서 **Windows 설치와 배포**를 수동으로 실행한다. 시험에 통과하면 실행 결과의 `windows`에서 하루 동안 내려받을 수 있다. 브랜치에서 만들면 판 번호는 `0.0.0`이다.

변경 요청에서는 [설치 프로그램 폴더](installer/windows/) 안의 파일이나 설치 작업 정의([installer.yml](.github/workflows/installer.yml), [build-installer.yml](.github/workflows/build-installer.yml))가 바뀔 때만 설치 파일을 만들고 설치·재설치·제거를 확인한다. [경로 판정 기준](.github/ci.py)에 따라 제품 Go 코드, 웹, Windows 앱이나 최상위 `LICENSE`만 바뀌면 설치 시험을 건너뛴다. 같은 변경 요청의 이전 실행은 취소한다. 이 시험은 실제로 PC 설정과 계정 자료를 변경하므로 개인 PC에서는 실행하지 않는다.

## 빌드와 검사

Go와 Node.js가 필요하다.

### 샌드박스 설치

Theora용 srt 포크를 쓴다. 저장소 맨 위에서 운영체제에 맞는 명령을 실행한다. [지원 판 번호](core/sandbox/srt-version.txt)를 읽어 [배포 파일](https://github.com/almightie0214/sandbox-runtime/releases)을 먼저 내려받고 그 파일로 설치한다.

**Windows PowerShell**

```powershell
$version = (Get-Content -Raw core/sandbox/srt-version.txt).Trim()
$file = "almightie0214-sandbox-runtime-$version.tgz"
$archive = Join-Path $env:TEMP $file
Invoke-WebRequest -Uri "https://github.com/almightie0214/sandbox-runtime/releases/download/v$version/$file" -OutFile $archive -ErrorAction Stop
npm.cmd install -g $archive
```

**Linux**

```sh
version=$(cat core/sandbox/srt-version.txt)
file="almightie0214-sandbox-runtime-$version.tgz"
archive=$(mktemp -d)/"$file"
curl -fLsS "https://github.com/almightie0214/sandbox-runtime/releases/download/v$version/$file" -o "$archive" &&
  npm install -g "$archive"
```

Windows에서는 설치 뒤 `theora-srt windows-install --allow-loopback`을 한 번 실행한다(관리자 승인 필요).
PC의 등록 판이 더 높으면 낮추지 않는다. 사용 중인 등록을 지원하는 새 설치 파일을 사용한다.

Linux에서는 bubblewrap 0.5.0 이상과 socat이 필요하다.

폴더 권한 변경과 샌드박스 재등록에는 설치본을 한 번 설치해 승인한 관리자 사본이 필요하다. 상태 조회와 프로필 읽기 허용은 현재 선택한 샌드박스 프로그램으로 처리한다.

Windows에서는 엔진을 교체하기 전에 포크를 먼저 설치한다. 권한 변경 버튼을 누르면 설치 프로그램이 Program Files에 둔 `theora-admin.exe`가 관리자 승인을 요청한다. 서명 없는 빌드는 게시자를 알 수 없다고 표시될 수 있다. 승인 전에 실행 파일 위치와 대상 경로를 확인한다. 실행 인자와 권리 범위는 [권한 변경 설명](docs/재설계-코어-인터페이스.md#대화-권한과-턴-되돌리기)에 있다. 다른 프로그램이 바꿀 수 없는 위치의 신뢰할 수 있는 실행 파일을 사용한다. 드라이브 맨 위에는 권한 변경 버튼이 없다. 새 폴더가 필요하면 그 폴더 자체를 작업 폴더(`dir`)로 지정해 다시 실행한다. 쓰기 요청을 허락하면 Theora가 그 폴더를 만든다.

Linux에서는 `ripgrep`도 설치한다. Ubuntu 24.04 이상은 AppArmor가 비특권 user namespace를 막고, bwrap 프로필(`bwrap-userns-restrict`)이 샌드박스 안의 권한을 빼서 srt가 시작하지 못한다. 다음 두 가지를 풀어야 한다(CI도 같게 한다).

```sh
sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0
sudo apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict
```

둘 다 재부팅하면 돌아온다. 계속 쓰려면 sysctl 설정 파일과 `/etc/apparmor.d/disable/`에 남긴다.

```powershell
npm --prefix web ci
npm --prefix web run build
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
go test -count=1 -timeout=0 ./...
```

## Windows 데스크톱 앱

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

로그인 주소에는 한 번만 쓸 수 있는 코드가 들어 있다. 다시 열려면 앱에서 브라우저 열기나 폰 접속을 다시 선택한다. 터미널에서 출력한 PC용 코드와 폰용 코드는 서로 다르다. 이미 사용한 주소를 다시 열 수 없으면 콘솔을 계속 켜 둔 채 같은 홈의 다른 터미널에서 `theora console link`를 실행한다. 첫 줄에 새 PC용 주소, 별도 줄에 Tailscale Serve 주소 뒤에 붙일 폰용 경로가 나온다. 로그인 쿠키가 있는 앱의 자료는 사용자 프로필의 `.theora/secrets/webview2` 아래 홈별 폴더에 둔다. 같은 콘솔의 파일 링크는 앱 안에서 열고 바깥 링크는 기본 브라우저에서 연다. Windows에서는 기본 브라우저와 탐색기 열기를 바탕 화면 셸에 맡기므로 앱을 끝내도 이 프로그램들은 계속 실행된다. 셸을 사용할 수 없으면 탐색기를 시작한 뒤 다시 시도한다.

창을 닫으면 화면만 사라진다. 알림 영역에서 다시 열거나 기본 브라우저로 접속할 수 있다. **끝내기**를 고르면 같은 홈의 터미널에서 시작한 Task도 멈추고 서버가 종료된다. 설정의 일반 탭에서 창을 닫을 때도 끝내도록 정할 수 있다. 멈춘 Task는 다시 켠 뒤 Task 목록에서 직접 실행한다.

Windows 앱과 콘솔에서 발생한 오류는 **받은편지함**에서 확인한다. 앱을 종료하면 앱 오류 기록이 사라진다. **설정 → 일반**에서 샌드박스를 다시 등록하거나 프로필 읽기를 허용할 수 있다. 폰에서 접속하려면 Tailscale Serve의 기본 HTTPS 주소가 `http://127.0.0.1:<콘솔 포트>`로 연결되게 설정한 뒤 앱에서 **폰 접속 QR 코드 → 보기**를 누른다. 코드를 가진 사람은 이 PC에서 명령을 실행할 수 있다. 스캔한 뒤 닫는다. 브라우저에서 웹 알림도 켜면 같은 사건에 대해 앱과 브라우저가 각각 알림을 보낼 수 있다.

실행 파일 아이콘은 `web/public/icon-*.png`를 묶은 리소스다. 그림을 바꿀 때만 GNU Binutils의 `windres`를 준비하고 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File cmd/theora-app/icon.ps1`을 실행한다. 스크립트가 `.theora/icon`에서 `windres -F pe-x86-64 -O coff -i theora.rc -o …\icon_windows_amd64.syso`를 실행한다. 다시 만든 리소스도 함께 커밋한다.

### Windows 앱 측정

앱의 `--port N`은 측정·시험 전용이다. `--port 0`을 주면 운영체제가 빈 포트를 배정한다. 이 인자는 Windows의 자동 시작이나 알림 클릭으로 실행할 때 저장하거나 전달하지 않는다. 동작 확인은 아래 예처럼 3회만 실행한다. 1,000회 반복 측정은 사용 중 누수가 의심될 때만 한다. 반복 측정은 끝날 때 앱도 정상 종료한다. **실제 홈과 사용자 프로필을 쓰지 않는다.** 시험용 폴더와 포트를 따로 정한다. 창을 계속 열어 두는 측정은 아래 인자에서 `--measure 3`을 `--observe 1m`으로 바꾸고, 측정을 마칠 때 알림 영역에서 끝낸다. 측정 기록에 로그인 주소를 적지 않는다. 측정은 창을 열고 닫으며 자원 사용 내역만 기록한다. 링크 확인은 따로 한다. 앱에서 첨부 파일을 눌러 로그인된 보조 창이 뜨는지, 바깥 링크와 MCP 로그인 최종 주소가 기본 브라우저로 가는지 확인한다.

```powershell
$root = Join-Path $PWD '.theora\window-check'
$bin = Join-Path $root 'home\bin'
$program = Join-Path $bin 'theora-app.exe'
New-Item -ItemType Directory -Force $bin | Out-Null
Copy-Item "$appHome\bin\theora-app.exe","$appHome\bin\theora-worker.exe" $bin
$env:USERPROFILE = $env:HOME = Join-Path $root 'profile'
New-Item -ItemType Directory -Force $env:USERPROFILE | Out-Null
Start-Process -FilePath $program -ArgumentList '--port 0 --measure 3' -Wait -RedirectStandardError "$root\measure.log"
```

`load`는 회차, 준비까지 걸린 밀리초, WebView2 프로세스 수와 전용 메모리 합계(바이트)다. `zero`는 회차와 창 및 WebView2 프로세스가 모두 사라질 때까지 걸린 밀리초다. `sample`은 회차, 앱 전용 메모리(바이트), 핸들 수, 고루틴 수, 가비지 수집 뒤 Go 힙(바이트)이다. `observe`는 앱 전용 메모리와 자바스크립트 메모리 크기(바이트), 문서·노드·이벤트 처리기 수다. 여러 구간을 비교해 증가 폭이 줄고 일정 범위에 머무는지 확인한다. 끝나면 [저장 자료와 수명](docs/재설계-코어-인터페이스.md#저장-자료와-수명)에 따라 시험용 홈에 해당하는 등록만 지우고 측정 자료와 임시 폴더를 정리한다.

## 명령

터미널 명령의 홈은 `THEORA_HOME` 또는 실행 파일이 든 `<홈>\bin\`의 상위 폴더다. secrets는 `~/.theora/secrets`에 둔다.

```text
theora console [--port N] | console link | task add <file> [T-번호] | run <task-id> | status [task-id] | measure <transcript.jsonl> | tell <task-id> <내용…> | login <provider> | models [provider]
```

일반 대화와 Task에서 긴 명령을 백그라운드로 실행하면 다음 모델 요청에 종료 결과와 남은 출력이 한 번 전달된다. 완료 알림만으로 새 요청을 보내지는 않는다. 검색은 필요할 때 앞뒤 문맥도 가져오며, 화면에 나온 줄은 다시 읽지 않고 바로 편집할 수 있다. 편집 전에 해당 줄이 달라졌으면 파일을 바꾸지 않는다.

일반 대화나 Task 세션의 실행 시간을 확인하려면 `theora measure <원문 기록 경로>`를 실행한다. 대화는 홈 아래 `projects/<프로젝트>/conversations/<대화>/transcript.jsonl`, Task는 실행 폴더의 `transcript-*.jsonl` 중 한 파일을 지정한다. 명령은 원문을 변경하지 않으며, 입력 문구·코드·도구 인자와 결과 본문을 제외한 JSON 배열을 출력한다.

- 모델 요청마다 시작과 종료, 첫 출력과 첫 도구 호출이 완성된 시각을 확인한다. 시각은 UTC이며 `duration_us`는 마이크로초다. 응답 대기에는 통신과 재시도도 포함된다.
- 입력·재사용 입력·출력과 제공자가 보고한 추론 토큰을 구분한다. 추론 토큰은 출력에 포함되므로 다시 더하지 않는다. 제공되지 않은 측정값은 `null`이거나 생략된다.
- 한 세션 안에서 같은 경로를 읽거나 편집한 기록은 같은 `file_id`로 표시한다. 파일 경로 자체는 내보내지 않는다. 줄 범위 읽기는 실제 반환한 첫 줄과 끝 줄을 `first_line`과 `last_line`으로 표시한다. 한 응답에 여러 호출이 들어갈 수 있으므로 응답 수와 도구 호출 수를 구분한다.
- 메시지와 도구 인자·결과의 텍스트 길이는 UTF-8 바이트다. 편집은 보낸 원문과 새 내용의 크기, 줄 교체 구간 수도 표시한다. 병렬 조회나 백그라운드 작업은 시간이 겹칠 수 있다. 도구별 시간은 승인 뒤의 호출 구간이며 백그라운드 명령은 시작 요청과 출력 조회를 따로 센다.

콘솔은 이 PC의 `127.0.0.1`에서만 접속을 받는다. 앱과 `theora console`은 처음에 7317부터 번호를 하나씩 올려 빈 포트를 잡고, 홈의 `config/theora.json`에 `console_port`로 기억한다. 다음부터는 기억한 포트를 먼저 쓴다. 그 포트를 쓸 수 없으면 7317부터 다시 찾아 새 번호를 저장한다. 설정을 읽지 못하면 원본을 그대로 두고 7317부터 찾는다. 읽거나 저장하지 못해도 콘솔은 열리며 화면과 터미널에 오류가 나온다.

폰 접속에는 이 PC의 Tailscale Serve가 필요하다. 포트가 바뀌면 앱과 터미널에 이유와 새 번호를 넣은 명령이 나온다. 예를 들어 새 포트가 7318이면 이 PC에서 `tailscale serve --bg http://127.0.0.1:7318`을 실행한다. Theora는 Serve 설정을 직접 바꾸지 않는다.

웹 개발 서버(`npm --prefix web run dev`)를 켜기 전에 같은 홈의 콘솔을 먼저 켠다. 개발 서버는 시작할 때 `THEORA_HOME`을 지정하면 그 홈에서, 생략하면 저장소의 `.theora`에서 잠긴 `data/console.lock`의 포트를 한 번 읽는다. Linux에서는 잠금을 확인할 때 util-linux의 `flock` 명령을 쓴다. 콘솔을 다시 켜서 포트가 바뀌면 웹 개발 서버도 다시 켠다.

앱과 터미널의 `--port N`은 측정·시험 전용이다. 지정하면 기억한 포트를 읽거나 바꾸지 않는다. 십진수 0이면 운영체제가 빈 포트를 배정하고, 1~65535이면 그 포트만 시도한다.

`theora console`이 출력한 주소는 지난 세션을 정리하는 동안에도 열 수 있다. 머리줄에 ‘샌드박스 정리 중’이 보이는 동안 새 샌드박스가 필요한 명령은 기다린다. 정리가 실패하면 콘솔 창에 ‘지난 세션 정리 실패’와 원인을 출력한다.

옆 막대 아래 **설정**을 누르면 설정 목록과 **사용량** 패널이 열린다. 남은 한도가 20% 이하이거나 로그인이 없거나 인증 파일에 오류가 있으면 버튼 옆에 점이 생긴다. 마우스를 올리면 이유가 보인다. 프로젝트와 기간별 토큰 집계는 **토큰 분석**에서 확인한다.

**계정**에서 이름을 누르고 고친 뒤 Enter를 누르거나 다른 곳을 누르면 저장된다. Esc로 취소하고 이름을 비워 저장하면 원래 이름으로 돌아간다. 같은 제공자에서는 이름을 다르게 쓴다. 제공자 ID와 계정 키 형식의 이름은 쓸 수 없다. 이름을 바꿔도 인증 파일과 명령에 쓰는 계정 키는 그대로다. 이메일 옆의 눈 단추로 해당 주소만 확인할 수 있고, 창을 다시 열면 가려진다.

첫 대화에서는 입력창의 **모델 고르기**에서 모델을 선택해야 보낼 수 있다. 새 대화는 최근에 만든 미보관 대화의 권한 모드와 모델, 추론 수준, 서비스 등급을 이어받는다. 지난 모델이 사용 목록에 없거나 로그인된 계정이 없으면 권한 모드만 이어받고 모델을 다시 고른다. **설정 → 모델**에서 제공자별로 사용 모델을 한꺼번에 고르거나 뺄 수 있다. 역할에 지정한 모델은 그 역할에서 먼저 빼야 한다. 역할은 하나씩 저장할 수 있고 Task를 시작하려면 조율자, 구현자, 리뷰어가 모두 필요하다.

Task 진행 화면에서 조각이 막히거나 오류가 나면 구현자의 보고를 읽을 수 있다. 조각을 눌러 명령 기록을 열고 실패한 명령을 펼치면 출력과 저장된 원문 경로를 볼 수 있다.

콘솔은 Ctrl-C로 끝내거나 창을 닫는다. Windows에서 이때 이미 진행 중인 샌드박스 쓰기 권한 조회와 회수는 계속된다. 콘솔이 강제로 끝나면 별도로 실행 중인 정리 프로세스가 남은 샌드박스의 쓰기 권한을 거두고 폴더를 지운다. 정리 프로세스가 시작되지 않거나 도중에 끝나도 콘솔은 계속 쓸 수 있다. 이 경우 콘솔이 표준 오류에 원인을 출력하고 강제 종료 뒤 정리는 다음 콘솔이 맡는다. 운영체제 종료나 전원 차단으로 정리가 끊겨도 다음 시작 때 이어서 처리한다. Windows에서 실행 파일을 교체할 때는 같은 파일을 쓰는 정리 프로세스(`theora.exe watch-console`)와 실행 중인 Task도 끝날 때까지 기다린다.
