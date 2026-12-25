package theora

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// What leaves this computer in a file or a text says only what is known to hold no secret. No look of a key is sought in
// it: a password looks like any word.

// outgoing puts sign in the place of all that others wrote. folders are Theora's own.
type outgoing struct {
	lang    lang.Language
	sign    string
	folders []string
}

// fixed are errors whose words no one but the program or Go chose.
var fixed = []error{context.Canceled, context.DeadlineExceeded, io.EOF, io.ErrUnexpectedEOF, fs.ErrExist, fs.ErrNotExist, fs.ErrPermission, os.ErrDeadlineExceeded, os.ErrProcessDone, net.ErrClosed, exec.ErrNotFound}

// error keeps of an error Theora's own sentences with the numbers in them, and what the system says by its codes. The
// words of a server, an agent or a program go, and so do the commands and addresses that a sentence names.
func (o outgoing) error(err error) string {
	switch e := err.(type) {
	case *lang.Text:
		return e.With(o.value).In(o.lang)
	case lang.List:
		return o.each(e, " · ")
	case interface{ Unwrap() []error }:
		return o.each(e.Unwrap(), ": ")
	}
	if text := o.system(err); text != "" {
		return text
	}
	if inner := errors.Unwrap(err); inner != nil {
		text := o.error(inner)
		if strings.HasPrefix(text, o.sign) { // One sign tells of all the words before.
			return text
		}
		return o.sign + ": " + text
	}
	if i := slices.IndexFunc(fixed, func(own error) bool { return errors.Is(err, own) }); i >= 0 {
		return fixed[i].Error()
	}
	return o.sign
}

// system tells an error of the system or of Go's own parts, and nothing for another.
func (o outgoing) system(err error) string {
	switch e := err.(type) {
	case syscall.Errno, *exec.ExitError, *json.SyntaxError:
		return e.Error()
	case *fs.PathError:
		return fmt.Sprintf("%s %s: %s", e.Op, o.value(e.Path), o.error(e.Err))
	case *os.LinkError:
		return fmt.Sprintf("%s %s %s: %s", e.Op, o.value(e.Old), o.value(e.New), o.error(e.Err))
	case *os.SyscallError:
		return e.Syscall + ": " + o.error(e.Err)
	case *net.OpError:
		return e.Op + " " + e.Net + ": " + o.error(e.Err)
	case *url.Error:
		return e.Op + " " + shownAddress(e.URL, o.sign) + ": " + o.error(e.Err)
	case *net.DNSError:
		return "DNS " + e.Name
	case interface{ Code() int }: // SQLite
		return fmt.Sprintf("%s %d", reflect.TypeOf(err), e.Code())
	}
	return ""
}

func (o outgoing) each(errs []error, between string) string {
	texts := make([]string, len(errs))
	for i, err := range errs {
		texts[i] = o.error(err)
	}
	return strings.Join(texts, between)
}

var (
	taskNumber = regexp.MustCompile(`^T-\d+$`)
	pathRest   = regexp.MustCompile(`^[\w.:\\/-]*$`)
)

// ownName is a name in a sentence that is no secret, such as the one a person gave a server.
type ownName string

// value keeps a number, a name of that kind, the number of a Task, and a path in Theora's own folders.
func (o outgoing) value(v any) any {
	switch v := v.(type) {
	case error:
		return o.error(v)
	case ownName:
		return v
	}
	if kind := reflect.ValueOf(v).Kind(); kind >= reflect.Bool && kind <= reflect.Complex128 {
		return v
	}
	text := fmt.Sprint(v)
	if taskNumber.MatchString(text) || slices.ContainsFunc(o.folders, func(folder string) bool {
		rest, own := strings.CutPrefix(text, filepath.Clean(folder))
		return own && pathRest.MatchString(rest)
	}) {
		return text
	}
	return o.sign
}

var (
	// valueless is a word of a command that carries no value: the name of an option, or what programs call their own parts.
	valueless = regexp.MustCompile(`^(?:-[A-Za-z]|--[a-z][a-z-]*|/[cC]|npx|uvx|bunx|acp|mcp|run|serve|start|stdio)$`)
	// fetcher runs a package whose name follows.
	fetcher     = regexp.MustCompile(`(?i)^(?:npx|uvx|bunx)(?:\.cmd|\.exe)?$`)
	packageName = regexp.MustCompile(`^@?[\w.-]+(?:/[\w.-]+)?(?:(?:@|==)[\w.-]+)?$`)
	// commonPath has only words that the addresses of such services share.
	commonPath = regexp.MustCompile(`^(?:/(?:api|beta|mcp|openai|sse|v\d{1,2}))*/?$`)
)

// shownServer is the only way by which a server goes into a file of settings. The values of its variables and its token
// are empty there. The names of the variables are such, or the server would be none that is read.
func shownServer(s config.MCPServer, sign string) movedServer {
	shown := movedServer{External: s.External, Command: shownCommand(s.Command, sign), Env: map[string]string{}, URL: shownAddress(s.URL, sign), Tools: s.Tools}
	for name := range s.Env {
		shown.Env[name] = ""
	}
	if s.Token != "" {
		shown.Token = new("")
	}
	return shown
}

// shownProvider has an agent or an address of the person's go the way of a server.
func shownProvider(p config.CustomProvider, sign string) config.CustomProvider {
	if p.Command == "" {
		p.BaseURL = shownServer(config.MCPServer{URL: p.BaseURL}, sign).URL
		return p
	}
	command := shownServer(config.MCPServer{Command: append([]string{p.Command}, p.Args...)}, sign).Command
	p.Command, p.Args = command[0], command[1:]
	return p
}

// shownCommand keeps of a command which program it starts, its options, and the package that npx and the like fetch.
func shownCommand(args []string, sign string) []string {
	shown := make([]string, len(args))
	fetches := false
	for i, arg := range args {
		switch {
		case valueless.MatchString(arg) || fetches && packageName.MatchString(arg):
			shown[i] = arg
		case i == 0:
			shown[i] = shownProgram(arg, sign)
		default:
			shown[i] = sign
		}
		fetches = fetcher.MatchString(shown[i]) || fetches && (arg == "-y" || arg == "--yes")
	}
	return shown
}

// shownProgram keeps the name of a program that is on this computer, without its folder. What leads to none may be a whole
// command line that was written there.
func shownProgram(program, sign string) string {
	if _, err := exec.LookPath(program); err != nil {
		return sign
	}
	return filepath.Base(program)
}

// shownAddress keeps of an address the server it leads to. A name and password, a path of its own and a query go.
func shownAddress(address, sign string) string {
	u, err := url.Parse(address)
	switch {
	case address == "":
		return ""
	case err != nil || u.Host == "":
		return sign
	}
	path := u.EscapedPath()
	if !commonPath.MatchString(path) {
		path = "/" + sign
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		path += "?" + sign
	}
	return u.Scheme + "://" + u.Host + path
}
