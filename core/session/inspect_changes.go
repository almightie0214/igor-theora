package session

import (
	"context"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// ReadChangeTimes keeps the last successful write or edit for each workspace path.
func ReadChangeTimes(ctx context.Context, transcript string, times map[string]time.Time) error {
	for line, err := range transcriptLines(ctx, transcript) {
		if err != nil {
			return err
		}
		var row struct {
			At   time.Time
			Work *WorkFact
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return err
		}
		if row.Work == nil || row.Work.Action != "changed" {
			continue
		}
		path := fileio.NormalizedPath(row.Work.Path)
		if prior, ok := times[path]; !ok || row.At.After(prior) {
			times[path] = row.At
		}
	}
	return nil
}
