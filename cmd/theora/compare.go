package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type comparePlan struct {
	ID     string                     `json:"id"`
	Arms   map[string]json.RawMessage `json:"arms"`
	Tasks  []string                   `json:"tasks"`
	Grader json.RawMessage            `json:"grader"`
}

type compareArm struct {
	Implementer config.Role
	Reviewer    config.Role
	ReviewerSet bool
	Without     []string
	Contracts   string
}

type compareTaskMeta struct {
	Source    string      `json:"source"`
	Pair      int         `json:"pair"`
	Base      string      `json:"base"`
	Arm       string      `json:"arm"`
	Role      engine.Role `json:"role"`
	Reviewer  engine.Role `json:"reviewer"`
	Grader    engine.Role `json:"grader"`
	Without   []string    `json:"without,omitempty"`
	Contracts string      `json:"contracts,omitempty"`
}

// compare add is issue-free, so it does not go through the ordinary DB commands.
func databaseWithCompare(ctx context.Context, a arguments, cfg config.Config, cwd string, out io.Writer, logger *slog.Logger) (int, error) {
	if a.command == "compare add" {
		return compareAddCommand(ctx, a, cfg, cwd, out, logger)
	}
	return databaseCommand(ctx, a, cfg.Project.Path, cwd, out)
}

func compareAddCommand(ctx context.Context, a arguments, cfg config.Config, cwd string, out io.Writer, logger *slog.Logger) (code int, err error) {
	path := a.values[0]
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 1, fmt.Errorf("read compare plan: %w", err)
	}
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil && code == 0 {
			code = 1
		}
	}()
	p := newFileProvider(cfg.Project.Path, logger)
	catalog := func(role config.Role) (map[string]map[string]int, error) {
		return runRoleCatalog(ctx, config.Roles{Implementer: role}, cfg.Models, liveRoleWindows(ctx, func(provider string) (*codex.Client, error) {
			return p.client(ctx, provider)
		}), logger)
	}
	return addCompare(ctx, s, data, cfg, out, a.wakeAt, catalog, logger)
}

func parseComparePlan(data []byte, cfg config.Config) (comparePlan, map[string]compareArm, error) {
	var plan comparePlan
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return plan, nil, fmt.Errorf("compare plan: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return plan, nil, fmt.Errorf("compare plan must contain exactly one JSON object")
	}
	lists, err := validateComparePlan(plan, cfg)
	return plan, lists, err
}

func validateComparePlan(plan comparePlan, cfg config.Config) (map[string]compareArm, error) {
	if !regexp.MustCompile(`^[a-z0-9-]{1,24}$`).MatchString(plan.ID) {
		return nil, fmt.Errorf("compare id must match [a-z0-9-]{1,24}")
	}
	if len(plan.Arms) < 2 {
		return nil, fmt.Errorf("compare needs at least 2 arms")
	}
	if cfg.Limits.MaxParallelTasks < len(plan.Arms) {
		return nil, fmt.Errorf("compare needs max_parallel_tasks >= %d", len(plan.Arms))
	}
	if len(plan.Tasks) == 0 {
		return nil, fmt.Errorf("compare needs at least 1 task")
	}
	grader, err := compareRoleList(plan.Grader, cfg)
	if err != nil {
		return nil, fmt.Errorf("compare grader: %w", err)
	}
	roles := make(map[string]compareArm)
	for name, raw := range plan.Arms {
		if !regexp.MustCompile(`^[a-z0-9]{1,12}$`).MatchString(name) {
			return nil, fmt.Errorf("compare arm %q must match [a-z0-9]{1,12}", name)
		}
		arm, err := parseCompareArm(raw, cfg)
		if err != nil {
			return nil, fmt.Errorf("compare arm %s: %w", name, err)
		}
		if err := compareGrader(grader, arm); err != nil {
			return nil, fmt.Errorf("compare arm %s: %w", name, err)
		}
		roles[name] = arm
	}
	return roles, nil
}

func compareRoleList(raw json.RawMessage, cfg config.Config) (config.Role, error) {
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		return config.Role{}, fmt.Errorf("requires a role list")
	}
	validated, err := config.Parse(filepath.Join(cfg.Project.Path, ".theora", "config", "theora.json"), []byte(fmt.Sprintf(`{"roles":{"implementer":%s}}`, raw)))
	if err != nil {
		return config.Role{}, err
	}
	if len(validated.Unknown) > 0 {
		return config.Role{}, fmt.Errorf("unknown key %s", validated.Unknown[0])
	}
	return validated.Roles.Implementer, nil
}

