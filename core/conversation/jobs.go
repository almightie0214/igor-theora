package conversation

import (
	"slices"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

// Job is a background command of a conversation's session, as its agent graph shows it.
type Job struct {
	N         uint64    `json:"n"`       // unique in the console's life; the panel opens its output by it
	Command   string    `json:"command"` // with its keys hidden: everything that shows it is a screen
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	Exit      int       `json:"exit_code"`
	Stopped   string    `json:"stopped,omitempty"`
	Problem   string    `json:"problem,omitempty"`
	Retiring  bool      `json:"retiring,omitempty"`
	Scope     []string  `json:"scope,omitempty"`
	dir       string
	worker    *sandbox.Worker
	id        uint64 // on worker
	output    *Screen
	unread    *jobOutput
}

// keptJobs is how many ended background commands a session keeps listed.
const keptJobs = 10

func (x *executor) startJob(w *sandbox.Worker, id, n uint64, line string) {
	x.l.mu.Lock()
	x.jobs = append(x.jobs, &Job{N: n, dir: x.plan.dir, Command: store.HideKeys(line), StartedAt: time.Now(), worker: w, id: id, output: &Screen{}, unread: &jobOutput{}})
	x.l.mu.Unlock()
	x.l.jobsChanged()
}

// startFront keeps the command the turn waits for, in place of the one before it: its output
// can be watched while it runs and after it ended, until the next one starts or the session ends.
func (x *executor) startFront(w *sandbox.Worker, line string) *Job {
	j := &Job{N: x.l.jobSeq.Add(1), dir: x.plan.dir, Command: store.HideKeys(line), StartedAt: time.Now(), worker: w, output: &Screen{}}
	x.l.mu.Lock()
	x.front = j
	if c := x.l.progress.Command; c != nil {
		c.N = j.N
	}
	x.l.mu.Unlock()
	x.l.progressChanged()
	return j
}

// leaveFront lists the command as a background one: the turn no longer waits for it.
func (x *executor) leaveFront(j *Job, id uint64) {
	x.l.mu.Lock()
	j.id, j.unread = id, &jobOutput{}
	x.jobs = append(x.jobs, j)
	x.front = nil
	x.l.mu.Unlock()
	x.l.jobsChanged()
}

func (x *executor) endFront(j *Job, end sandbox.Result, done bool, err error) {
	why := jobEnd(end)
	if !done && err != nil {
		why = err
	}
	x.l.mu.Lock()
	j.EndedAt, j.Exit, j.Stopped = time.Now(), end.Exit, end.Stopped
	x.l.mu.Unlock()
	j.output.finish(why)
	x.l.jobsChanged()
}

func (x *executor) dropJob(w *sandbox.Worker, id uint64) {
	x.l.mu.Lock()
	x.jobs = slices.DeleteFunc(x.jobs, func(j *Job) bool {
		if j.worker == w && j.id == id {
			j.output.finish(lang.Errorf("시작하지 못함"))
			return true
		}
		return false
	})
	x.l.mu.Unlock()
	x.l.jobsChanged()
}

func (x *executor) watchJobs(w *sandbox.Worker) {
	w.OnFinish(func(id uint64, end sandbox.Result) {
		x.endJobs(w, id, end)
		if end.Stopped != "" && end.Note != "" {
			x.l.sandboxNotice(lang.Errorf("%s", end.Note))
		}
	})
	w.OnOutput(func(id uint64, data []byte) {
		x.l.mu.Lock()
		i := slices.IndexFunc(x.jobs, func(j *Job) bool { return j.worker == w && j.id == id })
		var out *Screen
		if i >= 0 {
			out = x.jobs[i].output
		}
		x.l.mu.Unlock()
		if out != nil {
			out.write(data)
		}
	})
}

// endJobs records the end of a worker's background command, or of all of them for id 0,
// and drops the oldest ended commands beyond keptJobs.
func (x *executor) endJobs(w *sandbox.Worker, id uint64, end sandbox.Result) {
	l := x.l
	l.mu.Lock()
	changed, ended := false, 0
	for i, j := range slices.Backward(x.jobs) {
		if j.worker == w && (id == 0 || j.id == id) && j.EndedAt.IsZero() {
			j.EndedAt, j.Exit, j.Stopped = time.Now(), end.Exit, end.Stopped
			j.output.finish(jobEnd(end))
			changed = true
		}
		if !j.EndedAt.IsZero() {
			if ended++; ended > keptJobs {
				x.jobs[i] = nil
			}
		}
	}
	x.jobs = slices.DeleteFunc(x.jobs, func(j *Job) bool { return j == nil })
	b := x.boxes[w]
	if id == 0 && b != nil {
		x.detachLocked(b)
		go x.closeBoxes([]*shellBox{b})
	} else {
		x.idleLocked(b)
	}
	l.mu.Unlock()
	if changed {
		l.jobsChanged()
	}
}

func jobEnd(end sandbox.Result) error {
	if end.Stopped == "" {
		return lang.Errorf("끝남 · 종료 코드 %d", end.Exit)
	}
	return sandbox.StopText(end.Stopped)
}

// BackgroundOutput is the output of command n of the conversation's open session: a background one or the last the turn waited for.
func (e *Engine) BackgroundOutput(id string, n uint64) (*Screen, error) {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		if x := l.exec; x != nil {
			if x.front != nil && x.front.N == n {
				return x.front.output, nil
			}
			if i := slices.IndexFunc(x.jobs, func(j *Job) bool { return j.N == n }); i >= 0 {
				return x.jobs[i].output, nil
			}
		}
	}
	return nil, lang.Errorf("백그라운드 명령 %d의 기록이 없음: 세션이 끝났거나 오래된 명령", n)
}

