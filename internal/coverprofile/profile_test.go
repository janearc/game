package coverprofile

import (
	"strings"
	"testing"
)

func TestReadGoModesAndColonPaths(t *testing.T) {
	for _, m := range []string{"set", "count", "atomic"} {
		header := "mode: " + m + "\n"
		empty, err := Read(strings.NewReader(header))
		if err != nil || len(empty) != 0 {
			t.Fatalf("%s header-only: %v %v", m, empty, err)
		}
		profiles, err := Read(strings.NewReader(header + "C:/work/main.go:1.1,2.2 3 0\nC:/work/main.go:1.1,2.2 3 1\n"))
		if err != nil || len(profiles) != 1 || profiles[0].FileName != "C:/work/main.go" || len(profiles[0].Blocks) != 1 || profiles[0].Blocks[0].Count != 1 {
			t.Fatalf("%s duplicate: %v %v", m, profiles, err)
		}
	}
	for _, input := range []string{"", "mode: other\n", "mode: \n", "m.go:1.1,2.2 1 0\n"} {
		if _, err := Read(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}
