package mutants

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
)

// aSource is a source file of two functions and a constant.
const aSource = `package a

const Limit = 3

func F(x int) int { return x + 1 }

func G(x int) int { return x - 1 }
`

// besideA is where the reasons for a/a.go live, from the root.
var besideA = filepath.Join(besideDir, "a", "a.game")

// put writes a file under root, making its folder.
func put(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), folderMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), ownerWrites); err != nil {
		t.Fatal(err)
	}
}

// rooted is a root holding a/a.go, a .mutants of these lines, and a
// reasons file beside a/a.go of those, each left out when empty.
func rooted(t *testing.T, mutantsText, besideText string) string {
	t.Helper()
	root := t.TempDir()
	put(t, root, "a/a.go", aSource)
	if mutantsText != "" {
		put(t, root, rootFile, mutantsText)
	}
	if besideText != "" {
		put(t, root, besideA, besideText)
	}
	return root
}

// readAt is the reasons and warnings at root, without git.
func readAt(t *testing.T, root string) (map[string]string, []string) {
	t.Helper()
	letBy, warnings, err := reasons(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	return letBy, warnings
}

// TestReasonsBesideTheirCodeAreRead: a reason beside its code is read
// beside .mutants, with or without its file's path, and named as the
// report names it.
func TestReasonsBesideTheirCodeAreRead(t *testing.T) {
	root := rooted(t, "b/b.go H: a => b :: rooted\n",
		"# why these\nF: x + 1 => x - 1 :: short\n"+
			"a/a.go G: x - 1 => x + 1 :: long\n")
	letBy, warnings := readAt(t, root)
	want := map[string]string{
		"b/b.go H: a => b":         "rooted",
		"a/a.go F: x + 1 => x - 1": "short",
		"a/a.go G: x - 1 => x + 1": "long",
	}
	if !maps.Equal(letBy, want) || count.Positive(len(warnings)) {
		t.Errorf("read %v, warned %v", letBy, warnings)
	}
}

// TestMutantsAloneIsReadAsBefore is the anti-test: with nothing beside
// the code, .mutants alone is read, as equivalents reads it.
func TestMutantsAloneIsReadAsBefore(t *testing.T) {
	root := rooted(t, "b/b.go H: a => b :: rooted\n", "")
	letBy, warnings := readAt(t, root)
	alone, err := equivalents(filepath.Join(root, rootFile))
	if err != nil || !maps.Equal(letBy, alone) ||
		count.Positive(len(warnings)) {
		t.Errorf("read %v, warned %v: %v", letBy, warnings, err)
	}
}

// TestAReasonGivenTwiceIsWarnedOfAndStandsOnce: a reason in .mutants and
// beside its code stands as .mutants gives it, and the warning names
// both files.
func TestAReasonGivenTwiceIsWarnedOfAndStandsOnce(t *testing.T) {
	root := rooted(t, "a/a.go F: x + 1 => x - 1 :: first\n",
		"F: x + 1 => x - 1 :: second\n")
	letBy, warnings := readAt(t, root)
	said := strings.Join(warnings, "\n")
	if letBy["a/a.go F: x + 1 => x - 1"] != "first" ||
		len(warnings) != count.One ||
		!strings.Contains(said, ".mutants and "+besideA) {
		t.Errorf("read %v, warned %v", letBy, warnings)
	}
}

// TestTwoReasonsForTwoMutantsAreNotWarnedOf is the anti-test: reasons
// for two mutants both stand, and nothing is said.
func TestTwoReasonsForTwoMutantsAreNotWarnedOf(t *testing.T) {
	root := rooted(t, "a/a.go F: x + 1 => x - 1 :: first\n",
		"G: x - 1 => x + 1 :: second\n")
	letBy, warnings := readAt(t, root)
	if len(letBy) != len([]string{"F", "G"}) ||
		count.Positive(len(warnings)) {
		t.Errorf("read %v, warned %v", letBy, warnings)
	}
}

// TestAFileWhoseSourceIsGoneIsWarnedOfAndNotRead: reasons for a source
// file that is not there are not read, and the file is named.
func TestAFileWhoseSourceIsGoneIsWarnedOfAndNotRead(t *testing.T) {
	root := rooted(t, "", "F: x + 1 => x - 1 :: short\n")
	if err := os.Remove(filepath.Join(root, "a", "a.go")); err != nil {
		t.Fatal(err)
	}
	letBy, warnings := readAt(t, root)
	said := strings.Join(warnings, "\n")
	if count.Positive(len(letBy)) || len(warnings) != count.One ||
		!strings.Contains(said, besideA+": a/a.go is gone") {
		t.Errorf("read %v, warned %v", letBy, warnings)
	}
}

// TestALineThatIsNoReasonBesideItsCodeIsRefused: a line beside its code
// that is not NAME :: WHY is refused, with the file, as in .mutants.
func TestALineThatIsNoReasonBesideItsCodeIsRefused(t *testing.T) {
	root := rooted(t, "", "F: x + 1 => x - 1\n")
	_, _, err := reasons(root, nil)
	if err == nil || !strings.Contains(err.Error(), besideA+":1:") {
		t.Errorf("a line with no reason: %v", err)
	}
	root = rooted(t, "no reason\n", "")
	if _, _, err := reasons(root, nil); err == nil {
		t.Error("a line of .mutants with no reason was read")
	}
}

// TestAFolderThatCannotBeWalkedIsRefused: a reasons folder the run
// cannot read is an error, not an empty list.
func TestAFolderThatCannotBeWalkedIsRefused(t *testing.T) {
	if os.Geteuid() == count.Nothing {
		t.Skip("root reads every folder")
	}
	root := rooted(t, "", "F: x + 1 => x - 1 :: short\n")
	shut := filepath.Join(root, besideDir, "a")
	if err := os.Chmod(shut, count.Nothing); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shut, folderMode) })
	if _, _, err := reasons(root, nil); err == nil {
		t.Error("a folder that cannot be read was read")
	}
}

