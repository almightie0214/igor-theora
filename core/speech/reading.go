package speech

import (
	"cmp"
	"regexp"
	"strings"
	"unicode"

	"github.com/almightie0214/igor-theora/core/lang"
)

// reading is the language the speech model reads a sentence in, and the sentence as it is said: the model guesses at
// digits and signs in Korean and Japanese. No words come back where there are none, or for a language it does not know.
func reading(text string, screen lang.Language) (code, words string) {
	text = commitName.ReplaceAllStringFunc(text, func(word string) string {
		if strings.ContainsAny(word, "0123456789") && strings.ContainsAny(word, "abcdef") {
			return ""
		}
		return word
	})
	switch code = spokenLanguage(text, screen); code {
	case "ko":
		text = korean.say(text)
	case "ja":
		text = japanese.say(text)
	case "en":
		text = writtenVersion.ReplaceAllString(writtenLabel.ReplaceAllString(text, "number ${1}"), "${1}version ${2}")
		text = strings.ReplaceAll(text, "version version ", "version ")
	default:
		return "", ""
	}
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
		return "", ""
	}
	return code, strings.TrimSpace(spaces.ReplaceAllString(strings.Map(sayable, text), " "))
}

var (
	commitName = regexp.MustCompile(` ?\b[0-9a-f]{7,40}\b`)
	spaces     = regexp.MustCompile(`\s+`)
)

// spokenLanguage goes by the letters, and by the screen where they leave it open.
func spokenLanguage(text string, screen lang.Language) string {
	var kana, han, latin bool
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Hangul, r):
			return "ko"
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			kana = true
		case unicode.Is(unicode.Han, r):
			han = true
		case unicode.Is(unicode.Latin, r):
			latin = true
		}
	}
	switch {
	case kana || han && screen == "ja":
		return "ja"
	case han:
		return "zh"
	case latin:
		return "en"
	}
	return string(screen)
}

// sayable leaves what is read or makes a pause. The model stumbles over pictures and arrows.
func sayable(r rune) rune {
	switch {
	case unicode.IsLetter(r), unicode.IsMark(r), unicode.IsNumber(r), strings.ContainsRune(".,!?:;'\"()-%&/+。、！？「」・", r):
		return r
	case strings.ContainsRune("·•→⇒", r):
		return ','
	case strings.ContainsRune("“”", r):
		return '"'
	case strings.ContainsRune("‘’", r):
		return '\''
	}
	return ' '
}

// A tongue is how numbers and what stands beside them are said in one language.
type tongue struct {
	digits       string   // from zero to nine
	tens         []string // ten, a hundred and a thousand
	myriads      []string // what every four digits more are called
	ten          bool     // the first myriad says its one
	zero         string   // in a row of digits that is no amount
	point, minus string
	dot          string // in the name of a file
	version      string
	from         string // between the two ends of a range
	gap          string // between a number and what it counts
	day, time    string // how a date, a time, a full hour and a part of a whole are written out
	hour, part   string
	units        map[string]string
	names        map[string]string // what the model reads wrongly as it is written
	letters      []string          // the name of each, from A
}

var korean = tongue{
	digits: "영일이삼사오육칠팔구", tens: []string{"십", "백", "천"}, myriads: []string{"만", "억", "조"},
	zero: "공", point: " 점 ", dot: " 점 ", minus: "마이너스 ", version: "버전 ", from: "에서 ", gap: " ",
	day: "${1}년 ${2}월 ${3}일", time: "${1}시 ${2}${3}분", hour: "${1}시", part: "${2}분의 ${1}",
	units:   map[string]string{"TB": "테라바이트", "TiB": "테라바이트", "GB": "기가바이트", "GiB": "기가바이트", "MB": "메가바이트", "MiB": "메가바이트", "KB": "킬로바이트", "kB": "킬로바이트", "KiB": "킬로바이트", "GHz": "기가헤르츠", "MHz": "메가헤르츠", "kHz": "킬로헤르츠", "Hz": "헤르츠", "ms": "밀리초", "px": "픽셀", "km": "킬로미터", "cm": "센티미터", "mm": "밀리미터", "kg": "킬로그램", "°C": "도", "℃": "도", "%": "퍼센트"},
	names:   map[string]string{"android": "안드로이드", "anthropic": "앤트로픽", "apply": "어플라이", "claude": "클로드", "client": "클라이언트", "codex": "코덱스", "com": "컴", "cuda": "쿠다", "docker": "도커", "electron": "일렉트론", "github": "깃허브", "go": "고", "json": "제이슨", "markdown": "마크다운", "merge": "머지", "npm": "엔피엠", "openai": "오픈에이아이", "prompt": "프롬프트", "push": "푸시", "python": "파이썬", "ram": "램", "readme": "리드미", "rebase": "리베이스", "task": "태스크", "webview": "웹뷰", "yaml": "야믈"},
	letters: strings.Fields("에이 비 씨 디 이 에프 지 에이치 아이 제이 케이 엘 엠 엔 오 피 큐 알 에스 티 유 브이 더블유 엑스 와이 제트"),
}

