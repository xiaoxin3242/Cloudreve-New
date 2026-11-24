package guesthome

import (
	"regexp"
	"strings"
)

// renderTemplate processes {if Var}...{else}...{/if} condition blocks and
// substitutes {Var} placeholders. Condition values are "1"/"0"; blocks are
// non-nested by design (the admin writes the HTML, nesting is a typo).
func renderTemplate(raw string, vars map[string]string) string {
	// 1. Condition blocks first: they decide which branch survives using the
	// raw variable values, before any textual substitution could interfere.
	raw = condRe.ReplaceAllStringFunc(raw, func(m string) string {
		groups := condRe.FindStringSubmatch(m)
		cond := vars[groups[1]]
		if cond == "1" {
			return groups[2]
		}
		return groups[3]
	})

	// 2. Plain variable substitution; unknown variables vanish, which keeps
	// partial templates from leaking raw keys to visitors.
	return varRe.ReplaceAllStringFunc(raw, func(m string) string {
		name := strings.TrimSpace(m[1 : len(m)-1])
		if v, ok := vars[name]; ok {
			return v
		}
		return ""
	})
}

var (
	condRe = regexp.MustCompile(`(?s)\{if\s+([A-Za-z_][A-Za-z0-9_]*)\}(.*?)(?:\{else\}(.*?))?\{/if\}`)
	varRe  = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)
)
