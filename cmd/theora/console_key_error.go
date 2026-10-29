package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Recognize workspace errors without reflecting untrusted text or credentials.
func providerKeyRejection(name string, status int, raw string) (int, error) {
	language := lang.Current()
	var body struct {
		Error struct{ Message string } `json:"error"`
	}
	_ = json.Unmarshal([]byte(raw), &body)
	switch status {
	case http.StatusBadRequest:
		if strings.Contains(body.Error.Message, "anthropic-workspace-id") {
			return 400, errors.New(lang.Text(language, "워크스페이스 ID가 필요하거나 올바르지 않습니다. 조직 범위 키에는 Console의 Workspaces에서 확인한 ID를 입력하세요 (HTTP 400)"))
		}
	case http.StatusNotFound:
		if strings.Contains(body.Error.Message, "Workspace") {
			return 400, errors.New(lang.Text(language, "워크스페이스를 찾을 수 없거나 키의 계정에 접근 권한이 없습니다. ID와 권한을 확인하세요 (HTTP 404)"))
		}
	case http.StatusUnauthorized, http.StatusForbidden:
		return 400, fmt.Errorf(lang.Text(language, "키가 거부됐습니다. 키의 활성 상태와 계정·워크스페이스 권한을 확인하세요 (HTTP %d)"), status)
	}
	return 502, fmt.Errorf(lang.Text(language, "%s 키 확인 실패 (HTTP %d)"), name, status)
}