// git runs git in root, as the run would, failing the test if it fails.
func git(t *testing.T, root string, args ...string) {
	t.Helper()
	who := []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"}
	if said, err := repo.Exec().Run(root, "", who, args); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, said)
	}
}

// committed is a root with a/a.go and its reasons for F and G
// committed, and git to ask.
func committed(t *testing.T) string {
	t.Helper()
	root := rooted(t, "", "F: x + 1 => x - 1 :: short\n"+
		"G: x - 1 => x + 1 :: long\n")
	git(t, root, "init", "-q")
	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "reasons")
	return root
}

// staleAt is the warnings reading the reasons at root gives, with git.
func staleAt(t *testing.T, root string) []string {
	t.Helper()
	_, warnings, err := reasons(root, repo.Exec())
	if err != nil {
		t.Fatal(err)
	}
	return warnings
}

// TestAReasonWhoseFunctionChangedIsStale: F changed since the commit
// that wrote its reason, so its line is warned of, by its number. G did
// not, so its line is not.
func TestAReasonWhoseFunctionChangedIsStale(t *testing.T) {
	root := committed(t)
	put(t, root, "a/a.go", strings.Replace(aSource, "x + 1", "x + 2",
		count.One))
	warnings := staleAt(t, root)
	said := strings.Join(warnings, "\n")
	if len(warnings) != count.One ||
		!strings.Contains(said, besideA+":1: stale: F has changed") {
		t.Errorf("warned %v", warnings)
	}
}

// TestAReasonWhoseFunctionIsAsItWasIsNotStale is the anti-test: a
// change to the constant, which no reason names, makes nothing stale.
func TestAReasonWhoseFunctionIsAsItWasIsNotStale(t *testing.T) {
	root := committed(t)
	put(t, root, "a/a.go", strings.Replace(aSource, "3", "4", count.One))
	if warnings := staleAt(t, root); count.Positive(len(warnings)) {
		t.Errorf("warned %v", warnings)
	}
}

