package theora

import (
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
)

type delta struct {
	Conversation string     `json:"conversation"`
	Text         string     `json:"text"`
	Restart      bool       `json:"restart"`
	Start        *time.Time `json:"start,omitempty"`
}

func (a *consoleAPI) publishDelta(id string, ev conversation.StreamDelta) {
	data, _ := json.Marshal(delta{id, ev.Text, ev.Restart, ev.Start})
	a.publish("event: delta\ndata: " + string(data) + "\n\n")
}

func (a *consoleAPI) publishCommandOutput(id, line string) {
	data, _ := json.Marshal(map[string]string{"conversation": id, "line": line})
	a.publish("event: command_output\ndata: " + string(data) + "\n\n")
}

// publishGitLine tells what Git and its hooks print for a commit or push of a person.
func (a *consoleAPI) publishGitLine(repo, line string) {
	data, _ := json.Marshal(map[string]string{"repo": repo, "line": line})
	a.publish("event: git_line\ndata: " + string(data) + "\n\n")
}

func (a *consoleAPI) publishSandbox(id string) {
	data, _ := json.Marshal(map[string]string{"conversation": id})
	a.publish("event: sandbox\ndata: " + string(data) + "\n\n")
}

// publishJobs tells the conversation's agent graph that a background command started or ended.
func (a *consoleAPI) publishJobs(id string) {
	data, _ := json.Marshal(map[string]string{"conversation": id})
	a.publish("event: background\ndata: " + string(data) + "\n\n")
}

// publishTerminals tells the conversation's terminal view that a shell tab opened or ended.
func (a *consoleAPI) publishTerminals(id string) {
	data, _ := json.Marshal(map[string]string{"conversation": id})
	a.publish("event: terminal\ndata: " + string(data) + "\n\n")
}

// publishPages tells the panel of a conversation that it has other pages open, or that one shows something else.
func (a *consoleAPI) publishPages(id string) {
	data, _ := json.Marshal(map[string]string{"conversation": id})
	a.publish("event: page\ndata: " + string(data) + "\n\n")
}

// publishReview tells the change view of a conversation that its review or what the person has seen is another one.
// run: a review started or ended, which the conversation counts among what runs.
func (a *consoleAPI) publishReview(id string, run bool) {
	data, _ := json.Marshal(map[string]any{"conversation": id, "run": run})
	a.publish("event: review\ndata: " + string(data) + "\n\n")
}

// publishCanvas tells the screens of a conversation that a frame of its canvas lies elsewhere.
func (a *consoleAPI) publishCanvas(id string) {
	data, _ := json.Marshal(map[string]string{"conversation": id})
	a.publish("event: canvas\ndata: " + string(data) + "\n\n")
}

// publishFiles tells the screens of a project that a person changed its files here.
func (a *consoleAPI) publishFiles(repo string) {
	data, _ := json.Marshal(map[string]string{"repo": repo})
	a.publish("event: files\ndata: " + string(data) + "\n\n")
}

// publishList tells every screen that what the lists show changed without a new event. With a conversation, its own screens
// show it too.
func (a *consoleAPI) publishList(id string) {
	data, _ := json.Marshal(map[string]string{"conversation": id})
	a.publish("event: list\ndata: " + string(data) + "\n\n")
}

func (a *consoleAPI) settingsChanged() {
	a.checkGitHub()
	a.publish("event: settings\ndata: {}\n\n")
}

func (a *consoleAPI) publishStages(previous map[string]string) (map[string]string, error) {
	current, err := a.db.StageStarts()
	if err != nil {
		return previous, err
	}
	notify := func(id string) {
		data, _ := json.Marshal(map[string]string{"task": id})
		a.publish("event: task_stage\ndata: " + string(data) + "\n\n")
	}
	for id, since := range current {
		if since != previous[id] {
			notify(id)
		}
	}
	for id := range previous {
		if _, active := current[id]; !active {
			notify(id)
		}
	}
	return current, nil
}

func (a *consoleAPI) publish(frame string) { a.send(frame, false) }

func (a *consoleAPI) send(frame string, background bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for ch, behind := range a.streams {
		if behind && !background {
			continue
		}
		select {
		case ch <- frame:
		default:
			// A slow reader reconnects and obtains the current text from the detail API.
			close(ch)
			delete(a.streams, ch)
		}
	}
}
func (a *consoleAPI) listenUpdates(background bool) (chan string, func()) {
	ch := make(chan string, 128)
	a.mu.Lock()
	a.streams[ch] = background
	a.mu.Unlock()
	return ch, func() { a.mu.Lock(); delete(a.streams, ch); a.mu.Unlock() }
}
