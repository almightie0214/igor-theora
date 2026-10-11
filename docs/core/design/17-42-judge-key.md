### 17.42 Jev API 키를 설정 화면에서 넣는다

**사용자 요청 (2026-10-10).** Jev(§17.35)의 API 키를 Telegram 봇 토큰처럼 설정 화면에서 넣는다. 지금은 `typesafe-auth.json`을 사람이 직접 써야 한다.

**동작.**
- **화면.** 설정 `Provider 계정` 탭의 provider 그룹들 아래에 카드 `Jev (TypeSafe)`: `type="password"`·`autocomplete="off"` 입력 `API 키`와 `확인` 버튼. `확인`은 입력을 비운 뒤 `POST /judge/key {"key": "<key>"}`를 보내고, 성공하면 설정을 다시 읽는다. 안내 문구·켜기·끄기·키 삭제·상태 줄·콘솔 링크는 §17.44이 정한다.
- **`POST /judge/key`.** 다른 쓰기 경로와 같은 JSON 본문 검사(모르는 필드 400)를 거친다. 키는 1~1,024바이트의 출력 가능한 ASCII(공백 제외)여야 하며 아니면 400 "API 키 형식 오류"이고 요청을 보내지 않는다. 확인은 `GET https://api.typesafe.ai/v1/models`(Bearer, 10초 제한, 리다이렉트를 따라가지 않음) 한 번이다 (2026-10-10 실측: API 키로 200을 주는 유일한 읽기 경로, §17.35-3). 연결 실패는 502 "TypeSafe 연결 실패", 200이 아니면 400 "TypeSafe 키 확인 실패 (HTTP <code>)"이며 파일을 쓰지 않는다. 200이면 `writeConfigJSON`(0600 temp+rename, provider 계정 파일과 같은 쓰기)으로 `typesafe-auth.json` `{"api_key": "<key>"}`를 쓰고 `{}`를 돌려준다. `judge.url`(다른 서버)이 있어도 확인은 TypeSafe로 한다 (키는 TypeSafe 키다).
- **비밀.** 키는 응답·오류 문자열·log·`/api/settings`에 없다. `/api/settings`의 `judge`는 `{"key": <typesafe-auth.json의 api_key가 비어 있지 않음>, "enabled": <judge.json 토글>, "url": <TypeSafe 콘솔 주소>}`뿐이다 (§17.44). 파일 읽기는 엔진의 판정(`runJudge`)과 같은 `readJudgeKey`를 쓴다.
- **적용 시점.** §17.44: 엔진이 판정 호출마다 키를 읽으므로 저장한 키는 실행 중인 엔진의 다음 판정부터 쓴다.
- 예산: §3.1 `cmd/theora` 상한을 측정값 7,296로 올린다.

완료 조건: `TestConsoleJudgeKey`(httptest: 설정 전 `key` 거짓(`enabled`는 §17.44부터 기본 참), 형식 오류 본문 다섯이 400이고 요청을 보내지 않음, 틀린 키는 400 `HTTP 401`, 302 응답은 따라가지 않고 400 `HTTP 302`이며 둘 다 파일 없음, 맞는 키는 200과 0600 파일·`readJudgeKey` 값·`key` 참, 연결 실패 502, 응답·설정에 키 없음, views.js·console.js의 카드·동작 문자열), 기존 `runJudge` 테스트. 변경 허용 경로: `cmd/theora/console_judge*.go`, `cmd/theora/console*_test.go`(설정 다시 읽기 줄을 고정한 기존 문자열만), `cmd/theora/judge.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `core/policy/*_test.go`(상한만), `docs/core/DESIGN.md`.

