package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var (
	lessonsFirstLine = regexp.MustCompile(`^<!-- theora-lessons through=[0-9]+ -->$`)
	lessonsHeading   = regexp.MustCompile(`^## ([a-z][a-z0-9]*(?:_[a-z0-9]+)*) \(([1-9][0-9]*)\)$`)
	lessonsTypeID    = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`)
)

// checkLessons checks a temporary local digest, never operational lessons.
func checkLessons(root string) error {
	data, err := os.ReadFile(filepath.Join(root, ".theora", "lessons", "digest.md"))
	if err != nil {
		return err
	}
	text := string(data)
	if !utf8.ValidString(text) {
		return fmt.Errorf("lessons file is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(text); n > 12000 {
		return fmt.Errorf("lessons file has %d runes; limit 12000", n)
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if !lessonsFirstLine.MatchString(lines[0]) {
		return fmt.Errorf("first line %q is not <!-- theora-lessons through=<log line number> -->", lines[0])
	}
	if len(lines) < 4 || lines[1] != "# Lessons" || lines[2] != "" || !introLine(lines[3]) {
		return fmt.Errorf("lessons file must continue with # Lessons, a blank line and a guidance paragraph")
	}
	at := 4
	for at < len(lines) && introLine(lines[at]) {
		at++
	}
	return checkLessonTypes(lines[at:])
}

func introLine(line string) bool {
	return line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "- ")
}

func checkLessonTypes(lines []string) error {
	seen := map[string]bool{}
	types := 0
	for at := 0; at < len(lines); types++ {
		ids, next, err := parseLessonType(lines, at)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if seen[id] {
				return fmt.Errorf("type id %s appears more than once", id)
			}
			seen[id] = true
		}
		at = next
	}
	if types > 16 {
		return fmt.Errorf("lessons file has %d types; limit 16", types)
	}
	return nil
}

// parseLessonType reads one blank line, the heading, the three fields and an
// optional Merged line starting at lines[at].
func parseLessonType(lines []string, at int) ([]string, int, error) {
	if lines[at] != "" || at+1 >= len(lines) {
		return nil, 0, fmt.Errorf("line %q: each type must follow one blank line", lines[at])
	}
	heading := lessonsHeading.FindStringSubmatch(lines[at+1])
	if heading == nil {
		return nil, 0, fmt.Errorf("line %q is not a ## <snake_case id> (<count>) heading", lines[at+1])
	}
	body := lines[at+2:]
	if len(body) < 3 || !lessonField(body[0], "- When: ") || !lessonField(body[1], "- Don't: ") || !lessonField(body[2], "- Fix: ") {
		return nil, 0, fmt.Errorf("type %s must have exactly - When:, - Don't: and - Fix: lines", heading[1])
	}
	ids := []string{heading[1]}
	if len(body) == 3 || !strings.HasPrefix(body[3], "- Merged: ") {
		return ids, at + 5, nil
	}
	merged, err := mergedIDs(body[3])
	if err != nil {
		return nil, 0, fmt.Errorf("type %s: %w", heading[1], err)
	}
	return append(ids, merged...), at + 6, nil
}

func lessonField(line, prefix string) bool {
	return strings.HasPrefix(line, prefix) && strings.TrimSpace(line[len(prefix):]) != ""
}

func mergedIDs(line string) ([]string, error) {
	ids := strings.Split(strings.TrimPrefix(line, "- Merged: "), ", ")
	for _, id := range ids {
		if !lessonsTypeID.MatchString(id) {
			return nil, fmt.Errorf("merged id %q is not snake_case", id)
		}
	}
	return ids, nil
}

func lessonsText(types ...string) string {
	return "<!-- theora-lessons through=1534 -->\n# Lessons\n\nGuidance paragraph.\n" + strings.Join(types, "")
}

func lessonType(id string, count int, merged string) string {
	text := fmt.Sprintf("\n## %s (%d)\n- When: condition\n- Don't: mistake\n- Fix: correction\n", id, count)
	if merged != "" {
		text += "- Merged: " + merged + "\n"
	}
	return text
}

func TestLessonsFileFormat(t *testing.T) {
	var many []string
	for i := 0; i < 17; i++ {
		many = append(many, lessonType(fmt.Sprintf("type_%d", i), 1, ""))
	}
	// The raw CRLF file is at the limit, while its LF form is smaller.
	boundary := lessonsText(lessonType("a", 1, ""), lessonType("b", 1, ""), lessonType("c", 1, ""))
	boundary = strings.ReplaceAll(boundary, "\n", "\r\n")
	boundary = strings.Replace(boundary, "Guidance paragraph.", "Guidance paragraph."+strings.Repeat("가", 12000-utf8.RuneCountInString(boundary)), 1)
	file := func(text string) map[string]string { return map[string]string{".theora/lessons/digest.md": text} }
	cases := []policyCase{
		{"CRLF at limit", file(boundary), ""},
		{"CRLF over limit", file(strings.Replace(boundary, "Guidance", "가Guidance", 1)), "limit 12000"},
		{"valid", file(lessonsText(lessonType("first_type", 3, "old_name, older_name"), lessonType("second", 1, ""))), ""},
		{"missing", map[string]string{}, "digest.md"},
		{"first line", file(strings.Replace(lessonsText(lessonType("a", 1, "")), "through=1534", "through=1534.1", 1)), "first line"},
		{"title", file(strings.Replace(lessonsText(lessonType("a", 1, "")), "# Lessons", "# Lesson", 1)), "# Lessons"},
		{"heading id", file(lessonsText(lessonType("Bad-Id", 1, ""))), "heading"},
		{"heading count", file(lessonsText(strings.Replace(lessonType("a", 1, ""), "(1)", "(x)", 1))), "heading"},
		{"field order", file(lessonsText(strings.Replace(lessonType("a", 1, ""), "- When:", "- Fix:", 1))), "exactly"},
		{"empty field", file(lessonsText(strings.Replace(lessonType("a", 1, ""), "- Don't: mistake", "- Don't: ", 1))), "exactly"},
		{"extra line", file(lessonsText(lessonType("a", 1, "") + "- Note: more\n")), "blank line"},
		{"two blank lines", file(lessonsText(lessonType("a", 1, ""), "\n"+lessonType("b", 1, ""))), "heading"},
		{"merged id", file(lessonsText(lessonType("a", 1, "Old-Name"))), "snake_case"},
		{"heading repeated", file(lessonsText(lessonType("a", 1, ""), lessonType("a", 2, ""))), "more than once"},
		{"merged repeated", file(lessonsText(lessonType("a", 1, "b"), lessonType("b", 2, ""))), "more than once"},
		{"merged twice", file(lessonsText(lessonType("a", 1, "c"), lessonType("b", 2, "c"))), "more than once"},
		{"types", file(lessonsText(many...)), "limit 16"},
		{"runes", file(lessonsText(lessonType("a", 1, "")) + strings.Repeat("가", 12000)), "limit 12000"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := checkLessons(fixtureRoot(t, test.files))
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v; want error containing %q", err, test.want)
			}
		})
	}
}
