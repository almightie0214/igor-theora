package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type Conversation struct {
	SandboxPending bool `json:"sandbox_pending,omitzero"`
	Archived       bool `json:"archived,omitzero"`
	// Playground marks a conversation started without a project; Project is then its own empty folder.
	Playground bool   `json:"playground,omitzero"`
	OpenedAt   string `json:"opened_at"`
	ID         string `json:"id"`
	// Project is the folder that the person chose, whose rules and memory hold. Folder is where the files are that it works on.
	Project string `json:"project"`
	Folder  string `json:"folder"`
	// Worktree is the one that Folder is, nil for the folder of the project.
	Worktree  *Worktree `json:"worktree,omitempty"`
	Task      string    `json:"task,omitempty"`
	Title     string    `json:"title"`
	CreatedAt string    `json:"created_at"`
	ActiveAt  string    `json:"active_at"`
	SeenAt    string    `json:"seen_at"`
	Mode      string    `json:"mode"`
	// Planning holds it to reading, whatever the mode, which holds again after.
	Planning bool `json:"planning,omitzero"`
	// Side is a question on the side of the conversation it forked off, which only reads.
	Side bool `json:"side,omitzero"`
	// Model is the person's choice. Answered lists the models that answered here in order of their last turn.
	Model    config.ChatTarget `json:"model"`
	Answered []config.Target   `json:"answered,omitempty"`
	Dir      string            `json:"-"`
	Status   string            `json:"status"`
	Error    string            `json:"error,omitempty"`
	// Unread says that the last answer, or the error that ended the conversation, came after the person last looked.
	Unread bool `json:"-"`
	// StatusAt is when the status began. A conversation rests since it last worked, whatever it was asked meanwhile.
	StatusAt string `json:"-"`
	// StatusID and AnswerID are the events that began the status and gave the last reply.
	StatusID, AnswerID int64 `json:"-"`
	// Answer is how the last reply starts. Branch and Changed are as the last turn left them.
	Answer  string   `json:"answer,omitempty"`
	Branch  string   `json:"branch,omitempty"`
	Changed *Changed `json:"changed,omitempty"`
	Pinned  bool     `json:"pinned,omitzero"`
	Label   *Label   `json:"label,omitempty"`
	// Place is where the person put it among the pinned, or among those with its label.
	Place *int `json:"place,omitempty"`
	// Until is when a conversation put off after the event PutOffAt comes back: a time, or answer for its next answer.
	Until    string `json:"-"`
	PutOffAt int64  `json:"-"`
	// Goes is the next time at which something of it goes by itself, and Missed the last that passed without that.
	Goes, Missed string `json:"-"`
	// Resumes is when the turn that stopped goes on by itself, if the person chose so.
	Resumes string `json:"resumes,omitempty"`
	// Scheduled is set for one that a schedule began.
	Scheduled *Scheduled `json:"scheduled,omitempty"`
	// Draft marks words left in the message box.
	Draft bool        `json:"draft,omitzero"`
	Usage UsageTotals `json:"usage"`
	// Elapsed is what its turns took, without the one at work.
	Elapsed int64 `json:"elapsed_ms"`
}

// HumanWord.Delivery is now or later while the word waits for the assistant's next model
// call or the end of its current turn, then delivered or withdrawn.
type HumanWord struct {
	Seq        int        `json:"seq"`
	Body       string     `json:"body"`
	Images     []string   `json:"images"`
	Files      []WordFile `json:"files"`
	Looking    string     `json:"looking,omitempty"` // what was in front of the person: a file and the lines in sight
	Comments   []byte     `json:"-"`                 // those that Body begins with, as they were made
	Delivery   string     `json:"delivery"`
	RecordedAt string     `json:"recorded_at"`
	// At is when it goes, if the person chose a time. Missed: that passed without it.
	At     string `json:"at,omitempty"`
	Missed bool   `json:"missed,omitempty"`
}

