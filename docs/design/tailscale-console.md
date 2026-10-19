# 폰에서 Tailscale로 콘솔에 접속한다 (tailscale-console)

콘솔(`theora ui`)은 `127.0.0.1:7470`에만 바인딩하고 Host·Origin을 localhost로만 받는다. 같은 tailnet의 폰에서 `tailscale serve`(역프록시)를 거쳐 들어오는 요청을 콘솔이 받도록 Host·Origin 검사를 넓힌다. 바인딩 주소·새 설정 키·인증 화면은 없다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-20, 운영 세션).** "이제 tailscale같은걸 써서 폰으로 직접 theora에 접속하고 싶어."

**관측할 결과.**
- PC에서 `tailscale serve --bg 7470`을 한 번 실행해 두면, 같은 tailnet에 로그인한 폰의 브라우저에서 `https://<pc>.<tailnet>.ts.net/`으로 콘솔의 모든 화면·SSE·POST(실행 버튼, 설계 채팅, 설정 저장)가 PC 브라우저와 같이 동작한다.
- PC 브라우저의 `http://127.0.0.1:7470`·`http://localhost:7470`은 지금 그대로다.
- 그 밖의 Host(DNS rebinding으로 127.0.0.1에 닿은 `evil.example:7470`, 포트가 붙은 `<pc>.<tailnet>.ts.net:7470`)는 지금처럼 403 `forbidden host`다. `tailscale funnel`(공개 인터넷)을 거친 요청은 Host가 무엇이든(`localhost:7470`을 보내도) 403 `forbidden host`다. 폰 브라우저에서 다른 사이트가 `https://<pc>.<tailnet>.ts.net`으로 보내는 form POST(Origin이 다른 사이트)는 403 `forbidden origin`이다.

**근거(Tailscale 1.104 `ipn/ipnlocal/serve.go`).**
- serve의 TCP 백엔드 역프록시는 `r.Out.Host = r.In.Host`로 Host를 그대로 넘긴다. 폰 브라우저가 `https://<pc>.<tailnet>.ts.net/`을 열면 Host는 `<pc>.<tailnet>.ts.net`(443이라 포트 없음)이고 POST Origin은 `https://<pc>.<tailnet>.ts.net`이다.
- serve는 들어오는 요청의 `Tailscale-User-Login`·`Tailscale-User-Name`·`Tailscale-User-Profile-Pic`·`Tailscale-Funnel-Request`·`Tailscale-Headers-Info` 헤더를 지운 뒤, Funnel(공개 인터넷) 요청에만 `Tailscale-Funnel-Request: ?1`을 붙인다. 그래서 serve를 거친 요청에서 이 헤더의 유무는 위조할 수 없다. HTTPS 핸들러는 TLS SNI로 고르고 HTTP Host는 그대로 넘기므로, Funnel 클라이언트는 `Host: localhost:7470`을 보내 지금의 localhost 예외를 통과할 수 있다. 따라서 Funnel 거부는 localhost 허용보다 먼저 와야 한다.
- Host 신뢰의 근거는 DNS다. `*.ts.net` 이름은 Tailscale이 발급·관리하며(MagicDNS는 그 노드의 Tailscale IP, Funnel 공개 DNS는 Funnel relay IP를 준다) 일반 웹 공격자가 그 이름을 임의의 주소, 특히 127.0.0.1로 풀리게 바꿀 수 없다. 그래서 PC 브라우저에서 열린 DNS rebinding 페이지는 `.ts.net`으로 끝나는 Host로 `127.0.0.1:7470`에 닿을 수 없다. 반면 식별 헤더(`Tailscale-User-Login`)는 신뢰 조건이 못 된다: rebinding 페이지의 origin(`http://evil.example:7470`)은 요청 URL과 같은 origin이라 same-origin `fetch`에 임의 커스텀 헤더를 붙일 수 있고 preflight가 없다. 그래서 식별 헤더는 쓰지 않는다.
- 이 PC의 프로세스가 직접 `127.0.0.1:7470`에 붙여 `.ts.net` Host를 쓰는 경우는 이미 `localhost:7470`을 쓸 수 있는 신뢰 범위다.

**확인 방법.**
1. 테스트: 4절 Task의 완료 조건.
2. 착륙 뒤 운영 확인: 5절.

