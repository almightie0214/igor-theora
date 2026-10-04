package flow

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// ExecutionResources is trusted adapter admission material, not source-overlap
// hints or model input. WritePaths are absolute physical files/directories (a
// directory includes descendants). EffectKeys identify actual shared DB/ref or
// external effect targets globally within this Flow database, never per Project.
// The adapter must map aliases to the same key and declare every possible write.
// Empty resources grant no workspace/effect authority. Provider slots are separate.
type ExecutionResources struct {
	WritePaths []string
	EffectKeys []string
	// OperationKeys authorize separately reserved effects, without holding them
	// for the lifetime of the model Run. They grant no immediate write authority.
	OperationKeys []string `json:",omitempty"`
}

func normalizeExecutionResources(in map[WorkID]ExecutionResources) (map[WorkID]ExecutionResources, error) {
	if in == nil {
		return nil, nil
	}
	out := make(map[WorkID]ExecutionResources, len(in))
	for node, scope := range in {
		if blank(node) || !utf8.ValidString(string(node)) {
			return nil, invalid(InvalidScope, "resources", "invalid WorkUnit identity")
		}
		normalized, err := normalizeResourceScope(scope)
		if err != nil {
			return nil, err
		}
		out[node] = normalized
	}
	return out, nil
}

func normalizeResourceScope(in ExecutionResources) (ExecutionResources, error) {
	var out ExecutionResources
	for _, path := range in.WritePaths {
		physical, err := physicalWritePath(path)
		if err != nil {
			return out, err
		}
		out.WritePaths = append(out.WritePaths, physical)
	}
	for _, key := range in.EffectKeys {
		if blank(key) || !utf8.ValidString(key) || strings.ContainsRune(key, 0) {
			return out, invalid(InvalidScope, "effect_key", "required UTF-8 physical resource identity")
		}
		out.EffectKeys = append(out.EffectKeys, key)
	}
	out.WritePaths = sortedResourceSet(out.WritePaths)
	out.EffectKeys = sortedResourceSet(out.EffectKeys)
	for _, key := range in.OperationKeys {
		if blank(key) || !utf8.ValidString(key) || strings.ContainsRune(key, 0) {
			return out, invalid(InvalidScope, "operation_key", "required UTF-8 physical resource identity")
		}
		out.OperationKeys = append(out.OperationKeys, key)
	}
	out.OperationKeys = sortedResourceSet(out.OperationKeys)
	return out, nil
}

func sortedResourceSet(values []string) []string {
	sort.Strings(values)
	var out []string
	for _, value := range values {
		if len(out) == 0 || out[len(out)-1] != value {
			out = append(out, value)
		}
	}
	return out
}

// Validate spelling before lexical cleaning or filesystem discovery can erase
// ambiguous components, including aliases of not-yet-created destinations.
func validateWritePathSpelling(path string) error {
	if !utf8.ValidString(path) || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		return invalid(InvalidScope, "write_path", "absolute UTF-8 path required")
	}
	// A lexical clean before symlink resolution can move link/../file to a
	// different resource. Reject parent traversal, including missing descendants,
	// rather than guess filesystem/platform-specific resolution order.
	for _, component := range strings.Split(filepath.ToSlash(path), "/") {
		if component == ".." {
			return invalid(InvalidScope, "write_path", "parent traversal is not allowed")
		}
		// Win32 strips trailing dots/spaces when creating ordinary paths. A
		// missing alias cannot be resolved by EvalSymlinks, so reject it before
		// persisting a lease under a different identity than the eventual write.
		if runtime.GOOS == "windows" && component != "." && (strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ")) {
			return invalid(InvalidScope, "write_path", "trailing dot or space is not allowed")
		}
	}
	return nil
}

