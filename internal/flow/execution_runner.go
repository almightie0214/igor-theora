package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// ExecutionRunnerPorts are the owner boundaries Flow needs to progress work.
// Execute must persist its terminal evidence before returning it, so Results can
// replay the same command after a process loss between Studio and Flow commits.
type ExecutionRunnerPorts struct {
	// BeginActivity fences host replacement across selection and result settlement.
	// Nil leaves lifecycle admission to the caller.
	BeginActivity func() (release func(), admitted bool)
	Registry      func(context.Context, ProjectKey) (WorkAgentRegistry, error)
	Reconcile     func(context.Context, ProjectKey) error
	Prepare       func(context.Context, WorkRequirement) (ExecutionResources, error)
	Results       func(context.Context, ProjectKey) ([]SettleCommand, error)
	Retained      func(context.Context, ProjectKey) ([]ExecutionRequest, error)
	Execute       func(context.Context, ExecutionRequest) (SettleCommand, error)
}

type executionRunnerResult struct {
	release func()
	command SettleCommand
	err     error
}

type executionRunnerPage struct {
	plan      WorkAgentPlan
	resources map[GoalID]map[WorkID]ExecutionResources
	expected  map[GoalID]map[WorkID][32]byte
	excluded  map[GoalID]map[WorkID][32]byte
	delay     time.Duration
}

// ExecutionRunner owns selection, claim, observation, acceptance, and fair
// rescan. The page bounds one transfer only; it is never an admission limit.
type ExecutionRunner struct {
	root      Root
	project   ProjectKey
	ports     ExecutionRunnerPorts
	ctx       context.Context
	cancel    context.CancelFunc
	wake      chan struct{}
	results   chan executionRunnerResult
	errors    chan error
	done      chan struct{}
	id        string
	sequence  atomic.Uint64
	active    sync.WaitGroup
	stopWatch func()
	mu        sync.Mutex
	dispatch  map[ExecutionDispatch]context.CancelFunc
	timer     *time.Timer
}

const executionRunnerPageSize = 32

func StartExecutionRunner(ctx context.Context, root Root, project ProjectKey, ports ExecutionRunnerPorts) (*ExecutionRunner, error) {
	if root.store == nil || project == "" || ports.Registry == nil || ports.Prepare == nil || ports.Execute == nil {
		return nil, ErrInvalidResult
	}
	ctx, cancel := context.WithCancel(ctx)
	r := &ExecutionRunner{root: root, project: project, ports: ports, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), results: make(chan executionRunnerResult), errors: make(chan error, 1), done: make(chan struct{}), id: fmt.Sprintf("%x", time.Now().UnixNano()), dispatch: make(map[ExecutionDispatch]context.CancelFunc)}
	r.stopWatch = root.ObserveExecutionStops(r.cancelStopped)
	go r.run()
	r.Wake() // startup scan is part of the durable intent contract.
	return r, nil
}

func (r *ExecutionRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *ExecutionRunner) Errors() <-chan error { return r.errors }

func (r *ExecutionRunner) Close() {
	r.cancel()
	<-r.done
}

func (r *ExecutionRunner) run() {
	defer close(r.done)
	defer r.stopWatch()
	for {
		select {
		case <-r.ctx.Done():
			r.cancelAll()
			r.active.Wait()
			r.drainResults()
			return
		case result := <-r.results:
			r.consume(result)
		case <-r.wake:
			r.handleWake()
		}
	}
}

func (r *ExecutionRunner) replay(current bool) (bool, error) {
	if current && r.ports.Reconcile != nil {
		if err := r.ports.Reconcile(r.ctx, r.project); err != nil {
			return false, err
		}
	}
	commands, err := r.root.pendingExecutionAcceptances(r.ctx, r.project)
	if err != nil {
		return false, err
	}
	if r.ports.Results != nil {
		studio, queryErr := r.ports.Results(r.ctx, r.project)
		if queryErr != nil {
			return false, queryErr
		} else {
			commands = append(commands, studio...)
		}
	}
	if current && r.ports.Retained != nil {
		retained, queryErr := r.ports.Retained(r.ctx, r.project)
		if queryErr != nil {
			return false, queryErr
		}
		for _, request := range retained {
			r.execute(request)
		}
	}
	retry := false
	for _, command := range commands {
		if err = r.observeAndAccept(command); err != nil {
			r.report(err)
			retry = true
		}
	}
	return retry, nil
}

