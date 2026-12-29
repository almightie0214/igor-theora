package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Rewind is the row a person left by going back to before one of their words.
type Rewind struct {
	ID    int64  `json:"-"`
	Fresh bool   `json:"-"` // it only has the assistant begin without all of it: the words stay, as in store.Fresh
	Seq   int    `json:"seq"`
	Again bool   `json:"again,omitzero"`    // the word stays, and the assistant answers it again
	Words int    `json:"words"`             // how many of theirs were gone back over
	Files int    `json:"files"`             // how many files were put back
	Undo  int    `json:"undo,omitzero"`     // the copy of what they held
	At    string `json:"undo_at,omitempty"` // when it was made: a number is given again once its copy came back
	Text  string `json:"text"`              // what the assistant hears of it
	Heard bool   `json:"heard,omitzero"`    // it did, so that this cannot be taken back
	Bare  bool   `json:"bare,omitzero"`     // nothing had come of the words
	// Taken is every word that left the conversation or the wait. Todos is the list as it was, and TodosHeard that the
	// assistant knew it.
	Taken      []takenWord `json:"taken"`
	Todos      []Todo      `json:"todos"`
	TodosHeard bool        `json:"todos_heard"`
}

type takenWord struct {
	Seq      int    `json:"seq"`
	Delivery string `json:"delivery"`     // as it was
	Box      bool   `json:"box,omitzero"` // it went into the message box
}

// Rewinding is what a person goes back to, and with which files.
type Rewinding struct {
	Seq         int
	Again       bool // as in Rewind
	Bare        bool // only while nothing has come of the words
	Back        bool // the files are as they were then
	Files, Undo int  // as in Rewind
	At          string
	// Attach copies sent files to the draft and names its images.
	Attach func([]WordFile) error
}

var (
	// ErrMovedOn says that the conversation went on after a person went back.
	ErrMovedOn = lang.Errorf("다음 말을 보낸 뒤에는 취소할 수 없습니다")
	// ErrNotBare says that something had come of the words.
	ErrNotBare = lang.Errorf("이미 답하기 시작했습니다")
)

// A word begins a turn when none is at work and no other word came with it. asking is no sign: a card also waits between turns.
const beginsTurn = `h.role='human' AND h.kind='turn' AND coalesce((SELECT role FROM events e WHERE e.conversation_id=h.conversation_id AND e.sequence<h.sequence
 AND e.role IN ('human','working','idle','error','preparing','done') AND e.kind IN ('turn','status') ORDER BY sequence DESC LIMIT 1),'') NOT IN ('human','working')`

// TurnStarts lists the words that began a turn. A person can go back to these.
func (s *Store) TurnStarts(id string) ([]int, error) {
	return readRows(s.db, "SELECT data->>'seq' FROM events h WHERE conversation_id=? AND "+beginsTurn, func(r *sql.Rows, seq *int) error { return r.Scan(seq) }, id)
}

// LastWord is the number of the person's last word, delivered or not.
func (s *Store) LastWord(id string) (seq int, err error) {
	err = s.db.QueryRow("SELECT coalesce(max(seq),0) FROM human_words WHERE conversation_id=?", id).Scan(&seq)
	return seq, err
}

// Since reads what the conversation did from a word on.
func (s *Store) Since(id string, seq int) ([]Event, error) {
	from, err := startOf(s.db, id, seq)
	if err != nil {
		return nil, err
	}
	return s.events("conversation_id=? AND id>=? ORDER BY id", id, from)
}

func startOf(db queryer, id string, seq int) (int64, error) {
	rows, err := readRows(db, "SELECT id FROM events h WHERE conversation_id=? AND data->>'seq'=? AND "+beginsTurn, func(r *sql.Rows, n *int64) error { return r.Scan(n) }, id, seq)
	if err == nil && len(rows) == 0 {
		err = lang.Errorf("턴을 시작한 말로만 되감을 수 있습니다")
	}
	if err != nil {
		return 0, err
	}
	return rows[0], nil
}

