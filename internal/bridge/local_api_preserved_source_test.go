package bridge

import (
	"path/filepath"
	"testing"
)

func TestLocalPreservedSourceRoutesKeepPathsInHostConfiguration(t *testing.T) {
	_, _, rt := localAPIFixture(t)
	paths := map[string]string{"original": filepath.Join(t.TempDir(), "original.sqlite3")}
	api, token, err := rt.newLocalAPI(LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "test", PreservedSources: paths}, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	delete(paths, "original")
	if api.config.PreservedSources["original"] == "" {
		t.Fatal("host source configuration was not detached")
	}
	for _, route := range []string{"/api/storage/source/query", "/api/storage/source/activate", "/api/storage/source/reconcile"} {
		response := localRequest(t, api, token, route, map[string]string{"Project": "project", "Source": "original", "Path": "client.sqlite3"})
		if response.Code != 400 {
			t.Fatal("client path accepted", route, response.Code, response.Body.String())
		}
		response = localRequest(t, api, token, route, map[string]string{"Project": "foreign", "Source": "original"})
		if response.Code != 403 {
			t.Fatal("foreign Project accepted", route, response.Code, response.Body.String())
		}
	}
}