var japanese = tongue{
	digits: "零一二三四五六七八九", tens: []string{"十", "百", "千"}, myriads: []string{"万", "億", "兆"}, ten: true,
	zero: "零", point: "点", dot: "ドット", minus: "マイナス", version: "バージョン", from: "から",
	day: "${1}年${2}月${3}日", time: "${1}時${2}${3}分", hour: "${1}時", part: "${2}分の${1}",
	units:   map[string]string{"TB": "テラバイト", "TiB": "テラバイト", "GB": "ギガバイト", "GiB": "ギガバイト", "MB": "メガバイト", "MiB": "メガバイト", "KB": "キロバイト", "kB": "キロバイト", "KiB": "キロバイト", "GHz": "ギガヘルツ", "MHz": "メガヘルツ", "kHz": "キロヘルツ", "Hz": "ヘルツ", "ms": "ミリ秒", "px": "ピクセル", "km": "キロメートル", "cm": "センチメートル", "mm": "ミリメートル", "kg": "キログラム", "°C": "度", "℃": "度", "%": "パーセント"},
	names:   map[string]string{"claude": "クロード", "github": "ギットハブ", "json": "ジェイソン", "readme": "リードミー"},
	letters: strings.Fields("エー ビー シー ディー イー エフ ジー エイチ アイ ジェイ ケー エル エム エヌ オー ピー キュー アール エス ティー ユー ブイ ダブリュー エックス ワイ ゼット"),
}

var (
	writtenName    = regexp.MustCompile(`[A-Za-z]+`)
	writtenFile    = regexp.MustCompile(`[\w-]+(?:\.[\w-]+)*\.[A-Za-z][A-Za-z0-9]{0,3}\b`)
	writtenLabel   = regexp.MustCompile(`#(\d)`)
	writtenDate    = regexp.MustCompile(`\b((?:19|20)\d\d)-0?(\d{1,2})-0?(\d{1,2})\b`)
	writtenTime    = regexp.MustCompile(`\b0?(1\d|2[0-4]|\d):(?:0([1-9])|([1-5]\d))\b`)
	writtenHour    = regexp.MustCompile(`\b0?(1\d|2[0-4]|\d):00\b`)
	writtenPart    = regexp.MustCompile(`\b(\d{1,3})/(\d{1,3})\b`)
	writtenVersion = regexp.MustCompile(`(^|[^-\w.])[vV](\d)`)
	writtenRange   = regexp.MustCompile(`(\d)([^\s\d.,~∼〜]{0,3})\s*[~∼〜]\s*(\d[\d,.]*)([^\s\d.,~∼〜]{0,3})`)
	writtenFrom    = regexp.MustCompile(`(\S)[~∼〜](\S)`)
	writtenNumber  = regexp.MustCompile(`(#?)((?:^|\s|\()-)?(\d{1,3}(?:,\d{3})+|\d+)((?:\.\d+)*)(?: ?(TiB|GiB|MiB|KiB|TB|GB|MB|KB|kB|GHz|MHz|kHz|Hz|ms|px|km|cm|mm|kg|°C|℃|%))?`)
	rangeUnit      = regexp.MustCompile(`^(?:[A-Za-z]+|%|℃|개월|시간|번째|단계|사람|마리|가지|문장|글자|종류|군데|[가-힣]|\p{Han})`)
	latinLetter    = regexp.MustCompile(`^[A-Za-z]`)
)

func (t tongue) say(text string) string {
	text = writtenFile.ReplaceAllStringFunc(text, t.file)
	text = writtenDate.ReplaceAllString(text, t.day)
	text = writtenTime.ReplaceAllString(writtenHour.ReplaceAllString(text, t.hour), t.time)
	text = writtenPart.ReplaceAllString(text, t.part)
	text = writtenVersion.ReplaceAllString(text, "${1}"+t.version+"${2}")
	text = strings.ReplaceAll(text, t.version+t.version, t.version)
	// Both ends of a range are of what stands behind the last: 3~5개 is said as 3개에서 5개.
	text = writtenRange.ReplaceAllStringFunc(text, func(all string) string {
		m := writtenRange.FindStringSubmatch(all)
		return m[1] + cmp.Or(m[2], rangeUnit.FindString(m[4])) + t.from + m[3] + m[4]
	})
	text = writtenFrom.ReplaceAllString(text, "${1}"+t.from+"${2}")
	var said strings.Builder
	at := 0
	for _, m := range writtenNumber.FindAllStringSubmatchIndex(text, -1) {
		said.WriteString(text[at:m[0]])
		words, end := t.number(text, m)
		said.WriteString(words)
		at = end
	}
	return writtenName.ReplaceAllStringFunc(said.String()+text[at:], t.name)
}

