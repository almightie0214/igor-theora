package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

type Metrics struct {
	Since  time.Time         `json:"since"`
	Until  time.Time         `json:"until"`
	Values map[string]Metric `json:"values"`
}

type Metric struct {
	Value float64 `json:"value"`
	Runs  []int64 `json:"runs"`
}

type retroTask struct {
	key     string
	seq     int64
	done    bool
	merged  string
	created time.Time
	touches []string
	deps    []string
	runs    []Run
	notes   []retroNote
}

type retroNote struct {
	id    int64
	at    time.Time
	human bool
}

type retroResult struct {
	Action   string `json:"action"`
	Output   string `json:"output"`
	Findings []struct {
		Reraises int    `json:"reraises"`
		Severity string `json:"severity"`
	} `json:"findings"`
	Missed []struct {
		Task      string `json:"task"`
		ReviewRun int64  `json:"review_run"`
	} `json:"missed"`
	Prior []struct {
		Finding  int  `json:"finding"`
		Resolved bool `json:"resolved"`
	} `json:"prior"`
}

type retroGoal struct {
	id, defect string
	created    time.Time
}

type retroHistory struct {
	goals   []retroGoal
	tasks   map[string]*retroTask
	runs    []Run
	results map[int64]retroResult
	parents map[int64]bool
	usage   map[int64]Usage
}

func (s *Store) RetroMetrics(ctx context.Context, since, until time.Time, shared []string) (metrics Metrics, err error) {
	metrics = Metrics{Since: since, Until: until, Values: make(map[string]Metric)}
	if !since.Before(until) {
		return metrics, fmt.Errorf("retro metrics: since must precede until")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return metrics, fmt.Errorf("begin retro metrics: %w", err)
	}
	defer rollback(tx, &err)
	h := retroHistory{tasks: make(map[string]*retroTask), results: make(map[int64]retroResult), parents: make(map[int64]bool)}
	if err = h.readTasks(ctx, tx); err != nil {
		return metrics, err
	}
	if err = h.readGoals(ctx, tx); err != nil {
		return metrics, err
	}
	if err = h.readRuns(ctx, tx); err != nil {
		return metrics, err
	}
	if err = h.readEdges(ctx, tx); err != nil {
		return metrics, err
	}
	if err = h.readNotes(ctx, tx); err != nil {
		return metrics, err
	}
	if err = metrics.readQuestions(ctx, tx); err != nil {
		return metrics, err
	}
	if err = tx.Commit(); err != nil {
		return metrics, fmt.Errorf("finish retro snapshot: %w", err)
	}
	metrics.taskMetrics(h, shared)
	metrics.waitMetrics(h)
	metrics.runMetrics(h)
	if err = metrics.missedMetrics(h); err != nil {
		return metrics, err
	}
	for name, metric := range metrics.Values {
		metric.Value = math.Round(metric.Value*100) / 100
		slices.Sort(metric.Runs)
		metric.Runs = slices.Compact(metric.Runs)
		if len(metric.Runs) > 20 {
			metric.Runs = metric.Runs[:20]
		}
		metrics.Values[name] = metric
	}
	return metrics, nil
}

func (h *retroHistory) readTasks(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT goal_id,id,COALESCE(seq,0),status,COALESCE(merged_commit,''),created_at,touches FROM tasks`)
	if err != nil {
		return fmt.Errorf("query retro tasks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var goal, id, status, created, touches string
		task := &retroTask{}
		if err := rows.Scan(&goal, &id, &task.seq, &status, &task.merged, &created, &touches); err != nil {
			return err
		}
		task.key, task.done = goal+"/"+id, status == "done"
		if task.created, err = time.Parse(time.RFC3339, created); err != nil {
			return fmt.Errorf("retro task %s creation: %w", task.key, err)
		}
		if err := json.Unmarshal([]byte(touches), &task.touches); err != nil {
			return fmt.Errorf("retro task %s touches: %w", task.key, err)
		}
		h.tasks[task.key] = task
	}
	return rows.Err()
}

func (h *retroHistory) readGoals(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,created_at,defect_of FROM goals WHERE defect_of<>''`)
	if err != nil {
		return fmt.Errorf("query retro goals: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var goal retroGoal
		var created string
		if err := rows.Scan(&goal.id, &created, &goal.defect); err != nil {
			return err
		}
		if goal.created, err = time.Parse(time.RFC3339, created); err != nil {
			return fmt.Errorf("retro goal %s creation: %w", goal.id, err)
		}
		h.goals = append(h.goals, goal)
	}
	return rows.Err()
}

