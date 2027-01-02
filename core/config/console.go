package config

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Console is how the person wants the console to look and act, the same on every device.
type Console struct {
	Language  lang.Language `json:"language"`  // what the console, the programs and the models write in
	Theme     string        `json:"theme"`     // light, dark, or system
	Accent    string        `json:"accent"`    // the colour of what is chosen or can be pressed
	Diff      string        `json:"diff"`      // what marks added and removed lines: green and red, or blue and orange
	Group     string        `json:"group"`     // what the sidebar groups conversations by: none, project, date, state or label
	Rows      []string      `json:"rows"`      // what stands under each title in the sidebar: line, proj, branch, stat
	Keys      ShortcutKeys  `json:"keys"`      // the keys the person gave to the console's acts
	Send      string        `json:"send"`      // the key that sends: enter or ctrl-enter
	Reveal    string        `json:"reveal"`    // how a reply appears: by letter, word or paragraph
	Smooth    bool          `json:"smooth"`    // new words fade in
	Wrap      bool          `json:"wrap"`      // code wraps
	Work      string        `json:"work"`      // what a turn did: answer (only the answer), line or open
	Think     string        `json:"think"`     // summaries of the thinking: hide, fold or open
	Favorites []string      `json:"favorites"` // projects listed first

	Notify struct {
		Ask  NoticeWays `json:"ask"`  // a permission or a question waits
		Done NoticeWays `json:"done"` // an answer, an error or a Task's result
	} `json:"notify"`
	NotifyWhen  string `json:"notify_when"`  // back: only while the console is not in front, or always
	NotifyWords bool   `json:"notify_words"` // notices carry the name and the line
	Daily       string `json:"daily"`        // when a notice counts what waits and what ended, as 09:00; empty never

	Editor  string `json:"editor"`  // the program that opens text outside the console: one of Editors, empty for the first there is
	Shell   string `json:"shell"`   // what a new terminal starts, by its id; empty for the first there is
	Looking bool   `json:"looking"` // words carry the name of the file in front in the panel and the lines in sight, or the address of the page there

	AfterAnswer  string        `json:"after_answer"`  // once a card is answered in its conversation: stay there or go to the next
	ArchiveAfter int           `json:"archive_after"` // days unopened until a conversation or Task is archived; 0 never
	DeleteAfter  int           `json:"delete_after"`  // days archived until it is deleted; 0 never
	Awake        string        `json:"awake"`         // while something is at work the PC does not fall asleep: on power, always or never
	Voice        VoiceSettings `json:"voice,omitzero"`
}

// VoiceSettings holds the local speech server connection and hands-free timing choices for this PC.
type VoiceSettings struct {
	Source        string `json:"source,omitempty"`
	ManagedModel  string `json:"managed_model,omitempty"`
	SpeakReply    *bool  `json:"speak_reply,omitempty"`
	Speaker       string `json:"speaker,omitempty"` // whose voice reads: one of SpeakerVoices or DeviceVoice, empty for the first
	WakeWord      string `json:"wake_word,omitempty"`
	URL           string `json:"url,omitempty"`
	Model         string `json:"model,omitempty"`
	Language      string `json:"language,omitempty"`
	SilenceMS     int    `json:"silence_ms,omitempty"`
	AnnounceAlert *bool  `json:"announce_alert,omitempty"`
}

// SpeakerVoices are the voices of the speech model, in its own order.
var SpeakerVoices = []string{"F1", "F2", "F3", "F4", "F5", "M1", "M2", "M3", "M4", "M5"}

// DeviceVoice reads with what the browser brings and not with the speech model of this PC.
const DeviceVoice = "device"

// ValidateVoiceURL checks that a speech server address is either loopback HTTP or HTTPS.
func ValidateVoiceURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", lang.Errorf("음성 서버 주소 형식이 올바르지 않습니다")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return "", lang.Errorf("http 음성 서버 주소는 이 PC(127.0.0.1, localhost)만 허용합니다")
		}
	default:
		return "", lang.Errorf("음성 서버 주소는 http 또는 https만 사용할 수 있습니다")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

var voiceLangShape = regexp.MustCompile(`^[A-Za-z0-9_-]{0,16}$`)

func (v VoiceSettings) check() error {
	if !slices.Contains([]string{"", "managed", "custom"}, v.Source) {
		return lang.Errorf("알 수 없는 화면 설정: %q", v.Source)
	}
	if !slices.Contains([]string{"", "base.en", "small.en", "large-v3-turbo-q5_0", "large-v3-turbo"}, v.ManagedModel) {
		return lang.Errorf("알 수 없는 화면 설정: %q", v.ManagedModel)
	}
	if v.Speaker != "" && v.Speaker != DeviceVoice && !slices.Contains(SpeakerVoices, v.Speaker) {
		return lang.Errorf("알 수 없는 화면 설정: %q", v.Speaker)
	}
	if utf8.RuneCountInString(v.WakeWord) > 80 || strings.ContainsFunc(v.WakeWord, unicode.IsControl) {
		return lang.Errorf("호출어는 제어 문자 없이 80자 이내로 입력하세요")
	}
	if _, err := ValidateVoiceURL(v.URL); err != nil {
		return err
	}
	if v.SilenceMS != 0 && (v.SilenceMS < 500 || v.SilenceMS > 5000) {
		return lang.Errorf("무음 대기 시간은 500에서 5000 밀리초 사이여야 합니다")
	}
	if !voiceLangShape.MatchString(strings.TrimSpace(v.Language)) {
		return lang.Errorf("음성 인식 언어 코드가 올바르지 않습니다")
	}
	return nil
}