// Resolve existing ancestors too: worktree destinations need not exist yet.
// Private operator-owned roots must remain stable while the lease is held; this
// is cooperative scheduling, not a sandbox against hostile filesystem mutation.
func physicalWritePath(path string) (string, error) {
	if err := validateWritePathSpelling(path); err != nil {
		return "", err
	}
	path = filepath.Clean(path)
	parent := path
	var tail []string
	for {
		physical, err := filepath.EvalSymlinks(parent)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				physical = filepath.Join(physical, tail[i])
			}
			if runtime.GOOS == "windows" {
				physical = strings.ToLower(physical)
			}
			return filepath.Clean(physical), nil
		}
		// A dangling link is not a missing destination; never guess its target.
		if _, statErr := os.Lstat(parent); !errors.Is(statErr, os.ErrNotExist) || !errors.Is(err, os.ErrNotExist) {
			return "", errors.Join(invalid(InvalidScope, "write_path", "cannot resolve physical path"), err)
		}
		next := filepath.Dir(parent)
		if next == parent {
			return "", err
		}
		tail = append(tail, filepath.Base(parent))
		parent = next
	}
}

func resourceScopesConflict(a, b ExecutionResources) bool {
	for _, left := range a.WritePaths {
		for _, right := range b.WritePaths {
			if pathContains(left, right) || pathContains(right, left) {
				return true
			}
		}
	}
	for _, left := range a.EffectKeys {
		for _, right := range b.EffectKeys {
			if left == right {
				return true
			}
		}
		if sortContains(b.OperationKeys, left) {
			return true
		}
	}
	for _, left := range a.OperationKeys {
		if sortContains(b.EffectKeys, left) {
			return true
		}
	}
	return false
}

func pathContains(parent, child string) bool {
	if parent == child {
		return true
	}
	return strings.HasPrefix(child, strings.TrimSuffix(parent, string(filepath.Separator))+string(filepath.Separator))
}

// Live writer serialization is local to this owner. Durable resources are
// historical evidence and cannot perpetually reserve a path after termination.
func loadExecutionResources(ctx context.Context, tx *sql.Tx, rt *runtimeState) ([]ExecutionResources, error) {
	var held []ExecutionResources
	for _, r := range rt.liveExecutions {
		r.OperationKeys = nil
		held = append(held, r)
	}
	for owner, op := range rt.liveOperations {
		q, err := readRecordedExecutionClaim(ctx, tx, owner.Project, owner.RunID)
		if err != nil {
			return nil, err
		}
		r := q.Resources
		r.OperationKeys = nil
		r.EffectKeys = append(append([]string(nil), r.EffectKeys...), op.Key)
		held = append(held, r)
	}
	sort.Slice(held, func(i, j int) bool { return string(canonicalJSON(held[i])) < string(canonicalJSON(held[j])) })
	return held, nil
}

func selectClaimResource(ctx context.Context, tx *sql.Tx, project ProjectKey, bundle GoalBundle, ready []WorkDecision, scopes map[WorkID]ExecutionResources, held []ExecutionResources) (WorkDecision, *ExecutionHandoff, bool, error) {
	for _, node := range ready {
		workflow := lineageTask(bundle, node.Task).Workflow
		unit := lineageNode(workflow, node.WorkUnit)
		sourceHeld, err := preservedSourceWorkHeld(ctx, tx, project, workflow.WorkflowRun, unit.ContextKey)
		if err != nil {
			return WorkDecision{}, nil, false, err
		}
		if sourceHeld {
			continue
		}
		scope, ok := scopes[node.WorkUnit]
		if scopes != nil && !ok {
			return WorkDecision{}, nil, false, invalid(InvalidScope, "resources", "missing ready WorkUnit scope")
		}
		binding, bound := developmentBinding(lineageTask(bundle, node.Task).Workflow, node.WorkUnit)
		stage := DevelopmentStage("")
		if bound && !binding.Retired {
			stage = binding.Stage
		}
		var handoff *ExecutionHandoff
		var handoffScope ExecutionResources
		var found bool
		if stage == DevelopmentFinalize {
			var err error
			handoff, handoffScope, found, err = loadDevelopmentHandoff(ctx, tx, project, node.Task, node.WorkUnit)
			if err != nil {
				return WorkDecision{}, nil, false, err
			}
		}
		if stage == DevelopmentFinalize && !found {
			continue
		}
		if found {
			scope = handoffScope
			handoff.Resources = handoffScope
		}
		blocked := slices.ContainsFunc(held, func(existing ExecutionResources) bool { return resourceScopesConflict(scope, existing) })
		if !blocked {
			return node, handoff, true, nil
		}
	}
	return WorkDecision{}, nil, false, nil
}

