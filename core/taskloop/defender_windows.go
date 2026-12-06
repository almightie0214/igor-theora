package taskloop

import (
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

func (r *run) watchDefender(workspace string) func() {
	seen := make(map[string]bool)
	stop, err := sandbox.WatchDefender(func(d sandbox.Detection, err error) {
		if err != nil {
			fmt.Fprintf(r.opts.Progress, "Defender 이벤트를 읽지 못함: %v\n", err)
			return
		}
		if seen[d.ID] {
			return
		}
		r.commandsMu.Lock()
		matches := d.Concerns([]string{workspace}, r.commands)
		r.commandsMu.Unlock()
		if !matches {
			return
		}
		seen[d.ID] = true
		target := []rune(strings.Join(strings.Fields(d.Path), " "))
		if len(target) > 300 {
			target = append(target[:300], '…')
		}
		choice := "Defender가 막음: " + d.Threat + " " + string(target)
		if d.Process != "" && !strings.EqualFold(d.Process, "Unknown") {
			choice += " (프로세스 " + d.Process + ")"
		}
		reason := "Microsoft Defender가 이 Task의 명령이나 파일을 위협으로 탐지했다(탐지 " + d.ID + "). 명령이 이유 없이 실패하거나 끊겼다면 이것이 원인이다. 탐지된 동작을 재시도하지 말고 다른 방식으로 Task를 진행하라."
		if err := r.decide("decision", "harness", "Defender 탐지", choice, reason); err != nil {
			r.abort(err)
		}
	})
	if err != nil {
		if err := r.decide("decision", "harness", "Defender 감시", "Defender 탐지를 감시하지 못함", err.Error()); err != nil {
			r.abort(err)
		}
		return func() {}
	}
	return stop
}