// LastTurn is the word that began the last turn, and whether nothing has come of it.
func (s *Store) LastTurn(id string) (seq int, bare bool, err error) {
	var from sql.NullInt64
	if err := s.db.QueryRow("SELECT max(id) FROM events h WHERE conversation_id=? AND "+beginsTurn, id).Scan(&from); err != nil || !from.Valid {
		return 0, false, err
	}
	err = s.db.QueryRow("SELECT data->>'seq' FROM events WHERE id=?", from.Int64).Scan(&seq)
	if err == nil {
		bare, err = nothingCame(s.db, id, from.Int64)
	}
	return seq, bare, err
}

func nothingCame(db queryer, id string, from int64) (bare bool, err error) {
	rows, err := readRows(db, "SELECT count(*)=0 FROM events WHERE "+goneOver+" AND kind<>'status' AND (role IN ('assistant','ask','rewind','task','tell','compact') OR role='tool' AND data->>'kind'<>'think' OR "+taskNotice+")",
		func(r *sql.Rows, bare *bool) error { return r.Scan(bare) }, id, from)
	return err == nil && rows[0], err
}

// What goes with the word at ?2. An answer stays that ends what the person allowed before it. A Task notice that came with
// the word would start a turn of its own once the answer to it is gone.
const goneOver = `events.conversation_id=?1 AND (events.id>=?2 AND NOT (role='answer' AND EXISTS(SELECT 1 FROM events a WHERE a.conversation_id=?1 AND a.id<?2 AND a.role='answer' AND a.data->>'id'=events.data->>'id'))
 OR events.id<?2 AND ` + taskNotice + ` AND NOT EXISTS(SELECT 1 FROM events a WHERE a.conversation_id=?1 AND a.role='assistant' AND a.kind='turn' AND a.id>events.id AND a.id<?2))`

// Rewind takes a word and what came after it out of the conversation, which waits for the person then.
func (s *Store) Rewind(id string, to Rewinding) (event int64, err error) {
	err = s.write(func(tx *sql.Tx) error {
		from, take, err := firstGone(tx, id, to)
		if err != nil {
			return err
		}
		if err := errors.Join(endLeave(tx, stamp(), "conversation_id=?", id), endRewinding(tx, id)); err != nil {
			return err
		}
		r := Rewind{Seq: to.Seq, Again: to.Again, Files: to.Files, Undo: to.Undo, At: to.At}
		if err := s.describe(tx, id, from, to.Back, &r); err != nil {
			return err
		}
		box, err := take(tx, id, from, &r)
		if err == nil && to.Bare && !r.Bare {
			err = ErrNotBare
		}
		if err != nil {
			return err
		}
		if err := turnTodosBack(tx, id, from, &r); err != nil {
			return err
		}
		if err := conversationEvent(tx, id, "rewind", "turn", "", stamp(), r); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT max(id) FROM events WHERE conversation_id=?", id).Scan(&event); err != nil {
			return err
		}
		if err := setApart(tx, id, from, event); err != nil {
			return err
		}
		if !to.Again {
			words := boxOf(box)
			if err := to.Attach(words.Files); err != nil {
				return err
			}
			if err := fillAgain(tx, id, words); err != nil {
				return err
			}
		}
		return rest(tx, id, "idle", lang.Say("기다림"), nil)
	})
	return event, err
}

// firstGone is where that begins which leaves the conversation, and what becomes of the words in it.
func firstGone(tx *sql.Tx, id string, to Rewinding) (from int64, take func(*sql.Tx, string, int64, *Rewind) ([]HumanWord, error), err error) {
	if from, err = startOf(tx, id, to.Seq); err != nil || !to.Again {
		return from, takeWords, err
	}
	var last int64
	err = tx.QueryRow("SELECT max(id) FROM events h WHERE conversation_id=? AND "+beginsTurn, id).Scan(&last)
	if err == nil && last != from {
		err = lang.Errorf("마지막 답만 다시 받을 수 있습니다")
	}
	return from + 1, sayAgain, err // The word stays.
}

