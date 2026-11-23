package signature_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/signature"
)

// head is a hash as git says one, long enough to be cut short.
const head = "0123456789abcdef0123456789abcdef01234567"

// git is what a mocked git says: its output by arguments, a command
// not named failing.
type git map[string]string

// tree is a repository in a folder of the test's, with git mocked as
// the answers say. the files are written by the test.
func tree(t *testing.T, answers git) (repo.Repo, string) {
	t.Helper()
	dir := t.TempDir()
	runner := NewMockRunner(gomock.NewController(t))
	runner.EXPECT().Run(dir, gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_, _ string, _, args []string) (string, error) {
			say, ok := answers[strings.Join(args, " ")]
			if !ok {
				return "", errors.New("git: no answer for " +
					strings.Join(args, " "))
			}
			return say, nil
		}).AnyTimes()
	return repo.At(dir, runner), dir
}

// tracked is a git that lists these files, at a commit, clean.
func tracked(names ...string) git {
	return git{
		"ls-files -z":                strings.Join(names, "\x00") + "\x00",
		"rev-parse --verify -q HEAD": head + "\n",
		"status --porcelain -- . :(exclude)" + signature.Analysis: "",
	}
}

// put writes a file under the folder.
func put(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOfByEnding(t *testing.T) {
	for file, want := range map[string]signature.Language{
		"a.go": signature.Go, "x/y/a_test.go": signature.GoTest,
		"a.md": signature.Markdown, "a.sh": signature.Shell,
		"a.bash": signature.Shell, "a.zsh": signature.Shell,
		"a.c": signature.C, "a.h": signature.C,
		"a.yaml": signature.YAML, "a.yml": signature.YAML,
		"a.toml": signature.TOML, "a.json": signature.JSON,
		".game": signature.Game, "x/.game": signature.Game,
		".game5/omissions/paths.game": signature.Game,
		"Makefile":                    signature.Other,
		"a.txt":                       signature.Other,
	} {
		if got := signature.Of(file); got != want {
			t.Errorf("Of(%q) = %v, want %v", file, got, want)
		}
	}
}

// the anti-test: one change to the name, the other answer.
func TestOfAnswersOtherWhenTheEndingIsNotOne(t *testing.T) {
	for file, was := range map[string]signature.Language{
		"a_test.go":  signature.GoTest,
		"a.game":     signature.Game,
		"a.go":       signature.Go,
		"a.markdown": signature.Other,
	} {
		changed := map[string]string{
			"a_test.go": "a_tests.go", "a.game": "a.gamex",
			"a.go": "a.gox", "a.markdown": "a.md",
		}[file]
		if signature.Of(changed) == was {
			t.Errorf("%q and %q are both %v", file, changed, was)
		}
	}
}

func TestLanguageNamesItself(t *testing.T) {
	if signature.GoTest.String() != "go test" ||
		signature.Other.String() != "other" {
		t.Fatal(signature.GoTest, signature.Other)
	}
}

func TestLines(t *testing.T) {
	for _, one := range []struct {
		body  string
		lines int
	}{
		{"", 0}, {"\n", 1}, {"a", 1}, {"a\n", 1}, {"a\nb", 2},
		{"a\nb\n", 2}, {"\n\n", 2},
	} {
		got, binary := signature.Lines([]byte(one.body))
		if got != one.lines || binary {
			t.Errorf("Lines(%q) = %d, %v; want %d", one.body, got,
				binary, one.lines)
		}
	}
}

// the anti-test: a NUL makes it binary and takes the lines away, and a
// NUL past the first 8000 bytes does not.
func TestLinesBinaryByNULInTheFirst8000(t *testing.T) {
	near := append([]byte("a\nb\n"), 0)
	got, binary := signature.Lines(near)
	if got != count.Nothing || !binary {
		t.Fatalf("near NUL: %d lines, binary %v", got, binary)
	}
	body := []byte(strings.Repeat("x", 7999) + "\x00")
	if _, binary := signature.Lines(body); !binary {
		t.Fatal("a NUL as byte 8000 is binary")
	}
	far := []byte(strings.Repeat("x", 8000) + "\x00\nb\n")
	got, binary = signature.Lines(far)
	if binary || got != 2 {
		t.Fatalf("far NUL: %d lines, binary %v", got, binary)
	}
}

// dirOf is a directory with this many lines of go and of go tests.
func dirOf(code, tests int) signature.Dir {
	var dir signature.Dir
	dir.Lines[signature.Go] = code
	dir.Lines[signature.GoTest] = tests
	return dir
}

func TestBandEdges(t *testing.T) {
	for _, one := range []struct {
		code, tests int
		want        signature.Band
	}{
		{10, 0, signature.Fewer}, {10, 7, signature.Fewer},
		{10, 8, signature.AboutAsMany}, {10, 14, signature.AboutAsMany},
		{10, 15, signature.Twice}, {10, 34, signature.Twice},
		{10, 35, signature.FiveTimes}, {10, 69, signature.FiveTimes},
		{10, 70, signature.More}, {10, 700, signature.More},
		{0, 5, signature.More}, {1, 0, signature.Fewer},
	} {
		if got := dirOf(one.code, one.tests).BandOf(); got != one.want {
			t.Errorf("%d code, %d tests: %v, want %v", one.code,
				one.tests, got, one.want)
		}
	}
}

// the anti-test: one more test line at each edge moves the band.
func TestBandMovesOneLineOverTheEdge(t *testing.T) {
	for _, edge := range []int{8, 15, 35, 70} {
		under := dirOf(10, edge-1).BandOf()
		over := dirOf(10, edge).BandOf()
		if under == over || over != under+1 {
			t.Errorf("edge %d: %v then %v", edge, under, over)
		}
	}
}

func TestBandNamesThemselves(t *testing.T) {
	if signature.Fewer.String() != "fewer" ||
		signature.More.String() != "more" {
		t.Fatal(signature.Fewer, signature.More)
	}
}

func TestRatio(t *testing.T) {
	if got := dirOf(4, 10).Ratio(); got != "2.5" {
		t.Errorf("ratio %q", got)
	}
	if got := dirOf(0, 10).Ratio(); got != "-" {
		t.Errorf("tests alone: ratio %q", got)
	}
	if got := dirOf(10, 0).Ratio(); got != "0.0" {
		t.Errorf("no tests: ratio %q", got)
	}
}

func TestDirSaysWhatItHolds(t *testing.T) {
	dir := dirOf(3, 4)
	dir.Lines[signature.Markdown] = 5
	if dir.Sum() != 12 || dir.Other() != 5 || !dir.IsPackage() {
		t.Fatalf("%+v", dir)
	}
	var docs signature.Dir
	docs.Lines[signature.Markdown] = 5
	if docs.IsPackage() {
		t.Fatal("markdown alone is not a package")
	}
}

func TestBuildAddsUpByDirectory(t *testing.T) {
	sig := signature.Build([]signature.File{
		{Path: "b/x.go", Lines: 10}, {Path: "b/x_test.go", Lines: 40},
		{Path: "a/y.go", Lines: 5}, {Path: "README.md", Lines: 3},
		{Path: "a/blob.bin", Binary: true},
	})
	var names []string
	for _, dir := range sig.Dirs {
		names = append(names, dir.Name)
	}
	if strings.Join(names, " ") != ". a b" {
		t.Fatalf("dirs %v", names)
	}
	a, b := sig.Dirs[1], sig.Dirs[2]
	if a.Code() != 5 || a.Files != 2 || a.Binary != 1 ||
		a.Count[signature.Other] != 1 {
		t.Errorf("a: %+v", a)
	}
	if b.Code() != 10 || b.Tests() != 40 || b.BandOf() != signature.FiveTimes {
		t.Errorf("b: %+v", b)
	}
	if sig.Total.Files != 5 || sig.Total.Sum() != 58 ||
		sig.Packages != 2 || sig.Spread[signature.Fewer] != 1 ||
		sig.Spread[signature.FiveTimes] != 1 {
		t.Errorf("total: %+v, packages %d, spread %v", sig.Total,
			sig.Packages, sig.Spread)
	}
}

// the anti-test: the order of the files is not the answer.
func TestBuildIsTheSameInAnyOrder(t *testing.T) {
	files := []signature.File{
		{Path: "a/x.go", Lines: 1}, {Path: "b/y.go", Lines: 2},
		{Path: "c/z.md", Lines: 3},
	}
	forward := signature.Build(files).Markdown()
	files[0], files[2] = files[2], files[0]
	if signature.Build(files).Markdown() != forward {
		t.Fatal("order changed the signature")
	}
	files[0].Lines++
	if signature.Build(files).Markdown() == forward {
		t.Fatal("a changed line did not change the signature")
	}
}

func TestMeasureCountsTrackedFilesOnly(t *testing.T) {
	here, dir := tree(t, tracked("main.go", "main_test.go", "docs/a.md"))
	put(t, dir, "main.go", "package main\n\nfunc main() {}\n")
	put(t, dir, "main_test.go", "package main")
	put(t, dir, "docs/a.md", "# a\n")
	put(t, dir, "untracked.go", "package main\n\n\n\n")
	sig, err := signature.Measure(here)
	if err != nil {
		t.Fatal(err)
	}
	if sig.Total.Code() != 3 || sig.Total.Tests() != 1 ||
		sig.Total.Files != 3 || sig.Packages != 1 {
		t.Fatalf("%+v", sig)
	}
	if sig.Commit != "0123456" {
		t.Fatalf("commit %q", sig.Commit)
	}
}

// the anti-test: the same file, tracked, is counted.
func TestMeasureCountsTheFileOnceTracked(t *testing.T) {
	here, dir := tree(t, tracked("main.go", "untracked.go"))
	put(t, dir, "main.go", "package main\n")
	put(t, dir, "untracked.go", "package main\n\n\n\n")
	sig, err := signature.Measure(here)
	if err != nil || sig.Total.Code() != 5 {
		t.Fatalf("%+v, %v", sig, err)
	}
}

func TestMeasureCountsALastLineWithoutANewline(t *testing.T) {
	here, dir := tree(t, tracked("a.go"))
	put(t, dir, "a.go", "package a\nvar x = 1")
	sig, err := signature.Measure(here)
	if err != nil || sig.Total.Code() != 2 {
		t.Fatalf("%+v, %v", sig, err)
	}
}

func TestMeasureCountsABinaryAsAFileNotLines(t *testing.T) {
	here, dir := tree(t, tracked("a.png", "b.go"))
	put(t, dir, "a.png", "\x89PNG\n\x00\n\n\n")
	put(t, dir, "b.go", "package b\n")
	sig, err := signature.Measure(here)
	if err != nil {
		t.Fatal(err)
	}
	if sig.Total.Files != 2 || sig.Total.Binary != 1 ||
		sig.Total.Sum() != 1 || sig.Total.Lines[signature.Other] != 0 {
		t.Fatalf("%+v", sig.Total)
	}
}

func TestMeasureSkipsWhatIsGoneOrNotAPlainFile(t *testing.T) {
	here, dir := tree(t, tracked("gone.go", "link.go", "sub", "a.go"))
	put(t, dir, "a.go", "package a\n")
	put(t, dir, "real.go", "package a\n\n\n")
	if err := os.Symlink("real.go", filepath.Join(dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	sig, err := signature.Measure(here)
	if err != nil || sig.Total.Files != 1 || sig.Total.Code() != 1 {
		t.Fatalf("%+v, %v", sig, err)
	}
}

func TestMeasureDoesNotCountTheAnalysisFile(t *testing.T) {
	here, dir := tree(t, tracked("a.go", signature.Analysis))
	put(t, dir, "a.go", "package a\n")
	put(t, dir, signature.Analysis, "one\ntwo\nthree\n")
	sig, err := signature.Measure(here)
	if err != nil || sig.Total.Files != 1 || sig.Total.Sum() != 1 {
		t.Fatalf("%+v, %v", sig, err)
	}
}

func TestMeasureSaysDirtyAndNoCommit(t *testing.T) {
	answers := tracked("a.go")
	answers["status --porcelain -- . :(exclude)"+signature.Analysis] =
		" M a.go\n"
	here, dir := tree(t, answers)
	put(t, dir, "a.go", "package a\n")
	sig, err := signature.Measure(here)
	if err != nil || sig.Commit != "0123456-dirty" {
		t.Fatalf("%q, %v", sig.Commit, err)
	}
	delete(answers, "rev-parse --verify -q HEAD")
	sig, err = signature.Measure(here)
	if err != nil || sig.Commit != "no-commit-dirty" {
		t.Fatalf("%q, %v", sig.Commit, err)
	}
	answers["status --porcelain -- . :(exclude)"+signature.Analysis] = ""
	sig, err = signature.Measure(here)
	if err != nil || sig.Commit != "no-commit" {
		t.Fatalf("%q, %v", sig.Commit, err)
	}
}

func TestMeasureStopsOnWhatGitRefuses(t *testing.T) {
	here, _ := tree(t, git{})
	if _, err := signature.Measure(here); err == nil {
		t.Error("no listing, no signature")
	}
	answers := tracked("a.go")
	delete(answers, "status --porcelain -- . :(exclude)"+signature.Analysis)
	here, dir := tree(t, answers)
	put(t, dir, "a.go", "package a\n")
	if _, err := signature.Measure(here); err == nil {
		t.Error("no status, no signature")
	}
}

func TestMeasureNamesAFileItCannotRead(t *testing.T) {
	here, dir := tree(t, tracked("a.go"))
	put(t, dir, "a.go", "package a\n")
	if err := os.Chmod(filepath.Join(dir, "a.go"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := signature.Measure(here); err == nil {
		t.Fatal("an unreadable file is an error")
	}
}

func TestMeasureNeedsAFolder(t *testing.T) {
	runner := NewMockRunner(gomock.NewController(t))
	missing := filepath.Join(t.TempDir(), "gone")
	if _, err := signature.Measure(repo.At(missing, runner)); err == nil {
		t.Fatal("no folder, no signature")
	}
	if err := signature.Write(repo.At(missing, runner),
		signature.Signature{}); err == nil {
		t.Fatal("no folder, no file")
	}
}

func TestWriteFilesTheMarkdownAndOnlyThat(t *testing.T) {
	here, dir := tree(t, tracked("a.go"))
	put(t, dir, "a.go", "package a\n")
	sig, err := signature.Measure(here)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".game5")); err == nil {
		t.Fatal("measuring wrote something")
	}
	if err := signature.Write(here, sig); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(filepath.Join(dir, signature.Analysis))
	if err != nil || string(first) != sig.Markdown() {
		t.Fatalf("%q, %v", first, err)
	}
	var found []string
	filepath.WalkDir(dir, func(path string, entry os.DirEntry, _ error) error {
		if !entry.IsDir() {
			found = append(found, strings.TrimPrefix(path, dir+"/"))
		}
		return nil
	})
	if strings.Join(found, " ") != "."+"game5/metrics/analysis.md a.go" &&
		strings.Join(found, " ") != "a.go .game5/metrics/analysis.md" {
		t.Fatalf("files: %v", found)
	}
	// a second run at the same commit writes the same bytes
	again, err := signature.Measure(here)
	if err != nil || signature.Write(here, again) != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(filepath.Join(dir, signature.Analysis))
	if string(second) != string(first) {
		t.Fatalf("second run differs:\n%s\n%s", first, second)
	}
	// the anti-test: a changed file is not the same bytes
	put(t, dir, "a.go", "package a\n\n")
	changed, _ := signature.Measure(here)
	if changed.Markdown() == string(first) {
		t.Fatal("a changed file gave the same bytes")
	}
}

func TestWriteCannotMakeItsFolder(t *testing.T) {
	here, dir := tree(t, tracked())
	put(t, dir, ".game5", "a file where a folder goes")
	if err := signature.Write(here, signature.Signature{}); err == nil {
		t.Fatal("a file in the way is an error")
	}
	if err := os.Remove(filepath.Join(dir, ".game5")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, signature.Analysis+"/x", "the file's place is a folder")
	if err := signature.Write(here, signature.Signature{}); err == nil {
		t.Fatal("a folder in the way is an error")
	}
}

func TestTextAndMarkdownSayTheSame(t *testing.T) {
	sig := signature.Build([]signature.File{
		{Path: "p/x.go", Lines: 10}, {Path: "p/x_test.go", Lines: 20},
		{Path: "README.md", Lines: 4},
	})
	sig.Commit = "abc1234-dirty"
	text, md := sig.Text(), sig.Markdown()
	for _, want := range []string{"p  ", "2.0", "markdown", "twice",
		"lines     go 10, go test 20, everything 34\nfiles     3\npackages  1"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	first, _, _ := strings.Cut(md, "\n")
	if first != "written by `game signature` and committed. taken at "+
		"abc1234-dirty." {
		t.Errorf("first line %q", first)
	}
	for _, want := range []string{"| p | 10 | 20 | 2.0 | 0 | 2 |",
		"| markdown | 1 | 4 |", "twice", "everything 34"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if len(line) > 80 {
			t.Errorf("line over 80: %q", line)
		}
	}
	if strings.Contains(text, "\x1b") {
		t.Error("colour in the text")
	}
}

func TestBarsScaleOnlyPastForty(t *testing.T) {
	var files []signature.File
	for i := range 41 {
		name := "p" + strings.Repeat("x", i)
		files = append(files, signature.File{Path: name + "/a.go", Lines: 10})
	}
	files = append(files, signature.File{Path: "q/a.go", Lines: 10},
		signature.File{Path: "q/a_test.go", Lines: 10})
	text := signature.Build(files).Text()
	if !strings.Contains(text, "fewer           41  "+
		strings.Repeat("#", 40)+"\n") ||
		!strings.Contains(text, "about as many    1  #\n") {
		t.Fatalf("scaled bars:\n%s", text)
	}
	// the anti-test: forty or fewer are a mark each
	small := signature.Build(files[:40]).Text()
	if !strings.Contains(small, "fewer           40  "+
		strings.Repeat("#", 40)+"\n") {
		t.Fatalf("one mark each:\n%s", small)
	}
	few := signature.Build(files[:3]).Text()
	if !strings.Contains(few, "fewer            3  ###\n") {
		t.Fatalf("three marks:\n%s", few)
	}
}

func TestMeasureNamesAFolderItCannotLookIn(t *testing.T) {
	here, dir := tree(t, tracked("d/a.go"))
	put(t, dir, "d/a.go", "package a\n")
	shut := filepath.Join(dir, "d")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shut, 0o755) })
	if _, err := signature.Measure(here); err == nil {
		t.Fatal("a shut folder is an error")
	}
}

// a NUL as the very first byte is binary, and a byte after it is not
// what makes it so. the anti-test: the same bytes without it are lines.
func TestLinesBinaryByANULAtTheStart(t *testing.T) {
	got, binary := signature.Lines([]byte("\x00a\nb\n"))
	if got != count.Nothing || !binary {
		t.Fatalf("leading NUL: %d lines, binary %v", got, binary)
	}
	got, binary = signature.Lines([]byte("xa\nb\n"))
	if got != 2 || binary {
		t.Fatalf("no NUL: %d lines, binary %v", got, binary)
	}
}

// only the binary files are counted as binary, in a directory and in
// the total.
func TestBuildCountsOnlyTheBinaryFilesAsBinary(t *testing.T) {
	sig := signature.Build([]signature.File{
		{Path: "a/blob.bin", Binary: true}, {Path: "a/y.go", Lines: 5},
		{Path: "b/x.go", Lines: 1}, {Path: "b/z.go", Lines: 1},
		{Path: "b/w.go", Lines: 1},
	})
	if sig.Dirs[0].Binary != 1 || sig.Dirs[1].Binary != 0 ||
		sig.Total.Binary != 1 {
		t.Errorf("binary: a %d, b %d, total %d", sig.Dirs[0].Binary,
			sig.Dirs[1].Binary, sig.Total.Binary)
	}
}

// the listing failing is the error, with everything else answering.
func TestMeasureStopsWhenGitWillNotListFiles(t *testing.T) {
	answers := tracked("a.go")
	delete(answers, "ls-files -z")
	here, dir := tree(t, answers)
	put(t, dir, "a.go", "package a\n")
	if _, err := signature.Measure(here); err == nil {
		t.Fatal("no listing, no signature")
	}
}

// a file that cannot be looked at is named with what failed: the look,
// not the read.
func TestMeasureSaysItCouldNotLookAtAFile(t *testing.T) {
	here, dir := tree(t, tracked("d/a.go"))
	put(t, dir, "d/a.go", "package a\n")
	shut := filepath.Join(dir, "d")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shut, 0o755) })
	_, err := signature.Measure(here)
	if err == nil || !strings.Contains(err.Error(), "statat d/a.go") {
		t.Fatalf("want a look-at error, got %v", err)
	}
}