## 1. 부족한 것

1-1. `cmd/theora/ui.go:57` `uiHandlerControl`이 `r.Host`를 `127.0.0.1:<port>`·`localhost:<port>`하고만 비교해, serve가 그대로 넘긴 `<pc>.<tailnet>.ts.net` Host는 403이다.

1-2. 같은 함수 62행이 POST의 Origin을 `http://127.0.0.1:<port>`·`http://localhost:<port>`하고만 비교해, 폰 브라우저의 `https://<pc>.<tailnet>.ts.net` Origin은 403이다. 그래서 화면은 열려도 모든 버튼·채팅·설정 저장이 실패한다.

1-3. Funnel 요청을 구분하지 않는다. 지금은 `.ts.net` Host를 받지 않아 문제가 아니지만, 1-1을 열면 Funnel을 켠 운영 실수에서 공개 인터넷의 `Host: localhost:7470` 요청이 통과한다.

콘솔 JS·HTML은 절대 주소(`127.0.0.1`, `:7470`)를 쓰지 않고 `/events`·`/api/...` 상대 경로만 쓴다(grep 확인). `Sec-Fetch-Site` 검사는 폰에서도 `same-origin`이라 그대로 통과한다. UI 수명(`parent_ui.go`·`ui_stop.go`의 `127.0.0.1:7470` 검사)과 프로젝트별 loopback wake(`execution_endpoint.go`의 `127.0.0.1:0`)는 PC 안의 일이라 바뀌지 않는다.

## 2. 변경

**`cmd/theora/ui.go` `uiHandlerControl`.** 지금의 Host 검사 자리에서 순서대로:
- `r.Header.Get("Tailscale-Funnel-Request") != ""`이면 Host와 무관하게 403 `forbidden host`. (localhost 허용보다 먼저다.)
- `tailnet := strings.HasSuffix(r.Host, ".ts.net")`. `r.Host != local && r.Host != named && !tailnet`이면 403 `forbidden host`. 포트가 붙은 `<pc>.<tailnet>.ts.net:7470`은 접미사가 맞지 않아 403이다(serve의 HTTPS 443만 받는다는 뜻. `--http=<port>`·`--https=<port>` 서빙은 지원하지 않는다).
- Origin 검사(POST, Origin 헤더가 있을 때): 지금의 두 HTTP origin에 더해 `tailnet`이면 `"https://"+r.Host`를 허용한다. 단일 값 조건·그 밖의 거부는 그대로다.
- 다른 곳은 바꾸지 않는다. 생산 변경은 Go 4~6줄이다.

**`docs/core/design/18-console.md` §18.2** 첫 항목("Host는 실제 리슨 포트의 …")을 위 규칙으로 고친다: Host는 `127.0.0.1:<port>`·`localhost:<port>` 또는 `.ts.net`으로 끝나는 이름(포트 없음. 같은 tailnet의 `tailscale serve`가 Host를 그대로 넘긴다)을 받고, POST Origin은 각각 `http://<Host>`(로컬 둘) 또는 `https://<Host>`(`.ts.net`)다. `Tailscale-Funnel-Request` 헤더가 있는 요청(serve가 공개 인터넷 요청에만 붙이며 들어오는 같은 이름 헤더는 지운다)은 Host와 무관하게 403이다. 근거 한 줄: `.ts.net` 이름은 Tailscale이 관리하는 DNS라 rebinding으로 loopback에 닿게 할 수 없다. 운영자는 PC에서 `tailscale serve --bg 7470`을 실행하고 폰(같은 tailnet)에서 `https://<pc>.<tailnet>.ts.net/`을 연다. "Origin이 없는 로컬 요청도 받는다"는 그대로 둔다.

**`docs/core/design/13-security.md` §13.3** 둘째 단락의 Host·Origin 문장("Host는 실행 포트의 … 허용한다.")을 §18.2와 같은 규칙으로 고친다(`.ts.net` Host와 `https://<Host>` Origin 허용, Funnel 헤더 403). "UI도 127.0.0.1에만 바인드한다. 세션·쿠키·별도 로그인 토큰으로 원격 접근을 허용하는 서버가 아니다."는 그대로 맞으므로 둔다(원격 접근은 tailnet 멤버십이 대신하며 콘솔 자체에 인증은 없다).