func (l *live) jobsChanged() {
	if l.JobsChanged != nil {
		l.JobsChanged(l.c.ID)
	}
}

// Background lists the background commands of the conversation's open session, oldest
// first: the running ones and the latest ended ones. A conversation without a session has none.
func (e *Engine) Background(id string) []Job {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	jobs := []Job{}
	if l == nil {
		return jobs
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if x := l.exec; x != nil {
		for _, j := range x.jobs {
			row := *j
			if b := x.boxes[j.worker]; b != nil && b != x.current && j.EndedAt.IsZero() {
				row.Retiring = true
				row.Scope = b.scope.paths()
			}
			jobs = append(jobs, row)
		}
	}
	return jobs
}

// Front is the last command a turn of the conversation's open session waited for.
func (e *Engine) Front(id string) *Job {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.exec == nil || l.exec.front == nil {
		return nil
	}
	return new(*l.exec.front)
}

func (e *Engine) StopBackground(id string, n uint64) error {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l != nil {
		l.mu.Lock()
		x := l.exec
		l.mu.Unlock()
		if x != nil {
			return x.Stop(n)
		}
	}
	return lang.Errorf("백그라운드 명령 %d의 세션이 끝남", n)
}

// A worker reply and the last drain before close compete for the same bytes.
// Never hold live.mu during an RPC: the reply reader also delivers job events.
type jobOutput struct {
	mu    sync.Mutex
	saved *sandbox.Result
	err   error
}

func (x *executor) saveOutputs(w *sandbox.Worker) {
	x.l.mu.Lock()
	var jobs []*Job
	for _, j := range x.jobs {
		if j.worker == w {
			jobs = append(jobs, j)
		}
	}
	x.l.mu.Unlock()
	for _, j := range jobs {
		u := j.unread
		u.mu.Lock()
		if u.saved == nil {
			res, done, err := w.Output(j.id)
			if !done {
				x.l.mu.Lock()
				res.Exit, res.Stopped = j.Exit, j.Stopped
				if j.EndedAt.IsZero() {
					res.Stopped = "closed"
				}
				x.l.mu.Unlock()
				// The close is the authoritative end even if the pipe has already gone.
				if res.Stopped == "closed" {
					err = nil
				}
			}
			if res.Truncated {
				res.Note += "\n" + lang.Say("샌드박스가 닫혀 긴 출력의 임시 파일은 지워짐")
			}
			u.saved, u.err = &res, err
		}
		u.mu.Unlock()
	}
}

func (j *Job) result(consume bool) (sandbox.Result, bool, error) {
	u := j.unread
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.saved == nil {
		if !consume {
			return j.worker.Status(j.id)
		}
		res, done, err := j.worker.Output(j.id)
		if !done {
			return res, false, err
		}
		u.saved, u.err = &res, err
	}
	res := *u.saved
	if consume {
		// Only the payload is consumed. Exit and stop information live with the row.
		u.saved.Stdout, u.saved.Stderr, u.saved.Note, u.saved.Truncated = nil, nil, "", false
	}
	return res, true, u.err
}