// the folder made and the file written have the modes they are given.
func TestWriteMakesTheFolderAndFileWithTheirModes(t *testing.T) {
	here, dir := tree(t, tracked())
	if err := signature.Write(here, signature.Signature{}); err != nil {
		t.Fatal(err)
	}
	folder, err := os.Stat(filepath.Join(dir, filepath.Dir(signature.Analysis)))
	if err != nil || folder.Mode().Perm() != 0o755 {
		t.Errorf("folder: %v, %v", folder, err)
	}
	file, err := os.Stat(filepath.Join(dir, signature.Analysis))
	if err != nil || file.Mode().Perm() != 0o644 {
		t.Errorf("file: %v, %v", file, err)
	}
}

// the folder failing is the error that says so, not the file's.
func TestWriteSaysWhichStepFailed(t *testing.T) {
	here, dir := tree(t, tracked())
	put(t, dir, ".game5", "a file where a folder goes")
	err := signature.Write(here, signature.Signature{})
	if err == nil || !strings.Contains(err.Error(), "openat .game5:") {
		t.Fatalf("want an error naming the folder, got %v", err)
	}
}

// the first column is left to its width and the rest to the right, and
// only the languages with files are listed.
func TestTextAlignsTheNameLeftAndListsOnlyLanguagesWithFiles(t *testing.T) {
	sig := signature.Build([]signature.File{
		{Path: "p/x.go", Lines: 10}, {Path: "README.md", Lines: 4},
	})
	text := sig.Text()
	for _, want := range []string{"\np          10 ", "\n.           0 ",
		"\nlanguage  files  lines\n", "\ngo            1     10\n"} {
		if !strings.Contains("\n"+text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"shell", "yaml", "toml", "json", "game"} {
		if strings.Contains(text, not) {
			t.Errorf("text lists %q with no files:\n%s", not, text)
		}
	}
}

// the markdown rule goes under the head of a table and nowhere else.
func TestMarkdownRulesOnlyUnderTheHead(t *testing.T) {
	sig := signature.Build([]signature.File{
		{Path: "p/x.go", Lines: 10}, {Path: "q/x.go", Lines: 10},
	})
	md := sig.Markdown()
	if !strings.Contains(md, "| directory | go | test | ratio | other | "+
		"files |\n| --- | ---: | ---: | ---: | ---: | ---: |\n| p |") {
		t.Errorf("no rule under the head:\n%s", md)
	}
	if got := strings.Count(md, "---:"); got != 5+2 {
		t.Errorf("rules: %d cells of ---:, want 7:\n%s", got, md)
	}
}
