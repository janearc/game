package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
)

// game5Repo is a repository holding the files given, by slash path under
// it, and an empty home to load it with.
func game5Repo(t *testing.T, files map[string]string) (repo, home string) {
	t.Helper()
	repo, home = t.TempDir(), t.TempDir()
	for name, text := range files {
		writeAt(t, filepath.Join(repo, filepath.FromSlash(name)), text)
	}
	return repo, home
}

// loadGame5 is Load of a repository made of the files given.
func loadGame5(t *testing.T, files map[string]string) (config.Config, error) {
	t.Helper()
	repo, home := game5Repo(t, files)
	return config.Load(home, home, repo)
}

// warned is whether a warning names the file ending in suffix, at the
// line, and says the fragment.
func warned(cfg config.Config, suffix string, at int, fragment string) bool {
	return slices.ContainsFunc(cfg.Warnings(), func(w config.Warning) bool {
		return strings.HasSuffix(w.Path(), filepath.FromSlash(suffix)) &&
			w.Line() == at && strings.Contains(w.Says(), fragment)
	})
}

// rule is the args of the first lint rule of a name, and whether there is
// one.
func rule(cfg config.Config, name string) ([]string, bool) {
	for _, each := range cfg.Lint() {
		if each.Name() == name {
			return each.Args(), true
		}
	}
	return nil, false
}

// rule 1: the folders give each line its leading words.
func TestGame5PathGivesLeadingWords(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/lint/abbreviations/esa.game": "ESA NOAA\n",
	})
	args, held := rule(cfg, "abbreviations")
	if err != nil || !held || !slices.Equal(args, []string{"ESA", "NOAA"}) {
		t.Fatalf("lint abbreviations read as %v %v: %v", args, held, err)
	}
}

// the anti-test: the same line with no folders above it is a whole line,
// and ESA is no key.
func TestAntiGame5PathGivesLeadingWords(t *testing.T) {
	t.Parallel()
	_, err := loadGame5(t, map[string]string{
		".game5/esa.game": "ESA NOAA\n",
	})
	if err == nil || !strings.Contains(err.Error(), "esa.game:1: ESA") {
		t.Fatalf("a top-level ESA line was read: %v", err)
	}
}

// rule 2: every folder in the table names its key, the plural and the key
// alike.
func TestGame5FoldersNameTheirKeys(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/omissions/a.game":   "drafts\n",
		".game5/omit/b.game":        "notes\n",
		".game5/excludes/a.game":    "fixtures\n",
		".game5/targets/demo.game":  "demo . :: go run ./demo\n",
		".game5/needs/contact.game": "CONTACT a way to reach you\n",
		".game5/project.game":       "name sample\nrapid checks 7\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Omit(), []string{"drafts", "notes"}) ||
		!slices.Equal(cfg.Exclude(), []string{"fixtures"}) ||
		len(cfg.Targets()) != count.One || len(cfg.Needs()) != count.One ||
		cfg.Named() != "sample" || cfg.RapidChecks() != 7 {
		t.Fatalf("the folders were not read as their keys: %+v", cfg)
	}
}

// an include is read from the folder includes or include, as the
// line "include NAME REF" is read from a .game, and apart from the
// members of the stack folder.
func TestGame5ReadsIncludesAsTheGameDoes(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/includes/stacks.game": "tools v1\n",
		".game5/include/more.game":    "deeper main\n",
		".game5/stack/members.game":   "a main\nb v2 theirs\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	var includes, members []string
	for _, each := range cfg.Includes() {
		includes = append(includes, each.Name()+" "+each.Ref())
	}
	for _, each := range cfg.Stack() {
		members = append(members, each.Name()+" "+each.Ref())
	}
	if !slices.Equal(includes, []string{"deeper main", "tools v1"}) ||
		!slices.Equal(members, []string{"a main", "b v2"}) ||
		!cfg.IsTheirs("b") {
		t.Errorf("includes %v, members %v, theirs %v", includes, members,
			cfg.Theirs())
	}
}

