package main

import (
	"encoding/json"
	"os"
	"testing"
)

func readStateFile(t *testing.T, path string) accountsState {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state accountsState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Accounts == nil || state.CacheKeys == nil {
		t.Fatal("state maps missing", string(data))
	}
	return state
}
