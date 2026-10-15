package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"
)

func queueInput(request string) DesignTurnInput {
	return DesignTurnInput{Text: "original  \n", Mode: "queue", RequestID: request,
		RequestedModel: json.RawMessage(`{"provider":"codex","model":"test","effort":"high","service_tier":"priority","context_tokens":100}`),
		Model:          `{"provider":"codex","model":"test","effort":"high","service_tier":"priority","context_tokens":100}`,
		AcceptsChoices: true, Attachments: []DesignAttachment{{Name: "notes", Mime: "text/plain", Data: []byte("original")}}}
}

func queuedTurn(t *testing.T, s *Store, request string) (int64, DesignDelivery) {
	chat, _ := newDesignChat(t, s, "active", designAt())
	d, err := s.AcceptDesignTurn(context.Background(), chat, queueInput(request), designAt())
	designError(t, err, nil)
	if d.Delivery != "queued" {
		t.Fatal(d)
	}
	return chat, d
}

func queueCounts(t *testing.T, s *Store, chats, turns, files int) {
	for table, want := range map[string]int{"design_chats": chats, "design_turns": turns, "design_attachments": files} {
		var got int
		designError(t, s.db.QueryRow("SELECT count(*) FROM "+table).Scan(&got), nil)
		if got != want {
			t.Fatalf("%s: %d, want %d", table, got, want)
		}
	}
}

// Terminal publication must not rely on Open's old-format backfill to close
// delivery state. Compare the full public projection before and after Open.
func TestDesignCompletedProjection(t *testing.T) {
	for _, outcome := range []string{"reply", "choice", "stop", "failure"} {
		t.Run(outcome, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "projection.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			defer s.Close()
			d, _, run := choiceSource(t, s)
			ctx, at := context.Background(), designAt()
			switch outcome {
			case "reply":
				err = s.AnswerDesignTurn(ctx, d.ID, run, "final", DesignTurnMeta{}, at)
			case "choice":
				err = s.AnswerDesignTurn(ctx, d.ID, run, "question", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at)
			case "stop":
				err = s.StopDesignTurn(ctx, d.ChatID, d.ID, at)
			case "failure":
				err = s.FailDesignTurn(ctx, d.ID, run, "fixture failed", DesignTurnMeta{})
			}
			designError(t, err, nil)
			before, err := s.DesignDeliveries(ctx, d.ChatID)
			designError(t, err, nil)
			if before[0].Delivery != "done" {
				t.Errorf("terminal %s delivery=%s, want done before Open", outcome, before[0].Delivery)
			}
			other, err := Open(path)
			designError(t, err, nil)
			defer other.Close()
			after, err := other.DesignDeliveries(ctx, d.ChatID)
			designError(t, err, nil)
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("terminal projection changed on Open: %s -> %s", before[0].Delivery, after[0].Delivery)
			}
		})
	}
}

// The existing connector delegates to SQLite and commits an independent Store
// write immediately before FinishRun's first Exec. A read-first transaction has
// already sampled status by then; its later UPDATE cannot upgrade that snapshot.
func TestDesignFinishRunConcurrentWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "finish.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { designError(t, s.Close(), nil) })
	question, queued, run := choiceSource(t, s)
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, question.ID, run, "question", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.AppendEvent(ctx, run, "model_response", `{"Provider":"codex","Model":"fixture"}`, at), nil)
	other, err := Open(path)
	designError(t, err, nil)
	defer other.Close()
	calls := 0
	beforeWrite := func() {
		calls++
		_, err := other.AnswerDesignChoice(ctx, question.ChatID, question.ID, "a", DesignTurnInput{RequestID: "overlap-answer"}, at)
		designError(t, err, nil)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	u.RawQuery = url.Values{"_pragma": {"journal_mode(WAL)", "foreign_keys(ON)", "busy_timeout(5000)"}}.Encode()
	db := sql.OpenDB(controlConnector{base: s.db.Driver(), dsn: u.String(), beforeWrite: beforeWrite})
	db.SetMaxOpenConns(1)
	designError(t, s.db.Close(), nil)
	s.db = db
	usage, result := Usage{Input: 7, Output: 3, CachedInput: 2}, `{"done":true}`
	err = s.FinishRun(ctx, run, "succeeded", "", result, usage, at)
	if err != nil {
		t.Fatalf("FinishRun after independent choice-answer commit: %v (writes=%d)", err, calls)
	}
	before, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM runs WHERE id=?", run))
	designError(t, err, nil)
	if calls != 1 || before.Status != "succeeded" || before.Failure != "" || before.Result != result || before.Usage != usage || before.Model != "codex/fixture" || !before.FinishedAt.Equal(at) {
		t.Fatalf("terminal result after concurrent writer: %+v, writes=%d", before, calls)
	}
	turns, err := other.DesignDeliveries(ctx, question.ChatID)
	designError(t, err, nil)
	if len(turns) != 3 || turns[1].ID != queued.ID || turns[1].Delivery != "queued" || turns[2].Kind != "answer" || !reflect.DeepEqual(turns[2].SourceTurnID, &question.ID) {
		t.Fatal("concurrent choice answer lost", turns)
	}
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "changed", Usage{}, at), ErrRunAlreadyFinished)
	after, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM runs WHERE id=?", run))
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("duplicate finish changed stored terminal", before, after)
	}
	designError(t, s.FinishRun(ctx, run+999, "succeeded", "", "{}", Usage{}, at), ErrRunNotFound)
	t.Log("independent SQLite choice-answer commit before first finish write; terminal result/usage/model saved once; second finish rejected")
}

