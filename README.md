# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

[English](README.en.md) · 한국어

Windows와 Linux에서 도는 LLM 코딩 에이전트 하네스다. 지금 코어를 다시 짓는 중이며, 이 문서는 그동안 짧게 둔다.

## 정본

- 모듈 사이의 약속: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- 옛 기능이 어디로 가는지: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- 저장소 규칙: [AGENTS.md](AGENTS.md)

## 빌드와 검사

Go와 Node.js가 필요하다. 샌드박스는 srt(`npm install -g @anthropic-ai/sandbox-runtime`)를 쓴다. Windows는 srt 네이티브, Linux는 bubblewrap 위에서 돈다.

Linux에는 `bubblewrap`, `socat`, `ripgrep`도 필요하다. Ubuntu 24.04 이상은 AppArmor가 비특권 user namespace를 막고, bwrap 프로필(`bwrap-userns-restrict`)이 샌드박스 안의 권한을 빼서 srt가 시작하지 못한다. 다음 두 가지를 풀어야 한다(CI도 같게 한다).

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

## 명령

홈은 `THEORA_HOME` 또는 실행 파일이 든 `<홈>\bin\`의 상위 폴더다. secrets는 `~/.theora/secrets`에 둔다.

```text
theora console [--addr IP:PORT] | task add <file> [T-번호] | run <task-id> | status [task-id] | tell <task-id> <내용…> | login <provider> | models [provider]
```
