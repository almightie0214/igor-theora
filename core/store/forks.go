package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Part is what a conversation goes on from: the first part of the transcript of another.
type Part struct {
	Heard []int                     // the words of the person that the model goes by
	Last  int                       // the highest number of a word in it
	At    func(int64) (int64, bool) // where a row begins that began at this offset, if it is in it
}

// Origin is the conversation that another forked off, and the message there to go to.
type Origin struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Event int64  `json:"event"`
	// Carried is a conversation that goes on from all of the other. Compacts is that it still has to be compacted for it.
	Carried  bool `json:"carried,omitzero"`
	Compacts bool `json:"compacts,omitzero"`
}

// Fork is a conversation that forked off an answer of another.
type Fork struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Answer int64  `json:"answer"`
	// Carried takes all of the other over, to be compacted.
	Carried bool `json:"-"`
	// Asked begins a question on the side, which takes over as much as its part has.
	Asked *Asked `json:"-"`
	// Worktree makes room for one of its own. Without it the fork works in the same folder.
	Worktree func(id string) (Worktree, error) `json:"-"`
}

// AnswerOffset is where the transcript has an answer, also one that the person went back over.
func (s *Store) AnswerOffset(id string, answer int64) (offset int64, err error) {
	const row = " WHERE conversation_id=?1 AND id=?2 AND role='assistant' AND kind='turn'"
	err = s.db.QueryRow("SELECT data->>'offset' FROM events"+row+" UNION ALL SELECT data->>'offset' FROM rewound"+row, id, answer).Scan(&offset)
	if errors.Is(err, sql.ErrNoRows) {
		err = lang.Errorf("답에서만 새 대화로 갈라 나갈 수 있습니다")
	}
	return offset, err
}

// LastWordBefore is the last word that the assistant had read at an answer. settled is that it changed nothing after that
// answer until the person said something else.
func (s *Store) LastWordBefore(id string, answer int64) (seq int, settled bool, at time.Time, err error) {
	var told string
	err = s.db.QueryRow(`WITH said AS (SELECT id,role,kind,data FROM events WHERE conversation_id=?1 UNION ALL SELECT id,role,kind,data FROM rewound WHERE conversation_id=?1),
 words AS (SELECT id,data->>'seq' AS seq FROM said WHERE role='human' AND kind='turn')
 SELECT (SELECT max(seq) FROM words WHERE id<?2), NOT EXISTS(SELECT 1 FROM said WHERE role='tool' AND data->>'kind' IN ('edit','shell','mcp') AND id>?2 AND id<ifnull((SELECT min(id) FROM words WHERE id>?2),id+1)),recorded_at
 FROM events WHERE conversation_id=?1 AND id=?2`, id, answer).Scan(&seq, &settled, &told)
	if errors.Is(err, sql.ErrNoRows) {
		err = lang.Errorf("되감은 답이라 그때의 파일을 알 수 없습니다")
	}
	if err == nil {
		at, err = time.Parse(time.RFC3339Nano, told)
	}
	return seq, settled, at, err
}

// LastAnswer is the last message of the assistant that it still goes by.
func (s *Store) LastAnswer(id string) (event int64, err error) {
	err = s.db.QueryRow("SELECT coalesce(max(id),0) FROM events WHERE conversation_id=? AND role='assistant' AND kind='turn'", id).Scan(&event)
	if err == nil && event == 0 {
		err = lang.Errorf("아직 답이 없습니다")
	}
	return event, err
}