// the anti-test: an include in a .game5 is refused for a name a member
// has, whichever file says it, as in a .game.
func TestAntiGame5ReadsIncludesAsTheGameDoes(t *testing.T) {
	t.Parallel()
	_, err := loadGame5(t, map[string]string{
		".game5/includes/stacks.game": "a v1\n",
		".game5/stack/members.game":   "a main\n",
	})
	if err == nil || !strings.Contains(err.Error(),
		"a is in the stack already") {
		t.Errorf("a name said twice: %v", err)
	}
}

// the anti-test: a folder not in the table is warned about and not read.
func TestAntiGame5FoldersNameTheirKeys(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/omission/a.game": "drafts\n",
	})
	if err != nil || count.Positive(len(cfg.Omit())) ||
		!warned(cfg, ".game5/omission", count.Nothing, "no key") {
		t.Fatalf("an unknown folder was read: %v %v", cfg.Omit(), err)
	}
}

// the table goes both ways: the folder a key is written in reads back as
// the key, and the key's own name does too.
func TestGame5TableGoesBothWays(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"lint", "omit", "target", "run",
		"exclude", "var", "hook", "needs", "wants", "patches", "stack",
		"include", "cover",
		"gpu", "sweep"} {
		folder, held := config.FolderFor(key)
		back, known := config.KeyFor(folder)
		self, named := config.KeyFor(key)
		if !held || !known || back != key || !named || self != key {
			t.Errorf("%s: folder %q %v, back %q %v, self %q %v", key,
				folder, held, back, known, self, named)
		}
	}
}

// the anti-test: a key said once has no folder, and a word that is no
// key's folder names none.
func TestAntiGame5TableGoesBothWays(t *testing.T) {
	t.Parallel()
	if folder, held := config.FolderFor("name"); held {
		t.Errorf("name has a folder, %q", folder)
	}
	if key, known := config.KeyFor("lints"); known {
		t.Errorf("lints names %q", key)
	}
}

// rule 3: a line that says its path again is warned about, naming file
// and line, and read without the words.
func TestGame5SayingThePathAgainWarns(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/lint/abbreviations/esa.game": "# ours\n" +
			"lint abbreviations ESA\n",
	})
	args, _ := rule(cfg, "abbreviations")
	at := count.Next(count.One)
	if err != nil || !slices.Equal(args, []string{"ESA"}) ||
		!warned(cfg, "esa.game", at, `read as "ESA"`) {
		t.Fatalf("read %v, warned %v: %v", args, cfg.Warnings(), err)
	}
}

// the anti-test: a line that says only part of its path is read as it
// stands, with no warning.
func TestAntiGame5SayingThePathAgainWarns(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/lint/abbreviations/esa.game": "lint ESA\n",
	})
	args, _ := rule(cfg, "abbreviations")
	if err != nil || !slices.Equal(args, []string{"lint", "ESA"}) ||
		count.Positive(len(cfg.Warnings())) {
		t.Fatalf("read %v, warned %v: %v", args, cfg.Warnings(), err)
	}
}

// rule 4: a key said once, said in two files, warns naming both, and the
// later file's stands.
func TestGame5TheLaterFileStands(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/a.game": "name first\n",
		".game5/b.game": "name second\n",
	})
	if err != nil || cfg.Named() != "second" ||
		!warned(cfg, "b.game", count.One, "a.game too") {
		t.Fatalf("named %q, warned %v: %v", cfg.Named(),
			cfg.Warnings(), err)
	}
}

// the anti-test: said in one file, it is not warned about.
func TestAntiGame5TheLaterFileStands(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/a.game": "name first\nlicense LICENSE\n",
	})
	if err != nil || cfg.Named() != "first" ||
		count.Positive(len(cfg.Warnings())) {
		t.Fatalf("named %q, warned %v: %v", cfg.Named(),
			cfg.Warnings(), err)
	}
}