## 3. 하지 않는 것

- 새 설정 키(허용 Host 목록), 새 listen 주소(Tailscale IP 바인딩), 로그인·토큰 화면, `X-Forwarded-*`·`Tailscale-User-*` 해석, `tailscale status` 호출. 문제가 생기면 그때 더한다.
- `tailscale funnel` 지원. 콘솔에 인증이 없으므로 공개 인터넷 노출은 막은 채로 둔다(Funnel 요청은 헤더로 403).
- serve의 비표준 포트(`--https=<port>`, `--http=<port>`) 지원.
- README·설치 안내 문서. 운영 절차는 DESIGN §18.2 한 문장과 이 설계 5절이 가진다.

## 4. Task

1. **`tailscale-console` — `.ts.net` Host와 그 https Origin을 받고 Funnel 요청을 거부한다** — 2절. 완료 조건:
   - `TestHTTPBoundary`(`cmd/theora/contracts_test.go`, DESIGN §3.3 계약 하나에 최상위 테스트 하나)의 기존 case를 넓힌다. 새 최상위 테스트는 만들지 않고 `contracts_test.go`·`TESTS.md`는 바꾸지 않는다.
   - `caseUIRejectsForeignHost`(`cmd/theora/ui_contract_test.go`): 기존 host×요청 표는 그대로 두고(새 Host를 다섯 요청과 곱하지 않는다), 대표 요청 GET `/` 세 건을 더한다. Host `pc.tailnet.ts.net`은 200이고 본문이 `consoleIndex`와 같다. Host `pc.tailnet.ts.net:7470`은 403 `forbidden host\n`이다. Host `localhost:7470`에 `Tailscale-Funnel-Request: ?1`을 붙이면 403 `forbidden host\n`이다.
   - `caseUIRejectsForeignOrigin`: 기존 origin 표는 그대로 두고, Host `pc.tailnet.ts.net`(요청 URL `http://pc.tailnet.ts.net/goal/close`)의 POST를 Origin `https://pc.tailnet.ts.net`(200)과 `http://pc.tailnet.ts.net`(403) 두 건만 더한다. absent·null·경로 붙은 값은 기존 표가 이미 검사하는 경계라 반복하지 않는다.
   - 테스트는 `httptest`만 쓰고 네트워크·운영 `.theora/`를 쓰지 않는다. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `cmd/theora/ui.go`, `cmd/theora/ui_contract_test.go`, `docs/core/design/18-console.md`, `docs/core/design/13-security.md`. touches: `cmd/theora/ui.go`, `cmd/theora/ui_contract_test.go`, `docs/core/design/18-console.md`, `docs/core/design/13-security.md`. deps: 없음.

   brief — 왜: 콘솔이 Host·Origin을 localhost로만 받아 같은 tailnet의 폰에서 `tailscale serve`를 거친 요청이 403이다. 무엇을: `.ts.net`으로 끝나는 Host(포트 없음)와 그 `https://<Host>` Origin을 받고, `Tailscale-Funnel-Request` 헤더가 있는 요청은 localhost 예외보다 먼저 403으로 거부한다. 어떻게: `uiHandlerControl`에 Funnel 거부 한 줄을 앞세우고 Host·Origin 비교에 조건을 더한다(Go 4~6줄). `TestHTTPBoundary`의 두 case에 대표 요청을 더하고 DESIGN §18.2·§13.3의 Host·Origin 문장을 같은 규칙으로 고친다.

Task가 하나라 goal-review는 붙지 않는다.

## 5. 착륙 뒤 운영자 확인

1. PC: Tailscale 로그인·관리 콘솔에서 Serve(및 HTTPS 인증서) 활성화 뒤 `tailscale serve --bg 7470`. `tailscale serve status`에 `https://<pc>.<tailnet>.ts.net (tailnet only)` → `http://127.0.0.1:7470`이 보인다. (`funnel`은 켜지 않는다.)
2. 폰(같은 tailnet 로그인): 브라우저에서 `https://<pc>.<tailnet>.ts.net/`을 열어 보드·상세·로그 SSE가 갱신되고 Task 시작·일시정지와 설계 채팅 전송이 되는지 본다.
3. PC 브라우저에서 `http://localhost:7470`이 그대로 되는지 본다.
