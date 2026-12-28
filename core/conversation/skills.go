package conversation

import (
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// skillInput lists enabled skills and the skills of plugins that are on,
// so the assistant reads a SKILL.md when a task matches its description.
func skillInput(home string) string {
	skills, plugins, err := config.LoadSkills(home)
	var b, broken strings.Builder
	line := func(name, description, path string) {
		if r := []rune(description); len(r) > 1024 {
			description = string(r[:1024]) + "…"
		}
		fmt.Fprintf(&b, "- %s: %s (%s)\n", name, strings.ReplaceAll(description, "\n", " "), path)
	}
	for _, s := range skills {
		if !s.On {
			continue
		}
		if s.Err != nil {
			broken.WriteString(lang.Say("스킬 %s를 쓸 수 없음: %v\n", s.Name, s.Err))
			continue
		}
		line(s.Name, s.Description, s.Path)
	}
	for _, p := range plugins {
		if !p.On {
			continue
		}
		if p.Err != nil {
			broken.WriteString(lang.Say("플러그인 %s의 일부를 쓸 수 없음: %v\n", p.Name, p.Err))
		}
		for _, s := range p.Skills {
			line(p.Name+":"+s.Name, s.Description, s.Path)
		}
	}
	if err != nil {
		broken.WriteString(lang.Say("스킬 목록을 다 읽지 못함: %v\n", err))
	}
	if b.Len() == 0 && broken.Len() == 0 {
		return ""
	}
	var out strings.Builder
	if b.Len() > 0 {
		out.WriteString(lang.Say("# 스킬\n일이 아래 설명에 맞으면 먼저 그 SKILL.md를 read로 읽고 따른다. 본문의 상대 경로와 ${CLAUDE_SKILL_DIR}는 SKILL.md가 있는 폴더, ${CLAUDE_PLUGIN_ROOT}는 %s 아래의 그 플러그인 폴더다.\n%s", config.PluginKind.Dir(home), b.String()))
	}
	return out.String() + broken.String()
}
