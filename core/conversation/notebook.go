package conversation

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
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
	// markdown writes them as Markdown with the pictures in it, for a person to see.
	markdown bool
}

// renderNotebook turns a Jupyter notebook into its cells and their outputs in order.
func renderNotebook(raw []byte) (string, []codex.Image, error) {
	var w notebookWords
	err := w.read(raw)
	return w.text.String(), w.pictures, err
}

// drawNotebook is the same as Markdown.
func drawNotebook(raw []byte) (string, error) {
	w := notebookWords{markdown: true}
	err := w.read(raw)
	return w.text.String(), err
}

func (w *notebookWords) read(raw []byte) error {
	var notebook struct {
		Cells *[]struct {
			Type    string           `json:"cell_type"`
			Source  notebookText     `json:"source"`
			Outputs []notebookOutput `json:"outputs"`
		} `json:"cells"`
		Metadata struct {
			Language struct {
				Name string `json:"name"`
			} `json:"language_info"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &notebook); err != nil || notebook.Cells == nil {
		return lang.Errorf("Jupyter 노트북 형식이 아님")
	}
	for n, cell := range *notebook.Cells {
		source := cell.Source.trimmed()
		if w.markdown && cell.Type == "markdown" {
			w.line(source)
		} else {
			w.part(lang.Say("[셀 %d · %s]", n+1, cell.Type), cmp.Or(notebook.Metadata.Language.Name, "python"), source)
		}
		for _, out := range cell.Outputs {
			w.output(out)
		}
	}
	return nil
}

// line writes words that stand by themselves, which Markdown wants a blank line after.
func (w *notebookWords) line(words string) {
	w.text.WriteString(words + "\n")
	if w.markdown {
		w.text.WriteString("\n")
	}
}

var backticks = regexp.MustCompile("`{3,}")

// part writes words under a head that tells what they are.
func (w *notebookWords) part(head, language, words string) {
	w.line(head)
	if !w.markdown {
		w.line(words)
		return
	}
	fence := "```"
	for _, run := range backticks.FindAllString(words, -1) {
		if len(run) >= len(fence) {
			fence = run + "`"
		}
	}
	w.line(fence + language + "\n" + words + "\n" + fence)
}

func (w *notebookWords) output(out notebookOutput) {
	switch out.Type {
	case "stream":
		w.part(lang.Say("[출력]"), "", out.Text.trimmed())
	case "error":
		w.part(lang.Say("[오류]")+" "+out.Name+": "+out.Value, "", terminalColor.ReplaceAllString(strings.Join(out.Traceback, "\n"), ""))
	case "execute_result", "display_data":
		// A picture's plain text only names its object.
		var text notebookText
		if !w.picture(out.Data) && json.Unmarshal(out.Data["text/plain"], &text) == nil && text != "" {
			w.part(lang.Say("[출력]"), "", text.trimmed())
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
			w.line(lang.Say("[출력 그림: 읽지 못함]"))
			continue
		}
		w.pictures = append(w.pictures, codex.Image{Mime: mime, Data: data})
		name := lang.Say("[출력 그림 %d]", len(w.pictures))
		if w.markdown {
			name = "!" + name + "(data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data) + ")"
		}
		w.line(name)
	}
	return pictured
}
