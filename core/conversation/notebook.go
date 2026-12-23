package conversation

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// notebookText is a notebook field written as one string or as a list of lines.
type notebookText string

func (t *notebookText) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		*t = notebookText(one)
		return nil
	}
	var lines []string
	if err := json.Unmarshal(raw, &lines); err != nil {
		return err
	}
	*t = notebookText(strings.Join(lines, ""))
	return nil
}

func (t notebookText) trimmed() string { return strings.TrimRight(string(t), "\r\n") }

var terminalColor = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// notebookOutput is one output of a notebook's code cell.
type notebookOutput struct {
	Type      string                     `json:"output_type"`
	Text      notebookText               `json:"text"`
	Data      map[string]json.RawMessage `json:"data"`
	Name      string                     `json:"ename"`
	Value     string                     `json:"evalue"`
	Traceback []string                   `json:"traceback"`
}

// notebookWords collects a notebook's cells and outputs as text, and the pictures
// its outputs hold beside the words that mark their places.
type notebookWords struct {
	text     strings.Builder
	pictures []codex.Image
}

// renderNotebook turns a Jupyter notebook into its cells and their outputs in order.
func renderNotebook(raw []byte) (string, []codex.Image, error) {
	var notebook struct {
		Cells *[]struct {
			Type    string           `json:"cell_type"`
			Source  notebookText     `json:"source"`
			Outputs []notebookOutput `json:"outputs"`
		} `json:"cells"`
	}
	if err := json.Unmarshal(raw, &notebook); err != nil || notebook.Cells == nil {
		return "", nil, lang.Errorf("Jupyter 노트북 형식이 아님")
	}
	var w notebookWords
	for n, cell := range *notebook.Cells {
		fmt.Fprintf(&w.text, "[셀 %d · %s]\n%s\n", n+1, cell.Type, cell.Source.trimmed())
		for _, out := range cell.Outputs {
			w.output(out)
		}
	}
	return w.text.String(), w.pictures, nil
}

func (w *notebookWords) output(out notebookOutput) {
	switch out.Type {
	case "stream":
		fmt.Fprintf(&w.text, "[출력]\n%s\n", out.Text.trimmed())
	case "error":
		fmt.Fprintf(&w.text, "[오류] %s: %s\n%s\n", out.Name, out.Value, terminalColor.ReplaceAllString(strings.Join(out.Traceback, "\n"), ""))
	case "execute_result", "display_data":
		// A picture's plain text only names its object.
		var text notebookText
		if !w.picture(out.Data) && json.Unmarshal(out.Data["text/plain"], &text) == nil && text != "" {
			fmt.Fprintf(&w.text, "[출력]\n%s\n", text.trimmed())
		}
	}
}

// picture takes the pictures among an output's forms and reports whether it had one.
func (w *notebookWords) picture(forms map[string]json.RawMessage) bool {
	pictured := false
	for _, mime := range []string{"image/png", "image/jpeg"} {
		var encoded notebookText
		if json.Unmarshal(forms[mime], &encoded) != nil || encoded == "" {
			continue
		}
		pictured = true
		data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(encoded)), ""))
		if err != nil || len(data) > MaxAttachment || http.DetectContentType(data) != mime {
			w.text.WriteString("[출력 그림: 읽지 못함]\n")
			continue
		}
		w.pictures = append(w.pictures, codex.Image{Mime: mime, Data: data})
		fmt.Fprintf(&w.text, "[출력 그림 %d]\n", len(w.pictures))
	}
	return pictured
}