// WordFile is a PDF or text attached to a human word: the name the person's file had
// and the name it is stored under in the conversation's files folder.
type WordFile struct {
	Name   string `json:"name"`
	Stored string `json:"stored"`
}

func (w HumanWord) empty() bool {
	return strings.TrimSpace(w.Body) == "" && len(w.Images) == 0 && len(w.Files) == 0
}

// Conversation numbers increase on creation, even if the wall clock changes.
// Of those that are compared only the first counts, with the model that the person had before. Those that a schedule began do not.
const latestConversations = "SELECT c.repo,mode,model FROM conversations c JOIN item_lifetimes USING(id) WHERE archived_at IS NULL AND id" + notOnSide +
	" AND NOT EXISTS(SELECT 1 FROM worktrees WHERE conversation_id=c.id AND compared NOT IN ('',c.id)) AND NOT EXISTS(SELECT 1 FROM scheduled WHERE conversation_id=c.id) ORDER BY length(id) DESC,id DESC"

// ConversationDefaults is what a new conversation begins with: the mode of the last one in a folder that is of its project,
// for what a person lets one project do says nothing of another, and the model of the last one anywhere.
func (s *Store) ConversationDefaults(ofProject func(folder string) bool) (mode string, model *config.ChatTarget, err error) {
	return conversationDefaults(s.db, ofProject)
}

func conversationDefaults(db queryer, ofProject func(folder string) bool) (mode string, model *config.ChatTarget, err error) {
	rows, err := db.Query(latestConversations)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var folder string
		var target []byte
		if err := rows.Scan(&folder, &mode, &target); err != nil {
			return "", nil, err
		}
		if model == nil {
			if err := json.Unmarshal(target, &model); err != nil {
				return "", nil, err
			}
		}
		if ofProject(folder) {
			return mode, model, nil
		}
	}
	return "default", model, rows.Err()
}

// CreateConversations begins a conversation with the same words for each of these. Several are to be compared.
func (s *Store) CreateConversations(begin []Beginning, parentDir string, first HumanWord, prepare func(at int, dir string) error) ([]Conversation, error) {
	if first.empty() {
		return nil, lang.Errorf("첫 말이 비어 있음")
	}
	made := make([]Conversation, len(begin))
	err := s.write(func(tx *sql.Tx) (err error) {
		if err := emptyBox(tx, "", begin[0].Box); err != nil {
			return err
		}
		for i, b := range begin {
			if made[i], err = b.create(tx, parentDir, first); err != nil {
				return err
			}
			if err := prepare(i, made[i].Dir); err != nil {
				return err
			}
			if len(begin) == 1 {
				return nil
			}
			made[i].Worktree.Compared = made[0].ID
			if _, err := tx.Exec("UPDATE worktrees SET compared=? WHERE conversation_id=?", made[0].ID, made[i].ID); err != nil {
				return err
			}
		}
		return nil
	})
	return made, err
}