// Fork makes a conversation that goes on from another, and waits for the person unless it is made for what they ask. It
// takes over no leave, and nothing that says where the other stands in the lists.
func (s *Store) Fork(from Conversation, f Fork, part Part, prepare func(dir string) error) (id string, err error) {
	err = s.write(func(tx *sql.Tx) error {
		through := f.Answer
		if f.Carried || f.Asked != nil {
			through = math.MaxInt64
		}
		way, err := part.way(tx, from.ID, through, f.Asked != nil)
		if err != nil {
			return err
		}
		title, model := "", from.Model
		if f.Asked != nil {
			f.Answer, title, model = way.answer, FirstTitle(cmp.Or(f.Asked.Text, f.Asked.Word.Body)), f.Asked.Model
		} else if title, err = nextTitle(tx, from.Title); err != nil {
			return err
		}
		at := stamp()
		if id, err = nextItem(tx, "C-", at); err != nil {
			return err
		}
		dir := filepath.Join(filepath.Dir(from.Dir), id)
		if _, err := tx.Exec(`INSERT INTO conversations(id,repo,task_id,title,created_at,active_at,seen_at,mode,model,dir,registered_through)
 VALUES(?,?,nullif(?,''),?,?,?,?,?,?,?,?)`, id, from.Project, from.Task, title, at, at, at, from.Mode, jsonText{model}, dir, way.registered); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO forks(conversation_id,origin_conversation,answer,carried,unsaved) VALUES(?,?,?,?,?)", id, from.ID, f.Answer, f.Carried, jsonText{slices.Compact(way.unsaved)}); err != nil {
			return err
		}
		if err := way.takeOver(tx, from.ID, id, part); err != nil {
			return err
		}
		if err := f.workIn(tx, from.ID, id); err != nil {
			return err
		}
		if err := rest(tx, id, "idle", lang.Say("기다림"), nil); err != nil {
			return err
		}
		if f.Asked != nil {
			if err := f.Asked.begin(tx, id, at); err != nil {
				return err
			}
		}
		return prepare(dir)
	})
	return id, err
}

func (f Fork) workIn(tx *sql.Tx, from, id string) error {
	if f.Worktree == nil {
		_, err := tx.Exec("INSERT INTO worktrees(conversation_id,folder,branch,base,origin,state,line,behind) SELECT ?,folder,branch,base,origin,state,line,behind FROM worktrees WHERE conversation_id=?", id, from)
		return err
	}
	w, err := f.Worktree(id)
	if err != nil {
		return err
	}
	return w.write(tx, id)
}

func (w *way) takeOver(tx *sql.Tx, from, id string, part Part) error {
	if _, err := tx.Exec("INSERT INTO left_out(conversation_id,names) SELECT ?,names FROM left_out WHERE conversation_id=?", id, from); err != nil {
		return err
	}
	if err := copyWords(tx, from, id, part); err != nil {
		return err
	}
	if err := w.write(tx, id); err != nil {
		return err
	}
	return turnTodosBack(tx, id, math.MaxInt64, new(Rewind))
}

// way is what a fork takes over of the rows that the screen shows.
type way struct {
	rows []Event
	// answer is the last one among them.
	answer int64
	// registered is the last word that a Task had been made of by then.
	registered int
	// unsaved are the turns that changed files. Their backups stay with the other conversation.
	unsaved []int
	// The turn being read, by its first word, the last word so far, and the last that a Task was to be made of.
	turn, word, asked int
}

// way reads what the screen showed up to an answer when it was the last, with the end of its turn, as far as a fork shows it
// too. With cut it ends at the first row of which the part has nothing, for the turn goes on.
func (p Part) way(tx *sql.Tx, id string, answer int64, cut bool) (way, error) {
	// Of what the person went back over, the answer's own part and those set apart later were still there.
	const path = `WITH path AS (SELECT id,role,kind,summary,recorded_at,data FROM events WHERE conversation_id=?1
 UNION ALL SELECT id,role,kind,summary,recorded_at,data FROM rewound WHERE conversation_id=?1 AND rewind>=coalesce((SELECT rewind FROM rewound WHERE id=?2),9223372036854775807))
 SELECT id,role,kind,summary,recorded_at,cast(data AS blob) FROM path WHERE id<=coalesce((SELECT id FROM (SELECT id,role FROM path WHERE id>?2 AND kind='turn' ORDER BY id LIMIT 1) WHERE role='done'),?2) ORDER BY id`
	all, err := readRows(tx, path, func(r *sql.Rows, e *Event) error {
		return r.Scan(&e.ID, &e.Role, &e.Kind, &e.Summary, &e.RecordedAt, (*[]byte)(&e.Data))
	}, id, answer)
	if err != nil {
		return way{}, err
	}
	w := way{unsaved: []int{}}
	for _, e := range all {
		if e.taken() {
			there, err := p.move(tx, id, &e)
			if err != nil {
				return w, err
			}
			if !there && cut {
				break
			}
			if !there {
				return w, fmt.Errorf("the first part of %s has nothing of its event %d", id, e.ID)
			}
			w.rows = append(w.rows, e)
			if e.Role == "assistant" {
				w.answer = e.ID
			}
		}
		if e.Data != nil && e.Kind != "todo" {
			if err := w.read(e); err != nil {
				return w, err
			}
		}
	}
	return w, nil
}

