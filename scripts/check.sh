#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p .theora/scratch
evidence=$(mktemp -d "$PWD/.theora/scratch/check.XXXXXX")
printf 'Check evidence: %s\n' "$evidence"

# Exclude only the repository's reserved local data and Git metadata.
find . -type d \( -name .git -o -path ./.theora -o -path ./.relay \) -prune -o \
    -type f -name '*.go' -print0 > "$evidence/go-files"
: > "$evidence/gofmt.txt"
while IFS= read -r -d '' file; do
    gofmt -l "$file" >> "$evidence/gofmt.txt"
done < "$evidence/go-files"
if [[ -s "$evidence/gofmt.txt" ]]; then
    cat "$evidence/gofmt.txt"
    exit 1
fi
go build ./...
go vet ./...
go test ./... -count=1 | tee "$evidence/tests.txt"
go build -o "$evidence/structurecheck" ./cmd/structurecheck
code=0
"$evidence/structurecheck" -root . > "$evidence/structurecheck.json" 2> "$evidence/structurecheck.stderr" || code=$?
cat "$evidence/structurecheck.stderr" >&2
printf 'structurecheck: exit %s\n' "$code"
if [[ "$code" -ne 0 ]]; then
    exit "$code"
fi
go test ./core/policy/ -count=1 -v | tee "$evidence/policy.txt"
grep -o 'core/\*\* logical lines: [0-9]*' "$evidence/policy.txt"
