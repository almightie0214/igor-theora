# role-contracts-trim 운영 evidence

## Task 5 `contract-move` 시작 전 바이너리 확인 (2026-10-17)

설계 `role-contracts-trim` §0-9 2에 따라 Task 4 `notice-text`(T-559)의 `MERGED_COMMIT`이 실행 중인 바이너리에 들어 있는지 확인했다.

- T-559 `role-contracts-trim/notice-text` merged_commit: `fbe6522154318650ea48f43817fb82117d284091`
- 실행 중 엔진 프로세스: `.theora/runtime/theora-fa36a18dd42f.exe` (pid 19336, 23628, 39460)

`theora status` 엔진 줄 원문:

```
엔진: 켜짐 · 바이너리 fa36a18dd42f = main
```

조상 확인 원문:

```
$ git merge-base --is-ancestor fbe6522154318650ea48f43817fb82117d284091 fa36a18dd42f897954807ff612e4b8c7d877f6ba; echo "merge-base exit=$?"
merge-base exit=0
```

확인이 끝났으므로 `theora start role-contracts-trim`으로 나머지 Task를 시작한다.
