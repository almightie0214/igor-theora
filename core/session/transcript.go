package session

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

// Only offsets stay resident after a turn leaves the live tail.
type transcript struct {
	compact    int
	lastNotice int   // Highest numbered harness message already written.
	historyEnd int64 // End of the history section committed by the last memory record.
	file       *os.File
	ends       []int64
	trail      trail              // The rows the conversation went back over.
	stripped   map[int]codex.Item // Attachments replaced in the accepted request.
	err        error
}
type entry[T any] struct {
	At               string           `json:"at"`
	ID               int              `json:"id"`
	Source           string           `json:"source"`
	Cut              bool             `json:"cut,omitzero"`
	Seq              int              `json:"seq,omitzero"`
	Holds            bool             `json:"holds,omitzero"` // the turn went on with it after the model had answered
	ReviewPatchBytes int              `json:"review_patch_bytes,omitzero"`
	ReviewTurn       string           `json:"review_turn,omitempty"`
	Instruction      string           `json:"instruction,omitempty"`
	Usage            string           `json:"usage,omitempty"`
	Item             T                `json:"item,omitempty"`
	Media            *codex.Item      `json:"image,omitempty"` // the pictures and PDFs a tool gave, under the name from when it gave only pictures
	Segment          *segment         `json:"segment,omitempty"`
	Refusal          *refusal         `json:"refusal,omitempty"`
	Rewind           *rewound         `json:"rewind,omitempty"`
	Timing           *toolTiming      `json:"timing,omitempty"`
	Work             *WorkFact        `json:"work,omitempty"`
	Change           *linediff.Change `json:"change,omitempty"` // the lines a file tool changed, for the conversation's screen
	Sections         []Section        `json:"sections,omitempty"`
	LeftOut          []LeftOut        `json:"left_out,omitempty"`
}

func (t *transcript) add(source string, item any, work *WorkFact) int {
	return t.writeEntry(entry[any]{Source: source, Item: item, Work: work})
}

func (t *transcript) writeEntry(row entry[any]) int {
	return t.write(exchangeRow[any]{entry: row})
}

type exchangeRow[T any] struct {
	entry[T]
	Exchange          T              `json:"exchange,omitempty"`
	CompactPercent    int            `json:"compact_percent,omitzero"`
	Memo              bool           `json:"memo,omitzero"`
	Error             string         `json:"error,omitempty"`
	ReasoningAccounts map[int]string `json:"reasoning_accounts,omitempty"`
}

// Provider envelopes are archived alongside items, but recall only reads items.
func (t *transcript) exchange(source string, value any, memo bool, err error) {
	line := exchangeRow[any]{entry: entry[any]{Source: source}, Exchange: value, Memo: memo}
	if source == "model_request" && !memo {
		line.CompactPercent = t.compact
	}
	if resp, ok := value.(*codex.Response); ok && !memo {
		for i, item := range resp.Items {
			if item.ReasoningAccount != "" {
				if line.ReasoningAccounts == nil {
					line.ReasoningAccounts = make(map[int]string)
				}
				line.ReasoningAccounts[i] = item.ReasoningAccount
			}
		}
	}
	if err != nil {
		line.Error = err.Error()
	}
	t.write(line)
}

func (t *transcript) write(value exchangeRow[any]) int {
	value.ID = len(t.ends)
	value.At = time.Now().UTC().Format(time.RFC3339Nano)
	if t.err != nil {
		return 0
	}
	line, err := json.Marshal(value)
	id := len(t.ends)
	if err == nil {
		var n int
		n, err = t.file.Write(append(line, '\n'))
		t.ends = append(t.ends, t.ends[id-1]+int64(n))
	}
	t.err = err
	return id
}

// start is where row id begins in the file. A row that could not be written has no place.
func (t *transcript) start(id int) int64 {
	if id < 1 {
		return 0
	}
	return t.ends[id-1]
}

func (t *transcript) get(id int) (entry[json.RawMessage], error) {
	var e entry[json.RawMessage]
	if id < 1 || id >= len(t.ends) || t.trail.passed(id) {
		return e, lang.Errorf("unknown transcript id %d", id)
	}
	start, end := t.ends[id-1], t.ends[id]
	data := make([]byte, end-start)
	if _, err := t.file.ReadAt(data, start); err != nil {
		return e, err
	}
	err := json.Unmarshal(data, &e)
	return e, err
}

func (t *transcript) recall(a arguments) (string, error) {
	term := a.text["word"]
	if a.section != 0 {
		if a.id != 0 || term != "" {
			return "", lang.Errorf("supply exactly one of id, word or section")
		}
		return t.readHistorySection(int(a.section))
	}
	if (a.id != 0) == (term != "") {
		return "", lang.Errorf("supply exactly one of id, word or section")
	}
	if a.id != 0 {
		e, err := t.get(int(a.id))
		if err == nil && e.Item == nil {
			return "", lang.Errorf("id does not refer to a transcript item")
		}
		return string(e.Item), err
	}
	return t.searchHistory(term)
}

const excerptRunes = 80

func excerpt(text string) string {
	end := 0
	for i := 0; i < excerptRunes && end < len(text); i++ {
		_, n := utf8.DecodeRuneInString(text[end:])
		end += n
	}
	return text[:end]
}

func (t *transcript) searchHistory(term string) (string, error) {
	// Output rows carry only the call ID, which can be reused on a later turn.
	recalls := map[string]bool{}
	var hits strings.Builder
	for id := 1; id < len(t.ends); id++ {
		if t.trail.passed(id) {
			continue
		}
		e, err := t.get(id)
		if err != nil {
			return "", err
		}
		if e.Source == "model_response" {
			clear(recalls)
		}
		var item codex.Item
		if e.Item == nil || json.Unmarshal(e.Item, &item) != nil {
			continue
		}
		if item.Kind == "function_call" {
			recalls[item.CallID] = item.Name == "recall"
		}
		if item.Name == "recall" || item.Kind == "function_call_output" && recalls[item.CallID] {
			continue
		}
		content := strings.Join([]string{item.Text, item.Output, item.Name, item.Arguments}, "\n")
		pos := strings.Index(content, term)
		if pos < 0 {
			continue
		}
		fmt.Fprintf(&hits, "#%d %s\n", id, excerpt(content[pos:]))
	}
	if hits.Len() == 0 {
		if t.historyEnd == 0 {
			return lang.Say("일치하는 기록이 없습니다. 아직 압축한 대화가 없습니다."), nil
		}
		return lang.Say("일치하는 기록이 없습니다."), nil
	}
	return hits.String(), nil
}
