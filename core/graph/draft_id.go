package graph

import (
	"strconv"
	"strings"
)

func DraftID(seq int64) string {
	if seq <= 0 {
		return ""
	}
	return "D-" + strconv.FormatInt(seq, 10)
}

func ParseDraftID(id string) (int64, bool) {
	if !strings.HasPrefix(id, "D-") || len(id) < 3 {
		return 0, false
	}
	rest := id[2:]
	if rest[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}
