package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// converted is a repository holding the .game, converted and written.
func converted(t drawer, base, game string) (string, config.Conversion) {
	t.Helper()
	repo := fresh(t, base)
	put(t, filepath.Join(repo, ".game"), game)
	done, err := config.Convert(repo)
	if err != nil {
		t.Fatalf("%v\n%s", err, game)
	}
	if err := done.Write(repo); err != nil {
		t.Fatal(err)
	}
	return repo, done
}

// textOf is what the conversion wrote at the path, and whether it did.
func textOf(done config.Conversion, rel string) (string, bool) {
	for _, made := range done.Files {
		if made.Path == rel {
			return made.Text, true
		}
	}
	return "", false
}

// pathsOf is every path the conversion writes.
func pathsOf(done config.Conversion) []string {
	var paths []string
	for _, made := range done.Files {
		paths = append(paths, made.Path)
	}
	return paths
}

// roundTrip is what is wrong, if anything, with a .game that is
// converted: the .game is loaded, converted, moved aside, and the .game5
// loaded alone, and the two are held to the same configuration.
func roundTrip(t drawer, base, game string) (config.Conversion,
	[]string) {
	t.Helper()
	repo := fresh(t, base)
	put(t, filepath.Join(repo, ".game"), game)
	whole, err := config.Load(base, base, repo)
	if err != nil {
		t.Fatalf("the .game does not load: %v\n%s", err, game)
	}
	done, err := config.Convert(repo)
	if err != nil {
		t.Fatalf("%v\n%s", err, game)
	}
	if err := done.Write(repo); err != nil {
		t.Fatal(err)
	}
	same, err := config.Compare(repo)
	if err != nil {
		t.Fatal(err)
	}
	if count.Positive(len(same)) {
		return done, same
	}
	err = os.Rename(filepath.Join(repo, ".game"),
		filepath.Join(repo, ".game.aside"))
	if err != nil {
		t.Fatal(err)
	}
	split, err := config.Load(base, base, repo)
	if err != nil {
		return done, []string{"the .game5 does not load: " + err.Error()}
	}
	said := config.Differences(whole, split)
	for _, warning := range split.Warnings() {
		said = append(said, "warned: "+warning.String())
	}
	return done, said
}

// every .game under testdata that loads is converted and read back as
// the same configuration. this repository has no .game of its own to
// add: it keeps a .game5.
func TestConvertReadsBackAsTheSame(t *testing.T) {
	games, err := filepath.Glob("testdata/real/*.game")
	if err != nil {
		t.Fatal(err)
	}
	if len(games) == 0 {
		t.Fatal("no .game under testdata/real, so nothing was converted")
	}
	for _, game := range games {
		raw, err := os.ReadFile(game)
		if err != nil {
			t.Fatal(err)
		}
		base, repo := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, ".game"), string(raw))
		if _, err := config.Load(base, base, repo); err != nil {
			t.Logf("%s does not load, so it is refused: %v", game, err)
			if _, err := config.Convert(repo); err == nil {
				t.Errorf("%s was converted though it does not load", game)
			}
			continue
		}
		if _, said := roundTrip(t, t.TempDir(), string(raw)); said != nil {
			t.Errorf("%s reads back differently: %v", game, said)
		}
	}
}

// the anti-test: a .game5 that says something else is told apart.
func TestAntiConvertReadsBackAsTheSame(t *testing.T) {
	repo, _ := converted(t, t.TempDir(), "name a\nomit drafts\nlint width 80\n")
	put(t, filepath.Join(repo, ".game5", "omissions", "paths.game"),
		"other\n")
	said, err := config.Compare(repo)
	if err != nil || len(said) != count.One ||
		!strings.HasPrefix(said[count.First], "omit:") {
		t.Fatalf("said %v: %v", said, err)
	}
}

