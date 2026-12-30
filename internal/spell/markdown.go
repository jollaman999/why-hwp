package spell

import (
	"regexp"
	"strings"
)

// markdown hides the parts of Markdown lines that are not prose.
type markdown struct {
	on    bool
	fence string // the marks that opened the code block the line is in
}

var mdHidden = regexp.MustCompile("``[^`]+``|`[^`]*`|<[^<>]*>|\\]\\((?:[^()]|\\((?:[^()]|\\([^()]*\\))*\\))*\\)|https?://[^\\s)]+")

// mask returns line with code, tags and link targets turned into bytes that
// no rule matches. Its length stays the same.
func (m *markdown) mask(line string) string {
	if !m.on {
		return line
	}
	t := strings.TrimSpace(line)
	if m.fence != "" {
		if strings.HasPrefix(t, m.fence) && strings.Trim(t, m.fence[:1]) == "" {
			m.fence = ""
		}
		return blank(line)
	}
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(t, f) {
			m.fence = f
			return blank(line)
		}
	}
	return mdHidden.ReplaceAllStringFunc(line, func(m string) string {
		if m[0] == ']' { // the end of the link text
			return "]" + blank(m[1:])
		}
		return blank(m)
	})
}

func blank(s string) string { return strings.Repeat("\x00", len(s)) }