func (b Beginning) create(tx *sql.Tx, parentDir string, first HumanWord) (Conversation, error) {
	c := Conversation{Task: b.Task, Mode: b.Mode, Planning: b.Planning, Model: b.Model, Status: "preparing", Title: cmp.Or(b.Title, FirstTitle(cmp.Or(b.Words, first.Body)))}
	project, err := filepath.Abs(b.Project)
	if err != nil {
		return c, err
	}
	c.Project = fileio.NormalizedPath(project)
	c.worksIn(nil)
	if b.Mode == "" {
		if c.Mode, _, err = conversationDefaults(tx, b.OfProject); err != nil {
			return c, err
		}
	}
	if b.Task != "" {
		var taskRepo string
		if err := tx.QueryRow("SELECT repo FROM tasks WHERE id=?", b.Task).Scan(&taskRepo); err != nil {
			return c, err
		}
		if taskRepo != c.Project {
			return c, lang.Errorf("Task 프로젝트가 다름")
		}
	}
	c.CreatedAt = stamp()
	if c.ID, err = nextItem(tx, "C-", c.CreatedAt); err != nil {
		return c, err
	}
	c.Dir = filepath.Join(parentDir, c.ID)
	c.ActiveAt, c.SeenAt, c.OpenedAt = c.CreatedAt, c.CreatedAt, c.CreatedAt
	if _, err := tx.Exec(`INSERT INTO conversations(id,repo,task_id,title,created_at,active_at,seen_at,mode,model,dir) VALUES(?,?,nullif(?,''),?,?,?,?,?,?,?)`, c.ID, c.Project, c.Task, c.Title, c.CreatedAt, c.ActiveAt, c.SeenAt, c.Mode, jsonText{c.Model}, c.Dir); err != nil {
		return c, err
	}
	if err := b.keep(tx, &c); err != nil {
		return c, err
	}
	if _, err := addWord(tx, c.ID, first, c.CreatedAt); err != nil {
		return c, err
	}
	if first.At != "" { // It rests until then.
		if err := conversationEvent(tx, c.ID, "idle", "status", "기다림", c.CreatedAt, nil); err != nil {
			return c, err
		}
	}
	if b.Task != "" {
		return c, recordPriorTaskNotices(tx, c.ID, b.Task)
	}
	return c, nil
}

var conversationColumns = `SELECT c.id,c.repo,coalesce(c.task_id,''),c.title,c.created_at,c.active_at,c.seen_at,c.mode,EXISTS(SELECT 1 FROM planning WHERE conversation_id=c.id),EXISTS(SELECT 1 FROM side_questions WHERE conversation_id=c.id),c.model,c.dir,
 coalesce(c.archived_status,s.role,'preparing'),iif(s.role='error',s.summary,''),coalesce(iif(s.role='idle',(SELECT recorded_at FROM events WHERE conversation_id=c.id AND kind='status' AND role='idle'
  AND id>coalesce((SELECT max(id) FROM events WHERE conversation_id=c.id AND kind='status' AND role NOT IN ('idle','asking')),0) ORDER BY id LIMIT 1),s.recorded_at),c.created_at),
 coalesce(s.id,0),coalesce(a.id,0),coalesce(a.summary,''),
 iif(s.role='error',s.recorded_at>c.seen_at,coalesce(a.recorded_at>c.seen_at,0)),
 EXISTS(SELECT 1 FROM pins WHERE conversation_id=c.id),EXISTS(SELECT 1 FROM drafts WHERE conversation_id=c.id AND place='input'),
 ` + itemTotals("c.id", "conversation_id=c.id") + `,
 (SELECT coalesce(sum(data->>'$.ms'),0) FROM events WHERE conversation_id=c.id AND role='done' AND recorded_at>=c.created_at),c.opened_at,c.archived,
 (SELECT json_group_array(json_object('provider',data->>'$.provider','model',data->>'$.model','effort',data->>'$.effort'))
  FROM (SELECT data,max(id) AS last FROM events WHERE conversation_id=c.id AND role='done' AND recorded_at>=c.created_at AND data->>'$.model'<>''
   GROUP BY data->>'$.provider',data->>'$.model' ORDER BY last)),
 coalesce((SELECT data->>'$.branch' FROM events WHERE conversation_id=c.id AND role='done' AND data->>'$.branch' IS NOT NULL ORDER BY id DESC LIMIT 1),''),
 coalesce((SELECT data->'$.changed' FROM events WHERE conversation_id=c.id AND role='done' AND data->'$.changed' IS NOT NULL ORDER BY id DESC LIMIT 1),'null'),
 coalesce((SELECT json_object('id',id,'name',name) FROM labeled JOIN labels ON id=label_id WHERE conversation_id=c.id),'null'),
 (SELECT place FROM orders WHERE conversation_id=c.id),coalesce(z.until,''),coalesce(z.last_event,0),
 coalesce((SELECT min(at) FROM timed WHERE conversation_id=c.id AND NOT missed),''),coalesce((SELECT max(at) FROM timed WHERE conversation_id=c.id AND missed),''),
 coalesce((SELECT at FROM timed WHERE conversation_id=c.id AND seq=0),''),
 coalesce((SELECT json_object('folder',folder,'branch',branch,'base',base,'origin',origin,'state',state,'compared',compared,'line',json(line),'behind',json(iif(behind,'true','false'))) FROM worktrees WHERE conversation_id=c.id),'null'),
 coalesce((SELECT json_object('name',name,'held',json(iif(held,'true','false'))) FROM scheduled WHERE conversation_id=c.id),'null') FROM conversation_list c
 LEFT JOIN snoozes z ON z.conversation_id=c.id
 LEFT JOIN events s ON s.id=(SELECT max(id) FROM events WHERE conversation_id=c.id AND kind='status')
 LEFT JOIN events a ON a.id=(SELECT max(id) FROM events WHERE conversation_id=c.id AND role='assistant' AND kind='turn')`

