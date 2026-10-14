package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Materialize only measurement inputs from the immutable base, not inherited edits.
func (e *Engine) measureLineBase(ctx context.Context, commit string) (LineBudget, error) {
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "budget")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return LineBudget{}, err
	}
	root, err := os.MkdirTemp(dir, "base-")
	if err != nil {
		return LineBudget{}, err
	}
	defer os.RemoveAll(root)
	files, err := e.deps.Git.BaseTreeFiles(ctx, commit)
	if err != nil {
		return LineBudget{}, err
	}
	for _, file := range files {
		if !lineSource(file) {
			continue
		}
		if !filepath.IsLocal(file) || filepath.ToSlash(filepath.Clean(file)) != file {
			return LineBudget{}, fmt.Errorf("invalid measurement path %q", file)
		}
		data, err := e.deps.Git.FileAt(ctx, commit, file)
		if err != nil {
			return LineBudget{}, err
		}
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return LineBudget{}, err
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			return LineBudget{}, err
		}
	}
	return e.deps.MeasureLines(root)
}

func lineSource(file string) bool {
	return file == "core/store/schema.sql" || strings.HasSuffix(file, ".go") && (strings.HasPrefix(file, "core/") || strings.HasPrefix(file, "cmd/theora/"))
}

func (e *Engine) codeBudgetPacket(ctx context.Context, a *attemptState, review bool) error {
	if e.deps.MeasureLines == nil {
		return nil
	}
	if a.budgetBase == nil {
		base := a.packetBase
		if base == "" {
			base = a.base
		}
		count, err := e.measureLineBase(ctx, base)
		if err != nil {
			return err
		}
		a.budgetBase = &count
	}
	head, err := e.goalHead(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	data, err := e.deps.Git.FileAt(ctx, head, "theora.budget.json")
	if err != nil {
		return err
	}
	cap, err := e.deps.ReadLineBudget(data)
	if err != nil {
		return err
	}
	var out strings.Builder
	values := a.budgetBase.values()
	keys := []string{"core_lines", "core_package_lines", "cmd_theora_lines", "core_packages", "sqlite_tables"}
	for _, key := range keys {
		limit := cap.values()[key]
		fmt.Fprintf(&out, "%s %s / %s (여유 %s)\n", key, lineNumber(values[key]), lineNumber(limit), lineNumber(limit-values[key]))
	}
	var packages []string
	for name := range a.budgetBase.PackageLines {
		if packageTouches(name, a.task.Touches) {
			packages = append(packages, name)
		}
	}
	sort.Strings(packages)
	for _, name := range packages {
		count := a.budgetBase.PackageLines[name]
		fmt.Fprintf(&out, "%s %s / %s (여유 %s)\n", name, lineNumber(count), lineNumber(cap.CorePackageLines), lineNumber(cap.CorePackageLines-count))
	}
	if review {
		count, err := e.deps.MeasureLines(a.worktree)
		if err != nil {
			return err
		}
		out.WriteString("Task 증가분:\n")
		for _, key := range keys {
			fmt.Fprintf(&out, "%s %+d\n", key, count.values()[key]-values[key])
		}
	}
	out.WriteString("이 상한은 전역 규칙이다. `theora.budget.json`을 고치지 않는다. 넘을 것 같으면 먼저 더 적은 코드로 쓸 수 있는지 보고, 그래도 필요하면 그대로 제출한다 — 엔진이 재서 기록하고 병합 때 상한에 더한다. 표(`sqlite_tables`)·패키지 수(`core_packages`)를 늘리면 Maestro가 판단한다.")
	a.packet.CodeBudget = out.String()
	return nil
}

func (e *Engine) finishTaskPacket(ctx context.Context, a *attemptState) error {
	if err := e.codeBudgetPacket(ctx, a, false); err != nil {
		return err
	}
	return e.goalFixInput(ctx, a)
}

func packageTouches(name string, touches []string) bool {
	for _, touch := range touches {
		touch = strings.TrimSuffix(strings.ToLower(strings.ReplaceAll(touch, `\`, "/")), "/")
		if touch == name || strings.HasPrefix(touch, name+"/") || strings.HasPrefix(name, touch+"/") {
			return true
		}
	}
	return false
}
