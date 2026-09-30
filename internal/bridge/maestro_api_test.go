package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMaestroPeerHasSeparateAuthorityAndProjection(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	var private bytes.Buffer
	s, uiToken, err := StartLocalAPI(context.Background(), config, LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy", MaestroSession: &private})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var peer struct{ Origin, Project, Bearer string }
	if json.Unmarshal(private.Bytes(), &peer) != nil || peer.Bearer == uiToken {
		t.Fatal("peer authority not isolated")
	}
	call := func(token, route, body string, status int) {
		t.Helper()
		r, err := http.NewRequest("POST", s.Origin+route, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Origin", s.Origin)
		r.Header.Set("Content-Type", "application/json")
		client := &http.Client{Timeout: time.Second}
		defer client.CloseIdleConnections()
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		io.Copy(io.Discard, response.Body)
		if response.StatusCode != status {
			t.Fatal(route, response.StatusCode)
		}
	}
	call(uiToken, "/internal/maestro/investigation/query", `{"Project":"project"}`, 401)
	call(peer.Bearer, "/api/flow/tasks/query", `{"Project":"project"}`, 401)
	call(peer.Bearer, "/internal/maestro/investigation/query", `{"Project":"other"}`, 403)
	call(peer.Bearer, "/internal/maestro/investigation/query", `{"Project":"project"}`, 200)
	call(peer.Bearer, "/internal/maestro/observations", `{"Project":"project","Data":[{"Identity":"incident","Evidence":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0],"Current":true}]}`, 200)
	if _, err := s.handler.config.MaestroQuery(context.Background(), "project"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.handler.config.MaestroQuery(context.Background(), "other"); err == nil {
		t.Fatal("projection Project escaped")
	}
}

func TestMaestroProjectionExpiresWithoutPeer(t *testing.T) {
	p := &maestroProjection{}
	p.setProject("project", []MaestroObservation{{Identity: "incident"}})
	value := p.projects["project"]
	value.observed = time.Now().Add(-6 * time.Second)
	p.projects["project"] = value
	if _, err := p.query(context.Background(), "project"); err == nil {
		t.Fatal("disconnected peer remained fresh")
	}
}
