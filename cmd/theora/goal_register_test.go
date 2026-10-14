package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRegisterGoalCard(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"success", "warning", "invalid", "syntax", "duplicate", "missing-dependency"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			project, consoleStore, control, handler := writeConsole(t)
			_, engineStore := projectStore(t)
			consoleHost, engineHost := &issueHost{}, &issueHost{}
			if mode == "warning" {
				consoleHost.failures, engineHost.failures = 5, 5
			}
			control.issues = &goalIssues{host: consoleHost, wait: (&parentClock{}).Wait}
			deps := engine.Deps{ProjectPath: project, Store: engineStore}
			attachGoalRegistration(&deps, &goalIssues{host: engineHost, wait: (&parentClock{}).Wait})
			card := registrationCard(mode)
			if mode == "duplicate" {
				goal, tasks, edges, err := graph.ParseGoalSpec([]byte(card))
				if err != nil {
					t.Fatal(err)
				}
				for _, db := range []*store.Store{consoleStore, engineStore} {
					if err := db.AddGoal(context.Background(), goal, tasks, edges); err != nil {
						t.Fatal(err)
					}
				}
			}
			result := consolePost(handler, "/goal/add", card)
			warning, err := deps.RegisterGoal(context.Background(), []byte(card))
			var body map[string]string
			if decodeErr := json.Unmarshal(result.Body.Bytes(), &body); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			checkGoalRegistrationResult(t, mode, result.Code, body, warning, err)
			if consoleHost.calls != engineHost.calls {
				t.Fatal("issue calls differ", consoleHost.calls, engineHost.calls)
			}
			if mode == "success" || mode == "warning" {
				for _, db := range []*store.Store{consoleStore, engineStore} {
					same, err := db.DesignCardRegistered(context.Background(), []byte(card))
					if err != nil || !same {
						t.Fatal(same, err)
					}
				}
			}
		})
	}
}

func registrationCard(mode string) string {
	switch mode {
	case "invalid":
		return `{"id":"g"}`
	case "syntax":
		return `{"id":`
	case "missing-dependency":
		return strings.Replace(issueSpec, `"touches":["core/"]`, `"touches":["core/"],"deps":["absent/t"]`, 1)
	default:
		return issueSpec
	}
}

func checkGoalRegistrationResult(t *testing.T, mode string, code int, body map[string]string, warning string, err error) {
	if mode == "success" || mode == "warning" {
		if code != 200 || err != nil || body["warning"] != warning {
			t.Fatal(code, body, warning, err)
		}
		if (mode == "warning") != strings.Contains(warning, "issue not created (exit 7)") || strings.Contains(warning, "secret") {
			t.Fatal(warning)
		}
		return
	}
	if err == nil || body["error"] != strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error()) {
		t.Fatal(code, body, err)
	}
	if mode == "duplicate" {
		var exists *goalExistsError
		if code != 409 || !errors.As(err, &exists) {
			t.Fatal(code, err)
		}
	} else {
		var invalid *graph.SpecError
		if code != 400 || !errors.As(err, &invalid) {
			t.Fatal(code, err)
		}
	}
}
