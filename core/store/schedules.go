package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Schedule is what runs by itself at set times. Each time Body is said in a new conversation (ask), or a new Task begins
// with the specification that it holds as JSON (task).
type Schedule struct {
	ID      int64             `json:"id"`
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Project string            `json:"repo"`
	Body    string            `json:"body"`
	Model   config.ChatTarget `json:"model"`
	Every   Every             `json:"every"`
	Paused  bool              `json:"paused"`
	Since   time.Time         `json:"-"` // from when its turns count
}

// Every is when a schedule runs, by the clock of this PC.
type Every struct {
	Unit    string `json:"unit"`              // day, weekday, week, minutes or once
	Clock   string `json:"clock,omitempty"`   // as 09:00, for day, weekday and week
	Days    []int  `json:"days,omitempty"`    // for week, from Sunday 0
	Minutes int    `json:"minutes,omitempty"` // from one to the next
	At      string `json:"at,omitempty"`      // for once
}

// The shortest is long enough for a turn that reads all of its beginning again. Each divides a day.
var intervals = []int{15, 30, 60, 120, 180, 360, 720}

// Check tells what is wrong with it.
func (e Every) Check() error {
	_, clock := time.Parse(config.DailyClock, e.Clock)
	_, at := time.Parse(time.RFC3339, e.At)
	ok := false
	switch e.Unit {
	case "day", "weekday":
		ok = clock == nil
	case "week":
		ok = clock == nil && len(e.Days) > 0 && !slices.ContainsFunc(e.Days, func(d int) bool { return d < 0 || d > 6 })
	case "minutes":
		ok = slices.Contains(intervals, e.Minutes)
	case "once":
		ok = at == nil
	}
	if !ok {
		return lang.Errorf("예약의 때가 올바르지 않습니다")
	}
	return nil
}

// Next is the first time after one at which it runs, zero for none. The hours of an interval count from midnight.
func (e Every) Next(after time.Time) (next time.Time) {
	if e.Unit == "once" {
		if at, err := time.Parse(time.RFC3339, e.At); err == nil && at.After(after) {
			return at.Local()
		}
		return next
	}
	after = after.Local()
	clock, _ := time.Parse(config.DailyClock, e.Clock)
	for n := 0; !next.After(after) || !e.on(next.Weekday()); n++ {
		if e.Unit == "minutes" {
			next = time.Date(after.Year(), after.Month(), after.Day(), 0, n*e.Minutes, 0, 0, time.Local)
		} else {
			next = time.Date(after.Year(), after.Month(), after.Day()+n, clock.Hour(), clock.Minute(), 0, 0, time.Local)
		}
	}
	return next
}

func (e Every) on(day time.Weekday) bool {
	switch e.Unit {
	case "weekday":
		return day != time.Sunday && day != time.Saturday
	case "week":
		return slices.Contains(e.Days, int(day))
	}
	return true
}

// Run is one turn of a schedule: how it came out, or why it did not run.
type Run struct {
	ID       int64  `json:"id"`
	Schedule int64  `json:"-"`
	At       string `json:"at"` // the time that it was for
	// Result is running, answered, nothing when there was nothing to tell, stopped, skipped, missed or failed, and landed or
	// unchanged for a Task.
	Result     string      `json:"result"`
	Reason     string      `json:"reason,omitempty"`
	Count      int         `json:"count"`          // the turns that were missed in a row
	Item       string      `json:"item,omitempty"` // the conversation or Task that it began
	Blocked    int         `json:"blocked"`        // the calls that nobody was there to allow
	Started    string      `json:"started_at"`
	Ended      string      `json:"ended_at,omitempty"`
	Archived   bool        `json:"archived,omitzero"` // the item is
	Usage      UsageTotals `json:"usage"`
	UsageError string      `json:"usage_error,omitempty"`
	name       string      // of the schedule
}

// Turn is a turn that a schedule begins.
func (s Schedule) Turn(at time.Time) *Run {
	return &Run{Schedule: s.ID, At: Timed(at), Result: "running", Count: 1, name: s.Name}
}

// Scheduled tells of a conversation that a schedule began.
type Scheduled struct {
	Name string `json:"name"`
	// Held is that nobody is there yet: the turn that the schedule began is not over.
	Held bool `json:"held"`
}

const scheduleColumns = "SELECT id,kind,name,repo,body,model,every,paused,since FROM schedules "

func readSchedule(r *sql.Rows, s *Schedule) error {
	var model, every, since []byte
	if err := r.Scan(&s.ID, &s.Kind, &s.Name, &s.Project, &s.Body, &model, &every, &s.Paused, &since); err != nil {
		return err
	}
	err := errors.Join(json.Unmarshal(model, &s.Model), json.Unmarshal(every, &s.Every))
	if err == nil {
		s.Since, err = time.Parse(time.RFC3339, string(since))
	}
	return err
}

// Schedules lists them, the newest first.
func (s *Store) Schedules() ([]Schedule, error) {
	return readRows(s.db, scheduleColumns+"WHERE deleted_at IS NULL ORDER BY id DESC", readSchedule)
}

