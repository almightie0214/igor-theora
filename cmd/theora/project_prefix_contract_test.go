package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func prefixListFixture(t *testing.T) (string, []projectEntry) {
	home := projectHome(t)
	var entries []projectEntry
	var rows []map[string]string
	for _, name := range []string{"igor-theora", "igor-test", "theora", "테오라", "t"} {
		entry := projectEntry{Name: name, Path: filepath.Join(home, name), AddedAt: "2026-01-01T00:00:00Z"}
		entries = append(entries, entry)
		rows = append(rows, map[string]string{"name": name, "path": entry.Path, "added_at": entry.AddedAt})
	}
	path := filepath.Join(home, ".theora", "projects.json")
	writeTestFile(t, path, string(mustJSON(t, map[string]any{"projects": rows})))
	return path, entries
}

func caseProjectPrefixRead(t *testing.T) {
	testHome(t)
	path, entries := prefixListFixture(t)
	before := readFileString(t, path)
	var output bytes.Buffer
	code, err := projectCommand(contractContext(t), arguments{command: "project list"}, t.TempDir(), &output)
	if code != 0 || err != nil {
		t.Fatal(code, err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != len(entries) {
		t.Fatal(output.String())
	}
	for i, prefix := range []string{"IT", "ITI", "TH", "P", "TT"} {
		fields := strings.Split(lines[i], "\t")
		if len(fields) != 5 || fields[0] != entries[i].Name || fields[1] != prefix || fields[2] != entries[i].Path {
			t.Fatal("list name/prefix/path", lines[i])
		}
	}
	if after := readFileString(t, path); before != after {
		t.Fatal("list changed registry bytes", before, after)
	}
}

func caseProjectPrefixWrite(t *testing.T) {
	testHome(t)
	path, want := prefixListFixture(t)
	var output bytes.Buffer
	code, err := projectCommand(contractContext(t), arguments{command: "project rename", values: []string{"theora", "x"}}, t.TempDir(), &output)
	if code != 0 || err != nil {
		t.Fatal(code, err, output.String())
	}
	for i, prefix := range []string{"IT", "ITI", "TH", "P", "TT"} {
		want[i].Prefix = prefix
	}
	want[2].Name = "x"
	data := []byte(readFileString(t, path))
	if bytes.TrimSpace(data)[0] != '[' {
		t.Fatal("write is not an array", string(data))
	}
	var stored []projectEntry
	if err := json.Unmarshal(data, &stored); err != nil || !reflect.DeepEqual(stored, want) {
		t.Fatal("prefixes were not persisted on rename", stored, want, err)
	}
	var object struct {
		Projects []struct {
			Name    string `json:"name"`
			Path    string `json:"path"`
			AddedAt string `json:"added_at"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(data, &object); err == nil {
		t.Fatal("object reader accepted array", string(data))
	}
	registry, err := projectRegistryRead()
	if err != nil || !reflect.DeepEqual(registry.Projects, want) {
		t.Fatal("array read changed entries", registry, err)
	}
	want = want[1:]
	want[0], want[3] = want[3], want[0]
	if err := projectRegistryUpdate(func(r *projectRegistry) error {
		r.Projects = r.Projects[1:]
		r.Projects[0], r.Projects[3] = r.Projects[3], r.Projects[0]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readFileString(t, path)), &stored); err != nil || !reflect.DeepEqual(stored, want) {
		t.Fatal("removal and reordering changed saved prefixes", stored, want, err)
	}
}

func caseProjectPrefixStored(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name, stored, want string
	}{
		{"missing", "", "ITI"}, {"invalid", "it1", "ITI"}, {"duplicate", "IT", "ITI"}, {"valid", "XY", "XY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := projectHome(t)
			writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "igor-theora", Path: t.TempDir(), Prefix: "IT"}, {Name: "igor-tool", Path: t.TempDir(), Prefix: tc.stored}})
			registry, err := projectRegistryRead()
			if err != nil || len(registry.Projects) != 2 || registry.Projects[0].Prefix != "IT" || registry.Projects[1].Prefix != tc.want {
				t.Fatal(registry, err)
			}
		})
	}
}

func caseProjectPrefixAdd(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	project, _ := projectStore(t)
	entry := projectEntry{Name: "igor-theora", Path: project}
	if err := projectRegistryUpdate(func(registry *projectRegistry) error {
		registry.Projects = append(registry.Projects, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var stored []projectEntry
	data := []byte(readFileString(t, filepath.Join(home, ".theora", "projects.json")))
	entry.Prefix = "IT"
	if err := json.Unmarshal(data, &stored); err != nil || !reflect.DeepEqual(stored, []projectEntry{entry}) {
		t.Fatal("new entry lacks persisted prefix", string(data), err)
	}
}

func caseProjectPrefixFormat(t *testing.T) {
	testHome(t)
	for _, data := range []string{"invalid", "null", `"text"`, "", "  \n", "[", "{", `[{"path":"x"}]`} {
		t.Run(data, func(t *testing.T) {
			home := projectHome(t)
			path := filepath.Join(home, ".theora", "projects.json")
			writeTestFile(t, path, data)
			if _, err := projectRegistryRead(); err == nil {
				t.Fatal("invalid registry accepted", data)
			}
			changed := false
			err := projectRegistryUpdate(func(*projectRegistry) error { changed = true; return nil })
			if err == nil || changed || readFileString(t, path) != data {
				t.Fatal("invalid registry was changed", changed, err)
			}
		})
	}
}

func caseProjectPrefixEdit(t *testing.T) {
	testHome(t)
	path, _ := prefixListFixture(t)
	_, _, _, h := writeConsole(t)
	r := consolePost(h, "/project/prefix", `{"name":"theora","prefix":" ab "}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), "접두: TH → AB") {
		t.Fatal(r.Code, r.Body)
	}
	var stored []projectEntry
	before := readFileString(t, path)
	if err := json.Unmarshal([]byte(before), &stored); err != nil || len(stored) != 5 || stored[2].Prefix != "AB" {
		t.Fatal(stored, err)
	}
	for _, tc := range []struct {
		body, reason string
	}{
		{`{"name":"theora","prefix":"G"}`, "대문자 1~3자"},
		{`{"name":"theora","prefix":"T"}`, "대문자 1~3자"},
		{`{"name":"theora","prefix":"ABCD"}`, "대문자 1~3자"},
		{`{"name":"theora","prefix":"A1"}`, "대문자 1~3자"},
		{`{"name":"theora","prefix":"IT"}`, "igor-theora"},
		{`{"name":"missing","prefix":"XY"}`, "목록에 없는 프로젝트"},
	} {
		if r := consolePost(h, "/project/prefix", tc.body); r.Code != 400 || !strings.Contains(r.Body.String(), tc.reason) {
			t.Fatal(tc.body, r.Code, r.Body)
		}
		if readFileString(t, path) != before {
			t.Fatal("rejected edit changed registry", tc.body)
		}
	}
	t.Run("lock", caseProjectPrefixLock)
}

func caseProjectPrefixLock(t *testing.T) {
	testHome(t)
	path, _ := prefixListFixture(t)
	_, _, _, h := writeConsole(t)
	before := readFileString(t, path)
	writeTestFile(t, path+".lock", "locked")
	if code, err := projectPrefixSet("theora", "ZZ", io.Discard); code != 1 || err == nil || readFileString(t, path) != before {
		t.Fatal("lock failure changed registry", code, err)
	}
	if r := consolePost(h, "/project/prefix", `{"name":"theora","prefix":"ZZ"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "프로젝트 목록 잠금") || readFileString(t, path) != before {
		t.Fatal("HTTP lock failure must return 400 with its cause and keep registry bytes", r.Code, r.Body)
	}
}

func caseProjectPrefixSources(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"unregistered", "registered", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			home := projectHome(t)
			project, s := projectStore(t)
			h := uiHandlerControl(s, project, "127.0.0.1:1234", "", newConsoleSignals(t.Context()), nil)
			entries := []projectEntry{{Name: "igor-theora", Path: t.TempDir(), Prefix: "IT"}}
			want := []string{"G", "IT"}
			if mode == "registered" {
				entries = append(entries, projectEntry{Name: "theora", Path: project, Prefix: "TH"})
				want[0] = "TH"
			}
			writeConsoleSourceRegistry(t, home, entries)
			if mode == "invalid" {
				writeTestFile(t, filepath.Join(home, ".theora", "projects.json"), "invalid")
				want = []string{"G"}
			}
			r := projectRequest(h, "GET", "/api/projects", "", "")
			var value struct {
				Projects      []map[string]any `json:"projects"`
				RegistryError string           `json:"registry_error"`
			}
			if err := json.Unmarshal(r.Body.Bytes(), &value); err != nil || r.Code != 200 || len(value.Projects) != len(want) {
				t.Fatal(r.Code, r.Body, err)
			}
			for i, prefix := range want {
				if value.Projects[i]["prefix"] != prefix || (i == 0 && value.Projects[i]["current"] != true) {
					t.Fatal("source prefix", value.Projects)
				}
			}
			if mode == "registered" && value.Projects[0]["name"] != "theora" {
				t.Fatal("startup did not use registry entry", value.Projects)
			}
			if (value.RegistryError != "") != (mode == "invalid") {
				t.Fatal("registry error", value.RegistryError)
			}
		})
	}
}

func caseProjectPrefixRules(t *testing.T) {
	testHome(t)
	pairs := []string{"P"}
	for a := byte('A'); a <= 'Z'; a++ {
		for b := byte('A'); b <= 'Z'; b++ {
			pairs = append(pairs, string([]byte{a, b}))
		}
	}
	for _, tc := range []struct {
		name string
		used []string
		want string
	}{
		{"a-b-c-d", nil, "ABC"}, {"a-b-c-d", []string{"ABC"}, "ABA"},
		{"igor-test", []string{"IT", "ITI"}, "ITG"},
		{"theora", []string{"TH"}, "THT"}, {"a", nil, "A"},
		{"테오라", []string{"P"}, "AA"}, {"테오라", []string{"P", "AA", "AB"}, "AC"},
		{"테오라", pairs, "AAA"},
	} {
		t.Run(tc.name+tc.want, func(t *testing.T) {
			home := projectHome(t)
			var entries []projectEntry
			for _, prefix := range tc.used {
				entries = append(entries, projectEntry{Name: prefix, Path: filepath.Join(home, prefix), Prefix: prefix})
			}
			entries = append(entries, projectEntry{Name: tc.name, Path: filepath.Join(home, "target")})
			writeConsoleSourceRegistry(t, home, entries)
			registry, err := projectRegistryRead()
			if err != nil || registry.Projects[len(entries)-1].Prefix != tc.want {
				t.Fatal(registry, tc.want, err)
			}
		})
	}
}

func caseProjectPrefixSite(t *testing.T) {
	testHome(t)
	path, _ := prefixListFixture(t)
	_, _, _, h := writeConsole(t)
	before := readFileString(t, path)
	req := httptest.NewRequest("POST", "http://localhost:1234/project/prefix", strings.NewReader(`{"name":"theora","prefix":"ZZ"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 403 || readFileString(t, path) != before {
		t.Fatal("cross-site prefix edit", out.Code, out.Body)
	}
}