// comments go with the line below them, and the header goes to the
// project file.
func TestConvertCarriesComments(t *testing.T) {
	_, done := converted(t, t.TempDir(), "# the header\n# says what this is\n"+
		"name x\n\n# why omit\nomit drafts\n\n# floating\n\n"+
		"omit more\n# last words\n")
	omit, _ := textOf(done, ".game5/omissions/paths.game")
	project, _ := textOf(done, ".game5/project.game")
	if omit != "# why omit\ndrafts\n\n# floating\nmore\n" ||
		project != "# the header\n# says what this is\nname x\n\n"+
			"# last words\n" {
		t.Errorf("omit:\n%s\nproject:\n%s", omit, project)
	}
}

// the anti-test: with no comments, none are written.
func TestAntiConvertCarriesComments(t *testing.T) {
	_, done := converted(t, t.TempDir(), "name x\nomit drafts\n")
	for _, made := range done.Files {
		if strings.Contains(made.Text, "#") {
			t.Errorf("%s: %q", made.Path, made.Text)
		}
	}
}

// lines of one name go in a file of that name, and a line of another
// name goes in another.
func TestConvertNamesFilesForPeople(t *testing.T) {
	_, done := converted(t, t.TempDir(), "target a . :: x\ntarget b . :: y\n"+
		"target b . :: z\nrun r . :: w\nstack p main\nlint allow f.md width\n"+
		"lint width 80\nvar V 1\nneeds N why\ncover allow f why\n"+
		"cover 80\ngpu ./g\nsweep allow f emails\n"+
		"exclude e\nomit o\npatches p/q\n")
	want := []string{".game5/cover/allow.game", ".game5/cover/floor.game",
		".game5/excludes/paths.game", ".game5/gpu/packages.game",
		".game5/lint/allow.game", ".game5/lint/rules.game",
		".game5/needs/n.game", ".game5/omissions/paths.game",
		".game5/patches/dirs.game", ".game5/runs/r.game",
		".game5/stack/members.game", ".game5/sweep/allow.game",
		".game5/targets/a.game", ".game5/targets/b.game",
		".game5/vars/vars.game"}
	if got := pathsOf(done); !slices.Equal(got, want) {
		t.Errorf("wrote %v, want %v", got, want)
	}
	if b, _ := textOf(done, ".game5/targets/b.game"); b !=
		"b . :: y\n\nb . :: z\n" && b != "b . :: y\nb . :: z\n" {
		t.Errorf("b:\n%s", b)
	}
}

// the anti-test: a key said once goes in the project file, not a folder.
func TestAntiConvertNamesFilesForPeople(t *testing.T) {
	_, done := converted(t, t.TempDir(), "name x\nlicense L\nrapid checks 5\n")
	got := pathsOf(done)
	if !slices.Equal(got, []string{".game5/project.game"}) {
		t.Errorf("wrote %v", got)
	}
}

// when grouping by name would change the order, files are numbered.
func TestConvertKeepsTheOrderOfAKey(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "target a . :: 1\ntarget b . :: 2\n"+
		"target a . :: 3\n")
	want := []string{".game5/targets/01-a.game",
		".game5/targets/02-b.game", ".game5/targets/03-a.game"}
	if got := pathsOf(done); !slices.Equal(got, want) || said != nil {
		t.Errorf("wrote %v, differs %v", got, said)
	}
}

// the anti-test: in order, the names are plain.
func TestAntiConvertKeepsTheOrderOfAKey(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "target a . :: 1\ntarget a . :: 3\n"+
		"target b . :: 2\n")
	want := []string{".game5/targets/a.game", ".game5/targets/b.game"}
	if got := pathsOf(done); !slices.Equal(got, want) || said != nil {
		t.Errorf("wrote %v, differs %v", got, said)
	}
}

// includes and members said in turn, as a stack says them, are the same
// stack read from the .game5: each kept in its own folder in the order
// said, and the two lists the same whichever folder is read first.
func TestConvertKeepsIncludesAndMembersTheSame(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "stack a main\n"+
		"include tools v1\nstack b main theirs\ninclude deeper main\n")
	want := []string{".game5/includes/stacks.game",
		".game5/stack/members.game"}
	if got := pathsOf(done); !slices.Equal(got, want) || said != nil {
		t.Errorf("wrote %v, differs %v", got, said)
	}
	text, _ := textOf(done, ".game5/includes/stacks.game")
	if text != "tools v1\ndeeper main\n" {
		t.Errorf("the includes:\n%s", text)
	}
}