func (s *Store) Schedule(id int64) (Schedule, error) {
	list, err := readRows(s.db, scheduleColumns+"WHERE deleted_at IS NULL AND id=?", readSchedule, id)
	if err == nil && len(list) == 0 {
		err = lang.Errorf("예약을 찾을 수 없음")
	}
	if err != nil {
		return Schedule{}, err
	}
	return list[0], nil
}

// SaveSchedule makes a schedule, or changes the one of that number. Its turns count from now.
func (s *Store) SaveSchedule(v Schedule) (id int64, err error) {
	name := cmp.Or(HideKeys(v.Name), FirstTitle(v.Body))
	values := []any{v.Kind, name, v.Project, v.Body, jsonText{v.Model}, jsonText{v.Every}, Timed(time.Now())}
	if v.ID != 0 {
		return v.ID, changedOne(s.exec("UPDATE schedules SET kind=?,name=?,repo=?,body=?,model=?,every=?,since=? WHERE id=? AND deleted_at IS NULL", append(values, v.ID)...))
	}
	err = s.write(func(tx *sql.Tx) error {
		return tx.QueryRow("INSERT INTO schedules(kind,name,repo,body,model,every,since) VALUES(?,?,?,?,?,?,?) RETURNING id", values...).Scan(&id)
	})
	return id, err
}

// PauseSchedule stops a schedule or has it go on. What would have run meanwhile was not missed.
func (s *Store) PauseSchedule(id int64, paused bool) error {
	return changedOne(s.exec("UPDATE schedules SET paused=?,since=? WHERE id=? AND deleted_at IS NULL", paused, Timed(time.Now()), id))
}

// DeleteSchedule takes a schedule away, or brings it back while nothing has cleaned it up.
func (s *Store) DeleteSchedule(id int64, back bool) error {
	return changedOne(s.exec("UPDATE schedules SET deleted_at=iif(?,NULL,?),since=? WHERE id=? AND (deleted_at IS NOT NULL)=?", back, stamp(), Timed(time.Now()), id, back))
}

// keptRuns is how many turns a schedule tells of.
const keptRuns = 30

// Runs lists the last turns of a schedule, the latest first.
func (s *Store) Runs(schedule int64) ([]Run, error) {
	return readRows(s.db, `SELECT id,at,result,iif(result='landed',coalesce(`+lastExceptions("r.item")+`,reason),reason),count,coalesce(item,''),blocked,started_at,coalesce(ended_at,''),
 EXISTS(SELECT 1 FROM item_lifetimes i WHERE i.id=r.item AND i.archived_at IS NOT NULL),`+itemTotals("r.item", "conversation_id=r.item OR task_id=r.item")+`
 FROM schedule_runs r WHERE schedule=? ORDER BY id DESC LIMIT ?`, func(r *sql.Rows, v *Run) error {
		return r.Scan(&v.ID, &v.At, &v.Result, &v.Reason, &v.Count, &v.Item, &v.Blocked, &v.Started, &v.Ended, &v.Archived, &v.Usage)
	}, schedule, keptRuns)
}

// OpenTurn is the conversation or Task of a turn that is not over, empty for none. A Task that stopped can still go on.
func (s *Store) OpenTurn(schedule int64) (item string, err error) {
	err = s.db.QueryRow(`SELECT r.item FROM schedule_runs r LEFT JOIN tasks t ON t.id=r.item WHERE r.schedule=?
 AND iif(t.id IS NULL,r.result='running',r.result NOT IN ('landed','unchanged') AND coalesce(t.end_reason,'') NOT IN ('no_progress','discarded','usage_unknown'))
 ORDER BY r.id DESC LIMIT 1`, schedule).Scan(&item)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return item, err
}

// AddScheduledTask registers the Task of a turn and writes the turn down with it.
func (s *Store) AddScheduledTask(r Run, repo, base string, spec any) (id string, err error) {
	err = s.write(func(tx *sql.Tx) error {
		if id, err = addTask(tx, repo, base, spec, "", nil); err != nil {
			return err
		}
		r.Item = id
		return r.write(tx)
	})
	return id, err
}

// AddRun writes down a turn that began nothing, for a reason.
func (s *Store) AddRun(r Run) error {
	return s.write(func(tx *sql.Tx) error { return r.write(tx) })
}

// write has the turns after this one count from now on, so that none runs twice.
func (r Run) write(tx *sql.Tx) error {
	now := stamp()
	ended := &now
	if r.Result == "running" {
		ended = nil
	}
	if _, err := tx.Exec("INSERT INTO schedule_runs(schedule,at,result,reason,count,item,started_at,ended_at) VALUES(?,?,?,?,?,nullif(?,''),?,?)",
		r.Schedule, r.At, r.Result, r.Reason, r.Count, r.Item, now, ended); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE schedules SET since=max(since,?) WHERE id=?", r.At, r.Schedule)
	return err
}

// begin writes the turn down with the conversation that it begins.
func (r Run) begin(tx *sql.Tx, c *Conversation) error {
	r.Item, c.Scheduled = c.ID, &Scheduled{r.name, true}
	if _, err := tx.Exec("INSERT INTO scheduled(conversation_id,name,held) VALUES(?,?,1)", c.ID, r.name); err != nil {
		return err
	}
	return r.write(tx)
}

