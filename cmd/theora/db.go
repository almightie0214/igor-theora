package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func validateDBFlags(a arguments, fs *flag.FlagSet) error {
	if !strings.HasPrefix(a.command, "db ") {
		return nil
	}
	var home, project, out bool
	fs.Visit(func(f *flag.Flag) {
		home = home || f.Name == "home"
		project = project || f.Name == "project"
		out = out || f.Name == "out"
	})
	if home && project {
		return errors.New("--home and --project are mutually exclusive")
	}
	if out && strings.TrimSpace(a.out) == "" {
		return errors.New("--out must not be blank")
	}
	if a.command == "db restore" && strings.TrimSpace(a.values[0]) == "" {
		return errors.New("backup path must not be blank")
	}
	return nil
}

func dbCommand(a arguments, cwd string, out io.Writer) (int, error) {
	path, err := dbCommandPath(a)
	if err != nil {
		return 1, err
	}
	switch a.command {
	case "db backup":
		var backup string
		backup, err = store.Backup(path, dbLocalPath(cwd, a.out))
		if err == nil {
			_, err = fmt.Fprintf(out, "Backup: %s\n", backup)
		}
	case "db migrate":
		err = dbMigrateOutput(path, out)
	case "db restore":
		err = dbRestoreOutput(path, dbLocalPath(cwd, a.values[0]), out)
	}
	return resultCode(err), err
}

func dbCommandPath(a arguments) (string, error) {
	root := filepath.Join(a.project, ".theora")
	if a.home {
		home, err := config.HomeDir()
		if err != nil {
			return "", err
		}
		root = home
	}
	return filepath.Join(root, "data", "core.sqlite3"), nil
}

func dbLocalPath(cwd, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(cwd, path)
}

func dbMigrateOutput(path string, out io.Writer) error {
	report, err := store.Migrate(path)
	if err != nil {
		return err
	}
	if !report.Migrated {
		_, err = fmt.Fprintf(out, "Database: %s\nSchema v%d is current.\n", path, report.ToVersion)
		return err
	}
	_, err = fmt.Fprintf(out, "Database: %s\nMigrated: v%d -> v%d\nSteps: %s\nBackup: %s\n",
		path, report.FromVersion, report.ToVersion, strings.Join(report.Steps, ", "), report.BackupPath)
	return err
}

func dbRestoreOutput(path, backup string, out io.Writer) error {
	report, err := store.Restore(path, backup)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Restored: %s\nSchema: v%d\nSafety backup: %s\n", path, report.Version, report.BackupPath)
	return err
}