// rule 4: vars/ is read first, so a file sorted before it may use its
// names; and a file's own var stands in that file.
func TestGame5VarsAreReadFirst(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/vars/tools.game":  "TOOLS /opt/tools\nDOCS $TOOLS/docs\n",
		".game5/vars/zz.game":     "MORE $DOCS/more\n",
		".game5/excludes/a.game":  "$MORE\n",
		".game5/a.game":           "var TOOLS /mine\nomit $TOOLS\n",
		".game5/omissions/b.game": "$TOOLS/x\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Exclude(), []string{"/opt/tools/docs/more"}) ||
		!slices.Equal(cfg.Omit(), []string{"/mine", "/opt/tools/x"}) {
		t.Fatalf("exclude %v, omit %v", cfg.Exclude(), cfg.Omit())
	}
}

// the anti-test: a var said outside vars/ reaches no other file.
func TestAntiGame5VarsAreReadFirst(t *testing.T) {
	t.Parallel()
	_, err := loadGame5(t, map[string]string{
		".game5/a.game":           "var TOOLS /opt/tools\n",
		".game5/omissions/b.game": "$TOOLS/x\n",
	})
	if err == nil || !strings.Contains(err.Error(), "TOOLS is no var") {
		t.Fatalf("a top-level var reached another file: %v", err)
	}
}

// rule 5: what is in the wrong place is warned about and read past.
func TestGame5WarnsAndReadsPast(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/scratch/a.game":      "x\n",
		".game5/lint/notes.txt":      "width 80\n",
		".game5/lint/empty.game":     " \n\n",
		".game5/omissions/ok.game":   "drafts\n",
		".game5/testing/r/out.json":  "{}\n",
		".game5/metrics/analysis.md": "# what the runs said\n",
	})
	if err != nil || !slices.Equal(cfg.Omit(), []string{"drafts"}) {
		t.Fatalf("omit %v: %v", cfg.Omit(), err)
	}
	for suffix, says := range map[string]string{
		".game5/scratch":  "no key is named scratch",
		"lint/notes.txt":  "not a .game file",
		"lint/empty.game": "the file is empty",
	} {
		if !warned(cfg, suffix, count.Nothing, says) {
			t.Errorf("%s: no %q in %v", suffix, says, cfg.Warnings())
		}
	}
	if len(cfg.Warnings()) != 3 {
		t.Errorf("testing or metrics was warned about: %v",
			cfg.Warnings())
	}
}

// the anti-test: a line wrong in itself is still an error, with its file
// and line.
func TestAntiGame5WarnsAndReadsPast(t *testing.T) {
	t.Parallel()
	_, err := loadGame5(t, map[string]string{
		".game5/lint/rules.game": "width 80\nnosuchlint\n",
	})
	if err == nil || !strings.Contains(err.Error(),
		filepath.FromSlash("lint/rules.game")+":2: lint: unknown lint") {
		t.Fatalf("a bad lint line was read past: %v", err)
	}
}

// rule 6: .game and .game5 together are warned about, and .game5 stands
// where both speak.
func TestGame5BothWarned(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game":               "name old\nomit drafts\n",
		".game5/project.game": "name new\n",
	})
	if err != nil || cfg.Named() != "new" ||
		!slices.Equal(cfg.Omit(), []string{"drafts"}) ||
		!warned(cfg, ".game", count.Nothing, "has .game and .game5") {
		t.Fatalf("named %q, warned %v: %v", cfg.Named(),
			cfg.Warnings(), err)
	}
}

// the anti-test: .game alone is read as it always was, with no warning.
func TestAntiGame5BothWarned(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game": "name old\nomit drafts\n",
	})
	if err != nil || cfg.Named() != "old" || cfg.Warnings() != nil {
		t.Fatalf("named %q, warned %v: %v", cfg.Named(),
			cfg.Warnings(), err)
	}
}