// write gives a conversation the rows as its first.
func (w way) write(tx *sql.Tx, id string) error {
	for i, e := range w.rows {
		var data any
		if e.Data != nil {
			data = string(e.Data)
		}
		if _, err := tx.Exec("INSERT INTO events(conversation_id,sequence,role,kind,summary,data,recorded_at) VALUES(?,?,?,?,?,?,?)", id, i+1, e.Role, e.Kind, e.Summary, data, e.RecordedAt); err != nil {
			return err
		}
	}
	return nil
}

func (w *way) read(e Event) error {
	var data struct {
		Seq        int
		Kind, Tool string
		Words      []int `json:"human_words"`
	}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return err
	}
	switch {
	case data.Tool == "task_add" && len(data.Words) > 0:
		w.asked = slices.Max(data.Words)
	case e.Role == "task":
		w.registered = w.asked
	case e.Role == "done":
		w.turn = 0
	case e.Role == "human":
		w.word = data.Seq
		w.turn = cmp.Or(w.turn, w.word) // Another word may come while the turn goes on.
	case e.Role == "tool" && data.Kind == "edit":
		w.unsaved = append(w.unsaved, cmp.Or(w.turn, w.word))
	}
	return nil
}

// taken tells whether a fork has the row too. What another model did with work that was handed to it stays with its record in
// the other conversation. The call that handed it over tells what came of it.
func (e Event) taken() bool {
	if e.Kind != "turn" {
		return e.Kind == "status" || e.Kind == "todo"
	}
	var step struct {
		Kind string
		Work int
	}
	handed := e.Role == "tool" && json.Unmarshal(e.Data, &step) == nil && step.Work != 0 && step.Kind != "delegate"
	return forked[e.Role] != nil && !handed
}

// LastWork is the highest number of work that the rows of a conversation tell of, 0 for none.
func (s *Store) LastWork(id string) (n int, err error) {
	err = s.db.QueryRow(`SELECT coalesce(max(data->>'work'),0) FROM (SELECT data FROM events WHERE conversation_id=?1 AND role='tool'
 UNION ALL SELECT data FROM rewound WHERE conversation_id=?1 AND role='tool')`, id).Scan(&n)
	return n, err
}

// forked are the rows of a turn that a fork shows too, and what in them says where the transcript has something.
var forked = map[string][]string{"human": {}, "assistant": {"offset"}, "tool": {"call", "output"}, "done": {}, "compact": {"offset"}, "switch": {}, "fresh": {}, "chapter": {}}

// move turns the data of a row into what the fork has, if the part goes as far.
func (p Part) move(tx *sql.Tx, id string, e *Event) (there bool, err error) {
	if e.Data == nil || e.Kind != "turn" {
		return true, nil
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return false, err
	}
	for _, name := range forked[e.Role] {
		var offset int64
		if err := json.Unmarshal(data[name], &offset); err != nil {
			return false, err
		}
		if offset == 0 { // A stretch of thinking has no call.
			continue
		}
		at, ok := p.At(offset)
		if !ok {
			return false, nil
		}
		data[name] = json.RawMessage(strconv.FormatInt(at, 10))
	}
	switch e.Role {
	case "human":
		var seq int
		if err := json.Unmarshal(data["seq"], &seq); err != nil || seq > p.Last {
			return false, err
		}
	case "done":
		delete(data, "changed") // The fork has changed nothing yet.
	case "compact":
		// How much the model took in after it is in the usage of the other conversation.
		to, err := inputAfter(tx, id, e.RecordedAt)
		if err != nil {
			return false, err
		}
		if to != nil {
			data["to"] = json.RawMessage(strconv.Itoa(*to))
		}
	}
	e.Data, err = json.Marshal(data)
	return err == nil, err
}

