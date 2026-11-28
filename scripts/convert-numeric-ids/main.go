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
	fs.StringVar(&projectDir, "project", "", "project directory to convert")
	fs.StringVar(&homeDir, "home", "", "Theora home directory (~/.theora) for home DB and shared lessons")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	projectDir = strings.TrimSpace(projectDir)
	homeDir = strings.TrimSpace(homeDir)
	if fs.NArg() != 0 || (projectDir == "" && homeDir == "") {
		fmt.Fprintln(stderr, "usage: convert-numeric-ids [--project <project-dir>] [--home <theora-home>]")
		return 2
	}
	var err error
	if projectDir == "" {
		err = convertHome(ctx, homeDir, stdout)
	} else {
		err = convertProject(ctx, projectDir, homeDir, stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "convert-numeric-ids: %v\n", err)
		return 1
	}
	return 0
}

func convertHome(ctx context.Context, homeDir string, out io.Writer) error {
	return convertHomeWith(ctx, homeDir, out, migrationHooks{})
}

func convertHomeWith(ctx context.Context, homeDir string, out io.Writer, hooks migrationHooks) error {
	absHome, err := resolveExistingDir(homeDir, "home")
	if err != nil {
		return err
	}
	staged, cleanup, err := stageHomeDatabase(ctx, absHome, true)
	if err != nil {
		return err
	}
	defer cleanup()
	dbTx := &dbTransaction{hook: hooks.replaceDB}
	if err := dbTx.replaceOne(staged.dstPath, staged.targetPath); err != nil {
		return errors.Join(err, dbTx.rollback())
	}
	dbTx.commit()
	if out != nil {
		fmt.Fprintf(out, "converted home %s: %d quotas, %d quota observations\n", absHome, staged.plan.quotas, staged.plan.quotaObservations)
	}
	return nil
}

func convertProject(ctx context.Context, projectDir, homeDir string, out io.Writer) error {
	return convertProjectWith(ctx, projectDir, homeDir, out, migrationHooks{})
}

func convertProjectWith(ctx context.Context, projectDir, homeDir string, out io.Writer, hooks migrationHooks) error {
	absProject, err := resolveExistingDir(projectDir, "project")
	if err != nil {
		return err
	}
	dbPath := filepath.Join(absProject, ".theora", "data", "core.sqlite3")
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("open project database: %w", err)
	}
	absHome, stagedHome, cleanupHome, err := prepareHomeForProject(ctx, absProject, homeDir)
	if err != nil {
		return err
	}
	if cleanupHome != nil {
		defer cleanupHome()
	}
	repo, err := openProjectRepo(ctx, absProject)
	if err != nil {
		return err
	}
	publishedWiki, err := readPublishedWiki(ctx, repo)
	if err != nil {
		return err
	}
	stagedProject, cleanupProject, err := stageProjectDatabase(ctx, dbPath, publishedWiki)
	if err != nil {
		return err
	}
	defer cleanupProject()
	if err := applyMigration(ctx, repo, absProject, absHome, stagedProject, stagedHome, hooks); err != nil {
		return err
	}
	if out != nil {
		if stagedHome != nil {
			fmt.Fprintf(out, "converted %s: %d goals, %d tasks, %d drafts (home %s: %d quotas, %d quota observations)\n",
				absProject, stagedProject.plan.userGoals, stagedProject.plan.userTasks, len(stagedProject.plan.draftMap),
				absHome, stagedHome.plan.quotas, stagedHome.plan.quotaObservations)
		} else {
			fmt.Fprintf(out, "converted %s: %d goals, %d tasks, %d drafts\n",
				absProject, stagedProject.plan.userGoals, stagedProject.plan.userTasks, len(stagedProject.plan.draftMap))
		}
	}
	return nil
}

func resolveExistingDir(dir, label string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve %s path: %w", label, err)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s directory unavailable: %s", label, abs)
	}
	return abs, nil
}

func prepareHomeForProject(ctx context.Context, absProject, homeDir string) (string, *stagedDB, func(), error) {
	if strings.TrimSpace(homeDir) == "" {
		return "", nil, nil, nil
	}
	absHome, err := resolveExistingDir(homeDir, "home")
	if err != nil {
		return "", nil, nil, err
	}
	if sameFilePath(filepath.Join(absProject, ".theora"), absHome) {
		return "", nil, nil, errors.New("home directory cannot be the project's .theora directory")
	}
	staged, cleanup, err := stageHomeDatabase(ctx, absHome, false)
	if err != nil {
		return "", nil, nil, err
	}
	return absHome, staged, cleanup, nil
}

// applyMigration executes Git ref/worktree migration, disk asset migration, and atomic DB
// replacement (project DB and optional home DB) as one reversible unit; any error rolls back
// all prior changes in reverse order.
func applyMigration(ctx context.Context, repo *gitops.Repo, absProject, absHome string, projectDB, homeDB *stagedDB, hooks migrationHooks) error {
	if err := checkAssetConflicts(absProject, projectDB.plan); err != nil {
		return err
	}
	gitMig, err := repo.MigrateNumericRefs(ctx, projectDB.plan.lookupGoal, projectDB.plan.lookupTask, projectDB.plan.dropWikiRuns)
	if err != nil {
		return err
	}
	assetTx, err := convertAssets(absProject, absHome, projectDB.plan)
	if err != nil {
		return errors.Join(err, assetTx.rollback(), gitMig.Rollback(ctx))
	}
	dbTx := &dbTransaction{hook: hooks.replaceDB}
	if err := dbTx.replaceOne(projectDB.dstPath, projectDB.targetPath); err != nil {
		return errors.Join(err, dbTx.rollback(), assetTx.rollback(), gitMig.Rollback(ctx))
	}
	if homeDB != nil {
		if err := dbTx.replaceOne(homeDB.dstPath, homeDB.targetPath); err != nil {
			return errors.Join(err, dbTx.rollback(), assetTx.rollback(), gitMig.Rollback(ctx))
		}
	}
	dbTx.commit()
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