// rule 7: a game line in .game5 is warned about and not read.
func TestGame5NoGameLine(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/project.game": "name x\ngame 0.5.0\n",
	})
	_, asked := cfg.MinGame()
	if err != nil || asked ||
		!warned(cfg, "project.game", 2, "the line is not read") {
		t.Fatalf("asked %v, warned %v: %v", asked, cfg.Warnings(), err)
	}
}

// the anti-test: the same line in .game asks for that game.
func TestAntiGame5NoGameLine(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game": "name x\ngame 0.5.0\n",
	})
	if _, asked := cfg.MinGame(); err != nil || !asked {
		t.Fatalf(".game's game line was not read: %v", err)
	}
}

// dotfileLint is a home whose dotfile has lint rules, and a repository
// made of the files given.
func dotfileLint(t *testing.T, files map[string]string) config.Config {
	t.Helper()
	repo, home := game5Repo(t, files)
	writeAt(t, filepath.Join(home, ".config", "game", "config"),
		"lint width 100\nlint comments\n")
	cfg, err := config.Load(home, home, repo)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// rule 8: a lint rule in .game5 replaces the dotfile's rules, as one in
// .game does.
func TestGame5LintReplaces(t *testing.T) {
	t.Parallel()
	cfg := dotfileLint(t, map[string]string{
		".game5/lint/width.game": "width 80\n",
	})
	want := []config.Rule{config.Ruled("width", "80")}
	if !reflect.DeepEqual(cfg.Lint(), want) {
		t.Fatalf("lint %v, want %v", cfg.Lint(), want)
	}
}

// the anti-test: an allowance is no rule, so the dotfile's stay.
func TestAntiGame5LintReplaces(t *testing.T) {
	t.Parallel()
	cfg := dotfileLint(t, map[string]string{
		".game5/lint/allow/readme.game": "README.md rows\n",
	})
	if len(cfg.Lint()) != 3 {
		t.Fatalf("the dotfile's rules went: %v", cfg.Lint())
	}
}

// rule 9: a link in .game5 is not followed, so nothing outside the
// repository is read.
func TestGame5ReadsNothingOutside(t *testing.T) {
	t.Parallel()
	outside := filepath.Join(t.TempDir(), "omit.game")
	writeAt(t, outside, "secret\n")
	repo, home := game5Repo(t, map[string]string{
		".game5/omissions/ok.game": "drafts\n",
	})
	link := filepath.Join(repo, ".game5", "omissions", "out.game")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home, home, repo)
	if err != nil || !slices.Equal(cfg.Omit(), []string{"drafts"}) ||
		!warned(cfg, "out.game", count.Nothing, "not a plain file") {
		t.Fatalf("omit %v, warned %v: %v", cfg.Omit(), cfg.Warnings(),
			err)
	}
}

// the anti-test: the same file, inside the repository, is read.
func TestAntiGame5ReadsNothingOutside(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{
		".game5/omissions/ok.game":  "drafts\n",
		".game5/omissions/out.game": "secret\n",
	})
	if err != nil || !slices.Equal(cfg.Omit(),
		[]string{"drafts", "secret"}) {
		t.Fatalf("omit %v: %v", cfg.Omit(), err)
	}
}

// a .game5 that is a file, or a link, is warned about and not read.
func TestGame5NotADirectory(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{".game5": "omit x\n"})
	if err != nil || cfg.Omit() != nil ||
		!warned(cfg, ".game5", count.Nothing, "not a directory") {
		t.Fatalf("omit %v, warned %v: %v", cfg.Omit(), cfg.Warnings(),
			err)
	}
}

// the anti-test: no .game5 at all says nothing.
func TestAntiGame5NotADirectory(t *testing.T) {
	t.Parallel()
	cfg, err := loadGame5(t, map[string]string{"go.mod": "module x\n"})
	if err != nil || cfg.Warnings() != nil {
		t.Fatalf("warned %v: %v", cfg.Warnings(), err)
	}
}