// copyWords keeps the numbers: the transcript names the words by them. What the model does not go by was taken back, or
// came later than what it goes by now.
func copyWords(tx *sql.Tx, from, to string, part Part) error {
	heard := part.Heard
	if heard == nil {
		heard = []int{}
	}
	if _, err := tx.Exec(`INSERT INTO human_words(conversation_id,seq,body,images,files,delivery,recorded_at)
 SELECT ?1,seq,body,images,files,iif(seq IN (SELECT value FROM json_each(?4)),'delivered','withdrawn'),recorded_at FROM human_words WHERE conversation_id=?2 AND seq<=?3`, to, from, part.Last, jsonText{heard}); err != nil {
		return err
	}
	_, err := tx.Exec("INSERT INTO looking(conversation_id,seq,body) SELECT ?1,seq,body FROM looking WHERE conversation_id=?2 AND seq<=?3", to, from, part.Last)
	return err
}

var numberedTitle = regexp.MustCompile(` \(\d+\)$`)

// nextTitle is the title with the first number that no conversation has yet.
func nextTitle(tx *sql.Tx, title string) (string, error) {
	title = numberedTitle.ReplaceAllString(title, "")
	for n := 2; ; n++ {
		next := fmt.Sprintf("%s (%d)", title, n)
		var taken bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM conversation_list WHERE title=?)", next).Scan(&taken); err != nil || !taken {
			return next, err
		}
	}
}

// Related is what a conversation forked off, or nil, and what forked off it. The message to go to in the first is the
// answer, or the row that has it folded.
func (s *Store) Related(id string) (origin *Origin, forks []Fork, err error) {
	origins, err := readRows(s.db, `SELECT o.id,o.title,(WITH RECURSIVE up(id) AS (SELECT f.answer UNION ALL SELECT rewind FROM rewound JOIN up USING(id)) SELECT max(id) FROM up),f.carried,`+compactsFirst+`
 FROM forks f JOIN conversation_list o ON o.id=f.origin_conversation WHERE f.conversation_id=?`, func(r *sql.Rows, o *Origin) error {
		return r.Scan(&o.ID, &o.Title, &o.Event, &o.Carried, &o.Compacts)
	}, id)
	if err != nil {
		return nil, nil, err
	}
	if len(origins) > 0 {
		origin = &origins[0]
	}
	forks, err = readRows(s.db, "SELECT c.id,c.title,f.answer FROM forks f JOIN conversations c ON c.id=f.conversation_id WHERE f.origin_conversation=? AND c.id"+notOnSide+" ORDER BY c.created_at", func(r *sql.Rows, f *Fork) error { return r.Scan(&f.ID, &f.Title, &f.Answer) }, id)
	return origin, forks, err
}

// Its rows from before are of when the other conversation wrote them.
const compactsFirst = `(f.carried AND NOT EXISTS(SELECT 1 FROM events e JOIN conversations c ON c.id=e.conversation_id
 WHERE c.id=f.conversation_id AND e.role IN ('compact','assistant','tool') AND e.recorded_at>=c.created_at))`

// CompactsFirst tells whether a conversation that goes on from all of another has yet to be compacted for it.
func (s *Store) CompactsFirst(id string) (first bool, err error) {
	err = s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM forks f WHERE f.conversation_id=? AND "+compactsFirst+")", id).Scan(&first)
	return first, err
}

// HasConversations tells whether any conversation is of a project folder, archived or not.
func (s *Store) HasConversations(repo string) (used bool, err error) {
	err = s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM conversation_list WHERE repo=? AND id"+notOnSide+")", repo).Scan(&used)
	return used, err
}
