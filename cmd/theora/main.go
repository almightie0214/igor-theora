package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

type arguments struct {
	command, project, branch, provider, account string
	values                                      []string
	attempt                                     int
	run                                         int64
	raw, child, all, now, start, jsonOutput     bool
	until, since                                string
	childArgs                                   []string
	wakeAt                                      string
	issues                                      *goalIssues
	stderr                                      io.Writer
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	dir, err := os.Getwd()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("working directory", "error", err)
		os.Exit(1)
	}
	os.Exit(execute(ctx, os.Args[1:], dir, os.Stdout, os.Stderr, wakeAddress))
}

func execute(ctx context.Context, args []string, cwd string, out, stderr io.Writer, wakeAt string, ghChecks ...func(context.Context, string) error) int {
	return executeWithIssues(ctx, args, cwd, out, stderr, wakeAt, nil, ghChecks...)
}

func executeWithIssues(ctx context.Context, args []string, cwd string, out, stderr io.Writer, wakeAt string, issues *goalIssues, ghChecks ...func(context.Context, string) error) int {
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	arg, err := parseArguments(args, cwd)
	if err != nil {
		logger.Error("arguments", "error", err)
		return 2
	}
	arg.wakeAt = wakeAt
	arg.issues, arg.stderr = issues, stderr
	checkGh := ghAuthStatus
	if len(ghChecks) > 0 {
		checkGh = ghChecks[0]
	}
	code, err := dispatch(ctx, arg, cwd, out, stderr, logger, checkGh)
	if err != nil {
		logger.Error(arg.command, "error", err)
	}
	return code
}

