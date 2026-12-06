package implement

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Only offsets stay resident after a turn leaves the live tail.
type transcript struct {
	file *os.File
	ends []int64
	err  error
}
type entry struct {
	ID     int             `json:"id"`
	Source string          `json:"source"`
	Item   json.RawMessage `json:"item"`
	Work   *workFact       `json:"work,omitempty"`
}

func (t *transcript) add(source string, item any, work *workFact) int {
	if t.err != nil {
		return 0
	}
	raw, err := json.Marshal(item)
	id := len(t.ends)
	if err == nil {
		var line []byte
		line, err = json.Marshal(entry{id, source, raw, work})
		if err == nil {
			var n int
			n, err = t.file.Write(append(line, '\n'))
			t.ends = append(t.ends, t.ends[id-1]+int64(n))
		}
	}
	t.err = err
	return id
}

func (t *transcript) get(id int) (entry, error) {
	if id < 1 || id >= len(t.ends) {
		return entry{}, fmt.Errorf("unknown transcript id %d", id)
	}
	start, end := t.ends[id-1], t.ends[id]
	data := make([]byte, end-start)
	if _, err := t.file.ReadAt(data, start); err != nil {
		return entry{}, err
	}
	var e entry
	err := json.Unmarshal(data, &e)
	return e, err
}

const excerptRunes = 80

func (t *transcript) recall(a arguments) (string, error) {
	term := a.text["word"]
	if (a.id != 0) == (term != "") {
		return "", errors.New("supply exactly one of id or word")
	}
	if a.id != 0 {
		e, err := t.get(int(a.id))
		return string(e.Item), err
	}
	var hits strings.Builder
	for id := 1; id < len(t.ends); id++ {
		e, err := t.get(id)
		if err != nil {
			return "", err
		}
		content := string(e.Item)
		var item codex.Item
		if json.Unmarshal(e.Item, &item) == nil {
			content = strings.Join([]string{item.Text, item.Output, item.Name, item.Arguments, content}, "\n")
		}
		pos := strings.Index(content, term)
		if pos < 0 {
			continue
		}
		snippet := content[pos:]
		end := 0
		for i := 0; i < excerptRunes && end < len(snippet); i++ {
			_, n := utf8.DecodeRuneInString(snippet[end:])
			end += n
		}
		fmt.Fprintf(&hits, "#%d %s\n", id, snippet[:end])
	}
	return hits.String(), nil
}
