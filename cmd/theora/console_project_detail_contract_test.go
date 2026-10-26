package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func projectDBImage(t *testing.T, project string) string {
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// A write Open refreshes planner statistics even when application data is unchanged.
	image := map[string][][]any{"schema": projectDBRows(t, db, "SELECT * FROM sqlite_schema WHERE name NOT LIKE 'sqlite_stat%' ORDER BY name")}
	tables := projectDBRows(t, db, "SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_stat%' ORDER BY name")
	for _, row := range tables {
		name := row[0].(string)
		image[name] = projectDBRows(t, db, `SELECT * FROM "`+strings.ReplaceAll(name, `"`, `""`)+`" ORDER BY rowid`)
	}
	data, err := json.Marshal(image)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func projectDBRows(t *testing.T, db *sql.DB, query string) [][]any {
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	result := [][]any{}
	for rows.Next() {
		values, pointers := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		result = append(result, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func projectRequest(h http.Handler, method, path, media, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost:1234"+path, strings.NewReader(body))
	if media != "" {
		r.Header.Set("Content-Type", media)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}