const capitals = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// initials tells capitals that are named one by one from a word that is written large. Such a word is longer and has
// a vowel, and so have the initials that are read as a word.
func initials(run string) bool {
	return len(run) < 4 || len(run) < 6 && !strings.ContainsAny(run, "AEIOU")
}

// file names the kind of a file by its letters, as it is no word.
func (t tongue) file(name string) string {
	parts := strings.Split(name, ".")
	last := len(parts) - 1
	if t.names[strings.ToLower(parts[last])] == "" {
		parts[last] = t.spelled(strings.ToUpper(parts[last]))
	}
	return strings.Join(parts, t.dot)
}

func (t tongue) spelled(run string) string {
	said := ""
	for _, letter := range run {
		if letter < 'A' {
			said += string(letter) // the digit in mp4
			continue
		}
		said += t.letters[letter-'A']
	}
	return said
}

// name spells capitals in a row: the model takes its time by the letters there are, which is too short to name them in,
// and cuts off what follows.
func (t tongue) name(word string) string {
	if said := t.names[strings.ToLower(word)]; said != "" {
		return said
	}
	var said strings.Builder
	least := min(2, len(word))
	for word != "" {
		run := len(word) - len(strings.TrimLeft(word, capitals))
		if rest := word[run:]; run > 0 && rest != "" && rest != "s" {
			run-- // the last capital begins a word of small letters, as in HTTPServer
		}
		if run < least || !initials(word[:run]) {
			run = max(run, 1)
			said.WriteString(word[:1] + strings.ToLower(word[1:run]))
			word = word[run:]
			continue
		}
		said.WriteString(t.spelled(word[:run]))
		word = strings.TrimPrefix(word[run:], "s") // more than one of them, as PRs
	}
	return said.String()
}

// number says what the match m of writtenNumber found, and tells where the text goes on behind it.
func (t tongue) number(text string, m []int) (said string, end int) {
	part := func(i int) string { return text[max(0, m[2*i]):max(0, m[2*i+1])] }
	whole, rest, unit, end := strings.ReplaceAll(part(3), ",", ""), part(4), part(5), m[9]
	if sign := part(2); sign != "" {
		said = strings.TrimSuffix(sign, "-") + t.minus
	}
	// Letters behind a unit make it the beginning of a word.
	if unit != "" && (unit == "%" || !latinLetter.MatchString(text[m[1]:])) {
		return said + t.amount(text[:m[6]], whole, rest) + t.gap + t.units[unit], m[1]
	}
	if t.gap == "" {
		return said + t.amount(text[:m[6]], whole, rest), end
	}
	if rest == "" {
		if words, took := koreanCount(whole, text[end:], part(1) != ""); words != "" {
			return said + words, end + took
		}
	}
	said += t.amount(text[:m[6]], whole, rest)
	if koreanWord.MatchString(text[end:]) && !koreanParticle.MatchString(text[end:]) {
		said += t.gap // the model runs a long number and its counter together
	}
	return said, end
}

func (t tongue) amount(before, whole, rest string) string {
	said := t.whole(whole)
	if rest == "" {
		return said
	}
	parts := strings.Split(rest[1:], ".")
	for _, p := range parts {
		said += t.point
		if len(parts) > 1 || strings.HasSuffix(before, t.version) {
			said += t.whole(p)
			continue
		}
		for _, d := range p {
			said += t.digit(d)
		}
	}
	return said
}

func (t tongue) digit(d rune) string { return string([]rune(t.digits)[d-'0']) }

// whole says an amount, and digit by digit what is none: a code that begins with zero, or more than words go to.
func (t tongue) whole(number string) string {
	said := ""
	if len(number) > 1 && number[0] == '0' || len(number) > 4*(len(t.myriads)+1) {
		for _, d := range number {
			if d == '0' {
				said += t.zero
				continue
			}
			said += t.digit(d)
		}
		return said
	}
	for group := (len(number) - 1) / 4; group >= 0; group-- {
		end := len(number) - 4*group
		four := t.thousands(number[max(0, end-4):end])
		if four == "" {
			continue
		}
		if group > 0 {
			if group == 1 && four == t.digit('1') && !t.ten {
				four = ""
			}
			four += t.myriads[group-1] + t.gap
		}
		said += four
	}
	return cmp.Or(strings.TrimSpace(said), t.digit('0'))
}

func (t tongue) thousands(number string) string {
	said := ""
	for i, d := range number {
		place := len(number) - 1 - i
		if d == '0' {
			continue
		}
		if d != '1' || place == 0 {
			said += t.digit(d)
		}
		if place > 0 {
			said += t.tens[place-1]
		}
	}
	return said
}