func readConversations(db queryer, query string, keys ...any) ([]Conversation, error) {
	return readRows(db, conversationColumns+query, func(r *sql.Rows, c *Conversation) error {
		var model, answered, changed, label, worktree, scheduled []byte
		if err := r.Scan(&c.ID, &c.Project, &c.Task, &c.Title, &c.CreatedAt, &c.ActiveAt, &c.SeenAt, &c.Mode, &c.Planning, &c.Side, &model, &c.Dir, &c.Status, &c.Error, &c.StatusAt, &c.StatusID, &c.AnswerID, &c.Answer, &c.Unread, &c.Pinned, &c.Draft, &c.Usage, &c.Elapsed, &c.OpenedAt, &c.Archived, &answered, &c.Branch, &changed, &label, &c.Place, &c.Until, &c.PutOffAt, &c.Goes, &c.Missed, &c.Resumes, &worktree, &scheduled); err != nil {
			return err
		}
		var w *Worktree
		err := errors.Join(json.Unmarshal(model, &c.Model), json.Unmarshal(answered, &c.Answered), json.Unmarshal(changed, &c.Changed), json.Unmarshal(label, &c.Label), json.Unmarshal(worktree, &w), json.Unmarshal(scheduled, &c.Scheduled))
		c.worksIn(w)
		return err
	}, keys...)
}

func (c *Conversation) worksIn(w *Worktree) {
	c.Folder = c.Project
	if c.Worktree = w; w != nil {
		c.Folder = fileio.NormalizedPath(w.Folder)
	}
}

func (s *Store) Conversations() ([]Conversation, error) {
	return readConversations(s.db, " WHERE c.id"+notOnSide+" ORDER BY c.active_at DESC,c.id")
}

// Attended reads the live conversations and Tasks among ids, or all of them without any. A Task brings the conversations
// that commissioned it or are about it, and a conversation its Tasks. Questions on the side are among them, which only the
// panel of their conversation shows.
func (s *Store) Attended(ids []string) ([]Conversation, []TaskSummary, error) {
	conversations, err := readConversations(s.db, ` WHERE NOT c.archived AND (?1='null' OR c.id IN (SELECT value FROM json_each(?1)) OR c.task_id IN (SELECT value FROM json_each(?1))
 OR c.id IN (SELECT origin_conversation FROM tasks WHERE id IN (SELECT value FROM json_each(?1))))`, jsonText{ids})
	if err != nil {
		return nil, nil, err
	}
	if ids != nil {
		for _, c := range conversations {
			ids = append(ids, c.ID)
		}
	}
	tasks, err := s.summaries(s.db, `WHERE NOT archived AND (?1='null' OR id IN (SELECT value FROM json_each(?1)) OR origin_conversation IN (SELECT value FROM json_each(?1))
 OR id IN (SELECT task_id FROM conversations WHERE id IN (SELECT value FROM json_each(?1)))) ORDER BY created_at,id`, jsonText{ids})
	return conversations, tasks, err
}

