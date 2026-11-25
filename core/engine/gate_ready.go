package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
)

var ErrGateUnrunnable = errors.New("gate_unrunnable")

// CheckGateRunnable checks the checkout's definition without running commands.
// Relative paths belong to the attempt worktree and may be made by an earlier command.
func CheckGateRunnable(project string) error {
	data, err := fileio.ReadFile(filepath.Join(project, "theora.gate.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	code := lang.Current()
	if err != nil {
		return fmt.Errorf("%w: %s", ErrGateUnrunnable, fmt.Sprintf(lang.Text(code, "theora.gate.json을 읽거나 해석하지 못했다: %v. 등록 전에 gate를 고친다"), err))
	}
	definition, err := config.ParseGate(data)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrGateUnrunnable, fmt.Sprintf(lang.Text(code, "theora.gate.json을 읽거나 해석하지 못했다: %v. 등록 전에 gate를 고친다"), err))
	}
	seen := make(map[string]bool)
	var missing []string
	for _, argv := range append(definition.CommandArgvs(), definition.Affected) {
		if len(argv) == 0 || seen[argv[0]] {
			continue
		}
		file := argv[0]
		seen[file] = true
		if !filepath.IsAbs(file) && strings.ContainsAny(file, `/\`) {
			continue
		}
		if err := gate.LookPath(file); err != nil {
			missing = append(missing, file)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrGateUnrunnable, fmt.Sprintf(lang.Text(code, "gate 명령 실행 파일을 찾을 수 없다: %s (theora.gate.json). 등록 전에 gate를 고친다"), strings.Join(missing, ", ")))
}
