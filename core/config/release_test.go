package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigRejectsReleaseBranch(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	for _, value := range []string{`"main"`, `""`, `null`, `1`, `true`, `[]`, `{}`} {
		_, err := Parse(path, []byte(`{"project":{"release_branch":`+value+`}}`))
		if err == nil || !strings.Contains(err.Error(), "release_branch는 Goal 착륙(p2-goal-branch)으로 대체됐다: project.branch를 main으로 바꾸고 release_branch를 지운다") {
			t.Fatalf("value %s error %v", value, err)
		}
	}
}