func parseCompareArm(raw json.RawMessage, cfg config.Config) (compareArm, error) {
	var input struct {
		Implementer json.RawMessage `json:"implementer"`
		Reviewer    json.RawMessage `json:"reviewer"`
		Without     []string        `json:"without"`
		Contracts   string          `json:"contracts"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return compareArm{}, err
	}
	arm := compareArm{Reviewer: cfg.Roles.Reviewer, Without: input.Without, Contracts: input.Contracts}
	var err error
	arm.Implementer, err = compareRoleList(input.Implementer, cfg)
	if err != nil {
		return arm, err
	}
	if len(input.Reviewer) > 0 {
		arm.ReviewerSet = true
		arm.Reviewer, err = compareRoleList(input.Reviewer, cfg)
		if err != nil {
			return arm, fmt.Errorf("reviewer: %w", err)
		}
	}
	seen := make(map[string]bool)
	for _, name := range arm.Without {
		if seen[name] || !slices.Contains(engine.CompareTools(), name) {
			return arm, fmt.Errorf("invalid or duplicate without tool %q", name)
		}
		seen[name] = true
	}
	return arm, nil
}

func compareGrader(grader config.Role, arm compareArm) error {
	models := make(map[string]bool)
	for _, judge := range grader.Entries() {
		models[judge.Provider+"/"+judge.Model] = true
	}
	for _, role := range []config.Role{arm.Implementer, arm.Reviewer} {
		for _, entry := range role.Entries() {
			if models[entry.Provider+"/"+entry.Model] {
				return fmt.Errorf("grader overlaps %s/%s", entry.Provider, entry.Model)
			}
		}
	}
	return nil
}

type compareIDError struct{ id string }

func (e *compareIDError) Error() string { return fmt.Sprintf("compare id %s already exists", e.id) }

type compareInputError struct{ message string }

func (e *compareInputError) Error() string { return e.message }

func compareSource(ctx context.Context, s *store.Store, source string) (graph.Task, string, error) {
	ref, err := taskReference(source)
	if err != nil {
		return graph.Task{}, "", &compareInputError{message: err.Error()}
	}
	task, err := s.Task(ctx, ref)
	if err != nil {
		return task, "", err
	}
	return compareOriginal(ctx, s, task)
}

func compareOriginal(ctx context.Context, s *store.Store, task graph.Task) (graph.Task, string, error) {
	source := task.GoalID + "/" + task.ID
	if strings.HasPrefix(task.GoalID, "theora-") || task.ID == "goal-review" || task.Compare != "" {
		return task, "", &compareInputError{message: source + ": reserved, goal-review or compare task cannot be compared"}
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return task, "", err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		merge := runs[i]
		if merge.Stage != "merge" || merge.Status != "succeeded" {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			run := runs[j]
			if run.Attempt == merge.Attempt && run.Stage == "implement" && run.Round == 1 {
				if run.BaseCommit != "" {
					return task, run.BaseCommit, nil
				}
				break
			}
		}
		break
	}
	return task, "", &compareInputError{message: source + ": no merged attempt"}
}

func compareCard(plan comparePlan, data []byte, originals []graph.Task, bases []string, roles map[string]compareTaskMeta) (graph.Goal, []graph.Task, []graph.Edge, error) {
	names := make([]string, 0, len(roles))
	for name := range roles {
		names = append(names, name)
	}
	slices.Sort(names)
	entries := make([]map[string]any, 0, len(originals)*len(names))
	var metas []compareTaskMeta
	for i, task := range originals {
		for j := range names {
			arm := names[(i+j)%len(names)]
			title := []rune("[" + arm + "] " + task.Title)
			title = title[:min(len(title), 200)]
			entry := map[string]any{"id": fmt.Sprintf("p%d-%s", i+1, arm), "title": string(title), "spec": task.Spec, "touches": task.Touches}
			if len(task.Allowed) > 0 {
				entry["allowed"] = task.Allowed
			}
			if task.Brief != "" {
				entry["brief"] = json.RawMessage(task.Brief)
			}
			entries = append(entries, entry)
			meta := roles[arm]
			meta.Source, meta.Pair, meta.Base, meta.Arm = plan.Tasks[i], i+1, bases[i], arm
			metas = append(metas, meta)
		}
	}
	card, err := json.Marshal(map[string]any{"id": "theora-compare-" + plan.ID, "title": lang.Text(lang.Current(), "비교 ") + plan.ID, "spec": string(data), "tasks": entries})
	if err != nil {
		return graph.Goal{}, nil, nil, err
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(card)
	if err != nil {
		return goal, nil, nil, err
	}
	for i := range tasks {
		meta, err := json.Marshal(metas[i])
		if err != nil {
			return goal, nil, nil, err
		}
		tasks[i].Compare = string(meta)
		// Parsing assigns identity and validates the card; stored acceptance fields retain their original bytes.
		original := originals[i/len(names)]
		tasks[i].Spec, tasks[i].Touches, tasks[i].Allowed = original.Spec, original.Touches, original.Allowed
		tasks[i].Brief, tasks[i].BriefSet, tasks[i].AllowedSet = original.Brief, original.BriefSet, original.AllowedSet
		tasks[i].Checks, tasks[i].ChecksRaw, tasks[i].Reverts = original.Checks, original.ChecksRaw, original.Reverts
		tasks[i].SwitchOnMerge = original.SwitchOnMerge
	}
	return goal, tasks, edges, nil
}

func resolveCompareRoles(plan comparePlan, arms map[string]compareArm, cfg config.Config, catalog func(config.Role) (map[string]map[string]int, error), logger *slog.Logger) (map[string]compareTaskMeta, int, error) {
	resolve := func(name string, list config.Role) (engine.Role, int, error) {
		windows, err := catalog(list)
		if err != nil {
			return engine.Role{}, 1, err
		}
		role, err := resolveRoleList(name, list, windows, false, logger)
		return role, 2, err
	}
	list, err := compareRoleList(plan.Grader, cfg)
	if err != nil {
		return nil, 2, err
	}
	grader, code, err := resolve("grader", list)
	if err != nil {
		return nil, code, err
	}
	roles := make(map[string]compareTaskMeta)
	for name, arm := range arms {
		role, code, err := resolve(name, arm.Implementer)
		if err != nil {
			return nil, code, err
		}
		reviewer, code, err := resolve(name+" reviewer", arm.Reviewer)
		if err != nil {
			return nil, code, err
		}
		digest, err := compareContracts(cfg.Project.Path, arm.Contracts)
		if err != nil {
			return nil, 2, err
		}
		roles[name] = compareTaskMeta{Role: role, Reviewer: reviewer, Grader: grader, Without: arm.Without, Contracts: digest}
	}
	return roles, 0, nil
}

type compareContractFile struct {
	Path    string
	Content []byte
}

func compareContractFiles(project, relative string) ([]compareContractFile, error) {
	relative = filepath.FromSlash(strings.ReplaceAll(relative, "\\", "/"))
	if !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("contracts must be a project-relative folder")
	}
	root := project
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("contracts must contain only regular directories: %s", root)
		}
	}
	var files []compareContractFile
	for _, role := range []string{"implementer", "reviewer", "cause"} {
		selector := filepath.Join("roles", role)
		_, err := os.Lstat(filepath.Join(root, selector))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		dir, err := engine.CompareContract(root, role)
		if err != nil {
			return nil, err
		}
		err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("not a regular contract file: %s", path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err == nil {
				files = append(files, compareContractFile{Path: filepath.ToSlash(rel), Content: data})
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("contracts needs at least one implementer, reviewer or cause role")
	}
	slices.SortFunc(files, func(a, b compareContractFile) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
}

func compareContracts(project, relative string) (string, error) {
	if relative == "" {
		return "", nil
	}
	files, err := compareContractFiles(project, relative)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(files)
	if err != nil {
		return "", err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	err = publishCompareContracts(filepath.Join(project, ".theora", "compare", "contracts"), digest, files)
	return digest, err
}

func publishCompareContracts(parent, digest string, files []compareContractFile) (err error) {
	target := filepath.Join(parent, digest)
	if info, statErr := os.Lstat(target); statErr == nil && info.IsDir() {
		return nil
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".contracts-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	for _, file := range files {
		path := filepath.Join(tmp, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, file.Content, 0600); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		if info, statErr := os.Lstat(target); statErr != nil || !info.IsDir() {
			return err
		}
	}
	return nil
}

func addCompare(ctx context.Context, s *store.Store, data []byte, cfg config.Config, out io.Writer, wake string, catalog func(config.Role) (map[string]map[string]int, error), logger *slog.Logger) (int, error) {
	plan, _, err := parseComparePlan(data, cfg)
	if err != nil {
		return 2, err
	}
	return addComparePlan(ctx, s, plan, data, cfg, out, wake, catalog, logger)
}

func addComparePlan(ctx context.Context, s *store.Store, plan comparePlan, data []byte, cfg config.Config, out io.Writer, wake string, catalog func(config.Role) (map[string]map[string]int, error), logger *slog.Logger) (int, error) {
	lists, err := validateComparePlan(plan, cfg)
	if err != nil {
		return 2, err
	}
	if _, err := s.Goal(ctx, "theora-compare-"+plan.ID); err == nil {
		return 2, &compareIDError{id: plan.ID}
	} else if !errors.Is(err, store.ErrGoalNotFound) {
		return 1, err
	}
	var originals []graph.Task
	var bases []string
	for _, source := range plan.Tasks {
		task, base, err := compareSource(ctx, s, source)
		if err != nil {
			var invalid *compareInputError
			if errors.Is(err, store.ErrTaskNotFound) || errors.As(err, &invalid) {
				return 2, fmt.Errorf("compare source %s: %w", source, err)
			}
			return 1, err
		}
		originals, bases = append(originals, task), append(bases, base)
	}
	roles, code, err := resolveCompareRoles(plan, lists, cfg, catalog, logger)
	if err != nil {
		return code, err
	}
	goal, tasks, edges, err := compareCard(plan, data, originals, bases, roles)
	if err != nil {
		return 2, err
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		return 1, err
	}
	connectProjectWake(cfg.Project.Path, wake)
	goal, err = s.Goal(ctx, goal.ID)
	if err != nil {
		return 1, err
	}
	_, err = fmt.Fprintf(out, lang.Text(lang.Current(), "%s %s: %d쌍 %dTask 등록\n"), goalNumbers(cfg.Project.Path).Label(goal.Seq), goal.ID, len(originals), len(tasks))
	return resultCode(err), err
}
