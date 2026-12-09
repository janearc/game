package modules

// what the search says when it cannot read git's ignore rules: it
// searches every directory, and says so once, naming the repository.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// unreadableRules is a git tree go-git will not open, for an extension
// it does not know, with a root module and an ignored nested one.
func unreadableRules(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":       "module example.com/root\n",
		".gitignore":   "gogpu/\n",
		"gogpu/go.mod": "module example.com/gogpu\n",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"},
		{"config", "extensions.worktreeConfig", "true"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

// askedTwice is how many searches are made, to show the second says
// nothing new.
const askedTwice = 2

// a repository go-git cannot open is searched whole, and the search
// says why, once, naming it.
func TestDirsSaysOnceWhenItCannotReadTheIgnoreRules(t *testing.T) {
	var heard bytes.Buffer
	was := said
	said = &heard
	t.Cleanup(func() { said = was })
	root := unreadableRules(t)
	for range askedTwice {
		dirs, err := Dirs(root)
		if err != nil || !slices.Contains(dirs, "gogpu") {
			t.Fatalf("dirs %v, %v", dirs, err)
		}
	}
	text := heard.String()
	if strings.Count(text, "every directory is searched") != 1 ||
		!strings.Contains(text, root) {
		t.Errorf("said %q", text)
	}
}
