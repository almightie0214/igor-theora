package config

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

func HomeDir() (string, error) {
	if home, ok := os.LookupEnv("THEORA_HOME"); ok {
		if !filepath.IsAbs(home) {
			return "", lang.Errorf("THEORA_HOME must be absolute: %q", home)
		}
		return filepath.Clean(home), nil
	}
	return InstalledHome()
}

// InstalledHome binds an installed program to its own bin directory.
func InstalledHome() (string, error) {
	exe, err := os.Executable()
	if err == nil && strings.EqualFold(filepath.Base(filepath.Dir(exe)), "bin") {
		return filepath.Dir(filepath.Dir(exe)), nil
	}
	return "", lang.Errorf("set THEORA_HOME or place the executable in <home>\\bin\\")
}

// Folders that Theora clears when it starts.
const (
	MCPTests      = "mcp-test"      // workers of running tests
	SkillInstalls = "skill-install" // clones and copies of running installs
)

// OwnPlaces gives what only Theora writes in its home: its records, its settings, and the programs it runs outside of the
// sandbox. What it reads there it trusts, so no tool of a conversation writes there. A star stands for any name, and two for
// all that a folder holds. The memories, skills and plugins are not here, for conversations keep them too, nor are the
// checkouts of Tasks, which a person may want a conversation to work on.
func OwnPlaces(home string) []string {
	places := []string{filepath.Join("projects", "*", "*.lock")}
	for _, folder := range []string{"archive", "bin", "config", "data", "git", MCPTests, "node", "npm", "sandbox", "setup", SkillInstalls, "speaker", "voice", "projects/*/conversations", "projects/*/internal.git", "projects/*/runs"} {
		places = append(places, filepath.Join(filepath.FromSlash(folder), "**"))
	}
	for i, place := range places {
		places[i] = filepath.Join(home, place)
	}
	return places
}

// The worker must never inherit read access to these stores from Programs.
func PrivateDirs(home string) []string {
	return []string{filepath.Join(home, "config"), filepath.Join(home, "data"), filepath.Join(home, "projects"), filepath.Join(home, "archive")}
}

// Profile is the user profile folder. Only a program's entry point calls it, once;
// everything below takes the folder it found.
func Profile() (string, error) {
	profile, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return profile, checkProfile(profile)
}

func checkProfile(profile string) error {
	if !filepath.IsAbs(profile) {
		return lang.Errorf("user profile must be absolute: %q", profile)
	}
	return nil
}

// SecretsDir is where the credentials of the given user profile live.
// PlaygroundDir holds the folders of conversations started without a project, one per conversation.
// It lies outside the Theora home, which the sandbox keeps out of write reach.
func PlaygroundDir(profile string) string { return filepath.Join(profile, "theora-playground") }

// IsPlayground reports whether repo is the folder of a conversation started without a project.
func IsPlayground(profile, repo string) bool {
	return profile != "" && repo != "" && fileio.NormalizedPath(filepath.Dir(repo)) == fileio.NormalizedPath(PlaygroundDir(profile))
}

func SecretsDir(profile string) (string, error) {
	if err := checkProfile(profile); err != nil {
		return "", err
	}
	return filepath.Join(profile, ".theora", "secrets"), nil
}

// BrowserProfiles holds what the shared browser keeps while it runs, the cookies of logins among it.
func BrowserProfiles(profile string) (string, error) {
	secrets, err := SecretsDir(profile)
	return filepath.Join(secrets, "browser"), err
}

// ProfileSecrets are credential paths under the user profile, slash-separated.
// Permission rules deny them to tools and the sandbox keeps the worker out.
var ProfileSecrets = []string{".ssh", ".aws", ".azure", ".gnupg", ".config/gh", ".git-credentials", ".netrc", ".claude.json"}

const DefaultCompact = 80

// Settings holds the theora.json values a session needs.
type Settings struct {
	Stall   time.Duration
	Compact int
}

// ReadSettings reads theora.json once; stall is used when no limit is set. With an error it gives the first values.
func ReadSettings(home string, stall time.Duration) (Settings, error) {
	var file struct {
		Minutes *float64 `json:"no_progress_minutes"` // fractions allowed, e.g. 0.5
		Compact *int     `json:"compaction_percent"`
	}
	path := filepath.Join(home, "config", "theora.json")
	_, err := fileio.ReadJSON(path, &file, false)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	first := Settings{Stall: stall, Compact: DefaultCompact}
	if err != nil {
		return first, err
	}
	s := first
	if file.Compact != nil {
		if *file.Compact < 1 || *file.Compact > 100 {
			return first, lang.Errorf("%s: compaction_percent must be between 1 and 100", path)
		}
		s.Compact = *file.Compact
	}
	if n := file.Minutes; n != nil && *n != 0 {
		stall := *n * float64(time.Minute)
		if *n < 0 || stall >= math.MaxInt64 || stall < float64(time.Millisecond) {
			return first, lang.Errorf("%s: no_progress_minutes must be a nonnegative duration in minutes", path)
		}
		s.Stall = time.Duration(stall)
	}
	return s, nil
}

func ReadConsolePort(home string) (uint16, error) {
	var settings struct {
		Port uint16 `json:"console_port"`
	}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &settings, false)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	return settings.Port, err
}

func SaveConsolePort(home string, port uint16) error {
	return saveSetting(home, "console_port", port)
}
