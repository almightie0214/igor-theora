package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const goModule = "github.com/almightie0214/igor-theora"
const goRootSymbol = goModule + "/core/config.BuildSourceRoot"

// GoBuildArgs separates compiler paths from the checkout used for contracts.
// env is the complete environment that the command will receive.
func GoBuildArgs(dir string, argv, env []string) ([]string, error) {
	command, start, work, err := goBuildCommand(dir, argv)
	if err != nil || command == 0 {
		return argv, err
	}
	if argv[command] != "list" && !goCompiles(argv[command], nil) {
		return argv, nil
	}
	root, err := goModuleRoot(work)
	if err != nil || root == "" {
		return argv, err
	}
	inherited, err := goInheritedArgs(env)
	if err != nil {
		return nil, err
	}
	if !goCompiles(argv[command], append(inherited, argv[start:]...)) {
		return argv, nil
	}
	flags, err := goLinkArgs(inherited, root, "build")
	if err != nil {
		return nil, err
	}
	args, err := goLinkArgs(argv[start:], root, argv[command])
	if err != nil {
		return nil, err
	}
	return args.compose(argv[:start], flags, root)
}

func (args goLinks) compose(command []string, flags goLinks, root string) ([]string, error) {
	if !args.pathSet {
		args.trimpath = !flags.pathSet || flags.trimpath
	}
	if !args.trimpath {
		return nil, fmt.Errorf("Go -trimpath conflicts with shared compilation")
	}
	var prefix []string
	if !args.pathSet {
		prefix = append(prefix, "-trimpath")
	}
	if !flags.global && !args.global {
		link, err := goRootLink("", root)
		if err != nil {
			return nil, err
		}
		prefix = append(prefix, "-ldflags="+link)
	}
	for _, inheritedFlag := range flags.links {
		if !slices.Contains(args.links, inheritedFlag) {
			prefix = append(prefix, "-ldflags="+inheritedFlag)
		}
	}
	out := append([]string(nil), command...)
	out = append(out, prefix...)
	out = append(out, args.argv...)
	return out, nil
}

func goInheritedArgs(env []string) ([]string, error) {
	defaults, err := goBuildDefaults(env)
	if err != nil {
		return nil, err
	}
	inherited, err := goWords(defaults)
	if err != nil {
		return nil, fmt.Errorf("parse GOFLAGS: %w", err)
	}
	return inherited, nil
}

func goBuildCommand(dir string, argv []string) (int, int, string, error) {
	if len(argv) < 2 || (filepath.Base(argv[0]) != "go" && filepath.Base(argv[0]) != "go.exe") {
		return 0, 0, dir, nil
	}
	work, skip, err := goBuildDir(dir, argv[1:])
	if err != nil {
		return 0, 0, dir, err
	}
	command := 1 + skip
	if command >= len(argv) {
		return 0, 0, dir, fmt.Errorf("Go -C requires a command")
	}
	start := command + 1
	if skip == 0 {
		work, skip, err = goBuildDir(work, argv[start:])
		start += skip
	}
	return command, start, work, err
}

func goBuildDir(dir string, argv []string) (string, int, error) {
	if len(argv) == 0 {
		return dir, 0, nil
	}
	name, value, equal := strings.Cut(argv[0], "=")
	if name != "-C" {
		return dir, 0, nil
	}
	size := 1
	if !equal {
		if len(argv) < 2 {
			return dir, 0, fmt.Errorf("Go -C requires a directory")
		}
		value, size = argv[1], 2
	}
	if value == "" {
		return dir, 0, fmt.Errorf("Go -C requires a nonempty directory")
	}
	return goInDir(dir, value), size, nil
}

func goInDir(dir, next string) string {
	if filepath.IsAbs(next) {
		return next
	}
	return filepath.Join(dir, next)
}

func goCompiles(command string, argv []string) bool {
	switch command {
	case "build", "test", "run", "vet":
		return true
	case "list":
		compile := map[string]bool{}
		for i := 0; i < len(argv); i++ {
			name, value, equal := strings.Cut(argv[i], "=")
			name = goFlagName(name)
			if name == "-export" || name == "-compiled" {
				enabled, _ := strconv.ParseBool(value)
				compile[name] = !equal || enabled
			} else if !equal && goFlagValue(name) {
				i++
			}
		}
		return compile["-export"] || compile["-compiled"]
	}
	return false
}

func goModuleRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("locate Go command directory: %w", err)
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("locate Go command directory: %w", err)
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil {
			if IsTheoraModule(data) {
				return dir, nil
			}
			return "", nil
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("read Go module: %w", err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// IsTheoraModule reports whether go.mod content declares the Theora module.
func IsTheoraModule(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		words := strings.Fields(line)
		if len(words) >= 2 && words[0] == "module" {
			module := words[1]
			if strings.HasPrefix(module, `"`) {
				module, _ = strconv.Unquote(module)
			}
			return module == goModule
		}
	}
	return false
}

type goLinks struct {
	argv     []string
	links    []string
	global   bool
	trimpath bool
	pathSet  bool
}

func goLinkArgs(argv []string, root, command string) (goLinks, error) {
	result := goLinks{argv: append([]string(nil), argv...)}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if goFlagName(arg) == "-args" || arg == "--" || (command == "run" && !strings.HasPrefix(arg, "-")) {
			break
		}
		name, value, equal := strings.Cut(arg, "=")
		name = goFlagName(name)
		if name == "-trimpath" {
			var err error
			result.trimpath, err = goTrimpath(value, equal)
			if err != nil {
				return result, err
			}
			result.pathSet = true
			continue
		}
		if name == "-ldflags" {
			var err error
			i, err = result.link(i, root)
			if err != nil {
				return result, err
			}
		} else if !equal && goFlagValue(name) {
			i++
		}
	}
	return result, nil
}

