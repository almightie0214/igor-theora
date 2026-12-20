package session

import (
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

const omittedPatch = "[변경 본문 생략"

// InlineReviewPatch bounds only the prompt. The gate still analyzes the full diff.
func InlineReviewPatch(raw []byte) string {
	const fileLimit, totalLimit = 16 << 10, 64 << 10
	const tail = "[이후 변경 생략. read 또는 shell로 작업 폴더를 직접 확인하세요.]\n"
	var b strings.Builder
	for patch := string(raw); patch != ""; {
		file, rest := splitPatch(patch)
		limit := min(fileLimit, totalLimit-b.Len()-len(tail))
		if len(file) > limit {
			header, _, _ := strings.Cut(file, "\n")
			lines := strings.Count(file, "\n")
			if !strings.HasSuffix(file, "\n") {
				lines++
			}
			file = fmt.Sprintf("%s\n%s · %d바이트, %d줄. read 또는 shell로 파일을 직접 확인하세요.]\n", header, omittedPatch, len(file), lines)
		}
		if len(file) > limit {
			b.WriteString(tail)
			break
		}
		b.WriteString(file)
		patch = rest
	}
	return b.String()
}

func splitPatch(patch string) (string, string) {
	if n := strings.Index(patch, "\ndiff --git "); n >= 0 {
		return patch[:n+1], patch[n+1:]
	}
	return patch, ""
}

// Only harness-supplied patch suffixes are eligible. Keep the transcript
// complete so replay and compaction can always rebuild an independent prefix.
type reviewPatch struct {
	id, size int
	spec     string
}

func (s *conversation) trackReviewPatch(id int, turn string, size int) {
	spec, _, ok := strings.Cut(turn, "/")
	if ok && size > 0 {
		s.reviewPatches = append(s.reviewPatches, reviewPatch{id, size, spec})
	}
}

// Work on the request copy only. A reference must point to an earlier full
// patch in this very request, never to a memo or a previous specification.
func (s *conversation) referencePatches(tail []codex.Item) {
	var spec string
	seen := make(map[string]int)
	for _, p := range s.reviewPatches {
		if p.spec != spec {
			clear(seen)
			spec = p.spec
		}
		i, ok := slices.BinarySearch(s.ids, p.id)
		if !ok || p.size > len(tail[i].Text) {
			continue
		}
		item := &tail[i]
		at := len(item.Text) - p.size
		patch := item.Text[at:]
		if !strings.HasPrefix(patch, "diff --git ") {
			continue
		}
		item.Text = item.Text[:at] + renderPatch(p.id, patch, seen)
	}
}

func renderPatch(id int, patch string, seen map[string]int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[변경 내용 %d] 앞서 본 파일도 이번 기준과 전체 변경에 비춰 다시 판단한다.\n", id)
	for patch != "" {
		file, rest := splitPatch(patch)
		patch = rest
		// Equal counts cannot establish that two omitted patches are identical.
		if strings.Contains(file, "\n"+omittedPatch) {
			b.WriteString(file)
			continue
		}
		if prior, ok := seen[file]; ok && prior != id {
			name, _, _ := strings.Cut(file, "\n")
			fmt.Fprintf(&b, "[변경 내용 %d와 동일] %s\n", prior, name)
			continue
		}
		seen[file] = id
		b.WriteString(file)
	}
	return b.String()
}
