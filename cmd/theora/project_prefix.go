package main

import (
	"fmt"
	"github.com/almightie0214/igor-theora/core/lang"
	"io"
	"strings"
)

func projectPrefixValid(prefix string) bool {
	if len(prefix) < 1 || len(prefix) > 3 || prefix == "G" || prefix == "T" {
		return false
	}
	for _, letter := range prefix {
		if letter < 'A' || letter > 'Z' {
			return false
		}
	}
	return true
}

func projectPrefixBase(name string) (string, string) {
	words := strings.FieldsFunc(name, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z')
	})
	letters := strings.ToUpper(strings.Join(words, ""))
	base := "P"
	if len(words) == 1 {
		base = letters[:min(2, len(letters))]
	} else if len(words) > 1 {
		base = ""
		for _, word := range words[:min(3, len(words))] {
			base += strings.ToUpper(word[:1])
		}
	}
	return base, letters
}

func projectPrefixNext(name string, used map[string]bool) (string, error) {
	base, letters := projectPrefixBase(name)
	if projectPrefixValid(base) && !used[base] {
		return base, nil
	}
	stem := base[:min(2, len(base))]
	for _, letter := range letters {
		candidate := stem + string(letter)
		if projectPrefixValid(candidate) && !used[candidate] {
			return candidate, nil
		}
	}
	for _, width := range []int{2, 3} {
		count := 26 * 26
		if width == 3 {
			count *= 26
		}
		for n := 0; n < count; n++ {
			candidate := make([]byte, width)
			value := n
			for i := width - 1; i >= 0; i-- {
				candidate[i], value = byte('A'+value%26), value/26
			}
			if !used[string(candidate)] {
				return string(candidate), nil
			}
		}
	}
	return "", fmt.Errorf(lang.Text(lang.Current(), "프로젝트 Goal 접두를 정하지 못했다: %s"), name)
}

func projectPrefixes(registry *projectRegistry) error {
	used := make(map[string]bool)
	for i := range registry.Projects {
		entry := &registry.Projects[i]
		if !projectPrefixValid(entry.Prefix) || used[entry.Prefix] {
			prefix, err := projectPrefixNext(entry.Name, used)
			if err != nil {
				return err
			}
			entry.Prefix = prefix
		}
		used[entry.Prefix] = true
	}
	return nil
}

func projectPrefixSet(name, prefix string, out io.Writer) (int, error) {
	language := lang.Current()
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	if !projectPrefixValid(prefix) {
		return 2, fmt.Errorf(lang.Text(language, "%w: Goal 접두는 대문자 1~3자이며 G·T는 쓸 수 없다"), errProjectInvalid)
	}
	var previous string
	err := projectRegistryUpdate(func(registry *projectRegistry) error {
		i, err := projectFind(*registry, name)
		if err != nil {
			return err
		}
		for j, entry := range registry.Projects {
			if j != i && entry.Prefix == prefix {
				return fmt.Errorf(lang.Text(language, "%w: Goal 접두 %s는 프로젝트 %q의 값이다"), errProjectExists, prefix, entry.Name)
			}
		}
		previous = registry.Projects[i].Prefix
		registry.Projects[i].Prefix = prefix
		return nil
	})
	code, err := projectExit(err)
	if err == nil {
		fmt.Fprintf(out, lang.Text(language, "접두: %s → %s\n"), previous, prefix)
	}
	return code, err
}
