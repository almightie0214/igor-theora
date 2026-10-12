package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConfigRejectsLandGate(t *testing.T) {
	for _, value := range []string{"true", "false", "null", "1", `"false"`, `[]`, `{}`} {
		for _, key := range []string{"land_gate", "Land_Gate"} {
			_, err := Parse("config/theora.json", []byte(`{"limits":{"`+key+`":`+value+`}}`))
			if err == nil || !strings.Contains(err.Error(), "land_gate는 task-to-main으로 없어졌다: limits에서 지운다") {
				t.Fatalf("%s: %v", value, err)
			}
		}
	}
	cfg, err := Parse("config/theora.json", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "land_gate") {
		t.Fatal(string(data))
	}
}