// DailyClock is how Console.Daily is written.
const DailyClock = "15:04"

// ShortcutKeys are by the name of the act. One without a choice has the key the console gave it.
type ShortcutKeys map[string]ShortcutKey

// ShortcutKey names places of keys, as Ctrl+Shift+K; empty for no key. App works in the Windows app alone, for one a browser keeps to itself.
type ShortcutKey struct {
	Key *string `json:"key,omitempty"`
	App *string `json:"app,omitempty"`
}

// UnmarshalJSON takes the place of what was there, so a choice the person took back goes.
func (k *ShortcutKeys) UnmarshalJSON(data []byte) error {
	keys := map[string]ShortcutKey{}
	*k = keys
	return json.Unmarshal(data, &keys)
}

var keyShape = regexp.MustCompile(`^(?:(?:Ctrl\+)?(?:Alt\+)?(?:Shift\+)?[!-~]{1,16})?$`)

// Editor is a program that opens a file at a line. ID is the scheme of its addresses.
type Editor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Editors are the ones the console knows how to ask.
var Editors = []Editor{{"vscode", "VS Code"}, {"vscode-insiders", "VS Code Insiders"}, {"cursor", "Cursor"}, {"windsurf", "Windsurf"}, {"zed", "Zed"}, {"idea", "IntelliJ IDEA"}}

// NoticeWays is how the person hears of something outside the screen.
type NoticeWays struct {
	Notice bool `json:"notice"`
	Sound  bool `json:"sound"`
}

// Clone shares no list or map with c, so that reading other choices over one leaves the other as it was.
func (c Console) Clone() (own Console) {
	data, err := json.Marshal(c)
	if err == nil {
		err = json.Unmarshal(data, &own)
	}
	if err != nil {
		panic(err) // Only strings, numbers and truths are in it.
	}
	return own
}

func consolePath(home string) string { return filepath.Join(home, "config", "console.json") }

func firstConsole(l lang.Language) Console {
	c := Console{Language: l, Theme: "system", Accent: "blue", Diff: "green", Group: "none", Rows: []string{}, Keys: ShortcutKeys{}, Send: "enter", Reveal: "word", Smooth: true, Work: "line", Think: "fold", Favorites: []string{}, NotifyWhen: "back", NotifyWords: true, Looking: true, AfterAnswer: "stay", ArchiveAfter: 7, Awake: "power"}
	c.Notify.Ask.Notice, c.Notify.Done.Notice = true, true
	return c
}

// ReadConsole gives the first choices until the person changes one, and with an error when the file cannot be read.
func ReadConsole(home string) (Console, error) {
	c := firstConsole(lang.Korean)
	_, err := fileio.ReadJSON(consolePath(home), &c, true)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		err = c.check()
	}
	if err != nil {
		return firstConsole(readLanguage(home)), err
	}
	return c, nil
}

func (c Console) check() error {
	type choice struct {
		value string
		known []string
	}
	choices := []choice{{c.Theme, []string{"light", "dark", "system"}}, {c.Accent, []string{"blue", "teal", "green", "violet", "pink", "orange"}}, {c.Diff, []string{"green", "blue"}}, {c.Group, []string{"none", "project", "date", "state", "label"}}, {c.Send, []string{"enter", "ctrl-enter"}}, {c.Reveal, []string{"letter", "word", "paragraph"}},
		{c.Work, []string{"answer", "line", "open"}}, {c.Think, []string{"hide", "fold", "open"}}, {c.NotifyWhen, []string{"back", "always"}}, {strconv.Itoa(c.ArchiveAfter), []string{"0", "7", "14", "30"}}, {strconv.Itoa(c.DeleteAfter), []string{"0", "30", "90", "365"}},
		{c.AfterAnswer, []string{"stay", "next"}}, {c.Awake, []string{"power", "always", "never"}}}
	for _, row := range c.Rows {
		choices = append(choices, choice{row, []string{"line", "proj", "branch", "stat"}})
	}
	editors := []string{""}
	for _, e := range Editors {
		editors = append(editors, e.ID)
	}
	choices = append(choices, choice{c.Editor, editors}, choice{string(c.Language), languages()})
	for _, choice := range choices {
		if !slices.Contains(choice.known, choice.value) {
			return lang.Errorf("알 수 없는 화면 설정: %q", choice.value)
		}
	}
	if _, err := time.Parse(DailyClock, c.Daily); c.Daily != "" && err != nil {
		return lang.Errorf("알 수 없는 화면 설정: %q", c.Daily)
	}
	for _, k := range c.Keys {
		for _, key := range []*string{k.Key, k.App} {
			if key != nil && !keyShape.MatchString(*key) {
				return lang.Errorf("알 수 없는 화면 설정: %q", *key)
			}
		}
	}
	return c.Voice.check()
}

// SaveConsole also drops the favorites whose folder is gone.
func SaveConsole(home string, c Console) error {
	if err := c.check(); err != nil {
		return err
	}
	c.Favorites = slices.DeleteFunc(append([]string{}, c.Favorites...), func(dir string) bool {
		_, err := os.Stat(dir)
		return errors.Is(err, os.ErrNotExist)
	})
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := fileio.EnsurePrivateDirectory(filepath.Dir(consolePath(home))); err != nil {
		return err
	}
	return fileio.WriteFile(consolePath(home), data, 0600)
}