func (h *retroHistory) readRuns(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT "+runColumns+",COALESCE(u.input,0),COALESCE(u.cached_input,0),COALESCE(u.output,0) FROM runs LEFT JOIN "+usageTokensSQL("run_id")+" u ON u.run_id=runs.id ORDER BY id")
	if err != nil {
		return fmt.Errorf("query retro runs: %w", err)
	}
	defer rows.Close()
	h.usage = make(map[int64]Usage)
	for rows.Next() {
		var tokens Usage
		run, err := scanRun(rows, &tokens.Input, &tokens.CachedInput, &tokens.Output)
		if err != nil {
			return err
		}
		h.usage[run.ID] = tokens
		h.runs = append(h.runs, run)
		task := h.tasks[run.GoalID+"/"+run.TaskID]
		task.runs = append(task.runs, run)
		var result retroResult
		if run.Result != "" {
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return fmt.Errorf("retro run %d result: %w", run.ID, err)
			}
		}
		h.results[run.ID] = result
	}
	return rows.Err()
}

func (h *retroHistory) readEdges(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT goal_id,to_task,from_goal,from_task FROM task_edges`)
	if err != nil {
		return fmt.Errorf("query retro dependencies: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var goal, task, depGoal, dep string
		if err := rows.Scan(&goal, &task, &depGoal, &dep); err != nil {
			return err
		}
		t := h.tasks[goal+"/"+task]
		t.deps = append(t.deps, depGoal+"/"+dep)
	}
	return rows.Err()
}

func (h *retroHistory) readNotes(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.goal_id,r.task_id,e.run_id,e.at,e.payload FROM events e JOIN runs r ON r.id=e.run_id WHERE e.kind='note'`)
	if err != nil {
		return fmt.Errorf("query retro notes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var goal, task, at, payload string
		var n retroNote
		if err := rows.Scan(&goal, &task, &n.id, &at, &payload); err != nil {
			return err
		}
		var note struct {
			Answer  struct{ By string }         `json:"operator_answer"`
			Budget  struct{ By string }         `json:"budget_grant"`
			Lines   struct{ By string }         `json:"line_grant"`
			Action  struct{ By, Action string } `json:"operator_action"`
			Trigger struct{ Kind string }       `json:"maestro_trigger"`
		}
		// Other notes may be plain text; they cannot release a Task.
		if json.Unmarshal([]byte(payload), &note) != nil {
			continue
		}
		if note.Trigger.Kind == "parent" {
			h.parents[n.id] = true
		}
		n.human = note.Answer.By == "human" || note.Budget.By == "human" || note.Lines.By == "human" || note.Action.By == "human" && note.Action.Action == "retry"
		if !n.human {
			continue
		}
		if n.at, err = time.Parse(time.RFC3339, at); err != nil {
			return fmt.Errorf("retro note time: %w", err)
		}
		t := h.tasks[goal+"/"+task]
		t.notes = append(t.notes, n)
	}
	return rows.Err()
}

func (m Metrics) contains(at time.Time) bool {
	return !at.IsZero() && !at.Before(m.Since) && at.Before(m.Until)
}
func (t *retroTask) reserved() bool { return strings.HasPrefix(t.key, "theora-") }

func (m Metrics) put(name string, value float64, ids ...int64) {
	m.Values[name] = Metric{Value: value, Runs: append([]int64{}, ids...)}
}
func (m Metrics) add(name string, value float64, ids ...int64) {
	metric := m.Values[name]
	metric.Value += value
	metric.Runs = append(metric.Runs, ids...)
	m.Values[name] = metric
}

type retroSample struct {
	value float64
	ids   []int64
	task  *retroTask
}

func (m Metrics) distribution(name string, samples []retroSample, maximum bool) {
	if len(samples) == 0 {
		return
	}
	samples = slices.Clone(samples)
	slices.SortFunc(samples, func(a, b retroSample) int {
		if a.value < b.value {
			return -1
		}
		if a.value > b.value {
			return 1
		}
		if a.task != nil && b.task != nil {
			return strings.Compare(a.task.key, b.task.key)
		}
		return 0
	})
	n := len(samples)
	median := samples[n/2].value
	if n%2 == 0 {
		median = (samples[n/2-1].value + median) / 2
	}
	var ids []int64
	for _, s := range samples {
		ids = append(ids, s.ids...)
	}
	m.put(name+".p50", median, ids...)
	if maximum {
		m.put(name+".max", samples[n-1].value, samples[n-1].ids...)
	}
}

func retroTop(samples []retroSample) []retroSample {
	slices.SortFunc(samples, func(a, b retroSample) int {
		if a.value > b.value {
			return -1
		}
		if a.value < b.value {
			return 1
		}
		if a.task.seq < b.task.seq {
			return -1
		}
		if a.task.seq > b.task.seq {
			return 1
		}
		return strings.Compare(a.task.key, b.task.key)
	})
	if len(samples) > 10 {
		return samples[:10]
	}
	return samples
}
