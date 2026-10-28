package claude

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"

	"reflect"
	"testing"
	"time"
)

func assertMessageResponse(t *testing.T, got, want codex.Response) {
	if got.Status != want.Status || got.Error != want.Error || !reflect.DeepEqual(got.Usage, want.Usage) || len(got.Items) != len(want.Items) {
		t.Fatalf("response = %+v; want %+v", got, want)
	}
	for i := range want.Items {
		if want.Items[i].Raw != nil {
			var actual, expected any
			if err := json.Unmarshal(got.Items[i].Raw, &actual); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(want.Items[i].Raw, &expected); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("Raw = %s; want %s", got.Items[i].Raw, want.Items[i].Raw)
			}
			got.Items[i].Raw, want.Items[i].Raw = nil, nil
		}
		if !reflect.DeepEqual(got.Items[i], want.Items[i]) {
			t.Fatalf("item = %+v; want %+v", got.Items[i], want.Items[i])
		}
	}
}

func claudeAuth() *codex.Auth {
	return &codex.Auth{
		AccessToken: "test-access", RefreshToken: "test-refresh", IDToken: "test-id",
		Provider: "claude", UserAgent: "claude-cli/test", ExpiresAt: time.Now().Add(time.Hour),
	}
}