// ValidateExecutionResources verifies the exact current claim and its physical
// authority before an adapter uses a workspace/effect. A receipt or ownership
// record alone is not write authority; expired/quarantined claims fail closed.
func (r Root) ValidateExecutionResources(ctx context.Context, q ExecutionRequest, wanted ExecutionResources) error {
	scope, err := normalizeResourceScope(wanted)
	if err != nil {
		return err
	}
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	r.store.writer.Lock()
	defer r.store.writer.Unlock()
	rt := &r.store.runtime
	if r.store.closed || !rt.initialized {
		return ErrStaleRun
	}
	if _, live := rt.liveExecutions[ExecutionClaim{Project: q.Project, RunID: q.RunID}]; !live {
		return ErrStaleRun
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	held, err := effectiveExecutionHoldForRun(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	if held {
		return ErrExecutionHeld
	}
	if err = authenticateMaterialClaim(ctx, tx, q); err != nil {
		return err
	}
	if blocked, err := preservedSourceResourceBlocked(ctx, tx, scope); err != nil || blocked {
		if err != nil {
			return err
		}
		return ErrExecutionHeld
	}
	return validateResourceCoverage(q.Resources, scope)
}

func validateResourceCoverage(held, scope ExecutionResources) error {
	for _, key := range scope.OperationKeys {
		if !sortContains(held.OperationKeys, key) && !sortContains(held.EffectKeys, key) {
			return invalid(InvalidScope, "operation_key", "operation outside claimed authority")
		}
	}
	for _, path := range scope.WritePaths {
		covered := false
		for _, parent := range held.WritePaths {
			if pathContains(parent, path) {
				covered = true
				break
			}
		}
		if !covered {
			return invalid(InvalidScope, "write_path", "path outside claimed resources")
		}
	}
	for _, key := range scope.EffectKeys {
		if !sortContains(held.EffectKeys, key) {
			return invalid(InvalidScope, "effect_key", "effect outside claimed resources")
		}
	}
	return nil
}

func sortContains(values []string, key string) bool {
	i := sort.SearchStrings(values, key)
	return i < len(values) && values[i] == key
}

// ReleaseExecutionResources is called only by the trusted executor boundary
// after all child and model/process activity for this execution has joined.
// Cancellation and a semantic result alone are not evidence for this call.
func (r Root) ReleaseExecutionResources(ctx context.Context, c ExecutionClaim) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	var resources ExecutionResources
	var present bool
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		for owner := range r.store.runtime.liveOperations {
			if owner.Project == c.Project && owner.RunID == c.RunID {
				return ErrOperationOwnerActive
			}
		}
		var task TaskID
		if err := tx.QueryRowContext(ctx, `SELECT w.task_id FROM flow_executions e JOIN flow_workflows w ON w.project=e.project AND w.id=e.workflow_id WHERE e.project=? AND e.id=?`, c.Project, c.RunID).Scan(&task); err != nil {
			return err
		}
		resources, present = r.store.runtime.liveExecutions[c]
		delete(r.store.runtime.liveExecutions, c)
		return settleRetiredIntegrationReservations(ctx, tx, &r.store.runtime, c.Project, task)
	})
	if err != nil && present {
		r.store.writer.Lock()
		r.store.runtime.liveExecutions[c] = resources
		r.store.writer.Unlock()
	}
	return err
}

func runtimeExecutionLive(rt *runtimeState, c ExecutionClaim) bool {
	if _, ok := rt.liveExecutions[c]; ok {
		return true
	}
	for owner := range rt.liveOperations {
		if owner.Project == c.Project && owner.RunID == c.RunID {
			return true
		}
	}
	return false
}