// describe tells whether anything had come of the words, and what the assistant hears.
func (s *Store) describe(tx *sql.Tx, id string, from int64, back bool, r *Rewind) (err error) {
	if r.Bare, err = nothingCame(tx, id, from); err != nil {
		return err
	}
	r.Text = lang.Say("사람이 대화를 여기로 되감았다.")
	if r.Again {
		r.Text = lang.Say("사람이 바로 앞의 말에 답을 다시 받는다. 앞서 한 답은 버렸다.")
	}
	if back {
		r.Text += lang.Say(" 파일은 그때로 되돌렸다.")
	} else {
		r.Text += lang.Say(" 파일은 되돌리지 않았으므로 앞에서 읽은 내용과 다를 수 있다.")
	}
	tasks, err := s.summaries(tx, "WHERE id IN (SELECT data->>'task' FROM events WHERE "+goneOver+" AND role='task' AND kind='turn') ORDER BY created_at,id", id, from)
	if err != nil {
		return err
	}
	r.Text += tellTasks(lang.Say("되감은 부분에서 등록한 Task는 그대로 있다."), tasks)
	notices, err := readRows(tx, "SELECT data->>'text' FROM events WHERE "+goneOver+" AND "+taskNotice+" ORDER BY id", func(r *sql.Rows, t *string) error { return r.Scan(t) }, id, from)
	if len(notices) > 0 {
		r.Text += lang.Say("\n되감은 부분에서 온 Task 통보:\n- %s", strings.Join(notices, "\n- "))
	}
	return err
}

func tellTasks(head string, tasks []TaskSummary) (text string) {
	for _, t := range tasks {
		text += "\n- " + t.ID + " " + t.Title + " (" + t.Display + ")"
	}
	if text != "" {
		text = "\n" + head + text
	}
	return text
}

// takeWords withdraws the words that are gone back over and those that wait, but for those that wait for a time. It gives what the message box gets of them:
// all that the person said in the first of the turns, and what waits.
func takeWords(tx *sql.Tx, id string, from int64, r *Rewind) (box []HumanWord, err error) {
	first, err := readRows(tx, `SELECT data->>'seq' FROM events WHERE conversation_id=?1 AND id>=?2 AND role='human' AND kind='turn'
 AND id<coalesce((SELECT min(id) FROM events h WHERE conversation_id=?1 AND id>?2 AND `+beginsTurn+`),9223372036854775807)`, func(r *sql.Rows, seq *int) error { return r.Scan(seq) }, id, from)
	if err != nil {
		return nil, err
	}
	words, err := readRows(tx, wordColumns+`WHERE conversation_id=?1 AND (delivery IN ('now','later') AND `+untimed+`
 OR seq IN (SELECT data->>'seq' FROM events WHERE conversation_id=?1 AND id>=?2 AND role='human' AND kind='turn')) ORDER BY seq`, readWord, id, from)
	for _, w := range words {
		waits := w.Delivery != "delivered"
		taken := takenWord{w.Seq, w.Delivery, waits || slices.Contains(first, w.Seq)}
		r.Taken = append(r.Taken, taken)
		if !waits {
			r.Words++
		}
		if taken.Box {
			box = append(box, w)
		}
	}
	r.Bare = r.Bare && r.Words == len(first)
	if err == nil {
		err = deliver(tx, id, r.Taken, func(takenWord) string { return "withdrawn" })
	}
	return box, err
}

// sayAgain has what the person added while the turn was at work wait again. The transcript has it after what is answered
// again, so it goes under a new number.
func sayAgain(tx *sql.Tx, id string, from int64, r *Rewind) ([]HumanWord, error) {
	words, err := readRows(tx, wordColumns+"WHERE conversation_id=?1 AND seq IN (SELECT data->>'seq' FROM events WHERE conversation_id=?1 AND id>=?2 AND role='human' AND kind='turn') ORDER BY seq", readWord, id, from)
	if err != nil {
		return nil, err
	}
	for _, w := range words {
		r.Taken, r.Words = append(r.Taken, takenWord{Seq: w.Seq, Delivery: w.Delivery}), r.Words+1
		w.Delivery = "now"
		if _, err := addWord(tx, id, w, stamp()); err != nil {
			return nil, err
		}
	}
	return nil, deliver(tx, id, r.Taken, func(takenWord) string { return "withdrawn" })
}

