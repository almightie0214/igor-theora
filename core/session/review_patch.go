package session

import (
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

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
		end := len(patch)
		if n := strings.Index(patch, "\ndiff --git "); n >= 0 {
			end = n + 1
		}
		file := patch[:end]
		patch = patch[end:]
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