func parseArguments(args []string, cwd string) (arguments, error) {
	a := arguments{project: cwd, branch: "main", childArgs: append([]string{"--child"}, args...)}
	fs := flag.NewFlagSet("theora", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&a.project, "project", cwd, "project directory")
	fs.StringVar(&a.branch, "branch", "main", "integration branch")
	fs.StringVar(&a.provider, "provider", "codex", "authentication provider: codex|claude|xai")
	fs.StringVar(&a.account, "account", "", "account key for logout")
	fs.IntVar(&a.attempt, "attempt", 0, "attempt number")
	fs.Int64Var(&a.run, "run", 0, "run id")
	fs.BoolVar(&a.start, "start", false, "start work with the engine")
	fs.StringVar(&a.until, "until", "", "run up to <goal>[/<task>]")
	fs.BoolVar(&a.now, "now", false, "halt current work and wait for a new child")
	fs.BoolVar(&a.all, "all", false, "test all packages for gate")
	fs.BoolVar(&a.raw, "raw", false, "raw JSON events")
	fs.StringVar(&a.since, "since", "7d", "metrics lookback duration")
	fs.BoolVar(&a.jsonOutput, "json", false, "metrics as JSON")
	fs.BoolVar(&a.child, "child", false, "")
	var flags, words []string
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
			words = append(words, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(word, "-") {
			if len(words) == 0 {
				a.childArgs = append(append(append([]string{}, args[:i+1]...), "--child"), args[i+1:]...)
			}
			words = append(words, word)
			continue
		}
		flags = append(flags, word)
		name := strings.TrimLeft(strings.SplitN(word, "=", 2)[0], "-")
		if !map[string]bool{"raw": true, "child": true, "all": true, "now": true, "start": true, "json": true}[name] && !strings.Contains(word, "=") && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	if err := fs.Parse(flags); err != nil {
		return a, err
	}
	if len(words) == 0 {
		return a, errors.New("usage: theora <init|login|logout|goal add|compare add|goal update|goal close|goal issue|goal stop|goal start|run|start|stop|status|log|events compact|task retry|task answer|task tell|task grant|usage|retro metrics|retro attempts|ui|gate|version>")
	}
	a.command, a.values = words[0], words[1:]
	switch a.command {
	case "goal", "task", "events", "ui", "retro", "compare":
		if len(a.values) > 0 {
			a.command += " " + a.values[0]
			a.values = a.values[1:]
		}
	}
	err := validateArguments(a, fs)
	if !filepath.IsAbs(a.project) {
		a.project = filepath.Join(cwd, a.project)
	}
	return a, err
}

func validateArguments(a arguments, fs *flag.FlagSet) error {
	if strings.TrimSpace(a.project) == "" {
		return errors.New("--project must not be blank")
	}
	if strings.TrimSpace(a.branch) == "" {
		return errors.New("--branch must not be blank")
	}
	counts := map[string][2]int{"init": {0, 0}, "login": {0, 0}, "logout": {0, 0}, "run": {0, 0}, "start": {0, 1}, "stop": {0, 0}, "ui": {0, 0}, "ui stop": {0, 0}, "status": {0, 1}, "usage": {0, 1}, "log": {1, 1}, "goal add": {1, 1}, "compare add": {1, 1}, "goal update": {1, 1}, "goal close": {2, 2}, "goal issue": {1, 1}, "goal stop": {1, 1}, "goal start": {1, 1}, "task retry": {1, 1}, "task answer": {2, 2}, "task tell": {2, 2}, "task grant": {2, 2}, "gate": {0, 0}, "events compact": {0, 0}, "retro metrics": {0, 0}, "retro attempts": {0, 0}, "version": {0, 0}}
	count, ok := counts[a.command]
	if !ok || len(a.values) < count[0] || len(a.values) > count[1] {
		return fmt.Errorf("invalid command or arguments for %q", a.command)
	}
	if a.provider != "codex" && a.provider != "claude" && a.provider != "xai" {
		return errors.New("--provider must be codex, claude, or xai")
	}
	if a.command == "start" && len(a.values) > 0 && !controlTarget(a.values[0]) {
		return errors.New("expected <goal>[/<task>]")
	}
	var err error
	fs.Visit(func(f *flag.Flag) {
		allowed := flagAllowed(a.command, f.Name)
		if f.Name == "child" && !a.child {
			allowed = false
		}
		if !allowed {
			err = fmt.Errorf("--%s is not valid for %s", f.Name, a.command)
		}
		if f.Name == "attempt" && a.attempt < 1 || f.Name == "run" && a.run < 1 {
			err = fmt.Errorf("--%s must be positive", f.Name)
		}
	})
	if a.command == "retro metrics" || a.command == "retro attempts" {
		_, sinceErr := retroDuration(a.since)
		err = errors.Join(err, sinceErr)
	}
	return errors.Join(err, validateRunFlags(a, fs))
}

func validateRunFlags(a arguments, fs *flag.FlagSet) error {
	start, until := false, false
	fs.Visit(func(f *flag.Flag) {
		start = start || f.Name == "start"
		until = until || f.Name == "until"
	})
	if start && until {
		return errors.New("--start and --until cannot be used together")
	}
	if until && !controlTarget(a.until) {
		return errors.New("--until requires <goal>[/<task>]")
	}
	return nil
}

func flagAllowed(command, name string) bool {
	switch command {
	case "run":
		return map[string]bool{"project": true, "child": true, "start": true, "until": true}[name]
	case "stop":
		return map[string]bool{"project": true, "now": true}[name]
	case "gate", "status":
		return map[string]bool{"project": true, "all": true}[name]
	case "retro metrics", "retro attempts":
		return map[string]bool{"project": true, "since": true, "json": true}[name]
	case "init":
		return map[string]bool{"project": true, "branch": true}[name]
	case "log":
		return name == "project" || name == "attempt" || name == "run" || name == "raw"
	case "login":
		return name == "project" || name == "provider"
	case "logout":
		return name == "project" || name == "provider" || name == "account"
	default:
		return name == "project"
	}
}

func dispatch(ctx context.Context, a arguments, cwd string, out, stderr io.Writer, logger *slog.Logger, checkGh func(context.Context, string) error) (int, error) {
	switch a.command {
	case "version":
		return versionCommand(out)
	case "init":
		err := initialize(a, cwd)
		if err == nil {
			err = draftGate(a.project, out)
		}
		return resultCode(err), err
	case "gate":
		return gateCommand(ctx, a.project, out, a.all)
	case "events compact":
		return eventsCompact(ctx, a.project, out, stderr)
	}
	cfg, err := config.Load(filepath.Join(a.project, ".theora", "config", "theora.json"))
	if err != nil {
		return 2, err
	}
	if strings.HasPrefix(a.command, "ui") {
		err = uiCommand(ctx, a.command, cfg.Project.Path, a.wakeAt)
		return resultCode(err), err
	}
	if a.command == "run" {
		return startRun(ctx, cfg, a, out, stderr, logger, checkGh)
	}
	if map[string]bool{"login": true, "logout": true}[a.command] {
		err = authenticate(ctx, a.command, a.provider, a.account, cfg.Project.Path, out)
		return resultCode(err), err
	}
	if map[string]bool{"start": true, "stop": true}[a.command] {
		return runControlCommand(ctx, a, cfg.Project.Path, out, 60*time.Second)
	}
	if a.command == "retro metrics" {
		return retroMetricsCommand(ctx, a, cfg, out, time.Now())
	}
	if a.command == "retro attempts" {
		return retroAttemptsCommand(ctx, a, cfg, out, time.Now())
	}
	if a.command == "usage" {
		s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
		if err != nil {
			return 1, err
		}
		err = usageOutput(ctx, s, a.values, out, cfg.Project.Path)
		err = errors.Join(err, s.Close())
		return commandCode(err), err
	}
	return databaseWithCompare(ctx, a, cfg, cwd, out, logger)
}

func versionCommand(out io.Writer) (int, error) {
	version := "devel"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		version = info.Main.Version
	}
	_, err := fmt.Fprintln(out, "theora "+version)
	return resultCode(err), err
}

func resultCode(err error) int {
	if err != nil {
		return 1
	}
	return 0
}

func initialize(a arguments, cwd string) (err error) {
	path := filepath.Join(a.project, ".theora", "config", "theora.json")
	if _, err := os.Lstat(path); err == nil {
		return errors.New("config already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	cfg := config.Default(a.project, config.DefaultRoles(cwd))
	cfg.Project.Branch = a.branch
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	// Serialize init callers without exposing an empty configuration to readers.
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("config initialization already active or inaccessible: %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(lock.Name())) }()
	if err := lock.Close(); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("config already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return config.Save(path, cfg)
}
