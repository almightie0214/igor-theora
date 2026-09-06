package studio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func invalidateDispatch(t *testing.T, s *Store, mode string, command *DispatchCommand) {
	t.Helper()
	switch mode {
	case "route":
		command.Input.Model = "gpt-4.1-mini-2025-04-14"
	case "reservation":
		command.Selection = "absent"
	case "credential":
		a, err := s.Account(context.Background(), "account-a")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.ReplaceCredential(context.Background(), a.ID, a.Revision, NewCredentialInput([]byte("new-secret"))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHTTPDispatchFailureFences(t *testing.T) {
	for _, mode := range []string{"malformed", "truncated", "redirect", "route", "stale", "credential", "reservation"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			_, s := openJournal(t, filepath.Join(t.TempDir(), "dispatch.sqlite"))
			c, reserve := selectionFixture(t, s, true)
			protected, err := protectCredential([]byte("fixture-secret"))
			if err != nil {
				t.Skip("native secret backend unavailable")
			}
			if _, err = s.db.Exec(`INSERT INTO studio_credentials VALUES('opaque','account-a',?)`, protected); err != nil {
				t.Fatal(err)
			}
			selected, _, err := s.SelectCall(ctx, c, reserve)
			if err != nil {
				t.Fatal(err)
			}
			calls, settlements := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if mode == "redirect" {
					w.Header().Set("Location", "/stolen")
					w.WriteHeader(307)
					return
				}
				if mode == "truncated" {
					w.Header().Set("Content-Length", "1000")
				}
				_, _ = w.Write([]byte(`{"id":`))
			}))
			defer server.Close()
			executor := NewHTTPExecutor(s, DispatchPort{
				Validate: func(context.Context, ReservationResult) error {
					if mode == "stale" {
						return ErrConflict
					}
					return nil
				},
				Settle: func(context.Context, ReservationResult, DispatchEvidence) error { settlements++; return nil },
			})
			executor.endpoint = server.URL
			command := DispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selected.ID, Input: ChatInput{Model: selected.Binding.Route.Model, Messages: []ChatMessage{{Role: "user", Content: "hello"}}, MaxOutputTokens: 32}}
			invalidateDispatch(t, s, mode, &command)
			_, err = executor.Dispatch(ctx, command)
			if err == nil || settlements != 0 {
				t.Fatal("failure settled", err)
			}
			before := calls
			if _, err = executor.Dispatch(ctx, command); err == nil || calls != before {
				t.Fatal("failure replayed")
			}
			if mode == "malformed" || mode == "truncated" || mode == "redirect" {
				if calls != 1 {
					t.Fatal("expected one request", calls)
				}
				if err = executor.SettleDispatch(ctx, c.Lane, c.Run, c.Dispatch); !errors.Is(err, ErrConflict) {
					t.Fatal("unknown settled", err)
				}
			} else if calls != 0 {
				t.Fatal("unauthorized request")
			}
		})
	}
}
