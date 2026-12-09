package modules_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/janearc/game/internal/modules"
)

// ignoring is a tree of a root module, a nested one a script fills and
// the .gitignore names, and a nested one nobody has committed.
func ignoring(t *testing.T, ignore string) string {
	t.Helper()
	return lay(t, map[string]string{
		"go.mod":                          modFor("example.com/root"),
		".gitignore":                      ignore,
		"native/third_party/gogpu/go.mod": modFor("example.com/gogpu"),
		"azazel/go.mod":                   modFor("example.com/root/azazel"),
	})
}

// gitInit makes dir a git tree, with nothing added.
func gitInit(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
}

// relsFound is the Rel of each module Find says of root.
func relsFound(t *testing.T, root string) []string {
	t.Helper()
	found, err := modules.Find(root)
	if err != nil {
		t.Fatal(err)
	}
	return relsOf(found)
}

// a directory git ignores is no module, and an untracked one it does not
// ignore still is.
func TestFindDropsWhatGitIgnoresAndKeepsWhatIsUntracked(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "gogpu/\n")
	gitInit(t, root)
	want := []string{".", "azazel"}
	if got := relsFound(t, root); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// the anti-test: ignore nothing and the module is found; the ignore of
// another directory leaves it found too.
func TestAntiFindKeepsAnIgnorableModuleGitDoesNotIgnore(t *testing.T) {
	t.Parallel()
	want := []string{".", "azazel", "native/third_party/gogpu"}
	for _, ignore := range []string{"", "gogpux/\n", "azazel/x/\n"} {
		root := ignoring(t, ignore)
		gitInit(t, root)
		if got := relsFound(t, root); !slices.Equal(got, want) {
			t.Errorf("ignoring %q: modules %v, want %v", ignore, got, want)
		}
	}
}

// outside a git tree nothing is dropped, .gitignore or not.
func TestFindKeepsEverythingOutsideAGitTree(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "gogpu/\n")
	want := []string{".", "azazel", "native/third_party/gogpu"}
	if got := relsFound(t, root); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// the anti-test: the same tree in a git tree drops it, so the walk above
// kept it for want of git and not for want of looking.
func TestAntiFindDropsTheSameTreeOnceItIsInGit(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "gogpu/\n")
	before := relsFound(t, root)
	gitInit(t, root)
	if after := relsFound(t, root); len(after) != len(before)-1 {
		t.Errorf("before git %v, after %v", before, after)
	}
}

// shut is the modes of a directory no one may read, and of one its owner
// opens again, as sys/stat.h's bits.
const (
	shut   = os.FileMode(0o000)
	opened = os.FileMode(0o755)
)

// superUser is root's user id, for whom no mode shuts a directory.
const superUser = 0

// shutAway makes the directory rel under root unreadable until the test
// ends. as root, which any mode lets read, the test is skipped.
func shutAway(t *testing.T, root, rel string) {
	t.Helper()
	if os.Geteuid() == superUser {
		t.Skip("root reads a directory of mode 000, so nothing is shut")
	}
	dir := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.Chmod(dir, shut); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, opened); err != nil {
			t.Error(err)
		}
	})
}

// an ignored directory is not entered, so one no one may read does not
// stop the search.
func TestFindPassesOverAnIgnoredTreeItCannotRead(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "gogpu/\n")
	gitInit(t, root)
	shutAway(t, root, "native/third_party/gogpu")
	want := []string{".", "azazel"}
	if got := relsFound(t, root); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// the anti-test: the same unreadable directory, not ignored, is walked
// into, and the search says it could not read it.
func TestAntiFindEntersATreeNotIgnored(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "gogpux/\n")
	gitInit(t, root)
	shutAway(t, root, "native/third_party/gogpu")
	if _, err := modules.Find(root); err == nil {
		t.Error("a directory not ignored was not entered")
	}
}

// a .gitignore below the root rules below its own directory, as git's
// does.
func TestFindHearsANestedGitignore(t *testing.T) {
	t.Parallel()
	root := lay(t, map[string]string{
		"go.mod":                          modFor("example.com/root"),
		"native/.gitignore":               "third_party/\n",
		"native/third_party/gogpu/go.mod": modFor("example.com/gogpu"),
		"azazel/go.mod":                   modFor("example.com/root/azazel"),
	})
	gitInit(t, root)
	want := []string{".", "azazel"}
	if got := relsFound(t, root); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// a search from below the top of a git tree hears the .gitignore above
// it, as git does from there.
func TestFindBelowTheTopHearsTheGitignoreAbove(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "gogpu/\n")
	gitInit(t, root)
	if got := relsFound(t, filepath.Join(root, "native")); len(got) != 0 {
		t.Errorf("modules below an ignore: %v, want none", got)
	}
}

// gitIn runs git in dir with a test's own identity and no signing.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	words := append([]string{"-c", "user.name=test", "-c",
		"user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", words...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// committed is ignoring's tree as a git tree with the root's go.mod and
// the paths given committed, forced past the .gitignore.
func committed(t *testing.T, ignore string, paths ...string) string {
	t.Helper()
	root := ignoring(t, ignore)
	gitInit(t, root)
	gitIn(t, root, append([]string{"add", "-f", "go.mod"}, paths...)...)
	gitIn(t, root, "commit", "-q", "-m", "fixture")
	return root
}

// git never ignores a tracked path, so a folder the .gitignore names
// whose go.mod is committed is a module.
func TestFindKeepsAnIgnoredModuleWhoseGoModIsCommitted(t *testing.T) {
	t.Parallel()
	root := committed(t, "gogpu/\n", "native/third_party/gogpu/go.mod")
	want := []string{".", "azazel", "native/third_party/gogpu"}
	if got := relsFound(t, root); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// the anti-test: in a tree with commits, a folder the .gitignore names
// that holds only untracked files is still passed over.
func TestAntiFindDropsAnIgnoredModuleWithNothingTracked(t *testing.T) {
	t.Parallel()
	root := committed(t, "gogpu/\n")
	want := []string{".", "azazel"}
	if got := relsFound(t, root); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// an unreadable ignored folder with nothing tracked, in a tree with
// commits, does not stop the search.
func TestFindPassesOverAnUnreadableIgnoredTreeWithNothingTracked(
	t *testing.T) {
	t.Parallel()
	root := committed(t, "gogpu/\n")
	shutAway(t, root, "native/third_party/gogpu")
	want := []string{".", "azazel"}
	if got := relsFound(t, root); !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
}

// Dirs, which mutants stands on, agrees.
func TestDirsDropsWhatGitIgnores(t *testing.T) {
	t.Parallel()
	root := ignoring(t, "gogpu/\n")
	gitInit(t, root)
	dirs, err := modules.Dirs(root)
	if err != nil || slices.Contains(dirs, "native/third_party/gogpu") ||
		!slices.Contains(dirs, "azazel") {
		t.Errorf("dirs %v, %v", dirs, err)
	}
}
