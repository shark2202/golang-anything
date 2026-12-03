package setup

import (
	"regexp"
	"strings"
	"testing"
)

// Every relative Markdown link in the shipped skill must point at a file the
// setup embeds. A language file that is linked but not embedded (or the other
// way around) is a broken skill once installed.
func TestSkillLinksResolveToEmbeddedFiles(t *testing.T) {
	files := map[string]bool{}
	for _, f := range skillFiles {
		files[f.name] = true
	}
	link := regexp.MustCompile(`\]\(([^)]+)\)`)
	for _, doc := range []struct {
		name string
		data []byte
	}{
		{"SKILL.md", skillMD},
		{"whole-app.md", wholeAppMD},
		{"new-app.md", newAppMD},
	} {
		for _, m := range link.FindAllStringSubmatch(string(doc.data), -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "#") {
				continue
			}
			if !files[target] {
				t.Errorf("%s links to %q, which setup does not install", doc.name, target)
			}
		}
	}
	// Every embedded file is reachable from SKILL.md or one of its linked docs.
	for name := range files {
		if name == "SKILL.md" || name == "whole-app.md" || name == "new-app.md" {
			continue
		}
		needle := "](" + name + ")"
		if !strings.Contains(string(skillMD), needle) {
			t.Errorf("%s is embedded but not linked from SKILL.md", name)
		}
	}
}
