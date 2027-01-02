package theora

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/speech"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// Main dispatches both executables before starting the window system.
// A child always inherits the same stdin, stdout and stderr wiring.
func Main(window func([]string) error) error {
	if window != nil {
		home, err := config.InstalledHome()
		if err != nil {
			return lang.Errorf("theora-app.exe를 홈의 bin 폴더에 두세요.\n%w", err)
		}
		if err = os.Setenv("THEORA_HOME", home); err != nil {
			return err
		}
	}
	lang.Set(config.CurrentLanguage())
	args := os.Args[1:]
	if window != nil && (len(args) == 0 || !slices.Contains([]string{"run", cleanupCommand, speech.SpeakerCommand}, args[0])) {
		return window(args)
	}

	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), lang.Say("usage: theora console [--port N] | console link | task add <file> [T-번호] | task diff T-번호 | task confirm-unpushed T-번호 결과커밋 원격커밋 | task apply|discard T-번호 검토번호 | task limits T-번호 --max-tokens N --max-cost-usd 금액 --max-seconds N | run <task-id> | status [task-id] | measure <transcript.jsonl> | tell <task-id> <내용…> | login <provider> [--device-code] | logout <계정> | models [provider]"))
	}
	flag.Parse()
	args = flag.Args()
	home, profile, err := Locate(args)
	if err == nil {
		err = Command(context.Background(), args, home, profile, nil, os.Stdout)
	}
	if err == flag.ErrHelp {
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	return nil
}

// Locate finds, once per process, the Theora home and the user profile a command line
// runs with. Built-in providers need no home to register credentials.
func Locate(args []string) (home, profile string, err error) {
	if err := checkArgs(args); err != nil {
		return "", "", err
	}
	if args[0] == "measure" || args[0] == speech.SpeakerCommand {
		return "", "", nil
	}
	if profile, err = config.Profile(); err != nil || args[0] == "login" && !strings.HasPrefix(args[1], "custom:") {
		return "", profile, err
	}
	home, err = config.HomeDir()
	if err == nil {
		err = config.ConfigureTools(home)
	}
	return home, profile, err
}

// Command runs a command line against home and the user profile, both absolute.
func Command(ctx context.Context, args []string, home, profile string, client *http.Client, out io.Writer) error {
	if err := checkArgs(args); err != nil {
		return err
	}
	if args[0] == "measure" {
		return session.Measure(ctx, args[1], out)
	}
	if args[0] == cleanupCommand {
		return watchConsole(home, profile)
	}
	if args[0] == speech.SpeakerCommand {
		return speech.RunSpeaker(args[1], os.Stdin, out)
	}
	ctx, stop := commandContext(ctx, args[0])
	defer stop()
	if args[0] == "login" {
		return login(ctx, home, profile, args[1], len(args) == 3)
	}
	if linkCommand(args) {
		return printLogin(ctx, home, out)
	}
	if _, err := taskloop.PrepareHome(home); err != nil {
		return err
	}
	if args[0] == "console" {
		return consoleCommand(ctx, home, profile, args[1:], client)
	}
	return databaseCommand(ctx, args, home, profile, client, out)
}

func databaseCommand(ctx context.Context, args []string, home, profile string, client *http.Client, out io.Writer) error {
	open := store.OpenExisting
	if args[0] == "task" || args[0] == "models" {
		open = store.Open
	}
	db, err := open(home)
	if err != nil {
		return err
	}
	if db != nil {
		defer db.Close()
	}
	if args[0] == "status" {
		if err := status(ctx, args[1:], db, out); err != nil || len(args) > 1 {
			return err
		}
		return accountStatus(ctx, home, profile, db, out)
	}
	if args[0] == "logout" {
		return logoutCommand(ctx, home, profile, db, args[1], out)
	}
	if db == nil {
		return lang.Errorf("없는 Task: %s", args[1])
	}
	return execute(ctx, args, home, profile, db, client, out)
}

func commandContext(ctx context.Context, command string) (context.Context, func()) {
	if command == "console" {
		return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	}
	return signal.NotifyContext(ctx, os.Interrupt)
}

