package release_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
)

// diskWork is the go.work WorkFor gives for the member x cloned from its
// repository into a fresh folder, with the patch given laid in the clone
// by a plain git apply, as build stack lays one. no patch is laid when it
// is empty.
func diskWork(t *testing.T, url, patch string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "clone", "-q", url, "x")
	if patch != "" {
		file := filepath.Join(t.TempDir(), "x.patch")
		if err := os.WriteFile(file, []byte(patch), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, filepath.Join(dir, "x"), "apply", file)
	}
	work, err := release.WorkFor(dir, placed("x"))
	if err != nil {
		t.Fatal(err)
	}
	return work
}

// the test: a member that omits a directory holding a go.mod has that
// module in neither go.work, so what WorkFor gives is what release
// writes for the same member.
func TestWorkForLeavesOutWhatTheMemberOmits(t *testing.T) {
	t.Parallel()
	own, dist, members := stackOf(t, "x", map[string]string{
		"go.mod":       "module example.com/x\n\ngo 1.25\n",
		".game":        "name x\nomit tools/\n",
		"tools/go.mod": "module example.com/x/tools\n\ngo 1.25\n",
	})
	out, err := release.Stack(own, stackOptions(dist), members)
	if err != nil {
		t.Fatal(err)
	}
	got := diskWork(t, memberDir(own, "x"), "")
	if got != out.Work() {
		t.Errorf("WorkFor\n%s\nrelease\n%s", got, out.Work())
	}
}

// the anti-test: a directory the member does not omit stays in both
// go.work files, so the omit line is what takes the other out.
func TestWorkForKeepsWhatTheMemberDoesNotOmit(t *testing.T) {
	t.Parallel()
	own, dist, members := stackOf(t, "x", map[string]string{
		"go.mod":       "module example.com/x\n\ngo 1.25\n",
		".game":        "name x\nomit other/\n",
		"tools/go.mod": "module example.com/x/tools\n\ngo 1.25\n",
	})
	out, err := release.Stack(own, stackOptions(dist), members)
	if err != nil {
		t.Fatal(err)
	}
	got := diskWork(t, memberDir(own, "x"), "")
	if got != out.Work() || !strings.Contains(got, "./x/tools") {
		t.Errorf("WorkFor\n%s\nrelease\n%s", got, out.Work())
	}
}

// the test: a go.mod a laid patch adds is untracked on disk, and is a
// module of the member all the same, as release finds it in the tree it
// lays, so the two go.work files agree.
func TestWorkForIncludesAModuleAPatchAdds(t *testing.T) {
	t.Parallel()
	own, dist, members := stackOf(t, "x", map[string]string{
		"go.mod": "module example.com/x\n\ngo 1.25\n",
	})
	at := memberDir(own, "x")
	patch := diffOf(t, at, "extra/go.mod", "module example.com/x/extra\n")
	addFiles(t, own.Dir(), map[string]string{"patches/x/0001-it.patch": patch})
	out, err := release.Stack(own, stackOptions(dist), members)
	if err != nil {
		t.Fatal(err)
	}
	got := diskWork(t, memberDir(own, "x"), patch)
	if got != out.Work() || !strings.Contains(got, "./x/extra") {
		t.Errorf("WorkFor\n%s\nrelease\n%s", got, out.Work())
	}
}