func deliver(tx *sql.Tx, id string, words []takenWord, as func(takenWord) string) error {
	for _, w := range words {
		if _, err := tx.Exec("UPDATE human_words SET delivery=? WHERE conversation_id=? AND seq=?", as(w), id, w.Seq); err != nil {
			return err
		}
	}
	return nil
}

// turnTodosBack puts back the list as it was when the word came. One that was not written down stays.
func turnTodosBack(tx *sql.Tx, id string, from int64, r *Rewind) error {
	if err := tx.QueryRow("SELECT NOT todos_changed FROM conversations WHERE id=?", id).Scan(&r.TodosHeard); err != nil {
		return err
	}
	var err error
	if r.Todos, err = readTodos(tx, id); err != nil {
		return err
	}
	var role string
	list := []byte("[]")
	err = tx.QueryRow("SELECT role,data FROM events WHERE conversation_id=? AND kind='todo' AND id<? ORDER BY id DESC LIMIT 1", id, from).Scan(&role, &list)
	if err != nil && !errors.Is(err, sql.ErrNoRows) || list == nil {
		return err
	}
	var items []Todo
	if err := json.Unmarshal(list, &items); err != nil {
		return err
	}
	return restoreTodos(tx, id, items, role != "human")
}

func restoreTodos(tx *sql.Tx, id string, items []Todo, heard bool) error {
	if err := putTodos(tx, id, items); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE conversations SET todos_changed=? WHERE id=?", !heard, id)
	return err
}

// setApart moves the rows, with their stars.
func setApart(tx *sql.Tx, id string, from, event int64) error {
	if _, err := tx.Exec(`INSERT INTO rewound(id,rewind,conversation_id,data,sequence,recorded_at,role,kind,summary,starred)
 SELECT id,?3,conversation_id,data,sequence,recorded_at,role,kind,summary,EXISTS(SELECT 1 FROM stars WHERE event_id=events.id) FROM events WHERE id<?3 AND `+goneOver, id, from, event); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM events WHERE id IN (SELECT id FROM rewound WHERE conversation_id=? AND rewind=?)", id, event); err != nil {
		return err
	}
	// The assistant is not to hear of the end of leave that it knows nothing of any more.
	_, err := tx.Exec("UPDATE events SET data=json_remove(data,'$.text') WHERE conversation_id=? AND id>=? AND role='answer'", id, from)
	return err
}

// boxOf makes one draft of words that were sent.
func boxOf(words []HumanWord) Draft {
	var d Draft
	var texts []string
	for _, w := range words {
		if strings.TrimSpace(w.Body) != "" {
			texts = append(texts, w.Body)
		}
		for _, name := range w.Images {
			d.Files = append(d.Files, WordFile{Stored: name})
		}
		d.Files = append(d.Files, w.Files...)
	}
	d.Text = strings.Join(texts, "\n\n")
	return d
}

// fillAgain puts words that were sent into the message box, and aside what it held.
func fillAgain(tx *sql.Tx, id string, words Draft) error {
	now, err := readDrafts(tx, id, 0)
	if err != nil {
		return err
	}
	if _, err := putDraft(tx, id, "stash", 0, now.Input); err != nil {
		return err
	}
	_, err = fillBox(tx, id, words, nil)
	return err
}

// rest records that the conversation is at rest, after an act of the person, who is there and sees it.
func rest(tx *sql.Tx, id, role, summary string, data any) error {
	if err := conversationEvent(tx, id, role, "status", summary, stamp(), data); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM snoozes WHERE conversation_id=?", id); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE conversations SET seen_at=active_at WHERE id=?", id)
	return err
}