// the anti-test: an include a .game5 does not say is a difference, so
// that a comparison that left includes out would be caught.
func TestAntiConvertSeesAMissingInclude(t *testing.T) {
	repo, _ := converted(t, t.TempDir(), "stack a main\ninclude tools v1\n")
	gone := filepath.Join(repo, ".game5", "includes")
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	said, err := config.Compare(repo)
	if err != nil || len(said) != count.One ||
		!strings.HasPrefix(said[count.First], "includes: ") {
		t.Errorf("differences %v, %v", said, err)
	}
}

// lint rules and allowances may be mixed; the order is kept.
func TestConvertKeepsMixedLintInOrder(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "lint width 80\nlint allow a.md width\n"+
		"lint rows 25\n")
	if said != nil || len(done.Files) != 3 ||
		!strings.Contains(done.Files[count.First].Path, "01-") {
		t.Errorf("wrote %v, differs %v", pathsOf(done), said)
	}
}

// lint tab reads the same from a .game and from the .game5 convert
// writes of it, as lint width does: compare finds no difference, and the
// rule is in the converted lint.
func TestConvertKeepsLintTabAsLintWidthIsKept(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "lint width 80\nlint tab 2\n")
	rules, whole := textOf(done, ".game5/lint/rules.game")
	if said != nil || !whole || !strings.Contains(rules, "tab 2") {
		t.Errorf("wrote %v, differs %v, rules %q", pathsOf(done), said, rules)
	}
}

// the anti-test: a tab said two ways is a different configuration, and
// compare says so.
func TestAntiConvertKeepsLintTabAsLintWidthIsKept(t *testing.T) {
	base := t.TempDir()
	repo, _ := converted(t, base, "lint width 80\nlint tab 2\n")
	put(t, filepath.Join(repo, ".game"), "lint width 80\nlint tab 4\n")
	same, err := config.Compare(repo)
	if err != nil || !count.Positive(len(same)) {
		t.Errorf("tab 2 and tab 4 compared the same: %v, %v", same, err)
	}
}

// a line that says its key again would be cut by the reader, so the
// key's lines go whole at the top.
func TestConvertKeepsALineThatSaysItsKeyAgain(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "target target . :: x\ntarget b . :: y\n")
	if _, whole := textOf(done, ".game5/target.game"); !whole ||
		said != nil {
		t.Errorf("wrote %v, differs %v", pathsOf(done), said)
	}
}

// the anti-test: another name is not.
func TestAntiConvertKeepsALineThatSaysItsKeyAgain(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "target other . :: x\n")
	if _, whole := textOf(done, ".game5/target.game"); whole ||
		said != nil {
		t.Errorf("wrote %v, differs %v", pathsOf(done), said)
	}
}

// the equals sign between a key and its value is not carried into a
// folder's file.
func TestConvertDropsTheEqualsSign(t *testing.T) {
	done, said := roundTrip(t, t.TempDir(), "omit = drafts\nname = x\n")
	text, _ := textOf(done, ".game5/omissions/paths.game")
	if said != nil || text != "drafts\n" {
		t.Errorf("omit %q, differs %v", text, said)
	}
}

// the game line is not written and is told.
func TestConvertDropsTheGameLine(t *testing.T) {
	_, done := converted(t, t.TempDir(), "game 0.4.0\nname x\n")
	if done.Dropped != "0.4.0" {
		t.Errorf("dropped %q", done.Dropped)
	}
	for _, made := range done.Files {
		if strings.Contains(made.Text, "0.4.0") {
			t.Errorf("%s says it: %q", made.Path, made.Text)
		}
	}
}

// the anti-test: with no game line, none is told.
func TestAntiConvertDropsTheGameLine(t *testing.T) {
	_, done := converted(t, t.TempDir(), "name x\n")
	if done.Dropped != "" {
		t.Errorf("dropped %q", done.Dropped)
	}
}