func linkCommand(args []string) bool {
	return len(args) == 2 && args[0] == "console" && args[1] == "link"
}

func checkArgs(args []string) error {
	if reportsStart(args) {
		return nil
	}
	if len(args) == 0 {
		return flag.ErrHelp
	}
	switch args[0] {
	case "console", cleanupCommand:
		return nil
	case "task":
		if taskAddCommand(args) || controlCommand(args) {
			return nil
		}
	case "run", "login", "logout", "measure", speech.SpeakerCommand:
		if len(args) == 2 || slices.Equal(args, []string{"login", "codex", "--device-code"}) {
			return nil
		}
	case "status", "models":
		if len(args) <= 2 {
			return nil
		}
	case "tell":
		if len(args) >= 3 && strings.TrimSpace(strings.Join(args[2:], " ")) != "" {
			return nil
		}
		return lang.Errorf("tell 내용을 입력하세요")
	}
	return flag.ErrHelp
}

func taskAddCommand(args []string) bool {
	return (len(args) == 3 || len(args) == 4 && validTaskNumber(args[3])) && args[1] == "add"
}

func validTaskNumber(id string) bool {
	number, err := strconv.ParseUint(strings.TrimPrefix(id, "T-"), 10, 63)
	return err == nil && number != 0 && id == fmt.Sprintf("T-%d", number)
}

func execute(ctx context.Context, args []string, home, profile string, db *store.Store, client *http.Client, out io.Writer) error {
	switch args[0] {
	case "task":
		if args[1] != "add" {
			return controlCLI(ctx, args, home, profile, db, client, out)
		}
		task, err := taskloop.Load(args[2])
		if err != nil {
			return err
		}
		if len(args) == 4 {
			task.ID = args[3]
		}
		msg, err := taskloop.Add(ctx, &task, db, home)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, task.ID, msg)
		return err
	case "tell":
		state, err := db.Tell(args[1], strings.Join(args[2:], " "))
		if err != nil {
			return err
		}
		when := lang.Say("다음 run의 첫 총괄 모델 요청 전에 전달합니다.")
		if state == "running" || state == "landing" {
			when = lang.Say("총괄 모델의 다음 요청 전에 전달합니다. 실행이 끊겼으면 다음 run의 첫 요청 전에 전달합니다.")
		}
		_, err = fmt.Fprintln(out, when)
		return err
	case "run":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		opts := taskloop.Options{Home: home, Profile: profile, WorkerExe: filepath.Join(filepath.Dir(exe), workerName), Store: db, Client: client, Progress: os.Stderr}
		if reportsStart(args) {
			return runReportingStart(ctx, args[1], opts, out)
		}
		return taskloop.Run(ctx, args[1], opts)
	default:
		filter := ""
		if len(args) == 2 {
			filter = args[1]
		}
		roles, err := provider.LoadWork(ctx, home, profile, os.Stderr, client, db)
		if err = cmp.Or(err, roles.Unread); err != nil {
			return err
		}
		return roles.RefreshModels(ctx, filter, out)
	}
}

func login(ctx context.Context, home, profile, name string, device bool) error {
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return err
	}
	if codex.IsSubscription(name) {
		return provider.LoginSubscription(ctx, dir, name, device, nil, func(url, code string) error {
			_, err := fmt.Fprintln(os.Stderr, strings.TrimSpace(url+" "+code))
			return err
		})
	}
	p, ok := codex.ProviderByID(name)
	if strings.HasPrefix(name, "custom:") || strings.HasPrefix(name, "acp:") {
		registry, err := provider.Providers(home)
		if err != nil {
			return err
		}
		p, ok = registry.Find(name)
	}
	if !ok {
		return lang.Errorf("알 수 없는 제공자: %s", name)
	}
	if p.Transport() == "cli" {
		return provider.Login(ctx, dir, p, os.Stdin, os.Stderr)
	}
	restore, err := hideInput(os.Stdin)
	if err != nil {
		return err
	}
	defer restore()
	return provider.Login(ctx, dir, p, os.Stdin, os.Stderr)
}