// TestAReasonNotYetCommittedIsNotChecked: a line added and not yet
// committed has no commit to compare with, and is not said to be stale.
func TestAReasonNotYetCommittedIsNotChecked(t *testing.T) {
	root := committed(t)
	put(t, root, besideA, "F: x + 1 => x - 1 :: short\n"+
		"G: x - 1 => x + 1 :: long\n"+
		"package: Limit = 3 => Limit = 4 :: new\n")
	put(t, root, "a/a.go", strings.Replace(aSource, "3", "4", count.One))
	if warnings := staleAt(t, root); count.Positive(len(warnings)) {
		t.Errorf("warned %v", warnings)
	}
}

// TestAReasonForThePackageIsStaleWhenItsConstantsChange is the
// anti-test: the same line committed is checked, and the constant it
// names has changed.
func TestAReasonForThePackageIsStaleWhenItsConstantsChange(t *testing.T) {
	root := committed(t)
	put(t, root, besideA, "package: Limit = 3 => Limit = 4 :: new\n")
	git(t, root, "commit", "-q", "-am", "the package")
	put(t, root, "a/a.go", strings.Replace(aSource, "3", "4", count.One))
	warnings := staleAt(t, root)
	if len(warnings) != count.One ||
		!strings.Contains(warnings[count.First], "stale: package") {
		t.Errorf("warned %v", warnings)
	}
}

// TestAReasonFileGitCannotBlameIsSaidOnce: a reasons file outside any
// repository cannot be checked, and that is said once for the file.
func TestAReasonFileGitCannotBlameIsSaidOnce(t *testing.T) {
	root := rooted(t, "", "F: x + 1 => x - 1 :: short\n")
	warnings := staleAt(t, root)
	if len(warnings) != count.One ||
		!strings.Contains(warnings[count.First], "is not known") {
		t.Errorf("warned %v", warnings)
	}
}

// TestASourceNotThereWhenTheReasonWasWrittenIsStale: the reason was
// committed before its source was, so the function then was nothing,
// and it has changed since.
func TestASourceNotThereWhenTheReasonWasWrittenIsStale(t *testing.T) {
	root := t.TempDir()
	put(t, root, besideA, "F: x + 1 => x - 1 :: early\n")
	git(t, root, "init", "-q")
	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "reasons first")
	put(t, root, "a/a.go", aSource)
	warnings := staleAt(t, root)
	if len(warnings) != count.One ||
		!strings.Contains(warnings[count.First], "stale: F") {
		t.Errorf("warned %v", warnings)
	}
}

// TestTextOfASourceThatDoesNotParseIsTheSource: a source go cannot
// parse is compared whole, so any change to it shows.
func TestTextOfASourceThatDoesNotParseIsTheSource(t *testing.T) {
	if got := textOf("not go", "F"); got != "not go" {
		t.Errorf("text of what does not parse: %q", got)
	}
	if got := textOf(aSource, "F"); !strings.HasPrefix(got, "func F") {
		t.Errorf("text of F: %q", got)
	}
}

// TestBlameIsReadByItsHeadersAndText: a header gives the commit and the
// line's number, and the text after a tab is the line. what is neither
// is passed over.
func TestBlameIsReadByItsHeadersAndText(t *testing.T) {
	commit := strings.Repeat("a", len(uncommitted))
	porcelain := commit + " 1 7 1\nauthor t\nsummary a b c\n\tF: x :: y\n"
	got := blamedLines(porcelain)
	if len(got) != count.One || got[count.First].commit != commit ||
		got[count.First].number != 7 || got[count.First].text != "F: x :: y" {
		t.Errorf("read %+v", got)
	}
}

// TestALineNamingNoFunctionIsPassedOver: a blank line, a comment and a
// line with no function are not checked.
func TestALineNamingNoFunctionIsPassedOver(t *testing.T) {
	for _, line := range []string{"", "# why", "no function :: why"} {
		if _, ok := functionNamed(line); ok {
			t.Errorf("%q names a function", line)
		}
	}
	if function, ok := functionNamed("a/a.go F: x => y :: z"); !ok ||
		function != "F" {
		t.Errorf("a line naming F names %q", function)
	}
}
