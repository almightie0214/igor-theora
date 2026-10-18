# 테스트 계약 목록

## 규칙

계약은 한 문장으로 적을 수 있고 DESIGN 절 번호가 있는 외부 관찰 약속이다. 거부·충돌·사이클 같은 실패 입력의 약속도 계약이다. 오류 문구·필드 유무·내부 상태 전이 순서·같은 경로의 다른 입력 같은 구현 분기는 계약이 아니다.

패키지별로 `계약 이름 — 한 문장 — DESIGN §n`을 적고 `Test<계약 이름>` top-level 테스트 하나로 검사한다. 입력 변형은 그 테스트 안의 표 한 줄이다. 이 목록에 없는 테스트는 보호 대상이 아니며 그 삭제는 범위 위반이 아니다. 목록의 계약을 검사하는 테스트의 삭제·개명은 Task가 명시적으로 요구할 때만 허용한다.

DESIGN §3.3의 세 층(순수 로직 표 테스트, 가짜 Git·실행기·provider의 엔진·명령 계약, 지정 다섯 파일의 실제 실행 스모크)을 따른다. 테스트 토큰 줄 상한과 `os/exec` 허용 파일 목록은 `core/policy/tests_test.go`가 고정한다. 정리 Task는 자기 패키지 상한·목록을 측정값으로 내린다. 상한 증가는 같은 diff의 계약 추가와 그 이름의 테스트를 리뷰가 확인할 때만 허용한다. 허용 목록은 기존 항목을 삭제하거나 같은 패키지의 지정 최종 파일로 교체만 하며 다섯 파일 밖으로 늘리지 않는다.

현재는 test-rules가 세운 목록의 뼈대다. 아래 빈 절의 계약은 후속 contract-list Task가 작성한다.

## core/agent

- ToolOutputValidUTF8 — 모든 tool 결과는 자르기 전에 잘못된 바이트 열을 U+FFFD 하나로 바꿔 대화와 event에 같은 유효한 UTF-8을 남기고 요청 JSON 왕복을 통과하며, 유효한 출력·64 KiB 상한·run의 exit 꼬리·read_output의 끝까지 페이지 읽기와 원본 출력 파일은 유지한다. — DESIGN §7.3·§7.4·§17.6

## core/briefer

## core/claude

## core/codex

## core/config

## core/engine

- ConflictRoundsDoNotCountAsFixRounds — 충돌 round는 보통 수정 round 한도 밖에서 attempt의 현재 실행당 두 번까지 열리며, retry 뒤 같은 attempt 번호에도 새 충돌 round를 연다. — DESIGN §17.32

## core/gate

## core/gitops

- GitPathSkipsWrapper — PATH의 Git이 `cmd/git.exe`이고 같은 설치의 `mingw64/bin/git.exe`가 있으면 직접 실행하고, 없거나 다른 설치 형태면 PATH 결과를 그대로 쓴다. — DESIGN §17.41

## core/graph

## core/policy

- TestLineCeiling — `core/**`·`cmd/**`의 테스트 토큰 줄은 패키지별·합계 상한 이하이고 같은 범위 제품 줄과 별도로 측정된다. — DESIGN §3.3·§3.4-8
- ExecAllowedFiles — `core/**`·`cmd/**`의 `_test.go`는 허용 파일 목록 안에서만 `os/exec`를 import한다. — DESIGN §3.3·§3.4-9

## core/release

## core/store

- AttemptRunsCurrentExecution — attempt 번호 조회는 interrupted만 있는 prepare 구간을 잇는 현재 실행의 run을 id 순으로 반환하며, prepare 없는 조회와 전체 조회는 모든 run을 유지한다. — DESIGN §5

## cmd/affected

## cmd/gatetest

## cmd/structurecheck

## cmd/theora