func TestDesignQueueRetryAfterEdit(t *testing.T) {
	for _, action := range []string{"cancel", "promote"} {
		t.Run(action, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "queue.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			ctx, at := context.Background(), designAt()
			chat, initial := queuedTurn(t, s, "request")
			input := queueInput("request")
			edited := DesignTurnInput{Text: "edited", Model: `{"model":"changed"}`, Attachments: []DesignAttachment{{Name: "new", Mime: "text/plain", Data: []byte("edited")}}}
			current, err := s.EditDesignQueue(ctx, chat, initial.ID, 0, edited, at)
			designError(t, err, nil)
			if current.EditVersion != 1 || current.Text != edited.Text || current.Model != edited.Model || !current.AcceptsChoices {
				t.Fatal(current)
			}
			// Retry uses original client intent, not effective defaults or edited content.
			input.Model = "newly resolved defaults"
			again, err := s.AcceptDesignTurn(ctx, chat, input, at)
			designError(t, err, nil)
			if !reflect.DeepEqual(again, current) {
				t.Fatal(again, current)
			}
			changed := input
			changed.Text = edited.Text
			_, err = s.AcceptDesignTurn(ctx, chat, changed, at)
			designError(t, err, ErrDesignRequestChanged)
			if action == "cancel" {
				current, err = s.CancelDesignQueue(ctx, chat, initial.ID, 1, at)
			} else {
				current, err = s.PromoteDesignQueue(ctx, chat, initial.ID, 1, at)
			}
			designError(t, err, nil)
			if current.EditVersion != 2 {
				t.Fatal(current)
			}
			var repeated DesignDelivery
			if action == "cancel" {
				repeated, err = s.CancelDesignQueue(ctx, chat, initial.ID, 1, at)
			} else {
				repeated, err = s.PromoteDesignQueue(ctx, chat, initial.ID, 1, at)
			}
			designError(t, err, nil)
			if !reflect.DeepEqual(current, repeated) {
				t.Fatal(repeated)
			}
			designError(t, s.Close(), nil)
			s, err = Open(path)
			designError(t, err, nil)
			defer s.Close()
			again, err = s.AcceptDesignTurn(ctx, chat, input, at)
			designError(t, err, nil)
			if !reflect.DeepEqual(again, current) {
				t.Fatal(again, current)
			}
			_, err = s.AcceptDesignTurn(ctx, chat, changed, at)
			designError(t, err, ErrDesignRequestChanged)
			files, err := s.DesignAttachments(ctx, chat)
			designError(t, err, nil)
			if len(files) != 1 || string(files[0].Data) != "edited" {
				t.Fatal(files)
			}
			queueCounts(t, s, 1, 2, 1)
		})
	}
}