// EndRun writes down how the turn came out that a schedule began in a conversation, or that its Task did not begin. A
// conversation that failed can still go on, and nobody is there then either.
func (s *Store) EndRun(item, result, reason, answer string) error {
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE scheduled SET held=? WHERE conversation_id=?", result == "failed", item); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE schedule_runs SET result=?2,reason=?3,answer=?4,ended_at=?5,
 blocked=(SELECT count(*) FROM events WHERE conversation_id=?1 AND role='tool' AND data->>'status'='blocked') WHERE item=?1`, item, result, reason, answer, stamp())
		return err
	})
}

// alone is a conversation at the turn of a schedule, in which nobody is there. That hears nothing but the word it began with.
const alone = "EXISTS(SELECT 1 FROM scheduled WHERE conversation_id=?1 AND held)"

// afterAlone has a word of the person that was to go now wait for the end of such a turn.
func afterAlone(tx *sql.Tx, id string, seq int) error {
	_, err := tx.Exec("UPDATE human_words SET delivery='later' WHERE conversation_id=?1 AND seq=?2 AND seq>1 AND delivery='now' AND "+alone, id, seq)
	return err
}

// GoesOnAlone tells a session that begins whether it goes on with the turn of a schedule. It does not once the person spoke,
// however the turn before it ended, and then hears what they said with the word of the schedule.
func (s *Store) GoesOnAlone(id string) (held bool, err error) {
	err = s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE human_words SET delivery='now' WHERE conversation_id=?1 AND seq>1 AND delivery='later' AND "+untimed+" AND "+alone, id); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE scheduled SET held=0 WHERE conversation_id=?1 AND held AND EXISTS(SELECT 1 FROM human_words WHERE conversation_id=?1 AND seq>1 AND delivery='now' AND "+untimed+")", id); err != nil {
			return err
		}
		return tx.QueryRow("SELECT "+alone, id).Scan(&held)
	})
	return held, err
}

// EndLeftRuns ends the turns that were at work when the previous console stopped.
func (s *Store) EndLeftRuns(reason string) error {
	_, err := s.exec("UPDATE schedule_runs SET result='failed',reason=?,ended_at=? WHERE result='running' AND item LIKE 'C-%'", reason, stamp())
	return err
}

// RunBefore is the last answer of the schedule before the one that began this conversation, and the time that it was for.
func (s *Store) RunBefore(conversation string) (at, answer string, err error) {
	err = s.db.QueryRow(`SELECT b.at,b.answer FROM schedule_runs r JOIN schedule_runs b ON b.schedule=r.schedule AND b.id<r.id AND b.answer<>''
 WHERE r.item=? ORDER BY b.id DESC LIMIT 1`, conversation).Scan(&at, &answer)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return at, answer, err
}

// RunArchived marks that the conversation of a turn was put away because there was nothing to tell.
func (s *Store) RunArchived(conversation string) error {
	_, err := s.exec("UPDATE schedule_runs SET archived_at=(SELECT archived_at FROM item_lifetimes WHERE id=item) WHERE item=?", conversation)
	return err
}

// FailedRuns counts the turns that failed after a time.
func (s *Store) FailedRuns(after time.Time) (n int, err error) {
	err = s.db.QueryRow("SELECT count(*) FROM schedule_runs WHERE result='failed' AND ended_at>?", after.UTC().Format(stampLayout)).Scan(&n)
	return n, err
}

// OldRun is a turn that nobody is told of any more. Archived is its conversation when that is still put away.
type OldRun struct {
	ID       int64
	Archived string
}

// deletedAwhile is how long a deleted schedule can come back.
const deletedAwhile = time.Hour

// OldRuns lists the turns beyond those that are kept, and all of the schedules that were deleted a while ago.
func (s *Store) OldRuns() ([]OldRun, error) {
	return readRows(s.db, `SELECT r.id,coalesce((SELECT i.id FROM item_lifetimes i WHERE i.id=r.item AND i.archived_at=r.archived_at),'')
 FROM (SELECT *,row_number() OVER (PARTITION BY schedule ORDER BY id DESC) AS place FROM schedule_runs) r JOIN schedules s ON s.id=r.schedule
 WHERE r.result<>'running' AND (place>? OR s.deleted_at<?) ORDER BY r.id`, func(r *sql.Rows, v *OldRun) error { return r.Scan(&v.ID, &v.Archived) }, keptRuns, awhileAgo())
}

func awhileAgo() string { return time.Now().Add(-deletedAwhile).UTC().Format(stampLayout) }

func (s *Store) DropRun(id int64) error {
	_, err := s.exec("DELETE FROM schedule_runs WHERE id=?", id)
	return err
}

// DropSchedules forgets the schedules that were deleted a while ago and have no turns left.
func (s *Store) DropSchedules() error {
	_, err := s.exec("DELETE FROM schedules WHERE deleted_at<? AND NOT EXISTS(SELECT 1 FROM schedule_runs WHERE schedule=schedules.id)", awhileAgo())
	return err
}
