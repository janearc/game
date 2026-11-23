package lint

import "github.com/janearc/game/internal/count"

// gofmtTab is how wide a tab is measured when the config says nothing:
// gofmt's own, the width it lines comments up by (go/format, tabWidth).
const gofmtTab = 8

// tabs is how wide lint measures a tab: the config's, or gofmt's.
func (rules Lint) tabs() int {
	if count.Positive(rules.tab) {
		return rules.tab
	}
	return gofmtTab
}