// a second convert writes nothing, and says why.
func TestConvertTwiceWritesNothing(t *testing.T) {
	repo, _ := converted(t, t.TempDir(), "name x\nomit d\n")
	before := listing(t, repo)
	_, err := config.Convert(repo)
	if !errors.Is(err, config.ErrConverted) ||
		!slices.Equal(listing(t, repo), before) {
		t.Errorf("second convert: %v", err)
	}
	done := config.Conversion{Files: []config.Made{{Path: "x"}}}
	if err := done.Write(repo); !errors.Is(err, config.ErrConverted) ||
		!slices.Equal(listing(t, repo), before) {
		t.Errorf("second write: %v", err)
	}
}

// the anti-test: the first convert does write.
func TestAntiConvertTwiceWritesNothing(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, ".game"), "name x\n")
	before := listing(t, repo)
	if _, err := config.Convert(repo); err != nil ||
		!slices.Equal(listing(t, repo), before) {
		t.Errorf("planning changed the tree or failed: %v", err)
	}
	converted(t, t.TempDir(), "name x\n")
}

// convert makes a plan with nothing written, and refuses what is not
// there or does not read.
func TestConvertRefuses(t *testing.T) {
	repo := t.TempDir()
	if _, err := config.Convert(repo); err == nil {
		t.Error("a repository with no .game was converted")
	}
	put(t, filepath.Join(repo, ".game"), "nonsense here\n")
	if _, err := config.Convert(repo); err == nil {
		t.Error("a .game that does not read was converted")
	}
	if _, err := config.Convert(filepath.Join(repo, "gone")); err == nil {
		t.Error("a repository that is not there was converted")
	}
	if _, err := config.Compare(filepath.Join(repo, "gone")); err == nil {
		t.Error("a repository that is not there was compared")
	}
	if _, err := config.Compare(t.TempDir()); err == nil {
		t.Error("a repository with no .game was compared")
	}
	put(t, filepath.Join(repo, ".game"), "nonsense here\n")
	if _, err := config.Compare(repo); err == nil {
		t.Error("a .game that does not read was compared")
	}
}

// the anti-test: a .game that reads is converted.
func TestAntiConvertRefuses(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, ".game"), "name x\n")
	if _, err := config.Convert(repo); err != nil {
		t.Error(err)
	}
}

// a .game5 that does not read is a difference, and not an error.
func TestCompareSaysAGame5ThatDoesNotRead(t *testing.T) {
	repo, _ := converted(t, t.TempDir(), "name x\nomit d\n")
	put(t, filepath.Join(repo, ".game5", "zzz.game"),
		"nonsense 1\n")
	said, err := config.Compare(repo)
	if err != nil || len(said) != count.One ||
		!strings.Contains(said[count.First], "does not read") {
		t.Errorf("said %v: %v", said, err)
	}
}

// a $name does not reach a file of its own, so the .game5 does not read
// and the comparison says so.
func TestConvertSaysWhatItCannotCarry(t *testing.T) {
	repo, _ := converted(t, t.TempDir(), "name x\nomit $name/out\n")
	said, err := config.Compare(repo)
	if err != nil || len(said) != count.One {
		t.Errorf("said %v: %v", said, err)
	}
}

// the anti-test: a var does.
func TestAntiConvertSaysWhatItCannotCarry(t *testing.T) {
	_, said := roundTrip(t, t.TempDir(), "var V x\nomit $V/out\n")
	if said != nil {
		t.Errorf("said %v", said)
	}
}

// every field of a config is compared or named as not compared, so a
// new one is not missed.
func TestDifferencesCoverEveryField(t *testing.T) {
	var cfg config.Config
	kind := reflect.TypeOf(cfg)
	for i := range kind.NumField() {
		name := kind.Field(i).Name
		if !config.Compares(name) {
			t.Errorf("%s is neither compared nor left out", name)
		}
	}
}

// the anti-test: a name that is not a field is not claimed.
func TestAntiDifferencesCoverEveryField(t *testing.T) {
	if config.Compares("noSuchField") {
		t.Error("a field that is not there was compared")
	}
}

