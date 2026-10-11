## 6. Gate

gate 명령의 정의는 대상 프로젝트에 커밋된 `theora.gate.json`이다 (§16.6). 각 명령을 대상 tree(worktree 또는 integration worktree)를 cwd로, gate 파일의 `timeout`(기본 30m) 안에 순서대로 실행한다. 하나라도 exit≠0이면 gate 실패이며 **남은 명령은 실행하지 않는다**. 각 명령의 stdout·stderr는 각각 1 MiB까지 캡처하고 잘렸음을 표시한다. 출력은 `events`에 `tool_result`로 넣는다. 파일로 쓰지 않는다.

환경변수: `PATH`, `HOME`, `USERPROFILE`, `SystemRoot`, `LocalAppData`, `TEMP`, `TMP`, `TMPDIR`, `GOPATH`, `GOCACHE`, `GOMODCACHE`, `GOFLAGS`, `GOTOOLCHAIN`, `GOPROXY`, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`만 상속한다. 그 밖은 전달하지 않는다 (`LocalAppData`는 Windows go build cache 기본 경로 유도용). 자식은 프로세스 그룹(Unix `Setpgid`, Windows Job object 또는 `CREATE_NEW_PROCESS_GROUP`+tree kill)으로 시작하고 timeout·취소 시 그룹 전체를 종료한다.