func endRewinding(tx *sql.Tx, id string) error {
	_, err := tx.Exec("DELETE FROM events WHERE conversation_id=? AND kind='status' AND role='rewinding'", id)
	return err
}

// Settle has a conversation whose files were put back rest as it did before.
func (s *Store) Settle(id string) error {
	return s.write(func(tx *sql.Tx) error { return settle(tx, id) })
}

func settle(tx *sql.Tx, id string) error {
	if err := endRewinding(tx, id); err != nil {
		return err
	}
	var role, summary string
	var data []byte
	if err := tx.QueryRow("SELECT role,summary,data FROM events WHERE conversation_id=? AND kind='status' ORDER BY id DESC LIMIT 1", id).Scan(&role, &summary, &data); err != nil {
		return err
	}
	var kept any
	if data != nil {
		kept = json.RawMessage(data)
	}
	var failure struct{ Kind string }
	if role == "error" && json.Unmarshal(data, &failure) == nil && failure.Kind == "rewind" {
		role, summary, kept = "idle", lang.Say("기다림"), nil // The files that it left halfway are whole again.
	}
	return rest(tx, id, role, summary, kept)
}

// LastRewind is the row of the last time a person went back, or 0.
func (s *Store) LastRewind(id string) (event int64, err error) {
	err = s.db.QueryRow("SELECT coalesce(max(id),0) FROM events WHERE conversation_id=? AND role='rewind'", id).Scan(&event)
	return event, err
}

// OpenRewind is the last time a person went back, or had the assistant begin anew, when it has not heard of it, or nil.
func (s *Store) OpenRewind(id string) (*Rewind, error) { return openRewind(s.db, id) }

func openRewind(db queryer, id string) (*Rewind, error) {
	rows, err := readRows(db, "SELECT id,role='fresh',data FROM events WHERE conversation_id=? AND role IN ('rewind','fresh') ORDER BY id DESC LIMIT 1", func(r *sql.Rows, w *Rewind) error {
		var data []byte
		if err := r.Scan(&w.ID, &w.Fresh, &data); err != nil {
			return err
		}
		return json.Unmarshal(data, w)
	}, id)
	if err != nil || len(rows) == 0 || rows[0].Heard {
		return nil, err
	}
	return &rows[0], nil
}

// RewindHeard notes that the transcript has the last rewind, which one before it went no further than.
func (s *Store) RewindHeard(id string) error {
	_, err := s.exec("UPDATE events SET data=json_set(data,'$.heard',json('true')) WHERE conversation_id=? AND role IN ('rewind','fresh') AND data->>'heard' IS NULL", id)
	return err
}

// Fresh has the assistant begin without what was said until now, which the screen keeps, and gives the row that says so.
func (s *Store) Fresh(id string) (event int64, err error) {
	err = s.write(func(tx *sql.Tx) error {
		var answered bool
		if err := tx.QueryRow("SELECT coalesce((SELECT role='assistant' FROM events WHERE conversation_id=? AND kind='turn' AND role IN ('assistant','fresh') ORDER BY id DESC LIMIT 1),0)", id).Scan(&answered); err != nil {
			return err
		}
		if !answered {
			return lang.Errorf("비울 맥락이 없습니다")
		}
		r := Rewind{Text: lang.Say("사람이 맥락을 새로 시작했다. 이 대화에서 앞서 오간 말과 한 일은 화면에만 남아 있고 너는 모른다. 파일과 허락한 것은 그대로다.")}
		todos, err := readTodos(tx, id)
		if err != nil {
			return err
		}
		if len(todos) > 0 {
			list, err := json.Marshal(todos)
			if err != nil {
				return err
			}
			r.Text += lang.Say("\n화면의 할 일 목록: %s", list)
		}
		tasks, err := s.summaries(tx, "WHERE origin_conversation=? ORDER BY created_at,id", id)
		if err != nil {
			return err
		}
		tasks = slices.DeleteFunc(tasks, func(t TaskSummary) bool { return t.Ended != nil })
		r.Text += tellTasks(lang.Say("이 대화에서 등록한 Task가 끝나지 않았다."), tasks)
		if err := conversationEvent(tx, id, "fresh", "turn", "", stamp(), r); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT max(id) FROM events WHERE conversation_id=?", id).Scan(&event); err != nil {
			return err
		}
		return settle(tx, id)
	})
	return event, err
}