func TestDesignQueueAtomic(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	input := queueInput("first")
	input.Text = "" // Attachments alone are an actual input, not invented text.
	first, err := s.AcceptDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	if first.Text != "" || first.Delivery != "ready" || first.Model != input.Model || !first.AcceptsChoices {
		t.Fatal(first)
	}
	input.RequestedModel = json.RawMessage(` { "context_tokens":100, "service_tier":"priority", "effort":"high", "model":"test", "provider":"codex" } `)
	again, err := s.AcceptDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	if !reflect.DeepEqual(first, again) {
		t.Fatal(again)
	}
	for _, mutate := range []func(*DesignTurnInput){
		func(i *DesignTurnInput) { i.Text = "different" },
		func(i *DesignTurnInput) { i.RequestedModel = nil },
		func(i *DesignTurnInput) { i.AcceptsChoices = false },
		func(i *DesignTurnInput) { i.RequestedModel = json.RawMessage(`{"context_tokens":9007199254740993}`) },
		func(i *DesignTurnInput) {
			i.Attachments = []DesignAttachment{{Name: "notes", Mime: "text/plain", Data: []byte("different")}}
		},
	} {
		changed := input
		mutate(&changed)
		_, err = s.AcceptDesignTurn(ctx, 0, changed, at)
		designError(t, err, ErrDesignRequestChanged)
	}
	_, err = s.AcceptDesignTurn(ctx, first.ChatID, input, at)
	designError(t, err, ErrDesignRequestChanged)
	queueCounts(t, s, 1, 1, 1)
	_, err = s.db.Exec(`CREATE TRIGGER reject_queue_file BEFORE INSERT ON design_attachments WHEN NEW.name='second' BEGIN SELECT RAISE(ABORT,'file rejected'); END`)
	designError(t, err, nil)
	broken := queueInput("broken")
	broken.Attachments = append(broken.Attachments, DesignAttachment{Name: "second", Mime: "text/plain"})
	for _, chat := range []int64{0, first.ChatID} {
		if _, err = s.AcceptDesignTurn(ctx, chat, broken, at); err == nil {
			t.Fatal("partial attachment write accepted")
		}
		queueCounts(t, s, 1, 1, 1)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_queue_file`)
	designError(t, err, nil)
	_, err = s.AcceptDesignTurn(ctx, 0, broken, at)
	designError(t, err, nil)
	queueCounts(t, s, 2, 2, 3)
}

func TestDesignQueueEditRace(t *testing.T) {
	for iteration := 0; iteration < 12; iteration++ {
		path := filepath.Join(t.TempDir(), "race.sqlite3")
		s, err := Open(path)
		designError(t, err, nil)
		other, err := Open(path)
		designError(t, err, nil)
		chat, turn := queuedTurn(t, s, "race")
		run := fieldRun(t, s, "design", "", true)
		ctx, at := context.Background(), designAt()
		start := make(chan struct{})
		type outcome struct {
			action string
			d      DesignDelivery
			err    error
		}
		results := make(chan outcome, 4)
		for _, action := range []string{"edit", "cancel", "promote", "claim"} {
			go func(action string) {
				<-start
				var d DesignDelivery
				var failure error
				switch action {
				case "edit":
					d, failure = other.EditDesignQueue(ctx, chat, turn.ID, 0, DesignTurnInput{Text: "winner", Model: "edited"}, at)
				case "cancel":
					d, failure = s.CancelDesignQueue(ctx, chat, turn.ID, 0, at)
				case "promote":
					d, failure = other.PromoteDesignQueue(ctx, chat, turn.ID, 0, at)
				case "claim":
					d, failure = s.ClaimDesignQueue(ctx, chat, turn.ID, 0, run, at)
				}
				results <- outcome{action, d, failure}
			}(action)
		}
		close(start)
		wins := 0
		var winner outcome
		for i := 0; i < 4; i++ {
			result := <-results
			if result.err == nil {
				wins++
				winner = result
			} else if !errors.Is(result.err, ErrDesignQueueChanged) {
				t.Fatal(result.err)
			}
		}
		if wins != 1 {
			t.Fatalf("%d winners", wins)
		}
		again, err := s.AcceptDesignTurn(ctx, chat, queueInput("race"), at)
		designError(t, err, nil)
		if !reflect.DeepEqual(again, winner.d) || again.EditVersion != 1 {
			t.Fatal(winner, again)
		}
		files, err := s.DesignAttachments(ctx, chat)
		designError(t, err, nil)
		if winner.action == "edit" && (again.Text != "winner" || len(files) != 0) {
			t.Fatal(again, files)
		}
		if winner.action != "edit" && (again.Text != turn.Text || len(files) != 1) {
			t.Fatal(again, files)
		}
		queueCounts(t, s, 1, 2, len(files))
		designError(t, other.Close(), nil)
		designError(t, s.Close(), nil)
	}
}

func TestDesignQueueEditAtomic(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, before := queuedTurn(t, s, "edit-atomic")
	_, err := s.db.Exec(`CREATE TRIGGER reject_edit_file BEFORE INSERT ON design_attachments WHEN NEW.name='bad' BEGIN SELECT RAISE(ABORT,'file rejected'); END`)
	designError(t, err, nil)
	input := DesignTurnInput{Text: "changed", Model: "changed", Attachments: []DesignAttachment{{Name: "first", Mime: "text/plain"}, {Name: "bad", Mime: "text/plain"}}}
	if _, err := s.EditDesignQueue(ctx, chat, before.ID, 0, input, at); err == nil {
		t.Fatal("partial edit accepted")
	}
	after, err := s.AcceptDesignTurn(ctx, chat, queueInput("edit-atomic"), at)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal(before, after)
	}
	files, err := s.DesignAttachments(ctx, chat)
	designError(t, err, nil)
	if len(files) != 1 || string(files[0].Data) != "original" {
		t.Fatal(files)
	}
}

func TestDesignQueueClaimSnapshot(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, d := queuedTurn(t, s, "claim")
	_, turns := readDesignChat(t, s, chat)
	firstRun := fieldRun(t, s, "design", "", true)
	designError(t, s.SetDesignTurnRun(ctx, turns[0].ID, firstRun), nil)
	promoted, err := s.PromoteDesignQueue(ctx, chat, d.ID, 0, at)
	designError(t, err, nil)
	if promoted.Delivery != "steer" || promoted.Model != d.Model || !reflect.DeepEqual(promoted.Attachments, d.Attachments) {
		t.Fatal(promoted)
	}
	// Promotion was accepted before the terminal write, so the old input yields.
	designError(t, s.AnswerDesignTurn(ctx, turns[0].ID, firstRun, "done", DesignTurnMeta{}, at), ErrDesignSteered)
	designError(t, s.FinishRun(ctx, firstRun, "succeeded", "", "null", Usage{}, at), nil)
	run := fieldRun(t, s, "design", "", true)
	claimed, err := s.ClaimDesignQueue(ctx, chat, d.ID, 1, run, at)
	designError(t, err, nil)
	if claimed.Delivery != "running" || claimed.RunID != run || claimed.PreviousTurnID == nil || *claimed.PreviousTurnID != turns[0].ID {
		t.Fatal(claimed)
	}
	assertDesignLast(t, s, chat, d.ID)
	_, err = s.EditDesignQueue(ctx, chat, d.ID, 1, DesignTurnInput{Text: "late"}, at)
	designError(t, err, ErrDesignQueueChanged)
	_, err = s.CancelDesignQueue(ctx, chat, d.ID, 2, at)
	designError(t, err, ErrDesignQueueChanged)
	again, err := s.AcceptDesignTurn(ctx, chat, queueInput("claim"), at)
	designError(t, err, nil)
	if !reflect.DeepEqual(again, claimed) {
		t.Fatal(again)
	}
}

func TestDesignQueuePromoteAfterEnd(t *testing.T) {
	for _, origin := range []string{"claim", "open"} {
		for _, ending := range []string{"answer", "failure", "stop"} {
			t.Run(origin+"/"+ending, func(t *testing.T) {
				ctx, at := context.Background(), designAt()
				path := filepath.Join(t.TempDir(), "promote.sqlite3")
				s, err := Open(path)
				designError(t, err, nil)
				t.Cleanup(func() { designError(t, s.Close(), nil) })
				chat, first := newDesignChat(t, s, "active", at)
				run := fieldRun(t, s, "design", "", true)
				if origin == "claim" {
					_, err = s.ClaimDesignQueue(ctx, chat, first, 0, run, at)
					designError(t, err, nil)
				} else {
					designError(t, s.SetDesignTurnRun(ctx, first, run), nil)
					designError(t, s.Close(), nil)
					s, err = Open(path)
					designError(t, err, nil)
				}
				queued, err := s.AcceptDesignTurn(ctx, chat, queueInput("after-end"), at)
				designError(t, err, nil)
				if queued.Delivery != "queued" {
					t.Fatal(queued)
				}
				switch ending {
				case "answer":
					designError(t, s.AnswerDesignTurn(ctx, first, run, "finished", DesignTurnMeta{}, at), nil)
				case "failure":
					designError(t, s.FailDesignTurn(ctx, first, run, "failed", DesignTurnMeta{}), nil)
				case "stop":
					designError(t, s.StopDesignTurn(ctx, chat, first, at), nil)
				}
				// Simulate an older writer leaving its marker unchanged. Current
				// terminal writers close it atomically; admission must still honor
				// old durable answer/error before that run's cleanup ends.
				_, err = s.db.Exec(`UPDATE design_turns SET delivery='running' WHERE id=?`, first)
				designError(t, err, nil)
				var delivery string
				designError(t, s.db.QueryRow(`SELECT delivery FROM design_turns WHERE id=?`, first).Scan(&delivery), nil)
				if delivery != "running" {
					t.Fatal(delivery)
				}
				promoted, err := s.PromoteDesignQueue(ctx, chat, queued.ID, 0, at)
				designError(t, err, nil)
				if promoted.Delivery != "ready" {
					t.Fatal(promoted)
				}
				designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
				pending, err := s.PendingDesignTurns(ctx)
				designError(t, err, nil)
				if len(pending) != 1 || pending[0].ID != queued.ID {
					t.Fatal(pending)
				}
				if promoted.Model != queued.Model || !reflect.DeepEqual(promoted.Attachments, queued.Attachments) {
					t.Fatal(promoted, queued)
				}
			})
		}
	}
}

func TestDesignQueueFirstRace(t *testing.T) {
	for _, different := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "first.sqlite3")
		s, err := Open(path)
		designError(t, err, nil)
		other, err := Open(path)
		designError(t, err, nil)
		start := make(chan struct{})
		type result struct {
			d   DesignDelivery
			err error
		}
		results := make(chan result, 2)
		for i, db := range []*Store{s, other} {
			input := queueInput("first-race")
			if different && i == 1 {
				input.Text = "other intent"
			}
			go func(db *Store, input DesignTurnInput) {
				<-start
				d, err := db.AcceptDesignTurn(context.Background(), 0, input, designAt())
				results <- result{d, err}
			}(db, input)
		}
		close(start)
		a, b := <-results, <-results
		if different {
			if a.err != nil {
				a, b = b, a
			}
			designError(t, a.err, nil)
			designError(t, b.err, ErrDesignRequestChanged)
		} else {
			designError(t, a.err, nil)
			designError(t, b.err, nil)
			if !reflect.DeepEqual(a.d, b.d) {
				t.Fatal(a, b)
			}
		}
		queueCounts(t, s, 1, 1, 1)
		designError(t, other.Close(), nil)
		designError(t, s.Close(), nil)
	}
}

func TestDesignQueueIntent(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	input := queueInput("intent")
	input.RequestedModel = json.RawMessage(`{"context_tokens":9007199254740992}`)
	input.Attachments = append(input.Attachments, DesignAttachment{Name: "second", Mime: "text/plain", Data: []byte("second")})
	_, err := s.AcceptDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	for _, mutate := range []func(*DesignTurnInput){
		func(i *DesignTurnInput) { i.Text += " " },
		func(i *DesignTurnInput) { i.Mode = "steer" },
		func(i *DesignTurnInput) { i.RequestedModel = json.RawMessage(`{"context_tokens":9007199254740993}`) },
		func(i *DesignTurnInput) { i.Attachments = []DesignAttachment{i.Attachments[1], i.Attachments[0]} },
	} {
		changed := input
		mutate(&changed)
		_, err := s.AcceptDesignTurn(ctx, 0, changed, at)
		designError(t, err, ErrDesignRequestChanged)
	}
	queueCounts(t, s, 1, 1, 2)
}

// All locks and ordering are rechecked after the advisory read, under writer authority.
func TestDesignDispatchClaimRecheck(t *testing.T) {
	for _, change := range []string{"priority", "active", "paused", "decision", "registering", "registered", "edit", "cancel"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			chat, d := queuedTurn(t, s, "candidate")
			_, turns := readDesignChat(t, s, chat)
			designError(t, s.AnswerDesignTurn(ctx, turns[0].ID, 0, "done", DesignTurnMeta{}, at), nil)
			pending, err := s.PendingDesignTurns(ctx)
			designError(t, err, nil)
			if len(pending) != 1 || pending[0].ID != d.ID {
				t.Fatal(pending)
			}
			want := ErrDesignQueueChanged
			switch change {
			case "priority":
				_, err = s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "explicit ready"}, at)
			case "active":
				_, err = s.ClaimDesignQueue(ctx, chat, d.ID, 0, fieldRun(t, s, "design", "", true), at)
			case "paused":
				err = s.PauseDesignQueue(ctx, chat)
			case "decision":
				_, err = s.db.Exec(`UPDATE design_turns SET decision='{}' WHERE id=?`, turns[0].ID)
			case "registering":
				_, err = s.db.Exec(`UPDATE design_chats SET registering_revision=1 WHERE id=?`, chat)
				want = ErrDesignRegistering
			case "registered":
				_, err = s.db.Exec(`UPDATE design_chats SET goal_id=? WHERE id=?`, DesignGoal, chat)
				want = ErrDesignChatRegistered
			case "edit":
				_, err = s.EditDesignQueue(ctx, chat, d.ID, 0, DesignTurnInput{Text: "edited"}, at)
			case "cancel":
				_, err = s.CancelDesignQueue(ctx, chat, d.ID, 0, at)
			}
			designError(t, err, nil)
			_, err = s.ClaimDesignQueue(ctx, chat, d.ID, d.EditVersion, fieldRun(t, s, "design", "", true), at)
			designError(t, err, want)
		})
	}
}

func TestDesignDispatchClaimRace(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "dispatch.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	other, err := Open(path)
	designError(t, err, nil)
	defer other.Close()
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "first", at)
	runs := []int64{fieldRun(t, s, "design", "", true), fieldRun(t, s, "design", "", true)}
	start, results := make(chan struct{}), make(chan error, 2)
	for i, db := range []*Store{s, other} {
		go func(db *Store, run int64) {
			<-start
			_, err := db.ClaimDesignQueue(ctx, chat, first, 0, run, at)
			results <- err
		}(db, runs[i])
	}
	close(start)
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	designError(t, a, nil)
	designError(t, b, ErrDesignQueueChanged)
	turns, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if turns[0].PreviousTurnID != nil || turns[0].EditVersion != 1 || turns[0].Delivery != "running" {
		t.Fatal("duplicate claim changed execution root", turns)
	}
}

func TestDesignDispatchPriority(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat := fieldChat(t, s)
	// Insert in the reverse of dispatch order. Explicit source ids distinguish
	// follow-ups from the old-format source transition.
	var ids []int64
	for _, kind := range []string{"review", "", "", "", "answer"} {
		ids = append(ids, fieldTurn(t, s, chat, kind, 0, nil))
	}
	for i, delivery := range []string{"ready", "queued", "ready", "steer", "ready"} {
		_, err := s.db.Exec(`UPDATE design_turns SET delivery=?,source_turn_id=? WHERE id=?`, delivery, ids[0], ids[i])
		designError(t, err, nil)
	}
	for _, id := range []int64{ids[4], ids[3], ids[2], ids[1]} {
		pending, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if pending == nil || pending.ID != id {
			t.Fatal("wrong dispatch priority", pending, id)
		}
		run := fieldRun(t, s, designRunStage(pending.Kind), "", true)
		_, err = s.ClaimDesignQueue(ctx, chat, id, 0, run, at)
		designError(t, err, nil)
		var terminalErr error
		if id == ids[4] {
			terminalErr = ErrDesignSteered // The already accepted steer beats this reply.
		}
		designError(t, s.AnswerDesignTurn(ctx, id, run, "done", DesignTurnMeta{}, at), terminalErr)
		designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
	}
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending != nil {
		t.Fatal("superseded review selected after user input", pending)
	}
}

func TestDesignQueueInvalid(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	for _, input := range []DesignTurnInput{{}, {Text: " \n"}, {Text: "x", Mode: "queue"}, {Text: "x", Mode: "steer"}, {Text: "x", Mode: "unknown", RequestID: "bad"}} {
		if _, err := s.AcceptDesignTurn(ctx, 0, input, at); err == nil {
			t.Fatal(input)
		}
	}
	queueCounts(t, s, 0, 0, 0)
	chat, d := queuedTurn(t, s, "input")
	_, err := s.EditDesignQueue(ctx, chat, d.ID, 1, DesignTurnInput{Text: "stale"}, at)
	designError(t, err, ErrDesignQueueChanged)
	_, err = s.CancelDesignQueue(ctx, chat, d.ID+100, 0, at)
	designError(t, err, sql.ErrNoRows)
	other, _ := newDesignChat(t, s, "other", at)
	_, err = s.CancelDesignQueue(ctx, other, d.ID, 0, at)
	designError(t, err, ErrDesignTurnChatMismatch)
}
