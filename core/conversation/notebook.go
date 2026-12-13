package conversation

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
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

// renderNotebook turns a Jupyter notebook into its cells and their outputs in
// order. A picture an output holds is returned beside the words that mark its place.
func renderNotebook(raw []byte) (string, []codex.Image, error) {
	var notebook struct {
		Cells *[]struct {
			Type    string       `json:"cell_type"`
			Source  notebookText `json:"source"`
			Outputs []struct {
				Type      string                     `json:"output_type"`
				Text      notebookText               `json:"text"`
				Data      map[string]json.RawMessage `json:"data"`
				Name      string                     `json:"ename"`
				Value     string                     `json:"evalue"`
				Traceback []string                   `json:"traceback"`
			} `json:"outputs"`
		} `json:"cells"`
	}
	if err := json.Unmarshal(raw, &notebook); err != nil || notebook.Cells == nil {
		return "", nil, errors.New("Jupyter 노트북 형식이 아님")
	}
	var b strings.Builder
	var pictures []codex.Image
	for n, cell := range *notebook.Cells {
		fmt.Fprintf(&b, "[셀 %d · %s]\n%s\n", n+1, cell.Type, cell.Source.trimmed())
		for _, out := range cell.Outputs {
			switch out.Type {
			case "stream":
				fmt.Fprintf(&b, "[출력]\n%s\n", out.Text.trimmed())
			case "error":
				fmt.Fprintf(&b, "[오류] %s: %s\n%s\n", out.Name, out.Value, terminalColor.ReplaceAllString(strings.Join(out.Traceback, "\n"), ""))
			case "execute_result", "display_data":
				pictured := false
				for _, mime := range []string{"image/png", "image/jpeg"} {
					var encoded notebookText
					if json.Unmarshal(out.Data[mime], &encoded) != nil || encoded == "" {
						continue
					}
					pictured = true
					data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(encoded)), ""))
					if err != nil || len(data) > maxAttachment || http.DetectContentType(data) != mime {
						b.WriteString("[출력 그림: 읽지 못함]\n")
						continue
					}
					pictures = append(pictures, codex.Image{Mime: mime, Data: data})
					fmt.Fprintf(&b, "[출력 그림 %d]\n", len(pictures))
				}
				// A picture's plain text only names its object.
				var text notebookText
				if !pictured && json.Unmarshal(out.Data["text/plain"], &text) == nil && text != "" {
					fmt.Fprintf(&b, "[출력]\n%s\n", text.trimmed())
				}
			}
		}
	}
	return b.String(), pictures, nil
}
