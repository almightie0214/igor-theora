package conversation_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/permission"
)

func TestSearchRespectsReadRulesAndGitExcludes(t *testing.T) {
	c := setup(t)
	for name, body := range map[string]string{
		".gitignore":  "ignored.txt\n",
		"ignored.txt": "마커\n",
		"private.txt": "마커\n",
		"binary.txt":  "마커\n\x00",
		"visible.txt": strings.Repeat("마커\n", 201),
	} {
		if err := os.WriteFile(filepath.Join(c.repo, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.engine.AddRule(permission.Rule{Action: "read", Target: "private.txt", Effect: "deny", Project: c.repo}); err != nil {
		t.Fatal(err)
	}
	row, err := c.engine.Create(c.ctx, c.repo, "", "", testModel, "마커 검색", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = row.ID
	c.req()
	c.reply(call("search", "search", `{"pattern":"마커","glob":"*.txt"}`))
	req := c.req()
	checkOutput(t, req, "search", "visible.txt:200:마커")
	for _, item := range req.Items {
		if item.CallID != "search" || item.Kind != "function_call_output" {
			continue
		}
		for _, forbidden := range []string{"ignored.txt", "private.txt", "binary.txt", "visible.txt:201:"} {
			if strings.Contains(item.Output, forbidden) {
				t.Fatalf("검색 출력에 %s가 포함됨", forbidden)
			}
		}
	}
	c.reply(message("검색 완료"))
	c.wait("idle")
}