func (r Root) pendingExecutionAcceptances(ctx context.Context, project ProjectKey) (out []SettleCommand, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT o.result,o.receipt FROM flow_execution_observations o JOIN flow_execution_records r ON r.project=o.project AND r.id=o.run_id JOIN flow_current_workflows current ON current.project=r.project AND current.workflow_id=r.workflow_id JOIN flow_work_progress progress ON progress.project=r.project AND progress.workflow_id=r.workflow_id AND progress.id=r.work_unit AND progress.current_execution=r.id WHERE o.project=? AND r.state='observed' AND progress.state='running' ORDER BY execution_sequence,r.id`, project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw, receiptRaw []byte
			var command SettleCommand
			var receipt ExecutionObservationReceipt
			if err = rows.Scan(&raw, &receiptRaw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &command); err != nil || json.Unmarshal(receiptRaw, &receipt) != nil || receipt.Project != project || receipt.RunID != command.RunID || receipt.ResultID != command.ResultID {
				if err == nil {
					err = ErrInvalidResult
				}
				return err
			}
			command.Calls = append([]ExecutionCallObservation(nil), receipt.Calls...)
			command.CommandID = "runner-accept-" + command.ResultID
			out = append(out, command)
		}
		return rows.Err()
	})
	return out, err
}

func (r *ExecutionRunner) dispatchPage() (time.Duration, bool, error) {
	page, prepareErr := r.preparePage()
	if prepareErr != nil {
		return page.delay, false, prepareErr
	}
	if len(page.expected) == 0 {
		return page.delay, false, nil
	}
	delay, more, claimErr := r.claimPage(page)
	return delay, more, claimErr
}

func (r *ExecutionRunner) preparePage() (executionRunnerPage, error) {
	page := executionRunnerPage{resources: make(map[GoalID]map[WorkID]ExecutionResources), expected: make(map[GoalID]map[WorkID][32]byte), excluded: make(map[GoalID]map[WorkID][32]byte)}
	work, err := r.root.QueryAdmissionWork(r.ctx, r.project)
	if err != nil {
		return page, err
	}
	if len(work) == 0 {
		return page, nil
	}
	registry, err := r.ports.Registry(r.ctx, r.project)
	if err != nil {
		return page, err
	}
	page.plan, err = r.root.planProjectWorkAgents(r.ctx, r.project, registry, nil, true)
	if err != nil {
		return page, err
	}
	exclude := func(item WorkRequirement) {
		goal, node := item.Request.Goal, item.Request.WorkUnit
		if page.excluded[goal] == nil {
			page.excluded[goal] = make(map[WorkID][32]byte)
		}
		page.resources[goal][node] = ExecutionResources{}
		page.excluded[goal][node] = item.Digest
	}
	var failures []error
	for _, item := range work {
		if item.Observation.RetryAfter > 0 && (page.delay == 0 || item.Observation.RetryAfter < page.delay) {
			page.delay = item.Observation.RetryAfter
		}
		if page.resources[item.Request.Goal] == nil {
			page.resources[item.Request.Goal] = make(map[WorkID]ExecutionResources)
		}
		if !runnerPlanContains(page.plan, item) {
			exclude(item)
			continue
		}
		prepared, prepareErr := r.ports.Prepare(r.ctx, item)
		if prepareErr != nil {
			exclude(item)
			failures = append(failures, prepareErr)
			continue
		}
		if page.expected[item.Request.Goal] == nil {
			page.expected[item.Request.Goal] = make(map[WorkID][32]byte)
		}
		page.resources[item.Request.Goal][item.Request.WorkUnit] = prepared
		page.expected[item.Request.Goal][item.Request.WorkUnit] = item.Digest
	}
	return page, errors.Join(failures...)
}

func (r *ExecutionRunner) claimPage(page executionRunnerPage) (time.Duration, bool, error) {
	for i := 0; i < executionRunnerPageSize; i++ {
		command := ProjectClaimCommand{Project: r.project, CommandID: fmt.Sprintf("runner-%s-%d", r.id, r.sequence.Add(1)), ReplayClass: ReplayUnknown, Resources: page.resources, ExpectedWork: page.expected, ExcludedWork: page.excluded}
		receipt, claimErr := r.root.ClaimProjectWork(r.ctx, command, page.plan)
		if errors.Is(claimErr, ErrWorkRequirementStale) {
			return page.delay, true, nil
		}
		if claimErr != nil {
			return page.delay, false, claimErr
		}
		if receipt.Request == nil {
			return page.delay, false, nil
		}
		delete(page.expected[receipt.Request.Goal], receipt.Request.WorkUnit)
		delete(page.resources[receipt.Request.Goal], receipt.Request.WorkUnit)
		if len(page.expected[receipt.Request.Goal]) == 0 {
			delete(page.expected, receipt.Request.Goal)
		}
		if len(page.resources[receipt.Request.Goal]) == 0 {
			delete(page.resources, receipt.Request.Goal)
		}
		r.execute(*receipt.Request)
		if len(page.expected) == 0 {
			return page.delay, false, nil
		}
	}
	return page.delay, len(page.expected) != 0, nil
}

func runnerPlanContains(plan WorkAgentPlan, item WorkRequirement) bool {
	if item.Work.Role == "" {
		return true
	}
	selection, ok := projectWorkAgentSelection(plan, item.Request)
	return ok && selection.WorkDigest == item.Digest
}

func (r *ExecutionRunner) execute(q ExecutionRequest) {
	release, admitted := r.beginActivity()
	if !admitted {
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	identity := DispatchIdentity(q)
	r.mu.Lock()
	if r.dispatch[identity] != nil {
		release()
		r.mu.Unlock()
		cancel()
		return
	}
	r.dispatch[identity] = cancel
	r.mu.Unlock()
	r.active.Add(1)
	go func() {
		defer r.active.Done()
		command, err := r.ports.Execute(ctx, q)
		cancel()
		r.mu.Lock()
		delete(r.dispatch, identity)
		r.mu.Unlock()
		select {
		case r.results <- executionRunnerResult{command: command, err: err, release: release}:
		case <-r.ctx.Done():
			r.consume(executionRunnerResult{command: command, err: err, release: release})
		}
	}()
}

func (r *ExecutionRunner) consume(result executionRunnerResult) {
	if result.release != nil {
		defer result.release()
	}
	if result.command.RunID != "" {
		if err := r.observeAndAccept(result.command); err != nil {
			r.report(err)
		}
	}
	if result.err != nil {
		r.report(result.err)
	}
	r.Wake()
}

func (r *ExecutionRunner) observeAndAccept(command SettleCommand) error {
	if _, err := r.root.ObserveExecution(context.WithoutCancel(r.ctx), command); err != nil {
		return err
	}
	var current bool
	err := r.root.store.db.QueryRowContext(context.WithoutCancel(r.ctx), `SELECT EXISTS(SELECT 1 FROM flow_executions r JOIN flow_current_workflows current ON current.project=r.project AND current.workflow_id=r.workflow_id JOIN flow_work_progress progress ON progress.project=r.project AND progress.workflow_id=r.workflow_id AND progress.id=r.work_unit AND progress.current_execution=r.id WHERE r.project=? AND r.id=? AND progress.state='running')`, command.Project, command.RunID).Scan(&current)
	if err != nil || !current {
		return err
	}
	if command.Reason == "cancelled" {
		_, _, err := r.root.SettleTaskCancellation(context.WithoutCancel(r.ctx), command, "account unavailable")
		return err
	}
	_, err = r.root.AcceptExecution(context.WithoutCancel(r.ctx), command)
	return err
}

func (r *ExecutionRunner) drainResults() {
	for {
		select {
		case result := <-r.results:
			r.consume(result)
		default:
			return
		}
	}
}

func (r *ExecutionRunner) cancelStopped(event ExecutionStopEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, identity := range event.Dispatches {
		if cancel := r.dispatch[identity]; cancel != nil {
			cancel()
		}
	}
	r.Wake()
}

func (r *ExecutionRunner) cancelAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	for _, cancel := range r.dispatch {
		cancel()
	}
}

func (r *ExecutionRunner) scheduleWake(delay time.Duration) {
	if delay <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.timer != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		r.mu.Lock()
		if r.timer != timer {
			r.mu.Unlock()
			return
		}
		r.timer = nil
		r.mu.Unlock()
		r.Wake()
	})
	r.timer = timer
}

func (r *ExecutionRunner) stopTimer() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *ExecutionRunner) report(err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	select {
	case r.errors <- err:
	default:
	}
}