// UndoRewind restores the conversation and clears only an unedited draft.
func (s *Store) UndoRewind(id string, event int64) (gone Draft, err error) {
	err = s.write(func(tx *sql.Tx) error {
		r, err := openRewind(tx, id)
		if err != nil {
			return err
		}
		if r == nil || r.ID != event {
			return ErrMovedOn
		}
		if _, err := tx.Exec("DELETE FROM events WHERE conversation_id=?1 AND (id=?2 OR id>?2 AND kind='status')", id, event); err != nil {
			return err
		}
		if r.Fresh {
			return settle(tx, id)
		}
		for _, query := range []string{
			"INSERT INTO events(id,conversation_id,data,sequence,recorded_at,role,kind,summary) SELECT id,conversation_id,data,sequence,recorded_at,role,kind,summary FROM rewound WHERE conversation_id=? AND rewind=?",
			"INSERT INTO stars(event_id,conversation_id) SELECT id,conversation_id FROM rewound WHERE conversation_id=? AND rewind=? AND starred",
			"DELETE FROM rewound WHERE conversation_id=? AND rewind=?",
		} {
			if _, err := tx.Exec(query, id, event); err != nil {
				return err
			}
		}
		if err := deliver(tx, id, r.Taken, func(w takenWord) string { return w.Delivery }); err != nil {
			return err
		}
		if err := restoreTodos(tx, id, r.Todos, r.TodosHeard); err != nil {
			return err
		}
		if gone, err = r.unfill(tx, id); err != nil {
			return err
		}
		return settle(tx, id)
	})
	return gone, err
}

func (r *Rewind) unfill(tx *sql.Tx, id string) (Draft, error) {
	var seqs []int
	for _, w := range r.Taken {
		if w.Box {
			seqs = append(seqs, w.Seq)
		}
	}
	words, err := readRows(tx, wordColumns+"WHERE conversation_id=? AND seq IN (SELECT value FROM json_each(?)) ORDER BY seq", readWord, id, jsonText{seqs})
	if err != nil {
		return Draft{}, err
	}
	now, err := readDrafts(tx, id, 0)
	got := boxOf(words)
	if err != nil || now.Input.Text != got.Text || string(now.Input.Comments) != "[]" ||
		!slices.EqualFunc(now.Input.Files, got.Files, func(a, b WordFile) bool { return a.Stored == b.Stored }) {
		return Draft{}, err
	}
	return now.Input, emptyBox(tx, id, 0)
}

// Rewound reads what a person went back over, the last first.
func (s *Store) Rewound(id string, event int64) ([]Event, error) {
	return readRows(s.db, "SELECT id,role,kind,summary,recorded_at,cast(data as blob) FROM rewound WHERE conversation_id=? AND rewind=? AND kind IN ('turn','permission','question','plan') ORDER BY id DESC", func(r *sql.Rows, e *Event) error {
		e.Conversation = id
		return r.Scan(&e.ID, &e.Role, &e.Kind, &e.Summary, &e.RecordedAt, (*[]byte)(&e.Data))
	}, id, event)
}

// TurnsWithoutBackup lists the turns that no backup was made of, also those that were gone back over, and those whose
// backups are with the conversation that this one forked off.
func (s *Store) TurnsWithoutBackup(id string) ([]int, error) {
	const lost = " WHERE conversation_id=?1 AND role='notice' AND kind='turn' AND data->>'lost_turn' IS NOT NULL"
	return readRows(s.db, "SELECT data->>'lost_turn' FROM events"+lost+" UNION SELECT data->>'lost_turn' FROM rewound"+lost+" UNION SELECT value FROM forks,json_each(unsaved) WHERE conversation_id=?1", func(r *sql.Rows, seq *int) error { return r.Scan(seq) }, id)
}
