package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

type migrationHooks struct {
	replaceDB func(newDB, targetDB string) error
}

func main() {
	os.Exit(runCLI(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("convert-numeric-ids", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var projectDir, homeDir string
	fs.StringVar(&projectDir, "project", "", "project directory to convert (required)")
	fs.StringVar(&homeDir, "home", "", "optional Theora home directory containing shared lessons")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || strings.TrimSpace(projectDir) == "" {
		fmt.Fprintln(stderr, "usage: convert-numeric-ids --project <project-dir> [--home <theora-home>]")
		return 2
	}
	if err := convertProject(ctx, projectDir, homeDir, stdout); err != nil {
		fmt.Fprintf(stderr, "convert-numeric-ids: %v\n", err)
		return 1
	}
	return 0
}

func convertProject(ctx context.Context, projectDir, homeDir string, out io.Writer) error {
	return convertProjectWith(ctx, projectDir, homeDir, out, migrationHooks{})
}

func convertProjectWith(ctx context.Context, projectDir, homeDir string, out io.Writer, hooks migrationHooks) error {
	absProject, err := filepath.Abs(projectDir)
	if err != nil {
		return fmt.Errorf("resolve project path: %w", err)
	}
	info, err := os.Stat(absProject)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("project directory unavailable: %s", absProject)
	}
	dbPath := filepath.Join(absProject, ".theora", "data", "core.sqlite3")
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("open project database: %w", err)
	}
	repo, err := openProjectRepo(ctx, absProject)
	if err != nil {
		return err
	}
	publishedWiki, err := readPublishedWiki(ctx, repo)
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp(filepath.Dir(dbPath), ".convert-numeric-ids-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	srcCopy := filepath.Join(workDir, "src.sqlite3")
	if err := copySQLiteFiles(dbPath, srcCopy); err != nil {
		return err
	}
	dstPath := filepath.Join(workDir, "v4.sqlite3")
	plan, err := convertDatabase(ctx, srcCopy, dstPath, publishedWiki)
	if err != nil {
		return err
	}
	if err := applyMigration(ctx, repo, absProject, homeDir, dstPath, dbPath, plan, hooks); err != nil {
		return err
	}
	if out != nil {
		fmt.Fprintf(out, "converted %s: %d goals, %d tasks, %d drafts\n", absProject, plan.userGoals, plan.userTasks, len(plan.draftMap))
	}
	return nil
}

// applyMigration executes Git ref/worktree migration, disk asset migration, and atomic DB
// replacement as one reversible unit; any error rolls back all prior changes in reverse order.
func applyMigration(ctx context.Context, repo *gitops.Repo, absProject, homeDir, dstPath, dbPath string, plan *migrationPlan, hooks migrationHooks) error {
	if err := checkAssetConflicts(absProject, plan); err != nil {
		return err
	}
	gitMig, err := repo.MigrateNumericRefs(ctx, plan.lookupGoal, plan.lookupTask, plan.dropWikiRuns)
	if err != nil {
		return err
	}
	assetTx, err := convertAssets(absProject, homeDir, plan)
	if err != nil {
		return errors.Join(err, assetTx.rollback(), gitMig.Rollback(ctx))
	}
	replace := hooks.replaceDB
	if replace == nil {
		replace = replaceDatabase
	}
	if err := replace(dstPath, dbPath); err != nil {
		return errors.Join(err, assetTx.rollback(), gitMig.Rollback(ctx))
	}
	return nil
}

func openProjectRepo(ctx context.Context, projectDir string) (*gitops.Repo, error) {
	branch := readProjectBranch(projectDir)
	if branch == "" {
		_, detected, failures := gitops.InspectProject(ctx, projectDir)
		if len(failures) > 0 {
			return nil, fmt.Errorf("inspect git repository: %w", errors.Join(failures...))
		}
		branch = detected
	}
	if branch == "" {
		return nil, errors.New("could not determine repository integration branch")
	}
	return gitops.Open(ctx, projectDir, branch)
}

func readProjectBranch(projectDir string) string {
	data, err := os.ReadFile(filepath.Join(projectDir, ".theora", "config", "theora.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		Project struct {
			Branch string `json:"branch"`
		} `json:"project"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Project.Branch)
}

func readPublishedWiki(ctx context.Context, repo *gitops.Repo) (map[string]bool, error) {
	head, err := repo.IntegrationHead(ctx)
	if err != nil {
		head, err = repo.Head(ctx)
		if err != nil {
			return nil, fmt.Errorf("read git head for wiki history: %w", err)
		}
	}
	goals, _, err := repo.WikiHistory(ctx, head)
	if err != nil {
		return nil, fmt.Errorf("read wiki history: %w", err)
	}
	return goals, nil
}

func copySQLiteFiles(srcDB, dstDB string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(srcDB + suffix)
		if errors.Is(err, os.ErrNotExist) && suffix != "" {
			continue
		}
		if err != nil {
			return fmt.Errorf("copy database%s: %w", suffix, err)
		}
		if err := os.WriteFile(dstDB+suffix, data, 0600); err != nil {
			return fmt.Errorf("write temp database%s: %w", suffix, err)
		}
	}
	return nil
}

// Replace core.sqlite3 atomically and remove stale v3 WAL/SHM sidecars so SQLite never replays v3 frames.
func replaceDatabase(newDB, targetDB string) error {
	sidecars := []string{targetDB + "-wal", targetDB + "-shm"}
	moved := make([]string, 0, len(sidecars))
	for _, side := range sidecars {
		if _, err := os.Stat(side); errors.Is(err, os.ErrNotExist) {
			continue
		}
		backup := side + ".v3bak"
		if err := fileio.Rename(side, backup); err != nil {
			return errors.Join(fmt.Errorf("move sidecar %s: %w", filepath.Base(side), err), restoreSidecars(moved))
		}
		moved = append(moved, side)
	}
	if err := fileio.Rename(newDB, targetDB); err != nil {
		return errors.Join(fmt.Errorf("replace database: %w", err), restoreSidecars(moved))
	}
	for _, side := range moved {
		_ = os.Remove(side + ".v3bak")
	}
	return nil
}

func restoreSidecars(moved []string) error {
	var err error
	for _, side := range moved {
		err = errors.Join(err, fileio.Rename(side+".v3bak", side))
	}
	return err
}