// ChangedItems lists the conversations and Tasks with new events that can change what they show, and moves the cursor.
func (s *Store) ChangedItems(after int64) ([]string, int64, error) {
	newest, err := s.LastEventID()
	if err != nil || newest == after {
		return nil, after, err
	}
	ids, err := readRows(s.db, `SELECT DISTINCT coalesce(conversation_id,task_id) FROM events WHERE id>? AND id<=?
 AND (conversation_id IS NOT NULL OR kind IN ('task_status','decision','round_start'))`, func(r *sql.Rows, id *string) error { return r.Scan(id) }, after, newest)
	return ids, newest, err
}

// LeftTurn is a conversation that was not at rest when the previous console died, with what it did then.
type LeftTurn struct {
	ID, Dir, Status, At string
	activeAt            string
}

// EndLeftTurns closes turns left behind when the previous console died, with the leave given for them, and says why.
func (s *Store) EndLeftTurns(end func(LeftTurn) (why string, failure any)) error {
	return s.write(func(tx *sql.Tx) error {
		// The end comes right after what the conversation did last, as the turn's does below.
		if err := endLeave(tx, "", "conversation_id IS NOT NULL"); err != nil {
			return err
		}
		turns, err := readRows(tx, `SELECT c.id,c.dir,c.active_at,coalesce(e.role,'preparing') AS status,coalesce(e.recorded_at,'') FROM conversations c
 LEFT JOIN events e ON e.id=(SELECT max(id) FROM events WHERE conversation_id=c.id AND kind='status') WHERE status NOT IN ('idle','error')`,
			func(r *sql.Rows, t *LeftTurn) error { return r.Scan(&t.ID, &t.Dir, &t.activeAt, &t.Status, &t.At) })
		if err != nil {
			return err
		}
		for _, t := range turns {
			why, failure := end(t)
			if err := conversationEvent(tx, t.ID, "error", "status", why, t.activeAt, failure); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Conversation(id string) (Conversation, error) {
	// A detached side question is awaiting cleanup, not available for another turn.
	rows, err := readConversations(s.db, ` WHERE c.id=? AND NOT c.archived AND NOT EXISTS(
 SELECT 1 FROM side_questions JOIN forks USING(conversation_id) WHERE conversation_id=c.id AND origin_conversation IS NULL)`, id)
	if err == nil && len(rows) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		return Conversation{}, err
	}
	return rows[0], nil
}
func (s *Store) SetConversationModel(id string, model config.ChatTarget) error {
	return changedOne(s.exec("UPDATE conversations SET model=? WHERE id=?", jsonText{model}, id))
}

// SendWord adds the words in the message box and empties it.
func (s *Store) SendWord(id string, word HumanWord) (int, error) {
	var seq int
	err := s.write(func(tx *sql.Tx) (err error) {
		seq, err = addWord(tx, id, word, stamp())
		return errors.Join(err, emptyBox(tx, id, 0))
	})
	return seq, err
}

// AddWord adds words that were not in the message box, which keeps what it holds.
func (s *Store) AddWord(id string, word HumanWord) (seq int, err error) {
	err = s.write(func(tx *sql.Tx) (err error) {
		seq, err = addWord(tx, id, word, stamp())
		return err
	})
	return seq, err
}

func addWord(tx *sql.Tx, id string, word HumanWord, at string) (int, error) {
	if word.empty() {
		return 0, lang.Errorf("말이 비어 있음")
	}
	images, files := word.Images, word.Files
	if images == nil {
		images = []string{}
	}
	if files == nil {
		files = []WordFile{}
	}
	// Who speaks to a conversation is back at it.
	if _, err := tx.Exec("DELETE FROM snoozes WHERE conversation_id=?", id); err != nil {
		return 0, err
	}
	var seq int
	err := tx.QueryRow(`INSERT INTO human_words(conversation_id,seq,body,images,files,delivery,recorded_at)
 SELECT ?1,coalesce(max(seq),0)+1,?2,?3,?4,?5,?6 FROM human_words WHERE conversation_id=?1 RETURNING seq`, id, word.Body, jsonText{images}, jsonText{files}, cmp.Or(word.Delivery, "now"), at).Scan(&seq)
	if err == nil {
		err = putBeside(tx, id, seq, word)
	}
	if err == nil && word.At != "" {
		err = setTime(tx, id, seq, word.At)
	}
	return seq, errors.Join(err, afterAlone(tx, id, seq))
}

// putBeside keeps what goes with a word and most words do not have.
func putBeside(tx *sql.Tx, id string, seq int, word HumanWord) error {
	for table, body := range map[string]string{"looking": word.Looking, "word_comments": string(word.Comments)} {
		if body == "" {
			continue
		}
		if _, err := tx.Exec("INSERT INTO "+table+"(conversation_id,seq,body) VALUES(?,?,?)", id, seq, body); err != nil {
			return err
		}
	}
	return nil
}

const wordColumns = `SELECT seq,body,images,files,delivery,recorded_at,
 coalesce((SELECT k.body FROM word_comments k WHERE k.conversation_id=human_words.conversation_id AND k.seq=human_words.seq),''),
 coalesce((SELECT l.body FROM looking l WHERE l.conversation_id=human_words.conversation_id AND l.seq=human_words.seq),''),
 coalesce((SELECT t.at FROM timed t WHERE t.conversation_id=human_words.conversation_id AND t.seq=human_words.seq),''),
 coalesce((SELECT t.missed FROM timed t WHERE t.conversation_id=human_words.conversation_id AND t.seq=human_words.seq),0) FROM human_words `

func readWord(r *sql.Rows, w *HumanWord) error {
	var images, files []byte
	if err := r.Scan(&w.Seq, &w.Body, &images, &files, &w.Delivery, &w.RecordedAt, &w.Comments, &w.Looking, &w.At, &w.Missed); err != nil {
		return err
	}
	return w.readAttachments(images, files)
}

func (w *HumanWord) readAttachments(images, files []byte) error {
	if err := json.Unmarshal(images, &w.Images); err != nil {
		return err
	}
	return json.Unmarshal(files, &w.Files)
}

// TurnWords is what the person has asked for since the word that began their last turn.
func (s *Store) TurnWords(id string, first int) (string, error) {
	words, err := readRows(s.db, `SELECT w.body FROM events e JOIN human_words w ON w.conversation_id=e.conversation_id AND w.seq=e.data->>'seq'
 WHERE e.conversation_id=?1 AND e.role='human' AND e.kind='turn' AND w.body<>''
 AND e.id>=(SELECT max(id) FROM events WHERE conversation_id=?1 AND role='human' AND kind='turn' AND data->>'seq'=?2) ORDER BY e.id`,
		func(r *sql.Rows, w *string) error { return r.Scan(w) }, id, first)
	return strings.Join(words, "\n"), err
}

// ReturnWords puts back taken words missing from delivered, the words the transcript
// holds. Only a process stopped between taking a word and writing it leaves one.
func (s *Store) ReturnWords(id string, delivered []int) error {
	if delivered == nil {
		delivered = []int{}
	}
	return s.write(func(tx *sql.Tx) error {
		returned, err := readRows(tx, "UPDATE human_words SET delivery='now' WHERE conversation_id=? AND delivery='delivered' AND seq NOT IN (SELECT value FROM json_each(?)) RETURNING seq",
			func(r *sql.Rows, n *int) error { return r.Scan(n) }, id, jsonText{delivered})
		if err != nil || len(returned) == 0 {
			return err
		}
		_, err = tx.Exec("DELETE FROM events WHERE conversation_id=? AND role='human' AND data->>'seq' IN (SELECT value FROM json_each(?))", id, jsonText{returned})
		return err
	})
}

func (s *Store) HumanWord(id string, seq int) (HumanWord, error) {
	rows, err := readRows(s.db, wordColumns+"WHERE conversation_id=? AND seq=?", readWord, id, seq)
	if err == nil && len(rows) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		return HumanWord{}, err
	}
	return rows[0], nil
}

// PastWord is something the person sent before, to send again.
type PastWord struct {
	Conversation string `json:"conversation"`
	Title        string `json:"title"`
	Text         string `json:"text"`
	Comments     []byte `json:"-"` // as in HumanWord
}

// PastWords lists what the person sent, the latest first and the same words once. An empty
// conversation or repo takes all of them.
func (s *Store) PastWords(conversation, repo, query string) ([]PastWord, error) {
	return readRows(s.db, `SELECT c.id, c.title, w.body, coalesce(k.body,'') FROM human_words w JOIN conversations c ON c.id=w.conversation_id
 LEFT JOIN word_comments k ON k.conversation_id=w.conversation_id AND k.seq=w.seq
 WHERE trim(w.body)!='' AND c.id`+notOnSide+` AND (?1='' OR c.id=?1) AND (?2='' OR c.repo=?2) AND instr(lower(w.body),lower(?3))
 GROUP BY w.body ORDER BY max(w.recorded_at) DESC, w.seq DESC LIMIT 200`, func(r *sql.Rows, w *PastWord) error {
		return r.Scan(&w.Conversation, &w.Title, &w.Text, &w.Comments)
	}, conversation, repo, query)
}

type HumanWordOutline struct {
	Seq        int    `json:"seq"`
	Body       string `json:"-"`
	Comments   []byte `json:"-"` // as in HumanWord
	Summary    string `json:"summary"`
	Answer     string `json:"answer"` // how the answer to it starts
	RecordedAt string `json:"recorded_at"`
	Starts     bool   `json:"starts,omitzero"` // it began a turn, to which the person can go back
	// Chapters are the things to do that the assistant turned to after it.
	Chapters []Chapter `json:"chapters,omitempty"`
	Images   int       `json:"-"`
	Files    int       `json:"-"`
}

// Chapter is a thing to do that the assistant turned to, as the title of what follows in the chat.
type Chapter struct {
	Event int64  `json:"event"`
	Title string `json:"title"`
}

// ConversationWords lists delivered words independently of event pagination.
func (s *Store) ConversationWords(id string) ([]HumanWordOutline, error) {
	return readRows(s.db, `WITH said AS (SELECT data->>'seq' AS seq, id, lead(id,1,9223372036854775807) OVER (ORDER BY id) AS next,
			`+beginsTurn+` AS starts FROM events h WHERE conversation_id = ?1 AND role = 'human')
		SELECT w.seq, w.body, coalesce(k.body, ''), images, files, recorded_at, coalesce(starts, 0), coalesce((SELECT summary FROM events e WHERE e.conversation_id = ?1
			AND e.role = 'assistant' AND e.kind = 'turn' AND e.id > said.id AND e.id < said.next ORDER BY e.id DESC LIMIT 1), ''),
			(SELECT json_group_array(json_object('event', id, 'title', summary)) FROM (SELECT e.id, summary FROM events e WHERE e.conversation_id = ?1
			AND e.role = 'chapter' AND e.id > said.id AND e.id < said.next ORDER BY e.id))
		FROM human_words w LEFT JOIN said ON said.seq = w.seq LEFT JOIN word_comments k ON k.conversation_id = w.conversation_id AND k.seq = w.seq
		WHERE w.conversation_id = ?1 AND delivery = 'delivered' ORDER BY w.seq`, func(r *sql.Rows, w *HumanWordOutline) error {
		var images, files, chapters []byte
		if err := r.Scan(&w.Seq, &w.Body, &w.Comments, &images, &files, &w.RecordedAt, &w.Starts, &w.Answer, &chapters); err != nil {
			return err
		}
		if err := json.Unmarshal(chapters, &w.Chapters); err != nil {
			return err
		}
		var word HumanWord
		if err := word.readAttachments(images, files); err != nil {
			return err
		}
		w.Images, w.Files = len(word.Images), len(word.Files)
		return nil
	}, id)
}

func conversationEvent(tx *sql.Tx, id, role, kind, summary, at string, data any) error {
	// Consecutive Windows clock readings can coincide. Seeing one event must
	// never acknowledge the next model reply on that same clock tick.
	var last string
	if err := tx.QueryRow("SELECT active_at FROM conversations WHERE id=?", id).Scan(&last); err != nil {
		return err
	}
	if at <= last {
		t, err := time.Parse(stampLayout, last)
		if err != nil {
			return err
		}
		at = t.Add(time.Nanosecond).Format(stampLayout)
	}
	var value any
	if data != nil {
		value = jsonText{data}
	}
	_, err := tx.Exec(`INSERT INTO events(conversation_id,sequence,role,kind,summary,data,recorded_at)
 SELECT ?1,max(coalesce((SELECT max(sequence) FROM events WHERE conversation_id=?1),0),coalesce((SELECT max(sequence) FROM rewound WHERE conversation_id=?1),0))+1,?2,?3,?4,?5,?6`, id, role, kind, Line(summary, 320), value, at)
	if err != nil {
		return err
	}
	if kind == "status" { // It goes on already, or stopped again.
		if _, err := tx.Exec("DELETE FROM timed WHERE conversation_id=? AND seq=0", id); err != nil {
			return err
		}
	}
	return changedOne(tx.Exec("UPDATE conversations SET active_at=? WHERE id=?", at, id))
}
func (s *Store) ConversationEvent(id, role, kind, summary string, data ...any) error {
	var value any
	if len(data) > 0 {
		value = data[0]
	}
	return s.write(func(tx *sql.Tx) error { return conversationEvent(tx, id, role, kind, summary, stamp(), value) })
}

// ConversationFailure reads why the conversation's last session ended in an error.
func (s *Store) ConversationFailure(id string) (data []byte, err error) {
	err = s.db.QueryRow("SELECT coalesce(data,'null') FROM events WHERE conversation_id=? AND kind='status' ORDER BY id DESC LIMIT 1", id).Scan(&data)
	return data, err
}

// LastTurnOrCompaction reads the row the conversation's last turn or compaction left, whichever came later.
func (s *Store) LastTurnOrCompaction(id string) (data []byte, err error) {
	err = s.db.QueryRow("SELECT data FROM events WHERE conversation_id=? AND role IN ('done','compact','fresh') ORDER BY id DESC LIMIT 1", id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

// InputAfter is what the conversation's first model request after at took in, or nil when there was none or it did not say.
func (s *Store) InputAfter(id, at string) (*int, error) { return inputAfter(s.db, id, at) }

func inputAfter(db queryer, id, at string) (*int, error) {
	rows, err := readRows(db, "SELECT input FROM usage WHERE conversation_id=? AND role='assistant' AND recorded_at>? ORDER BY rowid LIMIT 1", func(r *sql.Rows, input **int) error { return r.Scan(input) }, id, at)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func (s *Store) ConversationUsage(id, role string, resp codex.Response) error {
	return s.write(func(tx *sql.Tx) error {
		for _, attempt := range resp.Tried {
			if attempt.Usage == nil {
				continue
			}
			if _, err := insertUsage(tx.Exec, "", id, nil, "", role, 0, attempt.Provider, attempt.Model, attempt.Account, *attempt.Usage); err != nil {
				return err
			}
		}
		if resp.Usage == (codex.Usage{}) && resp.Model == "" {
			return nil
		}
		_, err := insertUsage(tx.Exec, "", id, nil, "", role, 0, resp.Provider, resp.Model, resp.Account, resp.Usage)
		return err
	})
}
