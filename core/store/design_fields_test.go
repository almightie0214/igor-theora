package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func oldDesignFields(t *testing.T, path string) *Store {
	definition := schema
	for _, name := range []string{"delivery", "request_id", "request_hash", "accepts_choices", "edit_version", "previous_turn_id", "source_turn_id", "decision", "last_design_turn_id", "queue_paused", "registering_turn_id"} {
		var lines []string
		for _, line := range strings.Split(definition, "\n") {
			if !strings.HasPrefix(line, "  "+name+" ") {
				lines = append(lines, line)
			}
		}
		definition = strings.Join(lines, "\n")
	}
	return runsStoreWithDefinition(t, path, "native", definition)
}

func fieldChat(t *testing.T, s *Store) int64 {
	res, err := s.db.Exec(`INSERT INTO design_chats(title,created_at,updated_at) VALUES('chat',?,?)`, timestamp(designAt()), timestamp(designAt()))
	designError(t, err, nil)
	id, err := res.LastInsertId()
	designError(t, err, nil)
	return id
}

func fieldTurn(t *testing.T, s *Store, chat int64, kind string, run int64, answer any) int64 {
	var runID any
	if run != 0 {
		runID = run
	}
	res, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,answer) VALUES(?,?,'original message',?,?,?)`, chat, kind, timestamp(designAt()), runID, answer)
	designError(t, err, nil)
	id, err := res.LastInsertId()
	designError(t, err, nil)
	return id
}

func fieldRun(t *testing.T, s *Store, stage, result string, open bool) int64 {
	ctx, at := context.Background(), designAt()
	designError(t, addDesignTask(s.db), nil)
	id, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: stage, StartedAt: at})
	designError(t, err, nil)
	if !open {
		designError(t, s.FinishRun(ctx, id, "succeeded", "", result, Usage{}, at), nil)
	}
	return id
}

const fieldProposal = `{"draft_action":{"action":"register","goal":"g","revision":1}}`
const fieldReview = `{"goal":"g","revision":1,"review":{"verdict":"changes_requested","findings":[]}}`

func TestDesignDeliveryFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fields.sqlite3")
	old := oldDesignFields(t, path)
	ctx, at := context.Background(), designAt()
	// Seed the pre-column writer format directly: current admission requires the
	// delivery columns, which this migration fixture deliberately does not have.
	chat := fieldChat(t, old)
	first := fieldTurn(t, old, chat, "", 0, nil)
	_, err := old.db.Exec(`UPDATE design_chats SET title='original input' WHERE id=?`, chat)
	designError(t, err, nil)
	_, err = old.db.Exec(`UPDATE design_turns SET text='original input',model='model snapshot' WHERE id=?`, first)
	designError(t, err, nil)
	_, err = old.db.Exec(`INSERT INTO design_attachments(turn_id,name,mime,size,data) VALUES(?,'note.txt','text/plain',14,?)`, first, []byte("original bytes"))
	designError(t, err, nil)
	run := fieldRun(t, old, "design", fieldProposal, false)
	_, err = old.db.Exec(`UPDATE design_turns SET run_id=?,answer='original answer',answered_at=?,answered_model='p/m',context_used=12,context_window=100 WHERE id=?`, run, timestamp(at), first)
	designError(t, err, nil)
	unstarted := fieldTurn(t, old, chat, "", 0, nil)
	review := fieldTurn(t, old, chat, "review", fieldRun(t, old, "design_review", fieldReview, false), "review answer")
	active := fieldTurn(t, old, chat, "revise", fieldRun(t, old, "design", "", true), nil)
	failed := fieldTurn(t, old, fieldChat(t, old), "", 0, nil)
	_, err = old.db.Exec(`UPDATE design_turns SET error='original failure' WHERE id=?`, failed)
	designError(t, err, nil)
	// Supply only the new reader's empty choice fields while taking the old
	// snapshot; drop them again before migration so Open must still add them.
	for _, definition := range []string{"decision TEXT", "accepts_choices INTEGER NOT NULL DEFAULT 0", "source_turn_id INTEGER"} {
		_, err = old.db.Exec(`ALTER TABLE design_turns ADD COLUMN ` + definition)
		designError(t, err, nil)
	}
	// Snapshot using the old pending expression before delivery exists.
	columns := strings.Replace(designChatColumns, " AND t.delivery NOT IN ('cancelled','done','steered')", "", 1)
	before, err := scanDesignChat(old.db.QueryRow(`SELECT `+columns+` FROM design_chats c LEFT JOIN goals g ON g.id=c.goal_id WHERE c.id=?`, chat))
	designError(t, err, nil)
	beforeTurns, err := designTurns(ctx, old.db, `t.chat_id=? ORDER BY t.id`, chat)
	designError(t, err, nil)
	attachments, err := old.DesignAttachments(ctx, chat)
	designError(t, err, nil)
	for _, name := range []string{"decision", "accepts_choices", "source_turn_id"} {
		_, err = old.db.Exec(`ALTER TABLE design_turns DROP COLUMN ` + name)
		designError(t, err, nil)
	}
	designError(t, old.Close(), nil)

	// Independent connections must both finish initialization, not merely see
	// columns added by an opener whose backfill has not committed yet.
	type opened struct {
		s   *Store
		err error
	}
	results := make(chan opened, 2)
	for i := 0; i < 2; i++ {
		go func() { s, err := Open(path); results <- opened{s, err} }()
	}
	for i := 0; i < 2; i++ {
		got := <-results
		designError(t, got.err, nil)
		assertDeliveryFields(t, got.s, chat, first, unstarted, review, active, failed)
		after, afterTurns := readDesignChat(t, got.s, chat)
		data, err := got.s.DesignAttachments(ctx, chat)
		designError(t, err, nil)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeTurns, afterTurns) || !reflect.DeepEqual(attachments, data) {
			t.Fatal("migration changed original chat, answer, metadata or attachments")
		}
		designError(t, got.s.Close(), nil)
	}
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	assertDeliveryFields(t, s, chat, first, unstarted, review, active, failed)
	assertDesignIndexes(t, s, first, failed)
	// A pre-upgrade child may finish after the first new Open. Reopening must
	// supplement its terminal state rather than leave the old running marker.
	_, err = s.db.Exec(`UPDATE design_turns SET answer='late old answer' WHERE id=?`, active)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	var delivery string
	designError(t, s.db.QueryRow(`SELECT delivery FROM design_turns WHERE id=?`, active).Scan(&delivery), nil)
	if delivery != "done" {
		t.Fatal("old child completion was not backfilled", delivery)
	}
}

func assertDeliveryFields(t *testing.T, s *Store, chat, first, unstarted, review, active, failed int64) {
	for _, row := range []struct {
		id       int64
		delivery string
		previous int64
	}{
		{first, "done", 0}, {unstarted, "ready", 0}, {review, "done", first}, {active, "running", first}, {failed, "done", 0},
	} {
		var delivery, request, hash string
		var choices bool
		var version, previous int64
		var decision sql.NullString
		err := s.db.QueryRow(`SELECT delivery,request_id,request_hash,accepts_choices,edit_version,COALESCE(previous_turn_id,0),decision FROM design_turns WHERE id=?`, row.id).Scan(&delivery, &request, &hash, &choices, &version, &previous, &decision)
		designError(t, err, nil)
		if delivery != row.delivery || previous != row.previous || request != "" || hash != "" || choices || version != 0 || decision.Valid {
			t.Fatalf("turn %d: delivery=%s previous=%d request=%s hash=%s choices=%t version=%d decision=%v", row.id, delivery, previous, request, hash, choices, version, decision)
		}
	}
	var last int64
	var paused bool
	var registering sql.NullInt64
	designError(t, s.db.QueryRow(`SELECT last_design_turn_id,queue_paused,registering_turn_id FROM design_chats WHERE id=?`, chat).Scan(&last, &paused, &registering), nil)
	if last != active || paused || registering.Valid {
		t.Fatal(last, paused, registering)
	}
}

func assertDesignIndexes(t *testing.T, s *Store, first, other int64) {
	_, err := s.db.Exec(`UPDATE design_turns SET request_id='global-request',request_hash='original' WHERE id=?`, first)
	designError(t, err, nil)
	if _, err := s.db.Exec(`UPDATE design_turns SET request_id='global-request' WHERE id=?`, other); err == nil {
		t.Fatal("request id was not globally unique across chats")
	}
	chat := fieldChat(t, s)
	a := fieldTurn(t, s, chat, "answer", 0, nil)
	b := fieldTurn(t, s, chat, "answer", 0, nil)
	_, err = s.db.Exec(`UPDATE design_turns SET source_turn_id=? WHERE id=?`, first, a)
	designError(t, err, nil)
	if _, err := s.db.Exec(`UPDATE design_turns SET source_turn_id=? WHERE id=?`, first, b); err == nil {
		t.Fatal("question source accepted two answers")
	}
	_, err = s.db.Exec(`UPDATE design_turns SET kind='review',source_turn_id=? WHERE id=?`, first, b)
	designError(t, err, nil)
}

func TestDesignSourceBackfill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sources.sqlite3")
	old := oldDesignFields(t, path)
	chat := fieldChat(t, old)
	parent := fieldTurn(t, old, chat, "", fieldRun(t, old, "design", fieldProposal, false), "register proposal")
	fieldTurn(t, old, fieldChat(t, old), "", 0, "another chat intervened")
	review := fieldTurn(t, old, chat, "review", 0, nil)
	other := fieldChat(t, old)
	prior := fieldTurn(t, old, other, "review", fieldRun(t, old, "design_review", fieldReview, false), "findings")
	revise := fieldTurn(t, old, other, "revise", 0, nil)
	unknown := fieldTurn(t, old, fieldChat(t, old), "review", 0, nil)
	designError(t, old.Close(), nil)
	s, err := Open(path)
	designError(t, err, nil)
	assertSource(t, s, review, parent, false, "")
	assertSource(t, s, revise, prior, false, "")
	assertSource(t, s, unknown, 0, false, designSourceUnknown)
	assertSourceFailures(t, s)

	// An old process can append old-format rows after the new process opened.
	midChat := fieldChat(t, s)
	midParent := fieldTurn(t, s, midChat, "", fieldRun(t, s, "design", fieldProposal, false), "proposal")
	mid := fieldTurn(t, s, midChat, "review", 0, nil)
	_, err = s.PendingDesignTurns(context.Background())
	designError(t, err, nil)
	assertSource(t, s, mid, midParent, false, "")
	// Writer transactions also finish the old-format transition.
	midRevise := fieldTurn(t, s, fieldChat(t, s), "review", fieldRun(t, s, "design_review", fieldReview, false), "findings")
	var midReviseChat int64
	designError(t, s.db.QueryRow(`SELECT chat_id FROM design_turns WHERE id=?`, midRevise).Scan(&midReviseChat), nil)
	child := fieldTurn(t, s, midReviseChat, "revise", 0, nil)
	_, input, err := s.AddDesignTurn(context.Background(), 0, DesignTurnInput{Text: "normal input"}, designAt())
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(context.Background(), input, 0, "normal answer", DesignTurnMeta{}, designAt()), nil)
	assertSource(t, s, child, midRevise, false, "")
	_, err = s.db.Exec(`UPDATE design_turns SET kind='review',accepts_choices=1 WHERE id=?`, parent)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	assertSource(t, s, review, parent, false, "")
}

func assertSource(t *testing.T, s *Store, id, want int64, choices bool, failure string) {
	var source int64
	var capability bool
	var line, text string
	designError(t, s.db.QueryRow(`SELECT COALESCE(source_turn_id,0),accepts_choices,error,text FROM design_turns WHERE id=?`, id).Scan(&source, &capability, &line, &text), nil)
	if source != want || capability != choices || line != failure || text != "original message" {
		t.Fatal(id, source, capability, line, text)
	}
}

func assertSourceFailures(t *testing.T, s *Store) {
	ctx := context.Background()
	unknownChat := fieldChat(t, s)
	unknown := fieldTurn(t, s, unknownChat, "review", 0, nil)
	if err := s.FinishDesignReviewRegistration(ctx, unknownChat, unknown, 0, "g", "registered", DesignTurnMeta{}, designAt()); err == nil {
		t.Fatal("registered an old follow-up with unknown source")
	}
	var blocked []int64
	for _, tc := range []struct{ kind, parent, stage, result string }{
		{"review", "review", "design", fieldProposal},
		{"review", "", "design", `{}`},
		{"review", "", "design", `{"draft_action":{"action":"delete","goal":"g","revision":1}}`},
		{"revise", "", "design_review", fieldReview},
		{"revise", "review", "design_review", `{"revision":1,"goal":"g","review":{"verdict":"pass"}}`},
		{"revise", "review", "design", fieldReview},
	} {
		chat := fieldChat(t, s)
		fieldTurn(t, s, chat, tc.parent, fieldRun(t, s, tc.stage, tc.result, false), "answer")
		blocked = append(blocked, fieldTurn(t, s, chat, tc.kind, 0, nil))
	}
	pending, err := s.PendingDesignTurns(context.Background())
	designError(t, err, nil)
	for _, id := range blocked {
		assertSource(t, s, id, 0, false, designSourceUnknown)
		for _, turn := range pending {
			if turn.ID == id {
				t.Fatal("unknown source was executable", id)
			}
		}
	}
}

func TestDesignReviewSourceTransition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transition.sqlite3")
	s, err := Open(path) // delivery-schema has already initialized this DB.
	designError(t, err, nil)
	chat := fieldChat(t, s)
	parent := fieldTurn(t, s, chat, "", fieldRun(t, s, "design", fieldProposal, false), "proposal")
	_, err = s.db.Exec(`UPDATE design_turns SET accepts_choices=1 WHERE id=?`, parent)
	designError(t, err, nil)
	// An old writer appends after initialization, before source-only consumption.
	review := fieldTurn(t, s, chat, "review", 0, nil)
	other := fieldChat(t, s)
	prior := fieldTurn(t, s, other, "review", fieldRun(t, s, "design_review", fieldReview, false), "findings")
	revise := fieldTurn(t, s, other, "revise", 0, nil)
	unknown := fieldTurn(t, s, fieldChat(t, s), "review", 0, nil)
	_, err = s.DesignDeliveries(context.Background(), chat)
	designError(t, err, nil)
	assertSource(t, s, review, parent, true, "")
	assertSource(t, s, revise, prior, false, "")
	assertSource(t, s, unknown, 0, false, designSourceUnknown)
	// Changing adjacency after the one-time fill cannot change the source.
	fieldTurn(t, s, chat, "", 0, "unrelated")
	designError(t, s.Close(), nil)
	opened := make(chan *Store, 2)
	failures := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			next, err := Open(path)
			opened <- next
			failures <- err
		}()
	}
	for i := 0; i < 2; i++ {
		s = <-opened
		designError(t, <-failures, nil)
		assertSource(t, s, review, parent, true, "")
		assertSource(t, s, revise, prior, false, "")
		designError(t, s.Close(), nil)
	}
}

func TestDesignOldClientFields(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "old client input"}, at)
	designError(t, err, nil)
	var capability bool
	var request, hash string
	designError(t, s.db.QueryRow(`SELECT accepts_choices,request_id,request_hash FROM design_turns WHERE id=?`, turn).Scan(&capability, &request, &hash), nil)
	if capability || request != "" || hash != "" {
		t.Fatal(capability, request, hash)
	}
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending == nil || pending.ID != turn {
		t.Fatal(pending)
	}
	designError(t, s.AnswerDesignTurnThen(ctx, turn, 0, "answer", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}), nil)
	_, turns := readDesignChat(t, s, chat)
	var source int64
	designError(t, s.db.QueryRow(`SELECT source_turn_id,accepts_choices FROM design_turns WHERE id=?`, turns[1].ID).Scan(&source, &capability), nil)
	if source != turn || capability {
		t.Fatal(source, capability)
	}
	// Internal follow-ups snapshot the direct parent's capability, not global
	// configuration or a neighbouring input. The public old input remains false.
	_, err = s.db.Exec(`UPDATE design_turns SET accepts_choices=1 WHERE id=?`, turns[1].ID)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurnThen(ctx, turns[1].ID, 0, "findings", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "revise", Text: "revise"}), nil)
	_, turns = readDesignChat(t, s, chat)
	designError(t, s.db.QueryRow(`SELECT source_turn_id,accepts_choices FROM design_turns WHERE id=?`, turns[2].ID).Scan(&source, &capability), nil)
	if source != turns[1].ID || !capability {
		t.Fatal(source, capability)
	}
	designError(t, s.AnswerDesignTurn(ctx, turns[2].ID, 0, "revised answer", DesignTurnMeta{}, at), nil)
	_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next normal input"}, at)
	designError(t, err, nil)
}

func TestDesignDeliveryProgress(t *testing.T) {
	for _, mode := range []string{"linked", "answer", "failure"} {
		t.Run(mode, func(t *testing.T) {
			ctx, at := context.Background(), designAt()
			path := filepath.Join(t.TempDir(), "progress.sqlite3")
			old := oldDesignFields(t, path)
			chat := fieldChat(t, old)
			first := fieldTurn(t, old, chat, "", fieldRun(t, old, "design", "", false), "first answer")
			designError(t, old.Close(), nil)
			s, err := Open(path)
			designError(t, err, nil)
			defer s.Close()
			assertDesignLast(t, s, chat, first)
			_, next, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next input"}, at)
			designError(t, err, nil)
			run := fieldRun(t, s, "design", "", true)
			if mode == "linked" {
				designError(t, s.SetDesignTurnRun(ctx, next, run), nil)
			}
			if mode == "failure" {
				designError(t, s.FailDesignTurn(ctx, next, run, "failed", DesignTurnMeta{}), nil)
			} else {
				designError(t, s.AnswerDesignTurnThen(ctx, next, run, "next answer", DesignTurnMeta{}, at, nil), nil)
			}
			designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
			designError(t, s.Close(), nil)
			s, err = Open(path)
			designError(t, err, nil)
			defer s.Close()
			assertDesignLast(t, s, chat, next)
			var previous int64
			designError(t, s.db.QueryRow(`SELECT previous_turn_id FROM design_turns WHERE id=?`, next).Scan(&previous), nil)
			if previous != first {
				t.Fatal("wrong execution predecessor", previous, first)
			}
		})
	}
}

func TestDesignDeliveryOrder(t *testing.T) {
	ctx, at := context.Background(), designAt()
	path := filepath.Join(t.TempDir(), "order.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	chat := fieldChat(t, s)
	lower := fieldTurn(t, s, chat, "", 0, nil)
	higher := fieldTurn(t, s, chat, "", 0, nil)
	_, err = s.db.Exec(`UPDATE design_turns SET source_turn_id=? WHERE id=?`, lower, higher)
	designError(t, err, nil)
	highRun := fieldRun(t, s, "design", "", true)
	lowRun := fieldRun(t, s, "design", "", true)
	// Claim order differs from input-id order. Completion order differs again.
	designError(t, s.SetDesignTurnRun(ctx, higher, highRun), nil)
	designError(t, s.SetDesignTurnRun(ctx, higher, highRun), nil)
	assertDesignLast(t, s, chat, higher)
	designError(t, s.SetDesignTurnRun(ctx, lower, lowRun), nil)
	designError(t, s.AnswerDesignTurn(ctx, lower, lowRun, "lower answer", DesignTurnMeta{}, at), nil)
	designError(t, s.AnswerDesignTurn(ctx, higher, highRun, "higher answer", DesignTurnMeta{}, at), nil)
	assertDesignLast(t, s, chat, lower)
	designError(t, s.SetDesignTurnRun(ctx, higher, highRun), ErrDesignTurnNotPending)
	// Neither a run-less confirmation nor a review changes the designer tail.
	confirmation := fieldTurn(t, s, chat, "", 0, nil)
	designError(t, s.AnswerDesignTurn(ctx, confirmation, 0, "confirmation", DesignTurnMeta{}, at), nil)
	review := fieldTurn(t, s, chat, "review", 0, nil)
	_, err = s.db.Exec(`UPDATE design_turns SET source_turn_id=? WHERE id=?`, lower, review)
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(ctx, review, fieldRun(t, s, "design_review", "", true)), nil)
	designError(t, s.Close(), nil)
	for i := 0; i < 2; i++ {
		s, err = Open(path)
		designError(t, err, nil)
		defer s.Close()
		assertDesignLast(t, s, chat, lower)
		var firstPrevious sql.NullInt64
		var previous, source int64
		designError(t, s.db.QueryRow(`SELECT previous_turn_id,source_turn_id FROM design_turns WHERE id=?`, higher).Scan(&firstPrevious, &source), nil)
		designError(t, s.db.QueryRow(`SELECT previous_turn_id FROM design_turns WHERE id=?`, lower).Scan(&previous), nil)
		if firstPrevious.Valid || previous != higher || source != lower {
			t.Fatal("execution order or source changed", firstPrevious, previous, source)
		}
		designError(t, s.Close(), nil)
	}
}

func TestDesignDeliveryWriteFailure(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat := fieldChat(t, s)
	first := fieldTurn(t, s, chat, "", 0, nil)
	run := fieldRun(t, s, "design", "", true)
	_, err := s.db.Exec(`CREATE TRIGGER reject_design_next BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'next rejected'); END`)
	designError(t, err, nil)
	if err = s.AnswerDesignTurnThen(ctx, first, run, "answer", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}); err == nil {
		t.Fatal("expected next insert failure")
	}
	var last, previous, linked sql.NullInt64
	var answer sql.NullString
	designError(t, s.db.QueryRow(`SELECT last_design_turn_id FROM design_chats WHERE id=?`, chat).Scan(&last), nil)
	designError(t, s.db.QueryRow(`SELECT previous_turn_id,run_id,answer FROM design_turns WHERE id=?`, first).Scan(&previous, &linked, &answer), nil)
	if last.Valid || previous.Valid || linked.Valid || answer.Valid {
		t.Fatal("failed answer committed execution state", last, previous, linked, answer)
	}
}

func assertDesignLast(t *testing.T, s *Store, chat, want int64) {
	var last int64
	designError(t, s.db.QueryRow(`SELECT last_design_turn_id FROM design_chats WHERE id=?`, chat).Scan(&last), nil)
	if last != want {
		t.Fatal("wrong last designer turn", last, want)
	}
}
