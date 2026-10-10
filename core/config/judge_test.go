package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJudgeConfigOptIn(t *testing.T) {
	root := t.TempDir()
	name := filepath.Join(root, ".theora", "config", "theora.json")
	cfg := Default(root, filepath.Join(root, "roles"))
	if cfg.Judge != nil {
		t.Fatal("default enabled judge")
	}
	if err := Save(name, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(name)
	if err != nil || strings.Contains(string(data), `"judge"`) {
		t.Fatalf("default JSON: %s, %v", data, err)
	}
	loaded, err := Load(name)
	if err != nil || loaded.Judge != nil {
		t.Fatalf("omitted judge: %+v, %v", loaded.Judge, err)
	}
	cases := []struct {
		body  string
		valid bool
	}{
		{`{"provider":"typesafe","model":"jev-latest"}`, true},
		{`{"provider":"typesafe","model":"local","url":"http://127.0.0.1:8080/v1/systemone"}`, true},
		{`{"provider":"other","model":"jev"}`, false},
		{`{"provider":"typesafe","model":" "}`, false},
		{`{"provider":"typesafe"}`, false},
		{`{"provider":"typesafe","model":"jev","url":"/systemone"}`, false},
		{`{"provider":"typesafe","model":"jev","url":"ftp://host/systemone"}`, false},
		{`{"provider":"typesafe","model":"jev","url":"https:///path"}`, false},
		{`{"provider":"typesafe","model":"jev","unknown":true}`, false},
		{`{"provider":"typesafe","model":"jev","usd_per_million_input":0,"monthly_usd_cap":5}`, true},
		{`{"provider":"typesafe","model":"jev","usd_per_million_input":-0.1}`, false},
		{`{"provider":"typesafe","model":"jev","monthly_usd_cap":-1}`, false},
		{`null`, false},
	}
	for _, tc := range cases {
		if err := os.WriteFile(name, []byte(`{"judge":`+tc.body+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(name)
		if (err == nil) != tc.valid {
			t.Errorf("Load(%s) = %v", tc.body, err)
		}
		if tc.valid && got.Judge == nil {
			t.Error("explicit judge disabled")
		}
	}
}