func (result *goLinks) link(i int, root string) (int, error) {
	_, value, equal := strings.Cut(result.argv[i], "=")
	if !equal {
		i++
		if i == len(result.argv) {
			return i, fmt.Errorf("Go -ldflags requires a value")
		}
		value = result.argv[i]
	}
	link, err := goRootLink(value, root)
	if err != nil {
		return i, err
	}
	result.argv[i] = link
	if equal {
		result.argv[i] = "-ldflags=" + link
	}
	result.links = append(result.links, link)
	result.global = result.global || !goLinkPattern(value)
	return i, nil
}

func goTrimpath(value string, equal bool) (bool, error) {
	if !equal {
		return true, nil
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("invalid Go -trimpath value: %w", err)
	}
	return enabled, nil
}

func goFlagName(name string) string {
	if strings.HasPrefix(name, "--") {
		return name[1:]
	}
	return name
}

func goFlagValue(name string) bool {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "-"), "test.")
	return strings.Contains("|asmflags|buildmode|buildvcs|compiler|gccgoflags|gcflags|installsuffix|mod|modfile|overlay|p|pgo|pkgdir|tags|toolexec|o|covermode|coverpkg|exec|run|skip|bench|benchtime|fuzz|fuzztime|fuzzminimizetime|count|cpu|list|parallel|shuffle|timeout|vet|blockprofile|blockprofilerate|coverprofile|cpuprofile|memprofile|memprofilerate|mutexprofile|mutexprofilefraction|outputdir|trace|f|", "|"+name+"|")
}

func goLinkPattern(value string) bool {
	value = strings.TrimSpace(value)
	equal := strings.IndexByte(value, '=')
	space := strings.IndexAny(value, " \t\r\n")
	return !strings.HasPrefix(value, "-") && equal >= 0 && (space < 0 || equal < space)
}

func goRootLink(value, root string) (string, error) {
	value = strings.TrimSpace(value)
	pattern := ""
	if goLinkPattern(value) {
		var tail string
		pattern, tail, _ = strings.Cut(value, "=")
		value = tail
		pattern += "="
	}
	words, err := goWords(value)
	if err != nil {
		return "", fmt.Errorf("parse Go -ldflags: %w", err)
	}
	found := false
	for i := 0; i < len(words); i++ {
		word := words[i]
		if word == "-X" && i+1 < len(words) {
			i++
			word = words[i]
		} else if strings.HasPrefix(word, "-X=") {
			word = strings.TrimPrefix(word, "-X=")
		} else {
			continue
		}
		if strings.HasPrefix(word, goRootSymbol+"=") {
			if word != goRootSymbol+"="+root {
				return "", fmt.Errorf("Go BuildSourceRoot conflicts with command directory")
			}
			found = true
		}
	}
	if !found {
		words = append(words, "-X", goRootSymbol+"="+root)
	}
	for i, word := range words {
		if word == "" || strings.ContainsAny(word, " \t\r\n\"'") {
			quote := `"`
			if strings.Contains(word, quote) {
				quote = "'"
			}
			if strings.Contains(word, quote) {
				return "", fmt.Errorf("Go linker argument cannot contain both quote characters")
			}
			words[i] = quote + word + quote
		}
	}
	return pattern + strings.Join(words, " "), nil
}

// Go's quoted argument syntax does not perform shell expansion or escaping.
func goWords(value string) ([]string, error) {
	var out []string
	for value = strings.TrimSpace(value); value != ""; value = strings.TrimSpace(value) {
		if value[0] == '\'' || value[0] == '"' {
			end := strings.IndexByte(value[1:], value[0])
			if end < 0 {
				return nil, fmt.Errorf("unterminated quoted Go argument")
			}
			out = append(out, value[1:end+1])
			value = value[end+2:]
		} else {
			end := strings.IndexAny(value, " \t\r\n")
			if end < 0 {
				end = len(value)
			}
			out = append(out, value[:end])
			value = value[end:]
		}
	}
	return out, nil
}

func goBuildDefaults(env []string) (string, error) {
	values := make(map[string]string)
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if ok {
			values[key] = value
		}
	}
	if values["GOFLAGS"] != "" {
		return values["GOFLAGS"], nil
	}
	path := values["GOENV"]
	if path == "off" {
		return "", nil
	}
	if path == "" {
		for _, name := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
			if values[name] != os.Getenv(name) {
				return "", fmt.Errorf("cannot locate saved Go settings for a different command environment")
			}
		}
		dir, err := os.UserConfigDir()
		if err != nil || !filepath.IsAbs(dir) {
			return "", fmt.Errorf("cannot locate saved Go settings from command environment")
		}
		path = filepath.Join(dir, "go", "env")
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read saved Go settings: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "GOFLAGS=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "GOFLAGS=")), nil
		}
	}
	return "", nil
}
