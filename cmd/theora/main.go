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
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type arguments struct {
	command, project, branch, provider, account string
	name, clone                                 string
	out, browser                                string
	values                                      []string
	coldStart                                   int
	binary                                      string
	attempt                                     int
	run                                         int64
	newBranch                                   bool
	raw, child, all, start, jsonOutput, design  bool
	calibrate                                   bool
	serve                                       int
	since                                       string
	childArgs                                   []string
	wakeAt                                      string
	stderr                                      io.Writer
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "window" {
		runtime.LockOSThread()
		os.Exit(appWindowRun(os.Stderr))
	}
	hub := &changeHub{}
	store.SetCommitNotifier(hub.commit)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	dir, err := os.Getwd()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("working directory", "error", err)
		os.Exit(1)
	}
	ctx = context.WithValue(ctx, changeHubKey{}, hub)
	os.Exit(execute(ctx, os.Args[1:], dir, os.Stdout, os.Stderr, wakeAddress))
}

func execute(ctx context.Context, args []string, cwd string, out, stderr io.Writer, wakeAt string) int {
	if len(args) == 0 {
		return appLaunch(ctx, cwd, stderr, appLaunchSettings())
	}
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	arg, err := parseArguments(args, cwd)
	if err != nil {
		logger.Error("arguments", "error", err)
		return 2
	}
	arg.wakeAt = wakeAt
	arg.stderr = stderr
	code, err := dispatch(ctx, arg, cwd, out, stderr, logger)
	if err != nil {
		logger.Error(arg.command, "error", err)
	}
	return code
}

func parseArguments(args []string, cwd string) (a arguments, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("%w; 명령 목록과 인자: theora help", err)
		}
	}()
	a = arguments{project: cwd, childArgs: append([]string{"--child"}, args...)}
	fs := flag.NewFlagSet("theora", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&a.project, "project", cwd, "project directory")
	fs.StringVar(&a.name, "name", "", "project name")
	fs.StringVar(&a.clone, "clone", "", "repository address to clone into the project")
	fs.StringVar(&a.branch, "branch", "", "integration branch for project add")
	fs.BoolVar(&a.newBranch, "new-branch", false, "create the branch from HEAD")
	fs.StringVar(&a.provider, "provider", "codex", "authentication provider: codex|claude|xai")
	fs.StringVar(&a.account, "account", "", "account key for logout")
	fs.IntVar(&a.attempt, "attempt", 0, "attempt number")
	fs.Int64Var(&a.run, "run", 0, "run id")
	fs.BoolVar(&a.start, "start", false, "start work with the engine")
	fs.BoolVar(&a.all, "all", false, "test all packages for gate")
	fs.StringVar(&a.out, "out", "", "uicheck capture directory")
	fs.StringVar(&a.browser, "browser", "", "uicheck headless browser executable")
	fs.BoolVar(&a.calibrate, "calibrate", false, "uicheck question calibration")
	fs.IntVar(&a.serve, "serve", 0, "uicheck fixture console port")
	fs.BoolVar(&a.raw, "raw", false, "raw JSON events")
	fs.BoolVar(&a.design, "design", false, "stored Goal design text")
	fs.StringVar(&a.since, "since", "7d", "metrics lookback duration")
	fs.BoolVar(&a.jsonOutput, "json", false, "metrics as JSON")
	fs.BoolVar(&a.child, "child", false, "")
	fs.IntVar(&a.coldStart, "cold-start", 0, "")
	fs.StringVar(&a.binary, "binary", "", "")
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
		if !map[string]bool{"raw": true, "child": true, "all": true, "start": true, "json": true, "calibrate": true, "new-branch": true, "design": true}[name] && !strings.Contains(word, "=") && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	if err := fs.Parse(flags); err != nil {
		return a, err
	}
	if len(words) == 0 {
		return a, errors.New("usage: theora <command>")
	}
	a.command, a.values = commandWords(words)
	err = validateArguments(a, fs)
	if !filepath.IsAbs(a.project) {
		a.project = filepath.Join(cwd, a.project)
	}
	return a, err
}

func validateArguments(a arguments, fs *flag.FlagSet) error {
	if strings.TrimSpace(a.project) == "" {
		return errors.New("--project must not be blank")
	}
	if err := validateCommandValues(a); err != nil {
		return err
	}
	if p, ok := codex.ProviderByID(a.provider); !ok || !p.Login {
		return errors.New("--provider must allow login")
	}
	if (a.command == "start" || a.command == "stop") && len(a.values) > 0 && !controlTarget(a.values[0]) {
		return errors.New("expected <goal>[/<task>]")
	}
	var err error
	fs.Visit(func(f *flag.Flag) {
		allowed := flagAllowed(a.command, f.Name)
		if (f.Name == "child" || f.Name == "binary") && !a.child {
			allowed = false
		}
		if !allowed {
			err = fmt.Errorf("--%s is not valid for %s", f.Name, a.command)
		}
		if map[string]bool{"attempt": a.attempt < 1, "run": a.run < 1}[f.Name] {
			err = fmt.Errorf("--%s must be positive", f.Name)
		}
	})
	if a.command == "retro metrics" || a.command == "retro attempts" {
		_, sinceErr := retroDuration(a.since)
		err = errors.Join(err, sinceErr)
	}
	return errors.Join(err, validateRunFlags(a, fs), validateUICheckFlags(a, fs), projectArguments(a))
}

