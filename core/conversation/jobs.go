package conversation

import (
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

// Job is a background command of a conversation's session, as its agent graph shows it.
type Job struct {
	Command   string    `json:"command"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	Exit      int       `json:"exit_code"`
	Stopped   string    `json:"stopped,omitempty"`
	worker    *sandbox.Worker
	id        uint64 // on worker
}

// keptJobs is how many ended background commands a session keeps listed.
const keptJobs = 10

func (x *executor) startJob(w *sandbox.Worker, id uint64, line string) {
	x.l.mu.Lock()
	x.jobs = append(x.jobs, &Job{Command: line, StartedAt: time.Now(), worker: w, id: id})
	x.l.mu.Unlock()
	x.l.jobsChanged()
}

func (x *executor) dropJob(w *sandbox.Worker, id uint64) {
	x.l.mu.Lock()
	x.jobs = slices.DeleteFunc(x.jobs, func(j *Job) bool { return j.worker == w && j.id == id })
	x.l.mu.Unlock()
	x.l.jobsChanged()
}

func (x *executor) watchJobs(w *sandbox.Worker) {
	w.OnFinish(func(id uint64, end sandbox.Result) { x.endJobs(w, id, end) })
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
			changed = true
		}
		if !j.EndedAt.IsZero() {
			if ended++; ended > keptJobs {
				x.jobs[i] = nil
			}
		}
	}
	x.jobs = slices.DeleteFunc(x.jobs, func(j *Job) bool { return j == nil })
	l.mu.Unlock()
	if changed {
		l.jobsChanged()
	}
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
			jobs = append(jobs, *j)
		}
	}
	return jobs
}
