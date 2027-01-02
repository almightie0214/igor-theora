package speech

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

var (
	// Korean counts with numbers of its own before these words: before the far ones up to ninety-nine, before the
	// others up to nineteen. Larger numbers and all other words take the numbers that came from Chinese.
	koreanCounter = regexp.MustCompile(`^(?:번째|사람|마리|시간|가지|군데|문장|종류|글자|마디|차례|자리|개|명|살|시|달|곳|줄|장|번|대|칸|배|건|권|병|잔|벌|월)`)
	koreanFar     = regexp.MustCompile(`^(?:번째|사람|마리|개|명|살)$`)
	koreanWord    = regexp.MustCompile(`^[가-힣]`)
	// What follows a word and belongs to it. Any other letter makes it a longer one, as 개월 and 대화. The large
	// numbers stand here because nothing parts them from what they multiply.
	koreanParticle = regexp.MustCompile(`^[이가은는을를의에와과로도만씩쯤까부마째짜정당보나든입였뿐밖중안전후뒤동넘더미십백천억조]`)
	// 번 that tells which one it is, and not how many times.
	koreanLabel = regexp.MustCompile(`^(?:이|은|을|과|의|으로|부터|까지|에| (?:항목|방법|질문|문제|카드|그림|표|단계|안|선택지|커밋|파일|줄|대화))`)

	koreanOnes   = []string{"", "한", "두", "세", "네", "다섯", "여섯", "일곱", "여덟", "아홉"}
	koreanTens   = []string{"", "열", "스물", "서른", "마흔", "쉰", "예순", "일흔", "여든", "아흔"}
	koreanMonths = map[int]string{6: "유월", 10: "시월"}
)

// koreanMost is the largest number before the word that Korean says with its own.
func koreanMost(counter string) int {
	switch {
	case koreanFar.MatchString(counter):
		return 99
	case counter == "시":
		return 12
	}
	return 19
}

// koreanCount says a number with the word behind it where the two go together, and tells how much of that text it took.
// label: the number is the name of something, as #140.
func koreanCount(whole, behind string, label bool) (words string, took int) {
	if label {
		return korean.whole(whole) + " 번", 0
	}
	n, err := strconv.Atoi(whole)
	counter := koreanCounter.FindString(behind)
	after := strings.TrimPrefix(behind, counter)
	if err != nil || counter == "" || whole[0] == '0' || koreanWord.MatchString(after) && !koreanParticle.MatchString(after) {
		return "", 0
	}
	if counter == "월" {
		return cmp.Or(koreanMonths[n], korean.whole(whole)+"월"), len(counter)
	}
	if n > koreanMost(counter) || counter == "번" && koreanLabel.MatchString(after) {
		return "", 0
	}
	said := koreanTens[n/10] + koreanOnes[n%10]
	if n == 20 {
		said = "스무"
	} else if n == 1 && counter == "번째" {
		said = "첫"
	}
	return said + " " + counter, len(counter)
}
