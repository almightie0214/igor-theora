# project-add 설계 문서가 착륙한 ignore 규칙과 맞는다 (project-add-doc)

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

`docs/design/project-add.md`의 `.gitignore` 줄 비교 규칙과 §0 운영 확인의 위치가 main의 코드·결정과 같아진다.

**관측 (2026-10-15).**

- project-add의 goal-review 지적 1(T-431)로 `projectFiles`(`cmd/theora/project.go`)는 줄 끝 CR과 줄 끝 ASCII 공백만 떼고 비교한다. 앞 공백·탭은 Git 패턴의 일부라 떼지 않는다 (main `e6eb14a7`).
- 설계 1-4는 아직 "줄 비교는 공백을 뗀 정확한 일치"다. Goal review가 시작된 뒤에는 엔진이 설계 변경을 거부하므로(`design_fixed`) 그 Goal 안에서 고치지 못했다.
- goal-review는 §0 확인 방법 2의 운영 확인 결과가 없다고 지적했다. 운영자 결정은 "착륙 뒤 운영 세션이 실행·보고하는 수용 조건"이며 설계에 그 문장이 없다.

**확인 방법.** gate exit 0, 아래 두 문장이 문서에 있고 다른 줄은 바뀌지 않았다.

## 1. 부족한 것

1. 1-4의 줄 비교 문장이 코드와 다르다.
2. §0 확인 방법 2에 운영 확인의 위치 문장이 없다.

## 2. Task

1. **`project-add-doc` — 설계 문서를 착륙한 규칙에 맞춘다** (문서 2문장) — 1-1, 1-2.
   - `docs/design/project-add.md` 1-4: `줄 비교는 공백을 뗀 정확한 일치, `/.theora/`도 같은 것으로 본다`를 `줄 비교는 줄 끝 CR과 줄 끝 ASCII 공백을 뗀 정확한 일치이며 `/.theora/`도 같은 것으로 본다. 앞 공백·탭은 Git 패턴의 일부라 떼지 않으므로 그런 줄은 일치가 아니고 `.theora/` 줄을 더한다. `\`로 escape된 줄 끝 공백은 백슬래시가 남아 일치하지 않는다`로 바꾼다.
   - 같은 문서 §0 확인 방법 2의 끝(`리뷰·병합·push 흐름이 전과 같다.` 뒤)에 `이 운영 확인은 Goal 착륙 뒤 운영 세션이 실행·보고하는 수용 조건이며, Task 후보와 goal-review의 코드 판정 근거가 아니다.`를 더한다.
   - 완료 조건: gate exit 0. 문장이 `cmd/theora/project.go`의 `projectFiles` 비교와 맞는지 코드를 읽어 확인한다 (다르면 코드가 아니라 문장을 코드에 맞춘다). 변경 허용 경로: `docs/design/project-add.md`. touches: 같은 경로. deps: 없음.

## 3. 하지 않는 것

- 코드·테스트는 바꾸지 않는다.
- §0 운영 확인 (a)–(d) 자체는 이 Goal이 아니다 (운영 세션이 따로 실행·보고한다).