// listing is every path under the directory.
func listing(t drawer, repo string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(repo, func(at string, _ os.DirEntry,
		err error) error {
		paths = append(paths, at)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

// the two planted cases of the plan are the reader's own tests: a setting
// said in two files warns naming both and the later stands
// (TestGame5TheLaterFileStands), and a .game beside a .game5 warns and
// the .game5 stands (TestGame5BothWarned), both in game5_test.go.

// drawer is what the helpers need of a test, which a rapid test is too.
type drawer interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
}

// fresh is a new directory under base.
func fresh(t drawer, base string) string {
	t.Helper()
	dir, err := os.MkdirTemp(base, "repo")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// a name that is not plain is made so, and a name with nothing plain in
// it is the key's.
func TestConvertMakesPlainNames(t *testing.T) {
	long := strings.Repeat("x", 70)
	_, done := converted(t, t.TempDir(), "target -dash . :: b\ntarget --- . :: c\ntarget Up . :: a\n"+
		"target "+long+" . :: d\n")
	want := []string{".game5/targets/dash.game",
		".game5/targets/target.game",
		".game5/targets/up.game",
		".game5/targets/" + long[:60] + ".game"}
	got := pathsOf(done)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("wrote %v, want %v", got, want)
	}
}

// the anti-test: a plain name is kept as it is.
func TestAntiConvertMakesPlainNames(t *testing.T) {
	_, done := converted(t, t.TempDir(), "target a.b_c-1 . :: a\n")
	if got := pathsOf(done); !slices.Equal(got,
		[]string{".game5/targets/a.b_c-1.game"}) {
		t.Errorf("wrote %v", got)
	}
}

// a write that cannot be made is an error, and one that cannot leave
// the repository is not made.
func TestConversionWriteSaysWhatFails(t *testing.T) {
	gone := config.Conversion{}
	if err := gone.Write(filepath.Join(t.TempDir(), "no")); err == nil {
		t.Error("written to a repository that is not there")
	}
	for _, files := range [][]config.Made{
		{{Path: ".game5/a"}, {Path: ".game5/a/b.game"}},
		{{Path: ".game5"}},
		{{Path: "../escape.game"}},
	} {
		repo := t.TempDir()
		err := config.Conversion{Files: files}.Write(repo)
		if err == nil {
			t.Errorf("%v was written", files)
		}
	}
}

// the anti-test: a plain conversion is written.
func TestAntiConversionWriteSaysWhatFails(t *testing.T) {
	repo := t.TempDir()
	files := []config.Made{{Path: ".game5/a/b.game", Text: "x\n"}}
	if err := (config.Conversion{Files: files}).Write(repo); err != nil {
		t.Error(err)
	}
}

// a repository that cannot be written to is an error that is not
// ErrConverted.
func TestConversionWriteToARepositoryThatIsNotWritable(t *testing.T) {
	repo := t.TempDir()
	if err := os.Chmod(repo, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(repo, 0o755) })
	err := config.Conversion{}.Write(repo)
	if err == nil || errors.Is(err, config.ErrConverted) {
		t.Errorf("wrote to a read-only repository: %v", err)
	}
}

// the anti-test: a repository that already has .game5 is ErrConverted.
func TestAntiConversionWriteToARepositoryThatIsNotWritable(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, ".game5", "x.game"), "x\n")
	err := config.Conversion{}.Write(repo)
	if !errors.Is(err, config.ErrConverted) {
		t.Errorf("wrote over a .game5: %v", err)
	}
}

// Verify says what differs, and says a .game that does not read as a
// difference.
func TestConversionVerify(t *testing.T) {
	repo, done := converted(t, t.TempDir(), "name x\nomit d\n")
	if said := done.Verify(repo); said != nil {
		t.Errorf("a fresh conversion differs: %v", said)
	}
	said := config.FromSource("nonsense 1\n").Verify(repo)
	if len(said) != count.One || !strings.Contains(said[count.First],
		"nonsense") {
		t.Errorf("said %v", said)
	}
}

// the anti-test: a conversion of another .game differs.
func TestAntiConversionVerify(t *testing.T) {
	repo, _ := converted(t, t.TempDir(), "name x\nomit d\n")
	said := config.FromSource("name x\nomit e\n").Verify(repo)
	if len(said) != count.One {
		t.Errorf("said %v", said)
	}
}
