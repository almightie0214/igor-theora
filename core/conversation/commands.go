package conversation

import (
	"errors"
	"io"
	"os"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

// ProjectCommands lists what the project itself runs to prepare and to check its work.
func (e *Engine) ProjectCommands(id string) ([]string, error) {
	path, err := e.FilePath(id, gate.Filename)
	if err != nil {
		return nil, err
	}
	f, _, err := fileio.OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return nil, err
	}
	definition, err := gate.ParseDefinition(gate.Filename, data)
	if err != nil {
		return nil, err
	}
	return definition.Commands(), nil
}