func validateRunFlags(a arguments, fs *flag.FlagSet) error {
	cold := false
	fs.Visit(func(f *flag.Flag) {
		cold = cold || f.Name == "cold-start"
	})
	if cold && (!a.child || a.coldStart < 1) {
		return errors.New(lang.Text(lang.Current(), "--cold-start에는 내부 자식과 부모 pid가 필요합니다"))
	}
	return nil
}

func validateUICheckFlags(a arguments, fs *flag.FlagSet) error {
	var serve bool
	fs.Visit(func(f *flag.Flag) { serve = serve || f.Name == "serve" })
	if !serve {
		return nil
	}
	if a.serve < 1 || a.serve > 65535 {
		return errors.New("--serve requires a port from 1 to 65535")
	}
	if fs.NFlag() != 1 {
		return errors.New("--serve cannot be used with other flags")
	}
	return nil
}

// Each command has a closed flag set; only the shared data-directory flag is open to every other command.
func flagAllowed(command, name string) bool {
	flags := map[string][]string{
		"window":         {},
		"project add":    {"project", "name", "clone", "branch", "new-branch"},
		"project path":   {"project", "clone"},
		"run":            {"project", "child", "cold-start", "binary", "start"},
		"gate":           {"project", "all"},
		"status":         {"project", "all"},
		"goal show":      {"project", "design"},
		"uicheck":        {"project", "out", "browser", "calibrate", "serve"},
		"retro metrics":  {"project", "since", "json"},
		"retro attempts": {"project", "since", "json"},
		"log":            {"project", "attempt", "run", "raw"},
		"login":          {"project", "provider"},
		"logout":         {"project", "provider", "account"},
	}
	if allowed, ok := flags[command]; ok {
		return slices.Contains(allowed, name)
	}
	return name == "project"
}

func dispatch(ctx context.Context, a arguments, cwd string, out, stderr io.Writer, logger *slog.Logger) (int, error) {
	if a.command == "run" {
		return startRun(ctx, a, out, stderr, logger)
	}
	if code, done, err := dispatchSettingsFree(ctx, a, cwd, out, stderr); done {
		return code, err
	}
	cfg, err := config.Load(filepath.Join(a.project, ".theora", "config", "theora.json"))
	if err != nil {
		return 2, err
	}
	if strings.HasPrefix(a.command, "ui") {
		err = uiCommand(ctx, a.command, cfg.Project.Path, a.wakeAt)
		return resultCode(err), err
	}
	if map[string]bool{"start": true, "stop": true}[a.command] {
		return runControlCommand(ctx, a, cfg.Project.Path, out)
	}
	if a.command == "retro metrics" {
		return retroMetricsCommand(ctx, a, cfg, out, time.Now())
	}
	if a.command == "retro attempts" {
		return retroAttemptsCommand(ctx, a, cfg, out, time.Now())
	}
	if a.command == "usage" || a.command == "usage chat" {
		s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
		if err != nil {
			return 1, err
		}
		if a.command == "usage chat" {
			err = usageChatOutput(ctx, s, a.values[0], out)
		} else {
			err = usageOutput(ctx, s, a.values, out, cfg.Project.Path)
		}
		err = errors.Join(err, s.Close())
		return commandCode(err), err
	}
	if a.command == "goal show" {
		return goalShowCommand(ctx, cfg.Project.Path, a.values[0], a.design, out)
	}
	return databaseWithCompare(ctx, a, cfg, cwd, out, logger)
}

// These commands work without project settings, so a gate worktree without .theora/config still runs uicheck (§10.1).
func dispatchSettingsFree(ctx context.Context, a arguments, cwd string, out, stderr io.Writer, logins ...func(context.Context, string) error) (int, bool, error) {
	switch a.command {
	case "help":
		err := helpOutput(out)
		return resultCode(err), true, err
	case "login", "logout":
		err := authenticate(ctx, a.command, a.provider, a.account, a.project, out, logins...)
		return resultCode(err), true, err
	case "window":
		return appWindowRun(stderr), true, nil
	case "version":
		code, err := versionCommand(out)
		return code, true, err
	case "project add", "project list", "project remove", "project rename", "project path":
		code, err := projectCommand(ctx, a, cwd, out)
		return code, true, err
	case "gate":
		code, err := gateCommand(ctx, a.project, out, a.all)
		return code, true, err
	case "uicheck":
		if _, err := config.HomeDir(); err != nil {
			return 1, true, err
		}
		code, err := uicheckCommand(ctx, a, out)
		return code, true, err
	}
	return 0, false, nil
}

func versionCommand(out io.Writer) (int, error) {
	version := "devel"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		version = info.Main.Version
	}
	_, err := fmt.Fprintln(out, strings.TrimSpace("theora "+version+" "+engine.BinaryRevision()))
	return resultCode(err), err
}

func resultCode(err error) int {
	if err != nil {
		return 1
	}
	return 0
}
