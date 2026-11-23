package main

import (
	"bytes"
	"strings"
	"testing"
)

// fromVerbs are the verbs that take --from.
var fromVerbs = []string{"build", "patch", "release"}

// wantFromHelp is the help line every --from gives, spelled out so a
// change to the real one is seen.
const wantFromHelp = "where stack members come from: dist (the default) " +
	"or road"

// every verb that takes --from says, in its help, which values it takes
// and which is the default.
func TestFromHelpNamesValuesAndDefault(t *testing.T) {
	t.Parallel()
	for _, verb := range fromVerbs {
		var out, errs bytes.Buffer
		code := runPzm([]string{verb, "--help"}, t.TempDir(), t.TempDir(),
			t.TempDir(), strings.NewReader(""), &out, &errs)
		if code != exitOK {
			t.Fatalf("%s --help: code %d: %s", verb, code, errs.String())
		}
		if !strings.Contains(out.String(), wantFromHelp) {
			t.Errorf("%s --help: no %q in %q", verb, wantFromHelp,
				out.String())
		}
	}
}
